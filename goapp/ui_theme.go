package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// palette defines the calm light-first Apple / Swiss Minimalism color system.
var palette = struct {
	canvas        ui.Color
	sidebar       ui.Color
	surface       ui.Color
	surfaceHover  ui.Color
	surfaceActive ui.Color
	subtleBg      ui.Color
	track         ui.Color
	switchOff     ui.Color
	border        ui.Color
	borderSoft    ui.Color
	borderHover   ui.Color
	ink           ui.Color
	secondary     ui.Color
	muted         ui.Color
	accent        ui.Color
	accentHover   ui.Color
	accentPressed ui.Color
	accentSoft    ui.Color
	accentBorder  ui.Color
	ok            ui.Color
	okSoft        ui.Color
	okBorder      ui.Color
	okText        ui.Color
	warn          ui.Color
	warnSoft      ui.Color
	warnBorder    ui.Color
	warnText      ui.Color
	bad           ui.Color
	badSoft       ui.Color
	badBorder     ui.Color
	badText       ui.Color
	badgeBg       ui.Color
	badgeBorder   ui.Color
	badgeText     ui.Color
}{
	canvas:        ui.RGB(245, 246, 248),
	sidebar:       ui.RGB(241, 243, 246),
	surface:       ui.RGB(255, 255, 255),
	surfaceHover:  ui.RGB(244, 246, 249),
	surfaceActive: ui.RGB(235, 238, 244),
	subtleBg:      ui.RGB(248, 249, 251),
	track:         ui.RGB(236, 238, 243),
	switchOff:     ui.RGB(203, 213, 225),
	border:        ui.RGB(228, 231, 237),
	borderSoft:    ui.RGB(239, 241, 245),
	borderHover:   ui.RGB(205, 211, 221),
	ink:           ui.RGB(17, 24, 39),
	secondary:     ui.RGB(75, 85, 99),
	muted:         ui.RGB(134, 144, 159),
	accent:        ui.RGB(37, 99, 235),
	accentHover:   ui.RGB(29, 78, 216),
	accentPressed: ui.RGB(30, 64, 175),
	accentSoft:    ui.RGB(239, 246, 255),
	accentBorder:  ui.RGB(191, 219, 254),
	ok:            ui.RGB(22, 163, 74),
	okSoft:        ui.RGB(240, 253, 244),
	okBorder:      ui.RGB(187, 247, 208),
	okText:        ui.RGB(21, 128, 61),
	warn:          ui.RGB(217, 119, 6),
	warnSoft:      ui.RGB(255, 251, 235),
	warnBorder:    ui.RGB(253, 230, 138),
	warnText:      ui.RGB(146, 64, 14),
	bad:           ui.RGB(220, 38, 38),
	badSoft:       ui.RGB(254, 242, 242),
	badBorder:     ui.RGB(254, 202, 202),
	badText:       ui.RGB(185, 28, 28),
	badgeBg:       ui.RGB(241, 244, 249),
	badgeBorder:   ui.RGB(226, 231, 240),
	badgeText:     ui.RGB(51, 65, 85),
}

var avnTheme = func() *ui.Theme {
	t := ui.LightTheme()
	t.Background = palette.canvas
	t.Surface = palette.surface
	t.SurfaceHover = palette.surfaceHover
	t.SurfacePressed = palette.surfaceActive
	t.Border = palette.border
	t.Text = palette.ink
	t.TextMuted = palette.muted
	t.Accent = palette.accent
	t.AccentHover = palette.accentHover
	t.AccentPressed = palette.accentPressed
	t.AccentText = palette.surface
	t.Success = palette.ok
	t.Warning = palette.warn
	t.Danger = palette.bad
	t.Scrollbar = ui.RGBA(15, 23, 42, 0.22)
	t.ScrollbarWidth = 4
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 13
	return t
}()

var (
	icVolume = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><path d="M15.54 8.46a5 5 0 0 1 0 7.07"/><path d="M19.07 4.93a10 10 0 0 1 0 14.14"/></svg>`))
	icMute   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"/><line x1="23" y1="9" x2="17" y2="15"/><line x1="17" y1="9" x2="23" y2="15"/></svg>`))
	icMoon   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>`))
	icPlay   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="6 4 20 12 6 20 6 4"/></svg>`))
	icSpark  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l1.9 4.6L18.5 9.5l-4.6 1.9L12 16l-1.9-4.6L5.5 9.5l4.6-1.9L12 3z"/><path d="M19 16l.8 2 2 .8-2 .8-.8 2-.8-2-2-.8 2-.8.8-2z"/></svg>`))
	icLink   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M9 17H7A5 5 0 0 1 7 7h2"/><path d="M15 7h2a5 5 0 1 1 0 10h-2"/><line x1="8" y1="12" x2="16" y2="12"/></svg>`))
	icClock  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><polyline points="12 7 12 12 15.5 14"/></svg>`))
	icSlider = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><line x1="4" y1="21" x2="4" y2="14"/><line x1="4" y1="10" x2="4" y2="3"/><line x1="12" y1="21" x2="12" y2="12"/><line x1="12" y1="8" x2="12" y2="3"/><line x1="20" y1="21" x2="20" y2="16"/><line x1="20" y1="12" x2="20" y2="3"/><line x1="1" y1="14" x2="7" y2="14"/><line x1="9" y1="8" x2="15" y2="8"/><line x1="17" y1="16" x2="23" y2="16"/></svg>`))
	icEye    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg>`))
	icEyeOff = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94"/><path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19"/><line x1="1" y1="1" x2="23" y2="23"/></svg>`))
	icReload = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><polyline points="23 4 23 10 17 10"/><path d="M20.49 15a9 9 0 1 1-2.12-9.36L23 10"/></svg>`))
	icClose  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>`))
	icWarn   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>`))
	icInfo   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg>`))
)

