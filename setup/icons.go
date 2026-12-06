package main

// The icons, drawn here rather than shipped as files: a sparkle (a large and a small
// four-pointed star, the usual sign for AI) and, unless all is well, a round badge with a
// sign for the state. On macOS the menu bar takes a black template (the system colours
// it); on Windows the notification area takes a coloured icon; the app bundle gets a
// larger one.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

type point struct{ x, y float64 }

func segmentDistance(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.x-(a.x+t*dx), p.y-(a.y+t*dy))
}

// star: a four-pointed star with curved, inward sides around c with radius r.
func star(p, c point, r float64) bool {
	const k = 0.62
	dx, dy := math.Abs(p.x-c.x)/r, math.Abs(p.y-c.y)/r
	return math.Pow(dx, k)+math.Pow(dy, k) <= 1
}

var (
	bigStar, smallStar    = point{0.44, 0.54}, point{0.79, 0.20}
	bigRadius, smallRad   = 0.42, 0.17
	badgeCentre           = point{0.75, 0.75}
	badgeRadius, badgeGap = 0.235, 0.06
)

// glyph says whether a point (in the badge, scaled to a unit square) belongs to its sign.
func glyph(state string, p point) bool {
	const w = 0.075
	switch state {
	case "update":
		return segmentDistance(p, point{0.5, 0.27}, point{0.5, 0.70}) < w ||
			segmentDistance(p, point{0.5, 0.72}, point{0.33, 0.55}) < w ||
			segmentDistance(p, point{0.5, 0.72}, point{0.67, 0.55}) < w
	case "problem", "setup":
		return segmentDistance(p, point{0.5, 0.26}, point{0.5, 0.55}) < w ||
			math.Hypot(p.x-0.5, p.y-0.71) < w*1.2
	case "report": // an evaluation reported something (»Nur melden, wenn«)
		return math.Hypot(p.x-0.5, p.y-0.5) < 0.17
	case "busy":
		for _, x := range []float64{0.27, 0.5, 0.73} {
			if math.Hypot(p.x-x, p.y-0.5) < 0.085 {
				return true
			}
		}
	}
	return false
}

// shape: 0 nothing, 1 the drawn part (sparkle, badge), 2 the sign inside the badge.
func shape(state string, p point) int {
	if state != "ok" {
		d := math.Hypot(p.x-badgeCentre.x, p.y-badgeCentre.y)
		if d <= badgeRadius {
			q := point{0.5 + (p.x-badgeCentre.x)*0.32/badgeRadius, 0.5 + (p.y-badgeCentre.y)*0.32/badgeRadius}
			if glyph(state, q) {
				return 2
			}
			return 1
		}
		if d <= badgeRadius+badgeGap {
			return 0
		}
	}
	if star(p, bigStar, bigRadius) || star(p, smallStar, smallRad) {
		return 1
	}
	return 0
}

// paint gives the colour at a point of the icon.
type paint func(u, v float64) color.NRGBA

func solid(c color.NRGBA) paint { return func(float64, float64) color.NRGBA { return c } }

// appGradient: blue at the top left to violet at the bottom right.
func appGradient(u, v float64) color.NRGBA {
	t := math.Max(0, math.Min(1, (u+v)/2))
	mix := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t) }
	return color.NRGBA{mix(0x25, 0x7c), mix(0x5b, 0x3a), mix(0xeb, 0xed), 255}
}

// draw renders one icon: the sparkle and badge in fill, the sign in mark; cut out (mark
// nil) it shows what lies below. With a background the motif sits on a rounded square.
func draw(size int, state string, fill color.NRGBA, mark *color.NRGBA, background paint) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const samples = 4
	inset, scale := 0.0, 1.0
	if background != nil {
		inset, scale = 0.15, 0.70
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a float64
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					u := (float64(x) + (float64(sx)+0.5)/samples) / float64(size)
					v := (float64(y) + (float64(sy)+0.5)/samples) / float64(size)
					var c color.NRGBA
					if background != nil && roundedSquare(u, v) {
						c = background(u, v)
					}
					switch shape(state, point{(u - inset) / scale, (v - inset) / scale}) {
					case 1:
						c = fill
					case 2:
						if mark != nil {
							c = *mark
						}
					}
					fa := float64(c.A) / 255
					r += float64(c.R) * fa
					g += float64(c.G) * fa
					b += float64(c.B) * fa
					a += fa
				}
			}
			n := float64(samples * samples)
			if a > 0 {
				img.SetNRGBA(x, y, color.NRGBA{uint8(r / a), uint8(g / a), uint8(b / a), uint8(255 * a / n)})
			}
		}
	}
	return img
}

func roundedSquare(u, v float64) bool {
	const m, radius = 0.06, 0.2
	cx := math.Max(m+radius, math.Min(1-m-radius, u))
	cy := math.Max(m+radius, math.Min(1-m-radius, v))
	return math.Hypot(u-cx, v-cy) <= radius
}

func encodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

var stateColor = map[string]color.NRGBA{
	"ok":      {0x1f, 0x9d, 0x55, 255},
	"update":  {0x25, 0x63, 0xeb, 255},
	"problem": {0xdc, 0x26, 0x26, 255},
	"setup":   {0xd9, 0x77, 0x06, 255},
	"busy":    {0x64, 0x74, 0x8b, 255},
	"report":  {0x7c, 0x3a, 0xed, 255},
}

// trayTemplatePNG: black sparkle, the badge's sign cut out, for the macOS menu bar.
func trayTemplatePNG(state string) []byte {
	return encodePNG(draw(36, state, color.NRGBA{0, 0, 0, 255}, nil, nil))
}

// trayColorPNG: the same in the colour of the state (macOS, when attention is needed).
func trayColorPNG(state string) []byte {
	white := color.NRGBA{255, 255, 255, 255}
	return encodePNG(draw(36, state, stateColor[state], &white, nil))
}

// trayICO: the app icon for the Windows notification area (white sparkle on a rounded
// square), the badge's sign cut out; the square in the colour of the state, the app's
// gradient while all is well or the state is being found out.
func trayICO(state string) []byte {
	bg := paint(appGradient)
	if state != "ok" && state != "busy" {
		bg = solid(stateColor[state])
	}
	var images [][]byte
	sizes := []int{16, 20, 24, 32, 48}
	for _, s := range sizes {
		images = append(images, encodePNG(draw(s, state, color.NRGBA{255, 255, 255, 255}, nil, bg)))
	}
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, []uint16{0, 1, uint16(len(images))})
	offset := 6 + 16*len(images)
	for i, data := range images {
		s := uint8(sizes[i])
		buf.Write([]byte{s, s, 0, 0})
		binary.Write(&buf, binary.LittleEndian, []uint16{1, 32})
		binary.Write(&buf, binary.LittleEndian, []uint32{uint32(len(data)), uint32(offset)})
		offset += len(data)
	}
	for _, data := range images {
		buf.Write(data)
	}
	return buf.Bytes()
}

// appIconPNG: white sparkle on a rounded square in the blue-violet gradient.
func appIconPNG(size int) []byte {
	return encodePNG(draw(size, "ok", color.NRGBA{255, 255, 255, 255}, nil, appGradient))
}

// appIconICNS: the app icon for the macOS bundle.
func appIconICNS() []byte {
	var body bytes.Buffer
	for _, e := range []struct {
		kind string
		size int
	}{{"ic07", 128}, {"ic08", 256}, {"ic09", 512}} {
		data := appIconPNG(e.size)
		body.WriteString(e.kind)
		binary.Write(&body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes()
}
