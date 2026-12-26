package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

// TestSelectBaseFocusReturnsToTriggerNotStaleInput verifies that closing a
// SelectBase opened while another (off-screen) input holds focus returns focus
// to the select's trigger rather than jumping back to the stale input.
func TestSelectBaseFocusReturnsToTriggerNotStaleInput(t *testing.T) {
	for _, mode := range []string{"access_press", "programmatic", "escape", "tab"} {
		t.Run(mode, func(t *testing.T) {
			text := NewSignal("4")
			level := NewSignal("Info")
			open := NewSignal(false)
			scroll := NewScrollState()
			var triggerEl, afterEl Element

			tt := NewTester(func() {
				ScrollView().TrackScroll(scroll).Style(style.Width(400), style.Height(300)).Children(func() {
					Column().Style(style.Padding(16), style.Gap(12), style.Align(style.Start)).Children(func() {
						TextInput(text).Label("Concurrency").Style(style.Width(200))
						Box().Style(style.Height(1500), style.NoShrink(true))
						sel := SelectBaseOpen(level, open)
						triggerEl = sel.Trigger.Label("Log Level").Style(style.Padding(6)).Children(func() {
							Text(level)
						})
						sel.Popup(func(panel Element) {
							for _, v := range []string{"Info", "Debug", "Error"} {
								sel.Item(v).Label(v).Style(style.Padding(4)).Children(func() { Text(v) })
							}
						})
						afterEl = Button("After Select")
					})
				})
			}, 400, 300)

			// Focus the top input, then scroll 1500px down so it is off-screen.
			tt.Focus("Concurrency")
			wantFocus(t, tt, "Concurrency")
			scroll.ScrollTo(0, 1500)
			tt.Frame()
			if scroll.Y() < 1000 {
				t.Fatalf("scroll Y = %v, want scrolled near bottom", scroll.Y())
			}
			// Stale off-screen input still holds focus.
			wantFocus(t, tt, "Concurrency")

			switch mode {
			case "access_press":
				tt.send(platform.SurfaceEvent{
					Kind:   platform.AccessAction,
					ID:     uint64(triggerEl.id),
					Action: platform.AccessPress,
				})
				tt.Frame()
				if !open.Peek() {
					t.Fatal("AccessPress did not open SelectBase")
				}
				tt.Click("Debug")
				if level.Peek() != "Debug" || open.Peek() {
					t.Fatalf("after choosing Debug: level=%q open=%v", level.Peek(), open.Peek())
				}
				wantFocus(t, tt, "Log Level")
			case "programmatic":
				open.Set(true)
				tt.Frame()
				wantFocus(t, tt, "Info")
				tt.Key(0, KeyDown)
				tt.Key(0, KeyEnter)
				if level.Peek() != "Debug" || open.Peek() {
					t.Fatalf("after Enter on Debug: level=%q open=%v", level.Peek(), open.Peek())
				}
				wantFocus(t, tt, "Log Level")
			case "escape":
				open.Set(true)
				tt.Frame()
				tt.Key(0, KeyEscape)
				if open.Peek() {
					t.Fatal("Escape did not close SelectBase")
				}
				wantFocus(t, tt, "Log Level")
			case "tab":
				open.Set(true)
				tt.Frame()
				tt.Key(0, KeyTab)
				if open.Peek() {
					t.Fatal("Tab did not close SelectBase")
				}
				if tt.e.focused != afterEl.id {
					t.Fatalf("Tab moved focus to node %d, want After Select (%d)", tt.e.focused, afterEl.id)
				}
			}

			if tt.Focused("Concurrency") {
				t.Fatal("focus jumped back to the stale off-screen TextInput")
			}
		})
	}
}

