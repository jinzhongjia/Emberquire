package ui

import (
	"strings"

	"emberquire/internal/core"
	"emberquire/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ghostIconButton renders a compact borderless toolbar icon button matching
// macOS Sequoia toolbar ergonomics.
func ghostIconButton(key string, icon *ui.SVG, label string, active, disabled bool) bool {
	btn := ui.ButtonBase().Key(key).Label(label).Tooltip(label).Disabled(disabled).Style(s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(7))
	iconColor := s.Palette.TextMuted
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case active:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Background(s.Palette.Accent.Alpha(0.14))
		iconColor = s.Palette.Accent
	case btn.Pressed() && !disabled:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Background(s.Palette.SurfacePressed)
		iconColor = s.Palette.Text
	case btn.Hovered() && !disabled:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Background(s.Palette.SurfaceHover)
		iconColor = s.Palette.Text
	}
	btn.Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(iconColor))
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return btn.Clicked()
}

// ghostTextButton renders a borderless icon + text toolbar button.
func ghostTextButton(key string, icon *ui.SVG, text string, active, disabled bool) bool {
	btn := ui.ButtonBase().Key(key).Disabled(disabled).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Padding(5, 10), s.Radius(7))
	fg := s.Palette.TextMuted
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case active:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Background(s.Palette.Accent.Alpha(0.14))
		fg = s.Palette.Accent
	case btn.Pressed() && !disabled:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Background(s.Palette.SurfacePressed)
		fg = s.Palette.Text
	case btn.Hovered() && !disabled:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		btn.Background(s.Palette.SurfaceHover)
		fg = s.Palette.Text
	}
	btn.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(fg))
		}
		if text != "" {
			ui.Text(text).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
		}
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return btn.Clicked()
}

// appleMenuOpts returns elevated, crisp macOS popover menu styling.
func appleMenuOpts(p applePalette) ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{
		Panel: func(panel ui.Element) {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			// TODO(mygo 1.0): .NoShadow is an attribute now: put s.Shadow(s.BoxShadow{}), no shadow, in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			panel.Background(p.Elevated).
				Border(1, p.PopoverBorder).
				Radius(10).
				Padding(4).
				NoShadow().
				Shadow(0, 12, 32, 0, p.ShadowStrong)
		},
		Item: func(item ui.Element) {
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			item.Padding(5, 10).Radius(6)
		},
	}
}

// styleApplePopover applies elevated popover chrome to a PopoverBase panel.
func styleApplePopover(panel ui.Element, p applePalette) {
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	panel.Background(p.Elevated).
		Border(1, p.PopoverBorder).
		Radius(12).
		Shadow(0, 14, 38, 0, p.ShadowStrong).
		Padding(16).
		Gap(10)
}

// renderBookCoverThumb renders either the book's decoded cover artwork with a
// subtle tactile spine sheen or a refined procedural cloth cover.
func renderBookCoverThumb(book core.Book, cover ui.ImageSource, w, h float32, p applePalette) {
	compact := w < 64
	if cover != nil {
		ui.Box().Style(s.Width(w), s.Height(h), s.Overflow(s.Clip)).Children(func() {
			ui.Image(cover).Fit(ui.Cover).Style(s.Width(w), s.Height(h))
			// Subtle left spine crease sheen for physical book depth.
			spineW := float32(6)
			if compact {
				spineW = 3
			}
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(spineW), ui.GradientFill(ui.LinearGradient{
				Angle: 90,
				Stops: []ui.GradientStop{
					{Color: s.RGBA(0, 0, 0, 0.24), At: 0},
					{Color: s.RGBA(255, 255, 255, 0.14), At: 0.45},
					{Color: s.RGBA(0, 0, 0, 0.0), At: 1},
				},
			}))
			// TODO(mygo 1.0): .Border(p.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.BorderWidth(1), s.BorderColor(p.Hairline), s.Radius(2, 7, 7, 2))
		})
		return
	}
	from, to, ink, sub := bookCloth(book.ID + ":" + book.Title)
	padH := float32(14)
	padV := float32(16)
	titleSize := float32(14)
	if compact {
		padH, padV, titleSize = 4, 5, 7
	}
	// TODO(mygo 1.0): .LinearGradient(ui.LinearGradient{From: from, To: to, Angle: 155, Oklab: true}) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, ui.GradientFill(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(w), s.Height(h), s.Overflow(s.Clip), s.Padding(padV, padH, padV-2, padH+4), s.Justify(s.SpaceBetween), ui.GradientFill(ui.LinearGradient{From: from, To: to, Angle: 155, Oklab: true})).
		Children(func() {
			// Tactile cloth spine crease along the left edge.
			spineW := float32(8)
			if compact {
				spineW = 3
			}
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0), s.Width(spineW), ui.GradientFill(ui.LinearGradient{
				Angle: 90,
				Stops: []ui.GradientStop{
					{Color: s.RGBA(0, 0, 0, 0.30), At: 0},
					{Color: s.RGBA(255, 255, 255, 0.10), At: 0.55},
					{Color: s.RGBA(0, 0, 0, 0.0), At: 1},
				},
			}))
			if !compact {
				ui.Column().Style(s.Gap(6)).Children(func() {
					// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(book.Title).Style(s.Font(nativeFontFamily("serif")), s.FontSize(titleSize), s.FontWeight(700), s.TextColor(ink), s.LineHeight(1.3), s.MaxLines(4))
					if book.Author != "" {
						// TODO(mygo 1.0): .TextColor(sub) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(book.Author).Style(s.FontSize(11), s.TextColor(sub), s.MaxLines(2), s.LineHeight(1.3))
					}
				})
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(sub) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(strings.ToUpper(book.Format)).Style(s.FontSize(9.5), s.FontWeight(600), s.LetterSpacing(1.1), s.TextColor(sub))
				})
			} else {
				// TODO(mygo 1.0): .TextColor(sub) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(strings.ToUpper(book.Format)).Style(s.FontSize(titleSize), s.FontWeight(700), s.TextColor(sub))
			}
		})
}

