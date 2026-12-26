package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
)

// TestDialogFirstFocusTooltipDoesNotFlashOrSwallowEscape verifies that
// opening a Dialog or DialogBase (with or without an OverlayShortcut on
// Escape) whose first focusable element has a Tooltip does not immediately
// flash a 0ms focus tooltip over the dialog and closes on the very first
// Escape press.
func TestDialogFirstFocusTooltipDoesNotFlashOrSwallowEscape(t *testing.T) {
	for _, kind := range []string{"dialog", "dialogbase_shortcut", "modal_overlay_shortcut"} {
		t.Run(kind, func(t *testing.T) {
			open := NewSignal(false)
			shortcutClosed := 0
			var closeBtn Element

			tt := NewTester(func() {
				Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
					Button("Upload").OnClick(func() { open.Set(true) })
				})
				content := func(panel Element) {
					closeBtn = Button("×").Label("Close").Tooltip("Close dialog").OnClick(func() { open.Set(false) })
					Button("Confirm").Tooltip("Start upload")
				}
				switch kind {
				case "dialog":
					Dialog(open, content)
				case "dialogbase_shortcut":
					DialogBase(open, func(_, panel Element) {
						panel.OverlayShortcut(0, KeyEscape, func() {
							shortcutClosed++
							open.Set(false)
						})
						content(panel)
					})
				case "modal_overlay_shortcut":
					Show(open, func() {
						Overlay(func() {
							panel := Column().Modal().OverlayShortcut(0, KeyEscape, func() {
								shortcutClosed++
								open.Set(false)
							})
							panel.Children(func() { content(panel) })
						})
					})
				}
			}, 480, 360)

			// Trigger via keyboard so focusVisible is true when the modal opens.
			tt.Key(0, KeyTab)
			wantFocus(t, tt, "Upload")
			tt.Key(0, KeyEnter)
			tt.Frame()

			if !open.Peek() {
				t.Fatal("dialog did not open")
			}
			if !closeBtn.Focused() || !closeBtn.FocusVisible() {
				t.Fatalf("first focusable close button: focused=%v visible=%v, want both true", closeBtn.Focused(), closeBtn.FocusVisible())
			}
			if tt.HasText("Close dialog") {
				t.Fatalf("0ms focus tooltip flashed on dialog open; texts=%q", tt.Texts())
			}

			// First Escape immediately closes the dialog (not swallowed by a tooltip).
			tt.Key(0, KeyEscape)
			tt.Frame()
			if open.Peek() {
				t.Fatal("first Escape did not close the dialog")
			}
			if kind != "dialog" && shortcutClosed != 1 {
				t.Errorf("OverlayShortcut(KeyEscape) count = %d, want 1", shortcutClosed)
			}
		})
	}
}

