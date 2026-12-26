//go:build windows && (amd64 || arm64)

package windows

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"
	"strings"
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

// TestTrayNumber numbers icons by their IDs, whatever order they come in,
// apart from the numbers NewTray counts.
func TestTrayNumber(t *testing.T) {
	number := func(ids ...string) map[string]uint32 {
		b := &Backend{trays: map[uint32]*tray{}}
		out := map[string]uint32{}
		for _, id := range ids {
			b.nextTray++
			tr := &tray{b: b, id: b.nextTray}
			b.trays[tr.id] = tr
			tr.SetID(id)
			if b.trays[tr.id] != tr || len(b.trays) != int(b.nextTray) {
				t.Fatalf("%q: the icons are %v", id, b.trays)
			}
			out[id] = tr.id
		}
		return out
	}
	a, b := number("app.cpu", "app.memory"), number("app.memory", "app.cpu")
	for id, n := range a {
		if b[id] != n {
			t.Errorf("%q is %#x, then %#x", id, n, b[id])
		}
		if n&(1<<31) == 0 {
			t.Errorf("%q is %#x, which NewTray may count to", id, n)
		}
	}
	if a["app.cpu"] == a["app.memory"] {
		t.Error("two IDs have one number")
	}
	// Without an ID, or with one another icon has, an icon keeps its own.
	if n := number("")[""]; n != 1 {
		t.Errorf("an icon without an ID is %#x", n)
	}
	if twice := number("app.cpu", "app.cpu"); twice["app.cpu"] != 2 {
		t.Errorf("an icon with the ID of another is %#x", twice["app.cpu"])
	}
}

// TestWhiten draws a template image white on a dark taskbar, as macOS
// tints it, keeping its shape.
func TestWhiten(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	src.SetNRGBA(0, 0, color.NRGBA{0, 0, 0, 255})
	src.SetNRGBA(1, 0, color.NRGBA{0, 0, 0, 56})
	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	out, err := whiten(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	for x, a := range []uint8{255, 56} {
		if c := color.NRGBAModel.Convert(img.At(x, 0)).(color.NRGBA); c != (color.NRGBA{255, 255, 255, a}) {
			t.Errorf("pixel %d is %v", x, c)
		}
	}
}

// TestTrayRefused adds an icon the notification area refuses, of no
// window: it stays unadded, which the next add retries, and the log says
// so once, rather than every time.
func TestTrayRefused(t *testing.T) {
	var out bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&out)
	b := &Backend{trays: map[uint32]*tray{}}
	tr := &tray{b: b, id: 1, tip: "refused"}
	b.trays[tr.id] = tr
	tr.add()
	tr.add()
	if tr.added {
		t.Fatal("an icon the notification area refused is added")
	}
	if n := strings.Count(out.String(), "did not take the tray icon"); n != 1 {
		t.Errorf("the log says %d times that the icon was refused: %q", n, out.String())
	}
	tr.Destroy()
}

// TestTrayNotificationIcon keeps a notification's temporary icon hidden on
// Windows 11 23H2+ (where the XAML tray still shows its balloon) and visible
// on earlier builds (where classic TrayNotify drops balloons for hidden
// icons), both when adding the icon and when showing the balloon.
func TestTrayNotificationIcon(t *testing.T) {
	orig := windowsBuild
	t.Cleanup(func() { windowsBuild = orig })
	b := &Backend{}
	for _, tc := range []struct {
		name   string
		build  uint32
		hidden bool
	}{
		{"Windows 10", 19045, false},
		{"Windows Server 2022", 20348, false},
		{"Windows 11 21H2", 22000, false},
		{"Windows 11 22H2 base", 22621, false},
		{"Windows 11 23H2", 22631, true},
		{"Windows 11 24H2", 26100, true},
	} {
		windowsBuild = func() uint32 { return tc.build }
		for _, flags := range []uint32{0, nifInfo} {
			d := (&tray{b: b, temporary: true}).data(flags)
			if tc.hidden {
				if d.Flags&nifState == 0 || d.State != nisHidden || d.StateMask != nisHidden {
					t.Errorf("%s flags %#x: the temporary icon is not hidden", tc.name, flags)
				}
			} else if d.Flags&nifState != 0 || d.State != 0 || d.StateMask != 0 {
				t.Errorf("%s flags %#x: the temporary icon sets visibility state (%#x/%#x/%#x)", tc.name, flags, d.Flags, d.State, d.StateMask)
			}
			if d := (&tray{b: b}).data(flags); d.Flags&nifState != 0 {
				t.Errorf("%s flags %#x: a tray icon sets its visibility", tc.name, flags)
			}
		}
	}
}

