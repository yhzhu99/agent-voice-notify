package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

type segKey struct {
	prefix string
	index  int
}

// appleSwitch draws an unmistakable Apple-style toggle switch with smooth knob
// animation and high-contrast ON/OFF track color. Returns true when toggled.
func appleSwitch(c *ui.Context, key any, on bool) bool {
	val := on
	sw := ui.SwitchBase(c.Key(key), &val).
		Size(40, 22).
		Radius(11).
		Cursor(ui.CursorPointer).
		Shrink(0)
	target := float32(0)
	if val {
		target = 1
	}
	pos := sw.Animate("knob", target, 140*time.Millisecond)
	trackColor := palette.switchOff.Mix(palette.accent, pos)
	if sw.Hovered() && !val {
		trackColor = palette.borderHover
	}
	sw.Background(trackColor)
	sw.Draw(func(p *ui.Painter, r ui.Rect) {
		const inset = float32(2)
		d := r.H - inset*2
		knob := ui.Rect{
			X: r.X + inset + pos*(r.W-r.H),
			Y: r.Y + inset,
			W: d,
			H: d,
		}
		p.Shadow(knob, d/2, 0, 1, 3, 0, ui.RGBA(15, 23, 42, 0.22))
		p.Fill(knob, palette.surface, d/2)
	})
	return sw.Changed()
}

// segmentedControl renders a calm Apple-style segmented selector with uniform
// font weight across states so selection changes never cause horizontal jitter.
func segmentedControl(c *ui.Context, keyPrefix string, labels []string, active int, compact bool, fillWidth bool) int {
	chosen := active
	padY := float32(4.5)
	padX := float32(11)
	fontSize := float32(12)
	trackRadius := float32(8)
	segRadius := float32(6)
	if compact {
		padY, padX, fontSize = 3.5, 9, 11.5
		trackRadius, segRadius = 7, 5
	}
	row := ui.Row(c).
		AlignItems(ui.Center).
		Padding(2.5).
		Gap(2).
		Background(palette.track).
		Radius(trackRadius).
		Shrink(0)
	if fillWidth {
		row = row.FillWidth()
	}
	row.Children(func() {
		for i, label := range labels {
			isActive := i == active
			btn := ui.ButtonBase(c).
				Key(segKey{prefix: keyPrefix, index: i}).
				Padding(padY, padX).
				Radius(segRadius).
				Cursor(ui.CursorPointer).
				Center()
			if fillWidth {
				btn = btn.Grow(1).MinWidth(0)
			}
			if isActive {
				btn = btn.
					Background(palette.surface).
					Shadow(0, 1, 2, 0, ui.RGBA(15, 23, 42, 0.08))
			} else if btn.Hovered() {
				btn = btn.Background(ui.RGBA(15, 23, 42, 0.045))
			}
			textColor := palette.secondary
			if isActive || btn.Hovered() {
				textColor = palette.ink
			}
			btn.Children(func() {
				ui.Text(c, label).
					FontSize(fontSize).
					FontWeight(500).
					FontFeatures("tnum").
					TextColor(textColor).
					SingleLine()
			})
			if btn.Clicked() {
				chosen = i
			}
		}
	})
	return chosen
}

// breathingDot renders a live indicator dot with a gentle breathing halo when animate is true.
func breathingDot(c *ui.Context, key any, col ui.Color, animate bool) {
	box := ui.Box(c).Key(key).Size(12, 12).Shrink(0)
	pulse := float32(0)
	if animate {
		pulse = box.Loop("pulse", 1800*time.Millisecond, ui.Bounce(ui.EaseInOut))
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx := r.X + r.W/2
		cy := r.Y + r.H/2
		if animate {
			haloR := float32(3.6) + pulse*2.4
			haloAlpha := float32(0.32) - pulse*0.20
			p.Fill(ui.Rect{X: cx - haloR, Y: cy - haloR, W: haloR * 2, H: haloR * 2}, col.Alpha(haloAlpha), haloR)
		}
		const coreR = float32(3.1)
		p.Fill(ui.Rect{X: cx - coreR, Y: cy - coreR, W: coreR * 2, H: coreR * 2}, col, coreR)
	})
}

