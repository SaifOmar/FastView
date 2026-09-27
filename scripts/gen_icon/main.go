// Command gen_icon draws FastView's application icon and encodes it as PNG and
// Windows ICO. Gio has no window-icon API (app.Config in v0.10.2 has no Icon
// field, and there is no WM_SETICON call), so the icon is pure packaging: on
// Windows it is read from the executable's resource table and on Linux from the
// .desktop file. This generator exists so the artwork is reproducible instead of
// a binary blob nobody can edit.
//
// Usage:
//
//	go run ./scripts/gen_icon.go -ico cmd/fastview/fastview.ico
//	go run ./scripts/gen_icon.go -png dev.fastview.FastView=out.png
//
// Drawing is done with the standard library's image/draw at 4x and downsampled,
// so edges land on pixel boundaries at small sizes where the icon has to stay
// legible. Colours come from the frozen ui.md §2 palette.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Palette, verbatim from internal/ui/theme/tokens.go. Only the three the mark
// actually uses are listed; §2 forbids any other colour in the app, and an
// icon is not the place to introduce one.
var (
	bg     = color.NRGBA{R: 0x12, G: 0x11, B: 0x10, A: 0xFF}
	accent = color.NRGBA{R: 0xF4, G: 0xC9, B: 0x5D, A: 0xFF}
)

// sizes are the ICO entries. 16/32/48 are what a Windows shell and a Linux
// launcher actually ask for; 256 covers high-DPI.
var sizes = []int{16, 24, 32, 48, 64, 128, 256}

func main() {
	icoPath := flag.String("ico", "", "write a multi-size Windows .ico here")
	pngSpec := flag.String("png", "", "write a PNG as name=path")
	size := flag.Int("size", 256, "pixel size of the PNG output")
	flag.Parse()

	if *icoPath == "" && *pngSpec == "" {
		log.Fatal("pass -ico path.ico and/or -png name=path")
	}
	// Both outputs are written when both flags are given: the Windows resource
	// and the Linux hicolor icon come from the same drawing code and must not
	// be allowed to drift apart.
	if *icoPath != "" {
		if err := writeICO(*icoPath); err != nil {
			log.Fatal(err)
		}
	}
	if *pngSpec != "" {
		name, path, ok := strings.Cut(*pngSpec, "=")
		if !ok || name == "" || path == "" {
			log.Fatalf("bad -png spec %q, want name=path", *pngSpec)
		}
		if err := writePNG(*size, path); err != nil {
			log.Fatal(err)
		}
	}
}

// renderIcon renders the icon at size px. The mark is a database cylinder: a
// solid gold body with two grooves that read as stacked discs. It is drawn in
// 64x64 design units and scaled, and deliberately carries no text and no more
// detail than survives a 16px downscale.
func renderIcon(px int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, px, px))
	s := float64(px) / 64 // design grid is 64x64; everything scales from it

	// Rounded background plate, radius 12 on the design grid.
	roundRect(img, 0, 0, float64(px), float64(px), 12*s, bg)

	// Cylinder geometry in design units: a rect body closed by elliptical caps.
	const (
		cx      = 32.0
		bodyW   = 34.0
		bodyH   = 38.0
		radiusX = 17.0
		capH    = 8.5
	)
	l := (cx - bodyW/2) * s
	r := (cx + bodyW/2) * s
	t := (32 - bodyH/2 + capH) * s
	b := (32 + bodyH/2 - capH) * s

	ellipse(img, cx*s, t, radiusX*s, capH*s, accent)
	ellipse(img, cx*s, b, radiusX*s, capH*s, accent)
	rect(img, l, t, r-l, b-t, accent)

	// Grooves. Insetting them from the silhouette keeps the body solid at the
	// edges: full-width ellipses would pinch the sides into a bowtie at small
	// sizes.
	const grooveH = 2.5
	const grooveIn = 3.5
	for _, f := range []float64{0.34, 0.68} {
		y := t + (b-t)*f
		rect(img, l+grooveIn*s, y-grooveH*s/2, r-l-grooveIn*2*s, grooveH*s, bg)
	}

	return img
}