// TestTraysAppearanceTemporary turns the taskbar dark or light while a
// notification's temporary icon shows: it has no handler to tell.
func TestTraysAppearanceTemporary(t *testing.T) {
	b := &Backend{trays: map[uint32]*tray{}}
	tr := &tray{b: b, id: 1, temporary: true}
	tr.dark = !tr.Dark()
	b.trays[tr.id] = tr
	b.traysAppearance()
}

// TestTrayMenuAt opens the menus of icons as Windows 11 opens its own:
// centered on the icon, away from the taskbar by the gap, on whichever
// side of the monitor the taskbar is.
func TestTrayMenuAt(t *testing.T) {
	const gap = 24
	for _, c := range []struct {
		name    string
		icon    rect
		bar     rect
		edge    uint32
		pt      point
		flags   uintptr
		exclude rect
	}{
		{"bottom", rect{1800, 2100, 1840, 2140}, rect{0, 2064, 3840, 2160}, 3,
			point{1820, 2040}, tpmCenterAlign | tpmBottomAlign | tpmVertical, rect{0, 2040, 3840, 2160}},
		{"top", rect{1800, 20, 1840, 60}, rect{0, 0, 3840, 96}, abeTop,
			point{1820, 120}, tpmCenterAlign | tpmVertical, rect{0, 0, 3840, 120}},
		{"left", rect{20, 1800, 60, 1840}, rect{0, 0, 96, 2160}, abeLeft,
			point{120, 1820}, tpmVCenterAlign, rect{0, 0, 120, 2160}},
		{"right", rect{3780, 1800, 3820, 1840}, rect{3744, 0, 3840, 2160}, abeRight,
			point{3720, 1820}, tpmRightAlign | tpmVCenterAlign, rect{3720, 0, 3840, 2160}},
		// A second monitor, left of the primary, with negative
		// coordinates.
		{"bottom, left monitor", rect{-200, 1040, -170, 1070}, rect{-1920, 1032, 0, 1080}, 3,
			point{-185, 1008}, tpmCenterAlign | tpmBottomAlign | tpmVertical, rect{-1920, 1008, 0, 1080}},
	} {
		pt, flags, exclude := trayMenuAt(c.icon, c.bar, c.edge, gap)
		if pt != c.pt || flags != c.flags || exclude != c.exclude {
			t.Errorf("%s: at %v, flags %#x, out of %v; want %v, %#x, %v", c.name, pt, flags, exclude, c.pt, c.flags, c.exclude)
		}
		if !overlaps(c.icon, c.bar) {
			t.Errorf("%s: the icon is not on the taskbar", c.name)
		}
	}
	if overlaps(rect{0, 0, 10, 10}, rect{10, 0, 20, 10}) {
		t.Error("rectangles that touch overlap")
	}
}

type trayTestHandler struct {
	visible []bool
}

func (*trayTestHandler) Clicked()                      {}
func (*trayTestHandler) RightClicked()                 {}
func (*trayTestHandler) MenuWillOpen()                 {}
func (*trayTestHandler) AppearanceChanged()            {}
func (*trayTestHandler) FileDragOver(bool)             {}
func (*trayTestHandler) FilesDropped([]string)         {}
func (h *trayTestHandler) VisibleChanged(visible bool) { h.visible = append(h.visible, visible) }