var (
	appIconOnce sync.Once
	appIconBmp  *ui.Bitmap
)

func getAppIconBitmap() *ui.Bitmap {
	appIconOnce.Do(func() {
		if bmp, err := ui.DecodeBitmap(iconPNG); err == nil {
			appIconBmp = bmp
		}
	})
	return appIconBmp
}

var (
	trayIconOnce   sync.Once
	trayActiveIcon []byte
	trayMutedIcon  []byte
)

// trayTemplateIcon returns a crisp 32x32 Retina monochrome PNG suitable for macOS
// template rendering (automatically adapts to light and dark menu bars).
func trayTemplateIcon(muted bool) []byte {
	trayIconOnce.Do(func() {
		trayActiveIcon = renderSpeakerTrayPNG(false)
		trayMutedIcon = renderSpeakerTrayPNG(true)
	})
	if muted {
		return trayMutedIcon
	}
	return trayActiveIcon
}

// renderSpeakerTrayPNG renders an anti-aliased 32x32 speaker glyph using 4x4 supersampling.
func renderSpeakerTrayPNG(muted bool) []byte {
	const outSize = 32
	const scale = 4
	const sz = outSize * scale // 128x128

	hi := make([]float64, sz*sz)
	plot := func(x, y int, a float64) {
		if x >= 0 && x < sz && y >= 0 && y < sz && a > hi[y*sz+x] {
			hi[y*sz+x] = a
		}
	}

	// Speaker body polygon: left box [22..44, 48..80] + horn trapezoid [44..68, 48..80 -> 26..102]
	for y := 0; y < sz; y++ {
		for x := 0; x < sz; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			inBox := fx >= 20 && fx <= 44 && fy >= 48 && fy <= 80
			// Round outer left corners of speaker body slightly.
			if inBox {
				if fx < 26 && fy < 54 && math.Hypot(fx-26, fy-54) > 6 {
					inBox = false
				}
				if fx < 26 && fy > 74 && math.Hypot(fx-26, fy-74) > 6 {
					inBox = false
				}
			}
			inHorn := false
			if fx >= 42 && fx <= 68 {
				t := (fx - 42) / (68 - 42)
				top := 48 - t*(48-26)
				bot := 80 + t*(102-80)
				if fy >= top && fy <= bot {
					inHorn = true
				}
			}
			if inBox || inHorn {
				plot(x, y, 1)
			}
		}
	}

	drawArc := func(cx, cy, radius, halfThick, maxAngle float64) {
		for y := 0; y < sz; y++ {
			for x := 0; x < sz; x++ {
				dx := float64(x) + 0.5 - cx
				dy := float64(y) + 0.5 - cy
				if dx < 0 {
					continue
				}
				ang := math.Abs(math.Atan2(dy, dx))
				if ang > maxAngle {
					// Rounded arc caps
					capX := cx + radius*math.Cos(maxAngle)
					capY := cy + radius*math.Sin(maxAngle)
					if dy < 0 {
						capY = cy - radius*math.Sin(maxAngle)
					}
					if math.Hypot(float64(x)+0.5-capX, float64(y)+0.5-capY) <= halfThick {
						plot(x, y, 1)
					}
					continue
				}
				if math.Abs(math.Hypot(dx, dy)-radius) <= halfThick {
					plot(x, y, 1)
				}
			}
		}
	}

	drawLine := func(x1, y1, x2, y2, halfThick float64) {
		vx, vy := x2-x1, y2-y1
		len2 := vx*vx + vy*vy
		if len2 == 0 {
			return
		}
		for y := 0; y < sz; y++ {
			for x := 0; x < sz; x++ {
				px, py := float64(x)+0.5-x1, float64(y)+0.5-y1
				t := math.Max(0, math.Min(1, (px*vx+py*vy)/len2))
				d := math.Hypot(px-t*vx, py-t*vy)
				if d <= halfThick {
					plot(x, y, 1)
				}
			}
		}
	}

	if !muted {
		drawArc(64, 64, 22, 4.6, 0.78)
		drawArc(64, 64, 40, 4.6, 0.82)
	} else {
		// Clean crisp X next to speaker cone when muted/paused.
		drawLine(82, 48, 110, 80, 4.6)
		drawLine(110, 48, 82, 80, 4.6)
	}

	img := image.NewNRGBA(image.Rect(0, 0, outSize, outSize))
	for oy := 0; oy < outSize; oy++ {
		for ox := 0; ox < outSize; ox++ {
			sum := 0.0
			for sy := 0; sy < scale; sy++ {
				for sx := 0; sx < scale; sx++ {
					sum += hi[(oy*scale+sy)*sz+(ox*scale+sx)]
				}
			}
			alpha := uint8(math.Round((sum / float64(scale*scale)) * 255))
			if alpha > 0 {
				img.SetNRGBA(ox, oy, color.NRGBA{R: 17, G: 24, B: 39, A: alpha})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

var (
	unixHomeRE = regexp.MustCompile(`^/(?:Users|home)/[^/]+`)
	winHomeRE  = regexp.MustCompile(`^[A-Za-z]:\\Users\\[^\\]+`)
)

func shortHomePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		rest := p[len(home):]
		if rest == "" || rest[0] == '/' || rest[0] == '\\' {
			return "~" + rest
		}
	}
	p = unixHomeRE.ReplaceAllString(p, "~")
	p = winHomeRE.ReplaceAllString(p, "~")
	return p
}

func agentMonogram(agent, label string) string {
	key := strings.ToLower(strings.TrimSpace(agent))
	if strings.HasPrefix(key, "wsl:") {
		parts := strings.Split(key, ":")
		key = parts[len(parts)-1]
	}
	switch key {
	case "codex":
		return "Cx"
	case "claude":
		return "Cl"
	case "gemini":
		return "Gm"
	case "agy":
		return "Ag"
	case "copilot":
		return "Cp"
	case "omp":
		return "OM"
	case "pi":
		return "Pi"
	case "opencode":
		return "OC"
	case "zcode":
		return "ZC"
	case "wsl":
		return "WS"
	}
	s := strings.TrimSpace(label)
	if s == "" {
		s = strings.TrimSpace(agent)
	}
	runes := []rune(s)
	if len(runes) == 0 {
		return "?"
	}
	if len(runes) == 1 {
		return strings.ToUpper(string(runes))
	}
	return strings.ToUpper(string(runes[:2]))
}

func relativeTimeLabel(tsMs int64, now time.Time) string {
	if tsMs <= 0 {
		return ""
	}
	t := time.UnixMilli(tsMs)
	diff := now.Sub(t)
	if diff < 0 {
		diff = 0
	}
	switch {
	case diff < 45*time.Second:
		return "刚刚"
	case diff < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(diff/time.Minute))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(diff/time.Hour))
	default:
		if t.YearDay() == now.AddDate(0, 0, -1).YearDay() && t.Year() == now.AddDate(0, 0, -1).Year() {
			return "昨天 " + t.Format("15:04")
		}
		return t.Format("01-02 15:04")
	}
}

