package ui

import (
	"fmt"
	"strings"

	"emberquire/internal/core"
	"emberquire/locales"
	"github.com/egoist/mygo/ui"
)

// ghostIconButton renders a compact borderless toolbar icon button matching
// macOS Sequoia toolbar ergonomics.
func ghostIconButton(c *ui.Context, key string, icon *ui.SVG, label string, active, disabled bool) bool {
	t := c.Theme()
	btn := ui.ButtonBase(c).Key(key).Label(label).Tooltip(label).Disabled(disabled).Size(28, 28).Center().Radius(7)
	iconColor := t.TextMuted
	switch {
	case active:
		btn.Background(t.Accent.Alpha(0.14))
		iconColor = t.Accent
	case btn.Pressed() && !disabled:
		btn.Background(t.SurfacePressed)
		iconColor = t.Text
	case btn.Hovered() && !disabled:
		btn.Background(t.SurfaceHover)
		iconColor = t.Text
	}
	btn.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(iconColor)
	})
	return btn.Clicked()
}

// ghostTextButton renders a borderless icon + text toolbar button.
func ghostTextButton(c *ui.Context, key string, icon *ui.SVG, text string, active, disabled bool) bool {
	t := c.Theme()
	btn := ui.ButtonBase(c).Key(key).Disabled(disabled).Row().AlignItems(ui.Center).Gap(5).Padding(5, 10).Radius(7)
	fg := t.TextMuted
	switch {
	case active:
		btn.Background(t.Accent.Alpha(0.14))
		fg = t.Accent
	case btn.Pressed() && !disabled:
		btn.Background(t.SurfacePressed)
		fg = t.Text
	case btn.Hovered() && !disabled:
		btn.Background(t.SurfaceHover)
		fg = t.Text
	}
	btn.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(14, 14).TextColor(fg)
		}
		if text != "" {
			ui.Text(c, text).FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
		}
	})
	return btn.Clicked()
}

// appleMenuOpts returns elevated, crisp macOS popover menu styling.
func appleMenuOpts(p applePalette) ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{
		Panel: func(panel ui.Element) {
			panel.Background(p.Elevated).
				Border(1, p.PopoverBorder).
				Radius(10).
				Padding(4).
				NoShadow().
				Shadow(0, 12, 32, 0, p.ShadowStrong)
		},
		Item: func(item ui.Element) {
			item.Padding(5, 10).Radius(6)
		},
	}
}

// styleApplePopover applies elevated popover chrome to a PopoverBase panel.
func styleApplePopover(panel ui.Element, p applePalette) {
	panel.Background(p.Elevated).
		Border(1, p.PopoverBorder).
		Radius(12).
		Shadow(0, 14, 38, 0, p.ShadowStrong).
		Padding(16).
		Gap(10)
}

