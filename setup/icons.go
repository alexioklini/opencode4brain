package main

// The icons, drawn here rather than shipped as files: a shield with a sign for the
// state. On macOS the menu bar takes a black template (the system colours it); on Windows
// the notification area takes a coloured icon; the app bundle gets a larger one.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

type point struct{ x, y float64 }

// Shield outline in a unit square.
var shield = []point{{0.5, 0.06}, {0.86, 0.19}, {0.86, 0.47}, {0.80, 0.66}, {0.67, 0.81}, {0.5, 0.94},
	{0.33, 0.81}, {0.20, 0.66}, {0.14, 0.47}, {0.14, 0.19}}

func inPolygon(p point, poly []point) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a.y > p.y) != (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
			in = !in
		}
	}
	return in
}

func segmentDistance(p, a, b point) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := ((p.x-a.x)*dx + (p.y-a.y)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p.x-(a.x+t*dx), p.y-(a.y+t*dy))
}

// glyph says whether a point belongs to the sign inside the shield.
func glyph(state string, p point) bool {
	const w = 0.065
	switch state {
	case "ok":
		return segmentDistance(p, point{0.33, 0.50}, point{0.45, 0.62}) < w ||
			segmentDistance(p, point{0.45, 0.62}, point{0.68, 0.36}) < w
	case "update":
		return segmentDistance(p, point{0.5, 0.28}, point{0.5, 0.66}) < w ||
			segmentDistance(p, point{0.5, 0.68}, point{0.35, 0.53}) < w ||
			segmentDistance(p, point{0.5, 0.68}, point{0.65, 0.53}) < w
	case "problem", "setup":
		return segmentDistance(p, point{0.5, 0.27}, point{0.5, 0.55}) < w ||
			math.Hypot(p.x-0.5, p.y-0.69) < w*1.15
	}
	return false // "busy": a plain shield
}

// draw renders one icon: the shield in fill, the sign cut out (template) or in mark.
func draw(size int, state string, fill, mark color.NRGBA, cutOut bool, background *color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const samples = 4
	inset, scale := 0.0, 1.0
	if background != nil {
		inset, scale = 0.2, 0.6 // the shield sits on a rounded square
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
						c = *background
					}
					p := point{(u - inset) / scale, (v - inset) / scale}
					if inPolygon(p, shield) {
						if glyph(state, p) {
							if !cutOut {
								c = mark
							} else if background == nil {
								c = color.NRGBA{}
							}
						} else {
							c = fill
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
}

// trayTemplatePNG: black shield with the sign cut out, for the macOS menu bar.
func trayTemplatePNG(state string) []byte {
	return encodePNG(draw(36, state, color.NRGBA{0, 0, 0, 255}, color.NRGBA{}, true, nil))
}

// trayColorPNG: the same in the colour of the state (macOS, when attention is needed).
func trayColorPNG(state string) []byte {
	return encodePNG(draw(36, state, stateColor[state], color.NRGBA{255, 255, 255, 255}, false, nil))
}

// trayICO: the app icon for the Windows notification area (white shield on a rounded
// square), the sign of the state cut out; the square in the colour of the state, blue as
// the app icon while all is well or the state is being found out.
func trayICO(state string) []byte {
	bg := appBlue
	if state != "ok" && state != "busy" {
		bg = stateColor[state]
	}
	var images [][]byte
	sizes := []int{16, 20, 24, 32, 48}
	for _, s := range sizes {
		images = append(images, encodePNG(draw(s, state, color.NRGBA{255, 255, 255, 255}, bg, true, &bg)))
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

// appIconPNG: white shield with a check on a blue rounded square.
var appBlue = color.NRGBA{0x25, 0x4b, 0xd6, 255}

func appIconPNG(size int) []byte {
	bg := appBlue
	return encodePNG(draw(size, "ok", color.NRGBA{255, 255, 255, 255}, bg, true, &bg))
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