func statusPill(c *ui.Context, dot, bg, border, fg ui.Color, label string) {
	ui.Row(c).
		AlignItems(ui.Center).
		Gap(5).
		Padding(2.5, 8).
		Radius(999).
		Background(bg).
		Border(1, border).
		Shrink(0).
		Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(dot).Shrink(0)
			ui.Text(c, label).FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(fg).SingleLine()
		})
}

func subtleTag(c *ui.Context, label string, bg, border, fg ui.Color) {
	ui.Row(c).
		AlignItems(ui.Center).
		Padding(1.5, 6).
		Radius(5).
		Background(bg).
		Border(1, border).
		Shrink(0).
		Children(func() {
			ui.Text(c, label).FontSize(10.5).FontWeight(500).FontFeatures("tnum").TextColor(fg).SingleLine()
		})
}

// agentBadge uses one calm neutral color family across all peer agents (sibling harmony).
func agentBadge(c *ui.Context, agent, label string, small bool) {
	size := float32(30)
	rad := float32(7)
	fs := float32(11.5)
	if small {
		size, rad, fs = 24, 6, 10
	}
	ui.Box(c).
		Size(size, size).
		Radius(rad).
		Background(palette.badgeBg).
		Border(1, palette.badgeBorder).
		Center().
		Shrink(0).
		Children(func() {
			ui.Text(c, agentMonogram(agent, label)).
				FontSize(fs).
				FontWeight(600).
				LetterSpacing(-0.2).
				TextColor(palette.badgeText).
				SingleLine()
		})
}

func hairline(c *ui.Context) {
	ui.Box(c).FillWidth().Height(1).Background(palette.borderSoft).Shrink(0)
}

func outlineButton(c *ui.Context, key any, icon *ui.SVG, label string, compact bool, disabled bool) bool {
	padY, padX, fs, rad := float32(6), float32(12), float32(12), float32(8)
	iconSz := float32(13.5)
	if compact {
		padY, padX, fs, rad, iconSz = 4.5, 9, 11.5, 7, 12.5
	}
	btn := ui.ButtonBase(c).
		Key(key).
		Padding(padY, padX).
		Gap(5).
		Radius(rad).
		Background(palette.surface).
		Border(1, palette.border).
		Center().
		Shrink(0).
		Disabled(disabled)
	if !disabled {
		btn = btn.Cursor(ui.CursorPointer)
		if btn.Pressed() {
			btn = btn.Background(palette.surfaceActive).Border(1, palette.borderHover)
		} else if btn.Hovered() {
			btn = btn.Background(palette.surfaceHover).Border(1, palette.borderHover)
		}
	} else {
		btn = btn.Opacity(0.5)
	}
	btn.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(iconSz, iconSz).TextColor(palette.secondary)
		}
		if label != "" {
			ui.Text(c, label).FontSize(fs).FontWeight(500).TextColor(palette.ink).SingleLine()
		}
	})
	return !disabled && btn.Clicked()
}

func primaryButton(c *ui.Context, key any, icon *ui.SVG, label string, compact bool, disabled bool) bool {
	padY, padX, fs, rad := float32(6.5), float32(13), float32(12.5), float32(8)
	iconSz := float32(13.5)
	if compact {
		padY, padX, fs, rad, iconSz = 5, 10, 11.5, 7, 12.5
	}
	btn := ui.ButtonBase(c).
		Key(key).
		Padding(padY, padX).
		Gap(5).
		Radius(rad).
		Background(palette.accent).
		Center().
		Shrink(0).
		Disabled(disabled)
	if !disabled {
		btn = btn.Cursor(ui.CursorPointer)
		if btn.Pressed() {
			btn = btn.Background(palette.accentPressed)
		} else if btn.Hovered() {
			btn = btn.Background(palette.accentHover)
		}
	} else {
		btn = btn.Opacity(0.55)
	}
	btn.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(iconSz, iconSz).TextColor(palette.surface)
		}
		if label != "" {
			ui.Text(c, label).FontSize(fs).FontWeight(500).TextColor(palette.surface).SingleLine()
		}
	})
	return !disabled && btn.Clicked()
}

