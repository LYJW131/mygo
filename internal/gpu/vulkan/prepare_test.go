//go:build linux && !android && (amd64 || arm64 || loong64)

package vulkan

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/internal/wait"
)

// TestPrepareLock checks Prepare's locking and lifecycle without touching
// global state in the parent test process:
//   - while Prepare is busy and another goroutine holds devices.Lock (as
//     acquireDevice does for the whole newDevice call), Prepare returns
//     false without acquiring devices.Lock;
//   - when preparation finishes (both on success and on failure), every
//     queued non-nil callback runs once, nil callbacks are tolerated, and
//     subsequent Prepare calls return true without touching devices.Lock;
//   - when a device already exists before Prepare starts, Prepare returns
//     true without launching a goroutine.
func TestPrepareLock(t *testing.T) {
	if os.Getenv("MYGO_TEST_PREPARE_LOCK") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPrepareLock$", "-test.v")
		cmd.Env = append(os.Environ(), "MYGO_TEST_PREPARE_LOCK=1")
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		if err != nil {
			t.Fatal(err)
		}
		return
	}

	resetState := func() {
		prepared.Lock()
		prepared.busy, prepared.done, prepared.ready = false, false, nil
		prepared.Unlock()
		devices.Lock()
		devices.current, devices.kept = nil, nil
		devices.Unlock()
	}

	holdDevicesLock := func(t *testing.T) func() {
		t.Helper()
		locked, unlock, unlocked := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			devices.Lock()
			close(locked)
			<-unlock
			devices.Unlock()
			close(unlocked)
		}()
		wait.For(t, "devices.Lock to be held", locked)
		release := sync.OnceFunc(func() {
			close(unlock)
			wait.For(t, "devices.Lock to be released", unlocked)
		})
		t.Cleanup(release)
		return release
	}

	t.Run("busy_does_not_block_on_devices_lock", func(t *testing.T) {
		resetState()
		t.Cleanup(resetState)

		prepared.Lock()
		prepared.busy, prepared.done = true, false
		prepared.Unlock()

		releaseLock := holdDevicesLock(t)

		k1, k2, kNil := &toolkit{}, &toolkit{}, &toolkit{}
		var cb1, cb2 atomic.Int32
		var got struct{ r1, r2, rNil bool }
		done := make(chan struct{})
		go func() {
			got.r1 = Prepare(k1, func() { cb1.Add(1) })
			got.r2 = Prepare(k2, func() { cb2.Add(1) })
			got.rNil = Prepare(kNil, nil)
			close(done)
		}()
		t.Cleanup(func() {
			releaseLock()
			<-done
		})

		wait.For(t, "Prepare while busy and devices.Lock is held", done)
		if got.r1 || got.r2 || got.rNil {
			t.Fatalf("Prepare while busy returned (%v, %v, %v), want all false", got.r1, got.r2, got.rNil)
		}
		if k1.asked || k2.asked || kNil.asked {
			t.Fatalf("DMABUFFormats called while busy: (%v, %v, %v)", k1.asked, k2.asked, kNil.asked)
		}
		if cb1.Load() != 0 || cb2.Load() != 0 {
			t.Fatalf("callbacks ran before completion: cb1=%d cb2=%d", cb1.Load(), cb2.Load())
		}
		prepared.Lock()
		queued := len(prepared.ready)
		prepared.Unlock()
		if queued != 2 {
			t.Fatalf("queued callbacks = %d, want 2 (nil callback must be ignored)", queued)
		}

		releaseLock()
	})

	for _, tc := range []struct {
		name    string
		succeed bool
	}{
		{name: "complete_success", succeed: true},
		{name: "complete_failure", succeed: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetState()
			t.Cleanup(resetState)
			t.Setenv("MYGO_GPU", "1")

			inAcquire, releaseAcquire := make(chan struct{}), make(chan struct{})
			unblockAcquire := sync.OnceFunc(func() { close(releaseAcquire) })

			var makeCalls atomic.Int32
			fakeDev := &device{}
			prevMake := makeDevice
			makeDevice = func(bool) (*device, error) {
				makeCalls.Add(1)
				close(inAcquire)
				<-releaseAcquire
				if tc.succeed {
					return fakeDev, nil
				}
				return nil, errors.New("vulkan: simulated device creation failure")
			}
			t.Cleanup(func() { makeDevice = prevMake })
			t.Cleanup(func() {
				unblockAcquire()
				wait.Until(t, "Prepare goroutine to finish", func() bool {
					prepared.Lock()
					defer prepared.Unlock()
					return !prepared.busy
				})
			})

			// First Prepare (as AttachContent calls it) starts background acquireDevice.
			k0 := &toolkit{}
			if Prepare(k0, nil) {
				t.Fatal("initial Prepare returned true before device was made")
			}
			if !k0.asked {
				t.Fatal("initial Prepare did not call DMABUFFormats")
			}

			// Wait until Prepare's goroutine is inside acquireDevice holding devices.Lock.
			wait.For(t, "Prepare goroutine to hold devices.Lock in acquireDevice", inAcquire)

			// Subsequent Prepare calls (as waitGPU calls on the first frame) must not
			// block on devices.Lock while acquireDevice is running.
			k1, kNil, k2 := &toolkit{}, &toolkit{}, &toolkit{}
			var cb1, cb2 atomic.Int32
			cb1Done, cb2Done := make(chan struct{}), make(chan struct{})
			var got struct{ r1, rNil, r2 bool }
			callsDone := make(chan struct{})
			go func() {
				got.r1 = Prepare(k1, func() { cb1.Add(1); close(cb1Done) })
				got.rNil = Prepare(kNil, nil)
				got.r2 = Prepare(k2, func() { cb2.Add(1); close(cb2Done) })
				close(callsDone)
			}()
			t.Cleanup(func() {
				unblockAcquire()
				<-callsDone
			})

			wait.For(t, "Prepare calls while acquireDevice holds devices.Lock", callsDone)
			if got.r1 || got.rNil || got.r2 {
				t.Fatalf("Prepare while starting returned (%v, %v, %v), want all false", got.r1, got.rNil, got.r2)
			}
			if k1.asked || kNil.asked || k2.asked {
				t.Fatalf("DMABUFFormats re-queried while starting: (%v, %v, %v)", k1.asked, kNil.asked, k2.asked)
			}
			if cb1.Load() != 0 || cb2.Load() != 0 {
				t.Fatalf("callbacks fired before acquireDevice returned: cb1=%d cb2=%d", cb1.Load(), cb2.Load())
			}

			// Let acquireDevice finish and verify every queued callback runs once.
			unblockAcquire()
			wait.For(t, "first queued callback", cb1Done)
			wait.For(t, "second queued callback", cb2Done)

			if cb1.Load() != 1 || cb2.Load() != 1 {
				t.Fatalf("callback counts = (%d, %d), want (1, 1)", cb1.Load(), cb2.Load())
			}
			if n := makeCalls.Load(); n != 1 {
				t.Fatalf("makeDevice called %d times, want 1", n)
			}

			devices.Lock()
			cur, kept := devices.current, devices.kept
			devices.Unlock()
			if tc.succeed {
				if cur != fakeDev || kept != fakeDev || fakeDev.refs != 1 {
					t.Fatalf("device state after success: current=%p kept=%p refs=%d, want fakeDev kept with refs=1", cur, kept, fakeDev.refs)
				}
			} else if cur != nil || kept != nil {
				t.Fatalf("device state after failure: current=%p kept=%p, want nil", cur, kept)
			}

			// Once done, Prepare must return true immediately without invoking callbacks
			// or acquiring devices.Lock.
			releaseLock := holdDevicesLock(t)
			k3 := &toolkit{}
			var cb3 atomic.Int32
			var gotAfter bool
			afterDone := make(chan struct{})
			go func() {
				gotAfter = Prepare(k3, func() { cb3.Add(1) })
				close(afterDone)
			}()
			t.Cleanup(func() {
				releaseLock()
				<-afterDone
			})
			wait.For(t, "Prepare after completion while devices.Lock is held", afterDone)
			if !gotAfter {
				t.Fatal("Prepare after completion returned false, want true")
			}
			releaseLock()
			if cb3.Load() != 0 {
				t.Fatalf("callback after completion ran %d times, want 0", cb3.Load())
			}
			if k3.asked {
				t.Fatal("DMABUFFormats called after completion")
			}
			if n := makeCalls.Load(); n != 1 {
				t.Fatalf("makeDevice called %d times after completion, want 1", n)
			}
		})
	}

	t.Run("existing_device_fast_path", func(t *testing.T) {
		resetState()
		t.Cleanup(resetState)
		t.Setenv("MYGO_GPU", "1")

		var makeCalls atomic.Int32
		prevMake := makeDevice
		makeDevice = func(bool) (*device, error) {
			makeCalls.Add(1)
			return nil, errors.New("unexpected makeDevice call")
		}
		t.Cleanup(func() { makeDevice = prevMake })

		existing := &device{refs: 1}
		devices.Lock()
		devices.current = existing
		devices.Unlock()

		k := &toolkit{}
		var cb atomic.Int32
		if !Prepare(k, func() { cb.Add(1) }) {
			t.Fatal("Prepare returned false when devices.current != nil")
		}
		if k.asked {
			t.Fatal("DMABUFFormats called on existing-device fast path")
		}
		if cb.Load() != 0 {
			t.Fatalf("callback ran %d times on existing-device fast path, want 0", cb.Load())
		}
		if n := makeCalls.Load(); n != 0 {
			t.Fatalf("makeDevice called %d times on existing-device fast path, want 0", n)
		}
		prepared.Lock()
		busy, done, queued := prepared.busy, prepared.done, len(prepared.ready)
		prepared.Unlock()
		if busy || done || queued != 0 {
			t.Fatalf("prepared state mutated on existing-device fast path: busy=%v done=%v queued=%d", busy, done, queued)
		}
	})
}