func clockTimeLabel(tsMs int64, now time.Time) string {
	if tsMs <= 0 {
		return ""
	}
	t := time.UnixMilli(tsMs)
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04:05")
	}
	return t.Format("01-02 15:04")
}

func elapsedLabel(startedMs int64, now time.Time) string {
	if startedMs <= 0 {
		return "00:00"
	}
	sec := int(now.Sub(time.UnixMilli(startedMs)) / time.Second)
	if sec < 0 {
		sec = 0
	}
	if sec < 3600 {
		return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	return fmt.Sprintf("%d:%02d:%02d", h, m, s)
}

func shortDurationBadge(ms int64) string {
	if ms < 1000 {
		return ""
	}
	sec := int(math.Round(float64(ms) / 1000))
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	m := sec / 60
	r := sec % 60
	if r == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dm %ds", m, r)
}

var announcementPrefixRE = regexp.MustCompile(`^[^，。！？!?]{1,28}，(?:完成|等你确认|出错)(?:，用时 [^。]+)?。`)

// previewSummaryText strips the leading "Agent，完成。" prefix for cards where
// the agent badge and state tag are already shown in the card header.
func previewSummaryText(ev Event) string {
	raw := strings.TrimSpace(ev.Text)
	if raw == "" {
		raw = strings.TrimSpace(ev.Message)
	}
	if raw == "" {
		return "任务已结束"
	}
	trimmed := strings.TrimSpace(announcementPrefixRE.ReplaceAllString(raw, ""))
	if trimmed != "" {
		return trimmed
	}
	return raw
}

func formatEngineName(status TTSStatus) string {
	switch status.Engine {
	case "edge":
		return "Edge TTS"
	case "sapi":
		return "Windows 系统语音"
	case "say":
		return "macOS 系统语音"
	case "espeak":
		return "eSpeak"
	case "":
		return "自动优选（待机）"
	default:
		return status.Engine
	}
}