func tintedButton(c *ui.Context, key any, icon *ui.SVG, label string, bg, border, fg ui.Color, compact bool) bool {
	padY, padX, fs, rad, iconSz := float32(5.5), float32(11), float32(12), float32(8), float32(13)
	if compact {
		padY, padX, fs, rad, iconSz = 4.5, 9, 11.5, 7, 12.5
	}
	btn := ui.ButtonBase(c).
		Key(key).
		Padding(padY, padX).
		Gap(5).
		Radius(rad).
		Background(bg).
		Border(1, border).
		Cursor(ui.CursorPointer).
		Center().
		Shrink(0)
	if btn.Pressed() {
		btn = btn.Opacity(0.82)
	} else if btn.Hovered() {
		btn = btn.Border(1, fg.Alpha(0.38))
	}
	btn.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(iconSz, iconSz).TextColor(fg)
		}
		if label != "" {
			ui.Text(c, label).FontSize(fs).FontWeight(500).TextColor(fg).SingleLine()
		}
	})
	return btn.Clicked()
}

func replayPillButton(c *ui.Context, key any) bool {
	btn := ui.ButtonBase(c).
		Key(key).
		Padding(3, 8).
		Gap(4).
		Radius(6).
		Background(palette.subtleBg).
		Border(1, palette.border).
		Cursor(ui.CursorPointer).
		Center().
		Shrink(0).
		Tooltip("重新播报这条语音")
	if btn.Pressed() {
		btn = btn.Background(palette.surfaceActive).Border(1, palette.borderHover)
	} else if btn.Hovered() {
		btn = btn.Background(palette.accentSoft).Border(1, palette.accentBorder)
	}
	fg := palette.secondary
	if btn.Hovered() {
		fg = palette.accent
	}
	btn.Children(func() {
		ui.Icon(c, icPlay).Size(10.5, 10.5).TextColor(fg)
		ui.Text(c, "重播").FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
	})
	return btn.Clicked()
}

func smallIconButton(c *ui.Context, key any, icon *ui.SVG, tooltip string, active bool) bool {
	btn := ui.ButtonBase(c).
		Key(key).
		Size(26, 26).
		Radius(6).
		Cursor(ui.CursorPointer).
		Center().
		Shrink(0).
		Tooltip(tooltip)
	if active {
		btn = btn.Background(palette.accentSoft).Border(1, palette.accentBorder)
	} else if btn.Pressed() {
		btn = btn.Background(palette.surfaceActive)
	} else if btn.Hovered() {
		btn = btn.Background(palette.surfaceHover)
	}
	fg := palette.muted
	if active {
		fg = palette.accent
	} else if btn.Hovered() {
		fg = palette.ink
	}
	btn.Children(func() {
		ui.Icon(c, icon).Size(13.5, 13.5).TextColor(fg)
	})
	return btn.Clicked()
}

// volumeControlRow renders a mute toggle button, smooth slider (0-100), and tabular readout.
func volumeControlRow(c *ui.Context, keyPrefix string, volume float64, onVolume func(float64), onToggleMute func()) {
	muted := math.Round(volume) <= 0
	icon := icVolume
	tip := "静音"
	if muted {
		icon = icMute
		tip = "取消静音"
	}
	ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(8).Children(func() {
		if smallIconButton(c, keyPrefix+"-mute", icon, tip, muted) && onToggleMute != nil {
			onToggleMute()
		}
		vol := math.Max(0, math.Min(100, volume))
		sl := ui.Slider(c.Key(keyPrefix+"-slider"), &vol, 0, 100).Grow(1).MinWidth(80)
		if sl.Changed() && onVolume != nil {
			onVolume(math.Round(vol))
		}
		ui.Box(c).
			Width(44).
			Padding(2.5, 0).
			Radius(5).
			Background(palette.subtleBg).
			Border(1, palette.borderSoft).
			Center().
			Shrink(0).
			Children(func() {
				ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(vol)))).
					FontSize(11).
					FontWeight(500).
					FontFeatures("tnum").
					TextColor(palette.secondary).
					SingleLine()
			})
	})
}

func eventStateColors(ev Event) (label string, bg, border, fg ui.Color) {
	switch {
	case ev.Kind == "manual":
		return "手动", palette.accentSoft, palette.accentBorder, palette.accent
	case ev.State == "error":
		return "出错", palette.badSoft, palette.badBorder, palette.badText
	case ev.State == "blocked":
		return "等你确认", palette.warnSoft, palette.warnBorder, palette.warnText
	default:
		return "完成", palette.okSoft, palette.okBorder, palette.okText
	}
}