// bookCoverCard draws a floating Apple Books-style cover without a heavy outer
// card frame: tactile 2:3 cover, subtle shadow lift on hover, crisp title,
// author, and hairline progress indicator.
func bookCoverCard(book core.Book, cover ui.ImageSource, percent float64, p applePalette, m locales.Messages, onOpen func(), menu func(*ui.Menu)) {
	ui.Column().Style(s.Width(148), s.Gap(8)).ContextMenu(menu).Children(func() {
		coverBtn := ui.ButtonBase().Key(book.ID).Style(s.Width(148), s.Height(212), s.Overflow(s.Clip), s.Radius(2, 7, 7, 2)).Tooltip(m.BookOpenTooltip(book.Title))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if coverBtn.Hovered() {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			coverBtn.Shadow(0, 12, 26, -3, p.BookShadowHover)
		} else {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			coverBtn.Shadow(0, 6, 18, -2, p.BookShadow)
		}
		coverBtn.Children(func() {
			renderBookCoverThumb(book, cover, 148, 212, p)
			if book.Path == "" {
				ui.Row().Style(s.Position(s.Absolute), s.Top(8), s.Right(8), s.Gap(3), s.Align(s.Center), s.Padding(2, 6), s.Radius(999), s.Background(s.RGBA(20, 20, 22, 0.72))).Children(func() {
					ui.Icon(iconCloud).Style(s.Width(11), s.Height(11), s.TextColor(s.Hex("#ffffff")))
					ui.Text(m.BookCloudBadge()).Style(s.FontSize(10), s.FontWeight(500), s.TextColor(s.Hex("#ffffff")))
				})
			}
		})
		coverBtn.OnClick(onOpen)

		ui.Column().Style(s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(book.Title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text), s.Grow(1), s.SingleLine(true)).Tooltip(book.Title)
				more := ui.ButtonBase().Key("more-"+book.ID).Label(m.CommonMoreActions()).Tooltip(m.CommonMoreActions()).Style(s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.Radius(5))
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if more.Hovered() {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					more.Background(s.Palette.SurfaceHover)
				}
				more.Children(func() {
					ui.Icon(iconMore).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
				})
				more.PopoverMenuButton(menu, appleMenuOpts(p))
			})
			if book.Author != "" {
				ui.Text(book.Author).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
			switch {
			case book.Path == "":
				ui.Text(m.BookCloudClickDownload()).Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
			case percent >= 1:
				ui.Text(m.BookFinished()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			case percent > 0:
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(2, 0, 0, 0)).Children(func() {
					ui.ProgressBar(percent).Style(s.Height(3), s.Radius(2), s.Grow(1))
					// TODO(mygo 1.0): .TextColor(p.TextTertiary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf("%.0f%%", percent*100).Style(s.FontSize(11), s.TextColor(p.TextTertiary))
				})
			}
		})
	})
}

// confirmModal holds state for Emberquire's custom MyGo confirmation dialog,
// replacing native system alert sheets so every dialog matches the app's UI.
type confirmModal struct {
	open         bool
	title        string
	message      string
	confirmText  string
	cancelText   string
	destructive  bool
	onConfirm    func()
	onConfirmCtx func()
}

