//go:build !js

package mygo

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/egoist/mygo/internal/update"
)

func TestPreparedUpdate(t *testing.T) {
	for _, from := range []string{"", "1.1.9"} {
		t.Run("from="+from, func(t *testing.T) {
			_, key, m, _ := updateServer(t, "1.2.0", "new", from)
			target, main := installedApp(t)
			prepare := func() *PreparedUpdate {
				t.Helper()
				pending, err := prepareUpdate(t.Context(), httpGet, m, key, "1.1.9", target, nil)
				if err != nil {
					t.Fatal(err)
				}
				if b, err := os.ReadFile(main); err != nil || string(b) != "v1" {
					t.Fatalf("premature replacement: %q %v", b, err)
				}
				return pending
			}
			p := prepare()
			cleanPreparedUpdates(target)
			if _, err := os.Stat(p.work); err != nil {
				t.Fatal("removed live update", err)
			}
			p.lock.Close() // Simulate a process exiting without running cleanup.
			cleanPreparedUpdates(target)
			if _, err := os.Stat(p.work); !os.IsNotExist(err) {
				t.Fatal("abandoned update survived")
			}
			p = prepare()
			if err := p.Discard(); err != nil {
				t.Fatal(err)
			}
			if err := p.Commit(); err == nil {
				t.Fatal("discarded update committed")
			}
			if left := leftoversBeside(target); len(left) > 0 {
				t.Fatalf("discard left %v", left)
			}
			p = prepare()
			quit := runningApp(t)
			if err := p.Commit(); err != nil {
				t.Fatal(err)
			}
			quit()
			if b, err := os.ReadFile(main); err != nil || string(b) != "new" {
				t.Fatalf("commit: %q %v", b, err)
			}
		})
	}
}

func TestCheckSourceVersionPolicy(t *testing.T) {
	srv, key, _, _ := updateServer(t, "1.2.0", "new", "")
	src := feedSource(srv.URL + "/update.json")
	reject := errors.New("unrelated commits")
	for _, tc := range []struct {
		current string
		err     error
	}{{"1.1.9", reject}, {"1.3.0", nil}} {
		got, err := checkUpdateIf(t.Context(), src, key, tc.current, false, func(v string) (bool, error) { return v == "1.2.0", tc.err })
		if !errors.Is(err, tc.err) || (got != nil) != (tc.err == nil) {
			t.Fatalf("version policy: %v %v", got, err)
		}
	}
	if got, err := checkUpdate(context.Background(), src, key, "1.3.0", false); err != nil || got != nil {
		t.Fatal("default downgrade guard lost")
	}
}

func installAppImage(ctx context.Context, get update.Getter, m update.Manifest, key, current, target string, progress func(downloaded, total int64)) error {
	p, err := prepareAppImage(ctx, get, m, key, current, target, progress)
	if err != nil {
		return err
	}
	return p.commitUnlessCanceled(ctx)
}

func installUpdate(ctx context.Context, get update.Getter, m update.Manifest, key, current, target string, progress func(downloaded, total int64)) error {
	p, err := prepareUpdate(ctx, get, m, key, current, target, progress)
	if err != nil {
		return err
	}
	return p.commitUnlessCanceled(ctx)
}
