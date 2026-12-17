//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// Generates the Agent Voice Notify icon family using an anti-aliased
// "Agent Spark + Voice Waveform" emblem on an Apple-style Swiss Blue squircle:
//   - goapp/resources/icon.png (512x512, used by MyGo to build AppIcon.icns and in-app brand icon)
//   - assets/agent-voice-notify-256.png (256x256)
//   - assets/agent-voice-notify.ico (16/32/48/256 multi-resolution Windows icon)
func main() {
	root, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	if _, err := os.Stat(filepath.Join(root, "goapp")); err != nil {
		root = filepath.Dir(root)
	}

	icon512 := renderAppIcon(512)
	writePNG(filepath.Join(root, "goapp", "resources", "icon.png"), icon512)

	icon256 := renderAppIcon(256)
	writePNG(filepath.Join(root, "assets", "agent-voice-notify-256.png"), icon256)

	writeICO(filepath.Join(root, "assets", "agent-voice-notify.ico"), []int{16, 32, 48, 256})
}

func renderAppIcon(size int) *image.NRGBA {
	const ss = 4 // 4x4 supersampling for razor-sharp anti-aliased edges
	hiSize := size * ss
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	// Safe margin matches Apple HIG squircle proportions while remaining crisp at 20px sidebar sizes.
	pad := 0.045
	half := 0.5 - pad

	// Normalized coordinates u, v in [-0.5, 0.5]
	sample := func(u, v float64) (r, g, b, a float64) {
		// Superellipse (squircle) exponent n=4.6 matches macOS app icon curvature.
		ax := math.Abs(u) / half
		ay := math.Abs(v) / half
		squircle := math.Pow(ax, 4.6) + math.Pow(ay, 4.6)
		if squircle > 1.0 {
			return 0, 0, 0, 0
		}

		// Calm Swiss / OpenAI Blue gradient (top-left luminous -> bottom-right deep cobalt)
		gt := clamp01(0.5*(u+0.5) + 0.72*(v+0.5) - 0.12)
		bgR := lerp(37, 29, gt)
		bgG := lerp(112, 68, gt)
		bgB := lerp(246, 206, gt)

		// Subtle radial top-left studio glow for Apple native depth without flashy neon.
		glowD := math.Hypot(u+0.20, v+0.26)
		glow := math.Exp(-glowD*glowD*4.2) * 0.14
		bgR = lerp(bgR, 147, glow)
		bgG = lerp(bgG, 197, glow)
		bgB = lerp(bgB, 255, glow)

		// Whisper-thin inner rim specular highlight along the top-inner edge.
		if squircle > 0.90 && squircle <= 1.0 {
			rim := clamp01((squircle - 0.90) / 0.10)
			topBias := clamp01((-v + 0.35) / 0.7)
			rimAlpha := rim * (0.08 + 0.14*topBias)
			bgR = lerp(bgR, 255, rimAlpha)
			bgG = lerp(bgG, 255, rimAlpha)
			bgB = lerp(bgB, 255, rimAlpha)
		}

		// Foreground Emblem: 4-point Agent Spark (left) + 3 rhythmic Voice Waveform bars (right)
		// Optically balanced with clean separation so the silhouette stays crisp from 16px to 512px.
		fg := 0.0
		const barHalfW = 0.031
		if inSpark(u+0.155, v+0.005, 0.198, 0.42) {
			fg = 1.0
		}
		if inSpark(u+0.015, v+0.205, 0.056, 0.44) {
			fg = 1.0
		}
		if inCapsule(u, v, 0.118, -0.125, 0.118, 0.125, barHalfW) ||
			inCapsule(u, v, 0.214, -0.205, 0.214, 0.205, barHalfW) ||
			inCapsule(u, v, 0.310, -0.098, 0.310, 0.098, barHalfW) {
			fg = 1.0
		}

		// Subtle soft drop shadow beneath foreground emblem for crisp figure-ground separation
		shadow := 0.0
		if fg == 0 {
			su, sv := u, v-0.015
			if inSpark(su+0.155, sv+0.005, 0.200, 0.42) ||
				inSpark(su+0.015, sv+0.205, 0.058, 0.44) ||
				inCapsule(su, sv, 0.118, -0.125, 0.118, 0.125, barHalfW+0.003) ||
				inCapsule(su, sv, 0.214, -0.205, 0.214, 0.205, barHalfW+0.003) ||
				inCapsule(su, sv, 0.310, -0.098, 0.310, 0.098, barHalfW+0.003) {
				shadow = 0.14
			}
		}

		r, g, b = bgR, bgG, bgB
		if shadow > 0 {
			r = lerp(r, 12, shadow)
			g = lerp(g, 24, shadow)
			b = lerp(b, 64, shadow)
		}
		if fg > 0 {
			// Pure crisp white emblem
			r, g, b = 255, 255, 255
		}
		return r, g, b, 1.0
	}

	invHi := 1.0 / float64(hiSize)
	for oy := 0; oy < size; oy++ {
		for ox := 0; ox < size; ox++ {
			var sr, sg, sb, sa float64
			for sy := 0; sy < ss; sy++ {
				v := (float64(oy*ss+sy)+0.5)*invHi - 0.5
				for sx := 0; sx < ss; sx++ {
					u := (float64(ox*ss+sx)+0.5)*invHi - 0.5
					r, g, b, a := sample(u, v)
					sr += r * a
					sg += g * a
					sb += b * a
					sa += a
				}
			}
			n := float64(ss * ss)
			alpha := sa / n
			if alpha <= 0 {
				continue
			}
			img.SetNRGBA(ox, oy, color.NRGBA{
				R: uint8(math.Round(clamp(sr/sa, 0, 255))),
				G: uint8(math.Round(clamp(sg/sa, 0, 255))),
				B: uint8(math.Round(clamp(sb/sa, 0, 255))),
				A: uint8(math.Round(clamp(alpha*255, 0, 255))),
			})
		}
	}
	return img
}