// renderConfirmDialog draws a compact, authentic macOS alert sheet using
// MyGo's ui.DialogBase: restrained scrim, left-aligned desktop typography,
// soft-tinted destructive action on the left, and safe primary default on the right.
func renderConfirmDialog(m *confirmModal, p applePalette, msg locales.Messages) {
	if !m.open {
		return
	}

	backdropCol := s.RGBA(0, 0, 0, 0.14)
	if p.Dark {
		backdropCol = s.RGBA(0, 0, 0, 0.42)
	}
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep m.open in a *ui.Signal and pass it
	ui.DialogBase(&m.open, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(backdropCol)
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Column is an attribute now: put s.Direction(s.Vertical) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(300).
			Column().
			Padding(20, 20, 16, 20).
			Gap(6).
			AlignItems(s.Start).
			Background(p.Elevated).
			Border(1, p.PopoverBorder).
			Radius(14).
			Shadow(0, 16, 44, -4, p.ShadowStrong)

		ui.Text(m.title).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text), s.LineHeight(1.4), s.Width(s.Fill))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if m.message != "" {
			ui.Text(m.message).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.5), s.Width(s.Fill))
		}

		cancelLabel := m.cancelText
		if cancelLabel == "" {
			cancelLabel = msg.CommonCancel()
		}
		confirmLabel := m.confirmText
		if confirmLabel == "" {
			confirmLabel = msg.CommonConfirm()
		}

		renderPrimary := func(key, label string, onClick func()) {
			btn := ui.ButtonBase().Key(key).Style(s.Grow(1), s.Height(30), s.Align(s.Center), s.Justify(s.Center), s.Radius(8)).AutoFocus()
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			switch {
			case btn.Pressed():
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				btn.Background(s.Palette.AccentPressed)
			case btn.Hovered():
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				btn.Background(s.Palette.AccentHover)
			default:
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				btn.Background(s.Palette.Accent)
			}
			btn.Children(func() {
				ui.Text(label).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.AccentText))
			})
			btn.OnClick(func() {
				defer touch()
				onClick()
			})
		}

		renderCancel := func() {
			m.open = false
			m.onConfirm = nil
			m.onConfirmCtx = nil
		}
		renderConfirm := func() {
			fn := m.onConfirm
			ctxFn := m.onConfirmCtx
			m.open = false
			m.onConfirm = nil
			m.onConfirmCtx = nil
			if fn != nil {
				fn()
			}
			if ctxFn != nil {
				ctxFn()
			}
		}

		ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Padding(12, 0, 0, 0)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if m.destructive {
				dangerBase := s.Palette.Danger.Alpha(0.12)
				dangerHover := s.Palette.Danger.Alpha(0.20)
				dangerPress := s.Palette.Danger.Alpha(0.28)
				dangerText := s.Hex("#d92d20")
				if p.Dark {
					dangerBase = s.Palette.Danger.Alpha(0.18)
					dangerHover = s.Palette.Danger.Alpha(0.26)
					dangerPress = s.Palette.Danger.Alpha(0.34)
					dangerText = s.Hex("#ff554a")
				}
				delBtn := ui.ButtonBase().Key("dialog-confirm").Style(s.Grow(1), s.Height(30), s.Align(s.Center), s.Justify(s.Center), s.Radius(8))
				// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				switch {
				case delBtn.Pressed():
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					delBtn.Background(dangerPress)
				case delBtn.Hovered():
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					delBtn.Background(dangerHover)
				default:
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					delBtn.Background(dangerBase)
				}
				delBtn.Children(func() {
					ui.Text(confirmLabel).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(dangerText))
				})
				delBtn.OnClick(func() {
					defer touch()
					renderConfirm()
				})
				renderPrimary("dialog-cancel", cancelLabel, renderCancel)
				return
			}

			cancelBtn := ui.ButtonBase().Key("dialog-cancel").Style(s.Grow(1), s.Height(30), s.Align(s.Center), s.Justify(s.Center), s.Radius(8))
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			switch {
			case cancelBtn.Pressed():
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				cancelBtn.Background(s.Palette.SurfacePressed)
			case cancelBtn.Hovered():
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				cancelBtn.Background(s.Palette.SurfaceHover)
			default:
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				cancelBtn.Background(s.Palette.Surface)
			}
			cancelBtn.Children(func() {
				ui.Text(cancelLabel).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text))
			})
			cancelBtn.OnClick(func() {
				defer touch()
				renderCancel()
			})
			renderPrimary("dialog-confirm", confirmLabel, renderConfirm)
		})
	})
}