// TestPopupCloseDoesNotStealFocusFromOtherControl verifies that clicking a
// different focusable control to dismiss a non-swallowing popup (MenuBase) or
// moving focus elsewhere before closing a SelectBase leaves focus on that
// control rather than pulling it back to the trigger.
func TestPopupCloseDoesNotStealFocusFromOtherControl(t *testing.T) {
	menuOpen := NewSignal(false)
	selOpen := NewSignal(false)
	choice := NewSignal("A")
	var otherBtn Element
	tt := NewTester(func() {
		Column().Style(style.Padding(20), style.Gap(16), style.Align(style.Start)).Children(func() {
			m := MenuBase(menuOpen)
			m.Trigger.Label("Menu").Style(style.Padding(6)).Children(func() { Text("Menu") })
			m.Popup(func(Element) {
				m.Item().Label("Item 1").Style(style.Padding(4)).Children(func() { Text("Item 1") })
			})

			sel := SelectBaseOpen(choice, selOpen)
			sel.Trigger.Label("Pick").Style(style.Padding(6)).Children(func() { Text(choice) })
			sel.Popup(func(Element) {
				sel.Item("A").Label("A").Style(style.Padding(4)).Children(func() { Text("A") })
				sel.Item("B").Label("B").Style(style.Padding(4)).Children(func() { Text("B") })
			})

			otherBtn = Button("Other")
		})
	}, 400, 400)

	// Clicking Other outside an open MenuBase dismisses the menu and focuses Other.
	tt.Click("Menu")
	if !menuOpen.Peek() {
		t.Fatal("MenuBase did not open")
	}
	tt.Click("Other")
	if menuOpen.Peek() {
		t.Fatal("clicking Other did not close MenuBase")
	}
	wantFocus(t, tt, "Other")

	// Moving focus to Other programmatically before closing SelectBase must not
	// let popLayer steal focus back to Pick.
	selOpen.Set(true)
	tt.Frame()
	wantFocus(t, tt, "A")
	otherBtn.Focus()
	wantFocus(t, tt, "Other")
	selOpen.Set(false)
	tt.Frame()
	wantFocus(t, tt, "Other")
}

// TestPopoverMenuButtonAndContextMenuFocusReturn verifies that a
// PopoverMenuButton opened via AccessPress while another input holds focus
// returns focus to the button, while a ContextMenuBase without a trigger still
// returns focus to the previously focused element.
func TestPopoverMenuButtonAndContextMenuFocusReturn(t *testing.T) {
	ctxOpen := NewSignal(false)
	var menuBtn Element
	tt := NewTester(func() {
		Column().Style(style.Padding(20), style.Gap(12), style.Align(style.Start)).Children(func() {
			TextInput(NewSignal("hello")).Label("Old Input").Style(style.Width(200))
			menuBtn = Button("Actions").PopoverMenuButton(func(m *Menu) {
				m.Item("Copy")
			})
			target := Box().Label("Canvas").Style(style.Width(200), style.Height(40))
			cm := ContextMenuBase(target, ctxOpen)
			cm.Popup(func(Element) {
				cm.Item().Label("Inspect").Style(style.Padding(4)).Children(func() { Text("Inspect") })
			})
		})
	}, 400, 400)

	// PopoverMenuButton opened via AccessPress while Old Input has focus.
	tt.Focus("Old Input")
	tt.send(platform.SurfaceEvent{
		Kind:   platform.AccessAction,
		ID:     uint64(menuBtn.id),
		Action: platform.AccessPress,
	})
	tt.Frame()
	if !tt.HasText("Copy") {
		t.Fatal("PopoverMenuButton did not open")
	}
	tt.Key(0, KeyEscape)
	wantFocus(t, tt, "Actions")

	// ContextMenuBase has no trigger: closing returns focus to the previously focused element.
	tt.Focus("Old Input")
	tt.RightClick("Canvas")
	if !ctxOpen.Peek() {
		t.Fatal("ContextMenuBase did not open")
	}
	tt.Key(0, KeyEscape)
	wantFocus(t, tt, "Old Input")
}