// renderBookCoverThumb renders either the book's decoded cover artwork with a
// subtle tactile spine sheen or a refined procedural cloth cover.
func renderBookCoverThumb(c *ui.Context, book core.Book, cover ui.ImageSource, w, h float32, p applePalette) {
	compact := w < 64
	if cover != nil {
		ui.Box(c).Size(w, h).Clip().Children(func() {
			ui.Image(c, cover).Fit(ui.Cover).Size(w, h)
			// Subtle left spine crease sheen for physical book depth.
			spineW := float32(6)
			if compact {
				spineW = 3
			}
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(spineW).
				LinearGradient(ui.LinearGradient{
					Angle: 90,
					Stops: []ui.GradientStop{
						{Color: ui.RGBA(0, 0, 0, 0.24), At: 0},
						{Color: ui.RGBA(255, 255, 255, 0.14), At: 0.45},
						{Color: ui.RGBA(0, 0, 0, 0.0), At: 1},
					},
				})
			ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Border(1, p.Hairline).Radius(2, 7, 7, 2)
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
	ui.Column(c).Size(w, h).Clip().Padding(padV, padH, padV-2, padH+4).Justify(ui.SpaceBetween).
		LinearGradient(ui.LinearGradient{From: from, To: to, Angle: 155, Oklab: true}).
		Children(func() {
			// Tactile cloth spine crease along the left edge.
			spineW := float32(8)
			if compact {
				spineW = 3
			}
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(spineW).
				LinearGradient(ui.LinearGradient{
					Angle: 90,
					Stops: []ui.GradientStop{
						{Color: ui.RGBA(0, 0, 0, 0.30), At: 0},
						{Color: ui.RGBA(255, 255, 255, 0.10), At: 0.55},
						{Color: ui.RGBA(0, 0, 0, 0.0), At: 1},
					},
				})
			if !compact {
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, book.Title).Font(nativeFontFamily("serif")).FontSize(titleSize).FontWeight(700).TextColor(ink).LineHeight(1.3).MaxLines(4)
					if book.Author != "" {
						ui.Text(c, book.Author).FontSize(11).TextColor(sub).MaxLines(2).LineHeight(1.3)
					}
				})
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, strings.ToUpper(book.Format)).FontSize(9.5).FontWeight(600).LetterSpacing(1.1).TextColor(sub)
				})
			} else {
				ui.Text(c, strings.ToUpper(book.Format)).FontSize(titleSize).FontWeight(700).TextColor(sub)
			}
		})
}