// inSpark evaluates a smooth concave 4-point star (astroid-like AI agent spark).
// k controls waist fullness (smaller = sharper points, ~0.26-0.32 = Apple/Gemini crispness).
func inSpark(x, y, radius, k float64) bool {
	ax := math.Abs(x) / radius
	ay := math.Abs(y) / radius
	if ax > 1 || ay > 1 {
		return false
	}
	// Smooth superellipse with exponent p < 1 forms concave star arms:
	// (ax^p + ay^p)^(1/p) <= 1. With p = 0.56, arms taper elegantly to crisp tips.
	p := 0.52 + k*0.20
	return math.Pow(ax, p)+math.Pow(ay, p) <= 1.0
}

func inCapsule(px, py, x1, y1, x2, y2, radius float64) bool {
	vx, vy := x2-x1, y2-y1
	wx, wy := px-x1, py-y1
	len2 := vx*vx + vy*vy
	t := 0.0
	if len2 > 0 {
		t = clamp01((wx*vx + wy*vy) / len2)
	}
	dx := px - (x1 + t*vx)
	dy := py - (y1 + t*vy)
	return dx*dx+dy*dy <= radius*radius
}

func lerp(a, b, t float64) float64 { return a + (b-a)*t }
func clamp01(v float64) float64    { return clamp(v, 0, 1) }
func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func writePNG(path string, src image.Image) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		panic(err)
	}
}

func writeICO(path string, sizes []int) {
	pngs := make([][]byte, len(sizes))
	for i, sz := range sizes {
		var buf bytes.Buffer
		_ = png.Encode(&buf, renderAppIcon(sz))
		pngs[i] = buf.Bytes()
	}
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + 16*len(sizes))
	for i, sz := range sizes {
		w := byte(sz)
		h := byte(sz)
		if sz >= 256 {
			w, h = 0, 0
		}
		out.Write([]byte{w, h, 0, 0})
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(pngs[i])))
		_ = binary.Write(&out, binary.LittleEndian, offset)
		offset += uint32(len(pngs[i]))
	}
	for _, data := range pngs {
		out.Write(data)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		panic(err)
	}
}