// writePNG renders the icon at the given size and writes it as a PNG.
func writePNG(size int, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, renderIcon(size)); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// writeICO builds a multi-size .ico holding PNG-compressed entries. Windows
// Vista and later read PNG entries directly, which is why no BMP/DIB encoding
// is needed here.
func writeICO(path string) error {
	type entry struct {
		size int
		data []byte
	}
	entries := make([]entry, 0, len(sizes))
	for _, s := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, renderIcon(s)); err != nil {
			return fmt.Errorf("encode %dpx: %w", s, err)
		}
		entries = append(entries, entry{size: s, data: buf.Bytes()})
	}

	// ICONDIR: reserved, type=1 (icon), count.
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, uint16(0)) // reserved
	binary.Write(&out, binary.LittleEndian, uint16(1)) // type: icon
	binary.Write(&out, binary.LittleEndian, uint16(len(entries)))

	// Directory entries are a fixed 16 bytes each; the image data follows.
	offset := 6 + 16*len(entries)
	for _, e := range entries {
		dim := byte(e.size)
		if e.size >= 256 {
			dim = 0 // 256 is encoded as 0 in the single-byte dimension fields
		}
		out.WriteByte(dim)                                           // width
		out.WriteByte(dim)                                           // height
		out.WriteByte(0)                                             // palette size (0 = not a paletted image)
		out.WriteByte(0)                                             // reserved
		binary.Write(&out, binary.LittleEndian, uint16(1))           // color planes
		binary.Write(&out, binary.LittleEndian, uint16(32))          // bits per pixel
		binary.Write(&out, binary.LittleEndian, uint32(len(e.data))) // bytes in resource
		binary.Write(&out, binary.LittleEndian, uint32(offset))      // offset of resource
		offset += len(e.data)
	}
	for _, e := range entries {
		out.Write(e.data)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

// --- raster primitives -----------------------------------------------------
//
// Every shape is filled with 4x4 supersampled coverage rather than
// anti-aliased by hand: it is enough to keep 16px edges from looking ragged,
// and it keeps the primitives to a few lines each.

func rect(dst *image.NRGBA, x, y, w, h float64, c color.NRGBA) {
	draw.Draw(dst, image.Rect(int(x), int(y), int(x+w), int(y+h)),
		&image.Uniform{c}, image.Point{}, draw.Src)
}

// ellipse fills an axis-aligned ellipse with 4x4 supersampled coverage.
func ellipse(dst *image.NRGBA, cx, cy, rx, ry float64, c color.NRGBA) {
	const ss = 4
	x0, x1 := int(math.Floor(cx-rx))-1, int(math.Ceil(cx+rx))+1
	y0, y1 := int(math.Floor(cy-ry))-1, int(math.Ceil(cy+ry))+1
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			hits := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					px := float64(x) + (float64(sx)+0.5)/ss
					py := float64(y) + (float64(sy)+0.5)/ss
					dx, dy := (px-cx)/rx, (py-cy)/ry
					if dx*dx+dy*dy <= 1 {
						hits++
					}
				}
			}
			if hits == 0 {
				continue
			}
			blend(dst, x, y, c, float64(hits)/(ss*ss))
		}
	}
}

// roundRect fills a rounded rect with 4x4 supersampled coverage.
func roundRect(dst *image.NRGBA, x, y, w, h, r float64, c color.NRGBA) {
	const ss = 4
	x0, x1 := int(x), int(x+w)
	y0, y1 := int(y), int(y+h)
	for py := y0; py < y1; py++ {
		for px := x0; px < x1; px++ {
			hits := 0
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := float64(px) + (float64(sx)+0.5)/ss
					fy := float64(py) + (float64(sy)+0.5)/ss
					if inRoundRect(fx, fy, x, y, w, h, r) {
						hits++
					}
				}
			}
			if hits == 0 {
				continue
			}
			blend(dst, px, py, c, float64(hits)/(ss*ss))
		}
	}
}

func inRoundRect(px, py, x, y, w, h, r float64) bool {
	if px < x || py < y || px > x+w || py > y+h {
		return false
	}
	// Only the four corner quadrants can be outside the inscribed rect.
	cx, cy := px, py
	if cx > x+w-r {
		cx = px - (x + w - r)
	} else if cx < x+r {
		cx = px - (x + r)
	} else {
		return true
	}
	if cy > y+h-r {
		cy = py - (y + h - r)
	} else if cy < y+r {
		cy = py - (y + r)
	} else {
		return true
	}
	return cx*cx+cy*cy <= r*r
}

func blend(dst *image.NRGBA, x, y int, c color.NRGBA, a float64) {
	if !(x >= 0 && y >= 0 && x < dst.Bounds().Dx() && y < dst.Bounds().Dy()) {
		return
	}
	if a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	dst.SetNRGBA(x, y, color.NRGBA{
		R: blendCh(dst.NRGBAAt(x, y).R, c.R, a),
		G: blendCh(dst.NRGBAAt(x, y).G, c.G, a),
		B: blendCh(dst.NRGBAAt(x, y).B, c.B, a),
		A: 0xFF,
	})
}

func blendCh(dst, src uint8, a float64) uint8 {
	return uint8(math.Round(float64(dst)*(1-a) + float64(src)*a))
}