// TestDialogTooltipHoverEscapeAndTabNavigation verifies:
//   - hovering the auto-focused button inside a dialog still shows its hover
//     tooltip after the delay, and Escape dismisses the hover tooltip first
//     without closing the dialog (WCAG 1.4.13); a second Escape closes the dialog;
//   - explicit Tab navigation inside a dialog shows focus tooltips normally,
//     and Shift+Tab back to the first button shows its tooltip too;
//   - pressing Escape while a focus tooltip is shown inside a closable dialog
//     still closes the dialog in one press (and if the dialog refuses Escape,
//     still dismisses the focus tooltip).
func TestDialogTooltipHoverEscapeAndTabNavigation(t *testing.T) {
	t.Run("hover tooltip inside dialog still dismisses on Escape (WCAG 1.4.13)", func(t *testing.T) {
		open := NewSignal(false)
		tt := NewTester(func() {
			Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
				Button("Open").OnClick(func() { open.Set(true) })
			})
			Dialog(open, func(panel Element) {
				Button("×").Label("Close").Tooltip("Close dialog").OnClick(func() { open.Set(false) })
				Button("Save").Tooltip("Save draft")
			})
		}, 480, 360)

		tt.Key(0, KeyTab)
		tt.Key(0, KeyEnter)
		tt.Frame()
		if tt.HasText("Close dialog") {
			t.Fatal("tooltip flashed on modal open")
		}

		// Explicitly hovering Close shows its hover tooltip.
		if err := tt.Hover("Close"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if !tt.HasText("Close dialog") {
			t.Fatalf("hover tooltip did not show on auto-focused close button; texts=%q", tt.Texts())
		}

		// First Escape dismisses the hover tooltip without closing the dialog.
		tt.Key(0, KeyEscape)
		tt.Frame()
		if tt.HasText("Close dialog") {
			t.Fatal("Escape did not dismiss hover tooltip")
		}
		if !open.Peek() {
			t.Fatal("Escape on hover tooltip also closed the dialog")
		}

		// Second Escape closes the dialog.
		tt.Key(0, KeyEscape)
		tt.Frame()
		if open.Peek() {
			t.Fatal("second Escape did not close the dialog")
		}
	})

	t.Run("Tab navigation shows focus tooltip and single Escape closes dialog", func(t *testing.T) {
		open := NewSignal(false)
		tt := NewTester(func() {
			Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
				Button("Open").OnClick(func() { open.Set(true) })
			})
			Dialog(open, func(panel Element) {
				Button("×").Label("Close").Tooltip("Close dialog").OnClick(func() { open.Set(false) })
				Button("Save").Tooltip("Save draft")
			})
		}, 480, 360)

		tt.Key(0, KeyTab)
		tt.Key(0, KeyEnter)
		tt.Frame()

		// Tabbing to Save shows Save's focus tooltip.
		tt.Key(0, KeyTab)
		if !tt.HasText("Save draft") {
			t.Fatalf("Tab to Save did not show focus tooltip; texts=%q", tt.Texts())
		}

		// Shift+Tab back to Close now shows Close's focus tooltip.
		tt.Key(Shift, KeyTab)
		if !tt.HasText("Close dialog") {
			t.Fatalf("Shift+Tab back to Close did not show focus tooltip; texts=%q", tt.Texts())
		}

		// Escape closes the dialog in one press despite the focus tooltip.
		tt.Key(0, KeyEscape)
		tt.Frame()
		if open.Peek() {
			t.Fatal("Escape was swallowed by focus tooltip inside dialog")
		}
	})

	t.Run("AutoFocus tipped button inside dialog suppresses frame-0 tooltip and allows later Tab tooltip", func(t *testing.T) {
		for _, mode := range []string{"autofocus", "autofocus_before_tip", "sync_focus", "sync_focus_before_tip", "modal_overlay_autofocus"} {
			t.Run(mode, func(t *testing.T) {
				open := NewSignal(false)
				var actionBtn Element
				tt := NewTester(func() {
					Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
						Button("Open").OnClick(func() { open.Set(true) })
					})
					body := func() {
						Button("First")
						switch mode {
						case "autofocus":
							actionBtn = Button("Action").Tooltip("Run action").AutoFocus()
						case "autofocus_before_tip":
							actionBtn = Button("Action").AutoFocus().Tooltip("Run action")
						case "sync_focus":
							actionBtn = Button("Action").Tooltip("Run action")
							actionBtn.Focus()
						case "sync_focus_before_tip":
							actionBtn = Button("Action")
							actionBtn.Focus()
							actionBtn.Tooltip("Run action")
						case "modal_overlay_autofocus":
							actionBtn = Button("Action").Tooltip("Run action").AutoFocus()
						}
					}
					if mode == "modal_overlay_autofocus" {
						Show(open, func() {
							Overlay(func() {
								Column().Modal().OverlayShortcut(0, KeyEscape, func() { open.Set(false) }).Children(body)
							})
						})
					} else {
						Dialog(open, func(panel Element) { body() })
					}
				}, 480, 360)

				tt.Key(0, KeyTab)
				tt.Key(0, KeyEnter)
				tt.Frame()

				if !actionBtn.Focused() || !actionBtn.FocusVisible() {
					t.Fatalf("Action button: focused=%v visible=%v, want both true", actionBtn.Focused(), actionBtn.FocusVisible())
				}
				if tt.HasText("Run action") {
					t.Fatalf("tooltip flashed on frame 0 for %s; texts=%q", mode, tt.Texts())
				}

				// Manual Tab away and back to Action shows its focus tooltip normally.
				tt.Key(0, KeyTab)
				tt.Key(0, KeyTab)
				if !actionBtn.Focused() || !tt.HasText("Run action") {
					t.Fatalf("manual Tab back to Action: focused=%v texts=%q", actionBtn.Focused(), tt.Texts())
				}

				// First Escape closes the dialog.
				tt.Key(0, KeyEscape)
				tt.Frame()
				if open.Peek() {
					t.Fatal("first Escape did not close dialog with AutoFocus tipped button")
				}
			})
		}
	})

	t.Run("refusable dialog staying open still dismisses focus tooltip on Escape", func(t *testing.T) {
		open := NewSignal(false)
		busy := NewSignal(true)
		tt := NewTester(func() {
			Watch(open.Get, func(on, prev bool) {
				if !on && prev && busy.Peek() {
					open.Set(true)
				}
			})
			Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
				Button("Open").OnClick(func() { open.Set(true) })
			})
			Dialog(open, func(panel Element) {
				Button("Close").Tooltip("Close dialog")
				Button("Save").Tooltip("Save draft")
			})
		}, 480, 360)

		tt.Key(0, KeyTab)
		tt.Key(0, KeyEnter)
		tt.Frame()
		tt.Key(0, KeyTab)
		if !tt.HasText("Save draft") {
			t.Fatal("focus tooltip did not show on Save")
		}
		tt.Key(0, KeyEscape)
		tt.Frame()
		if !open.Peek() {
			t.Fatal("refusable dialog closed while busy")
		}
		if tt.HasText("Save draft") {
			t.Fatal("focus tooltip remained visible after Escape on refusable dialog")
		}
	})

	t.Run("unclosable modal still lets Escape dismiss focus tooltip", func(t *testing.T) {
		open := NewSignal(false)
		tt := NewTester(func() {
			Column().Style(style.Padding(20), style.Align(style.Start)).Children(func() {
				Button("Open").OnClick(func() { open.Set(true) })
			})
			Show(open, func() {
				Overlay(func() {
					Column().Modal().Children(func() {
						Button("First").Tooltip("First tip")
						Button("Second").Tooltip("Second tip")
					})
				})
			})
		}, 480, 360)

		tt.Key(0, KeyTab)
		tt.Key(0, KeyEnter)
		tt.Frame()
		tt.Key(0, KeyTab)
		if !tt.HasText("Second tip") {
			t.Fatal("focus tooltip did not show on Second")
		}
		tt.Key(0, KeyEscape)
		tt.Frame()
		if tt.HasText("Second tip") {
			t.Fatal("Escape did not dismiss focus tooltip inside unclosable modal")
		}
	})
}