// TestTrayHiddenBoundsDoesNotReadd checks that querying Bounds, rect or
// menuPlacement on a hidden or destroyed tray icon returns empty without
// re-adding it to the notification area, while first-time Bounds on a
// visible icon and SetVisible(true) still add it once.
func TestTrayHiddenBoundsDoesNotReadd(t *testing.T) {
	origNotify := shellNotifyIcon
	origGetRect := shellNotifyIconGetRect
	origBuild := windowsBuild
	t.Cleanup(func() {
		shellNotifyIcon = origNotify
		shellNotifyIconGetRect = origGetRect
		windowsBuild = origBuild
	})

	var adds, deletes, getRects int
	wantRect := rect{Left: 1800, Top: 2100, Right: 1840, Bottom: 2140}
	shellNotifyIcon = func(msg uint32, _ *notifyIconData) (bool, error) {
		switch msg {
		case nimAdd:
			adds++
		case nimDelete:
			deletes++
		}
		return true, nil
	}
	shellNotifyIconGetRect = func(uintptr, uint32) (rect, bool) {
		getRects++
		return wantRect, true
	}
	windowsBuild = func() uint32 { return 22631 }

	b := &Backend{trays: map[uint32]*tray{}}
	h := &trayTestHandler{}
	tr := &tray{b: b, h: h, id: 1}
	b.trays[tr.id] = tr

	// A visible icon not yet added by wmAppTrayAdd is added on first Bounds query.
	if got := tr.Bounds(); got.Width <= 0 || got.Height <= 0 {
		t.Fatalf("first Bounds() = %+v, want non-empty rect", got)
	}
	if !tr.added || adds != 1 || getRects != 1 {
		t.Fatalf("after first Bounds(): added=%v adds=%d getRects=%d, want true 1 1", tr.added, adds, getRects)
	}

	// Hide the icon, then query Bounds/rect/menuPlacement repeatedly:
	// none may re-add the icon or query Shell_NotifyIconGetRect.
	tr.SetVisible(false)
	if tr.added || tr.Visible() || deletes != 1 {
		t.Fatalf("after SetVisible(false): added=%v visible=%v deletes=%d, want false false 1", tr.added, tr.Visible(), deletes)
	}
	for range 3 {
		if r, ok := tr.rect(); ok || r != (rect{}) {
			t.Fatalf("hidden rect() = (%+v, %v), want zero false", r, ok)
		}
		if got := tr.Bounds(); got != (platform.Rect{}) {
			t.Fatalf("hidden Bounds() = %+v, want zero", got)
		}
		if _, _, _, ok := tr.menuPlacement(); ok {
			t.Fatal("hidden menuPlacement() = true, want false")
		}
	}
	if tr.added || tr.Visible() || adds != 1 || getRects != 1 {
		t.Fatalf("after hidden queries: added=%v visible=%v adds=%d getRects=%d, want false false 1 1", tr.added, tr.Visible(), adds, getRects)
	}

	// Showing it again adds the icon once and Bounds works again.
	tr.SetVisible(true)
	if !tr.added || !tr.Visible() || adds != 2 {
		t.Fatalf("after SetVisible(true): added=%v visible=%v adds=%d, want true true 2", tr.added, tr.Visible(), adds)
	}
	if r, ok := tr.rect(); !ok || r != wantRect {
		t.Fatalf("restored rect() = (%+v, %v), want (%+v, true)", r, ok, wantRect)
	}
	if got := tr.Bounds(); got.Width <= 0 || got.Height <= 0 {
		t.Fatalf("restored Bounds() = %+v, want non-empty rect", got)
	}
	if adds != 2 || getRects != 3 {
		t.Fatalf("after restored queries: adds=%d getRects=%d, want 2 3", adds, getRects)
	}
	if len(h.visible) != 2 || h.visible[0] != false || h.visible[1] != true {
		t.Fatalf("VisibleChanged calls = %v, want [false true]", h.visible)
	}

	// Destroying the icon deletes it; subsequent Bounds and SetVisible(true) do not re-add it.
	tr.Destroy()
	if tr.added || tr.Visible() || deletes != 2 {
		t.Fatalf("after Destroy(): added=%v visible=%v deletes=%d, want false false 2", tr.added, tr.Visible(), deletes)
	}
	for range 2 {
		if r, ok := tr.rect(); ok || r != (rect{}) {
			t.Fatalf("destroyed rect() = (%+v, %v), want zero false", r, ok)
		}
		if got := tr.Bounds(); got != (platform.Rect{}) {
			t.Fatalf("destroyed Bounds() = %+v, want zero", got)
		}
	}
	tr.SetVisible(true)
	if tr.added || tr.Visible() || adds != 2 || getRects != 3 {
		t.Fatalf("after destroyed queries: added=%v visible=%v adds=%d getRects=%d, want false false 2 3", tr.added, tr.Visible(), adds, getRects)
	}

	// Hiding an icon before it was ever added must also keep Bounds from adding it.
	tr2 := &tray{b: b, h: &trayTestHandler{}, id: 2}
	b.trays[tr2.id] = tr2
	tr2.SetVisible(false)
	if got := tr2.Bounds(); got != (platform.Rect{}) {
		t.Fatalf("never-added hidden Bounds() = %+v, want zero", got)
	}
	if tr2.added || adds != 2 || deletes != 2 || getRects != 3 {
		t.Fatalf("after never-added hidden Bounds(): added=%v adds=%d deletes=%d getRects=%d, want false 2 2 3", tr2.added, adds, deletes, getRects)
	}
	tr2.Destroy()
}