// bookCoverCard draws a floating Apple Books-style cover without a heavy outer
// card frame: tactile 2:3 cover, subtle shadow lift on hover, crisp title,
// author, and hairline progress indicator.
func bookCoverCard(c *ui.Context, book core.Book, cover ui.ImageSource, percent float64, p applePalette, m locales.Messages, onOpen func(), menu func(*ui.Menu)) {
	t := c.Theme()
	ui.Column(c).Width(148).Gap(8).ContextMenu(menu).Children(func() {
		coverBtn := ui.ButtonBase(c).Key(book.ID).Size(148, 212).Radius(2, 7, 7, 2).Clip().Tooltip(m.BookOpenTooltip(book.Title))
		if coverBtn.Hovered() {
			coverBtn.Shadow(0, 12, 26, -3, p.BookShadowHover)
		} else {
			coverBtn.Shadow(0, 6, 18, -2, p.BookShadow)
		}
		coverBtn.Children(func() {
			renderBookCoverThumb(c, book, cover, 148, 212, p)
			if book.Path == "" {
				ui.Row(c).Absolute().Top(8).Right(8).Gap(3).AlignItems(ui.Center).Padding(2, 6).Radius(999).
					Background(ui.RGBA(20, 20, 22, 0.72)).Children(func() {
					ui.Icon(c, iconCloud).Size(11, 11).TextColor(ui.Hex("#ffffff"))
					ui.Text(c, m.BookCloudBadge()).FontSize(10).FontWeight(500).TextColor(ui.Hex("#ffffff"))
				})
			}
		})
		coverBtn.OnClick(onOpen)

		ui.Column(c).Gap(3).Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, book.Title).FontSize(13).FontWeight(600).TextColor(t.Text).Grow(1).SingleLine().Tooltip(book.Title)
				more := ui.ButtonBase(c).Key("more-"+book.ID).Label(m.CommonMoreActions()).Tooltip(m.CommonMoreActions()).Size(20, 20).Center().Radius(5)
				if more.Hovered() {
					more.Background(t.SurfaceHover)
				}
				more.Children(func() {
					ui.Icon(c, iconMore).Size(13, 13).TextColor(t.TextMuted)
				})
				more.PopoverMenuButton(menu, appleMenuOpts(p))
			})
			if book.Author != "" {
				ui.Text(c, book.Author).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
			switch {
			case book.Path == "":
				ui.Text(c, m.BookCloudClickDownload()).FontSize(11).TextColor(t.Accent)
			case percent >= 1:
				ui.Text(c, m.BookFinished()).FontSize(11).TextColor(t.TextMuted)
			case percent > 0:
				ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(2, 0, 0, 0).Children(func() {
					ui.Progress(c, percent).Height(3).Radius(2).Grow(1)
					ui.Text(c, fmt.Sprintf("%.0f%%", percent*100)).FontSize(11).TextColor(p.TextTertiary)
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
	onConfirmCtx func(*ui.Context)
}

// renderConfirmDialog draws a compact, authentic macOS alert sheet using
// MyGo's ui.DialogBase: restrained scrim, left-aligned desktop typography,
// soft-tinted destructive action on the left, and safe primary default on the right.
func renderConfirmDialog(c *ui.Context, m *confirmModal, p applePalette, msg locales.Messages) {
	if !m.open {
		return
	}
	t := c.Theme()
	backdropCol := ui.RGBA(0, 0, 0, 0.14)
	if p.Dark {
		backdropCol = ui.RGBA(0, 0, 0, 0.42)
	}
	ui.DialogBase(c, &m.open, func(backdrop, panel ui.Element) {
		backdrop.Background(backdropCol)
		panel.Width(300).
			Column().
			Padding(20, 20, 16, 20).
			Gap(6).
			AlignItems(ui.Start).
			Background(p.Elevated).
			Border(1, p.PopoverBorder).
			Radius(14).
			Shadow(0, 16, 44, -4, p.ShadowStrong)

		ui.Text(c, m.title).FontSize(14).FontWeight(600).TextColor(t.Text).LineHeight(1.4).FillWidth()
		if m.message != "" {
			ui.Text(c, m.message).FontSize(12.5).TextColor(t.TextMuted).LineHeight(1.5).FillWidth()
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
			btn := ui.ButtonBase(c).Key(key).Grow(1).Height(30).Center().Radius(8).AutoFocus()
			switch {
			case btn.Pressed():
				btn.Background(t.AccentPressed)
			case btn.Hovered():
				btn.Background(t.AccentHover)
			default:
				btn.Background(t.Accent)
			}
			btn.Children(func() {
				ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(t.AccentText)
			})
			if btn.Clicked() {
				onClick()
			}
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
				ctxFn(c)
			}
		}

		ui.Row(c).Gap(8).FillWidth().Padding(12, 0, 0, 0).Children(func() {
			if m.destructive {
				dangerBase := t.Danger.Alpha(0.12)
				dangerHover := t.Danger.Alpha(0.20)
				dangerPress := t.Danger.Alpha(0.28)
				dangerText := ui.Hex("#d92d20")
				if p.Dark {
					dangerBase = t.Danger.Alpha(0.18)
					dangerHover = t.Danger.Alpha(0.26)
					dangerPress = t.Danger.Alpha(0.34)
					dangerText = ui.Hex("#ff554a")
				}
				delBtn := ui.ButtonBase(c).Key("dialog-confirm").Grow(1).Height(30).Center().Radius(8)
				switch {
				case delBtn.Pressed():
					delBtn.Background(dangerPress)
				case delBtn.Hovered():
					delBtn.Background(dangerHover)
				default:
					delBtn.Background(dangerBase)
				}
				delBtn.Children(func() {
					ui.Text(c, confirmLabel).FontSize(13).FontWeight(500).TextColor(dangerText)
				})
				if delBtn.Clicked() {
					renderConfirm()
				}
				renderPrimary("dialog-cancel", cancelLabel, renderCancel)
				return
			}

			cancelBtn := ui.ButtonBase(c).Key("dialog-cancel").Grow(1).Height(30).Center().Radius(8)
			switch {
			case cancelBtn.Pressed():
				cancelBtn.Background(t.SurfacePressed)
			case cancelBtn.Hovered():
				cancelBtn.Background(t.SurfaceHover)
			default:
				cancelBtn.Background(t.Surface)
			}
			cancelBtn.Children(func() {
				ui.Text(c, cancelLabel).FontSize(13).FontWeight(500).TextColor(t.Text)
			})
			if cancelBtn.Clicked() {
				renderCancel()
			}
			renderPrimary("dialog-confirm", confirmLabel, renderConfirm)
		})
	})
}
