// Shared painting primitives for UI components (Agent C).
package ui

import (
	"image"
	"image/color"

	gf32 "gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

type colorNRGBA = color.NRGBA

// accent18 is the selection tint: Accent at 18% alpha (ui.md §2).
var (
	accent18         = theme.Accent
	colorTransparent = color.NRGBA{} // true no-op fill; was Bg, which repainted panels
	fontItalic       = font.Italic

	// columnTint marks the selected column down its full height (P5-C4), the way
	// a focused field reads in a web table. It is a warm grey-tinted step above
	// Bg rather than a second Accent wash: at 18% Accent it would compete with
	// the selected row's own selection tint where the two overlap, and the row
	// must stay the stronger signal.
	columnTint = color.NRGBA{R: 0x26, G: 0x22, B: 0x1C, A: 0xFF}
)

func init() {
	accent18.A = 46 // 0.18 * 255
}

// labelOpts fully describes a single-line clipped cell label.
type labelOpts struct {
	txt    string
	face   font.Font
	size   unit.Sp
	color  colorNRGBA
	italic bool
	w, h   int
}

// paintRect fills size pixels at the current transform with c.
func paintRect(gtx layout.Context, size image.Point, c colorNRGBA) {
	stack := clip.Rect{Max: size}.Push(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	stack.Pop()
}

// drawClippedLabel paints a one-line label hard-clipped to (w, h) at the
// current transform — vertically centered in h — then advances the transform
// by w on the x axis. Text is never ellipsized — density over prettiness
// (ui.md §4.1).
func drawClippedLabel(gtx layout.Context, mt *material.Theme, o labelOpts) {
	macro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints = layout.Exact(image.Pt(o.w, o.h))
	l := material.Body2(mt, o.txt)
	l.Font = o.face
	if o.italic {
		l.Font.Style = fontItalic
	}
	l.TextSize = o.size
	l.Color = o.color
	l.MaxLines = 1
	l.Truncator = ""
	d := l.Layout(cgtx)
	call := macro.Stop()

	dy := (o.h - d.Size.Y) / 2
	if dy < 0 {
		dy = 0
	}
	stack := clip.Rect{Max: image.Pt(o.w, o.h)}.Push(gtx.Ops)
	vcenter := op.Offset(image.Pt(0, dy)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	vcenter.Pop()
	stack.Pop()
	op.Offset(image.Pt(o.w, 0)).Add(gtx.Ops)
}

// measureLabel returns the rendered width of a label laid out at o's style,
// clamped to o.w. Recording is discarded: no draw ops are emitted.
func measureLabel(gtx layout.Context, mt *material.Theme, o labelOpts) int {
	macro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints = layout.Exact(image.Pt(o.w, o.h))
	l := material.Body2(mt, o.txt)
	l.Font = o.face
	if o.italic {
		l.Font.Style = fontItalic
	}
	l.TextSize = o.size
	l.Color = o.color
	l.MaxLines = 1
	l.Truncator = ""
	d := l.Layout(cgtx)
	macro.Stop()
	return min(d.Size.X, o.w)
}

// drawCenteredLabel draws a one-line label horizontally centered within w.
func drawCenteredLabel(gtx layout.Context, mt *material.Theme, o labelOpts) {
	w := measureLabel(gtx, mt, o)
	center := op.Offset(image.Pt(max((o.w-w)/2, 0), 0)).Push(gtx.Ops)
	drawClippedLabel(gtx, mt, o)
	center.Pop()
}

// strokeRRect outlines a w×h rounded rect with an exactly-1px hairline (ui.md
// §2). The path sits 1px outside the fill bounds so the clip on the fill never
// shaves the stroke to half a pixel; call after the fill, without a clip.
func strokeRRect(gtx layout.Context, w, h, radius int, c colorNRGBA) {
	path := clip.UniformRRect(
		image.Rectangle{Min: image.Pt(-1, -1), Max: image.Pt(w+1, h+1)}, radius+1,
	).Path(gtx.Ops)
	stroke := clip.Stroke{Path: path, Width: float32(gtx.Dp(unit.Dp(1)))}.Op().Push(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	stroke.Pop()
}

// fillRing draws a thickness-px ring inside the w×h rect at the current
// transform — the focus ring (ui.md §2: 1px Accent). Filled edges rather than
// a clip.Stroke because a stroke straddles its path, and the row/cell clips
// callers already hold would shave it to half a pixel; four fills are always
// exactly thickness px wide and need no clip cooperation.
func fillRing(gtx layout.Context, w, h, thickness int, c colorNRGBA) {
	if thickness <= 0 || w <= 0 || h <= 0 {
		return
	}
	if t := 2 * thickness; t > w {
		thickness = w / 2
	}
	if t := 2 * thickness; t > h {
		thickness = h / 2
	}
	if thickness <= 0 {
		return
	}
	edge := func(off image.Point, size image.Point) {
		o := op.Offset(off).Push(gtx.Ops)
		paintRect(gtx, size, c)
		o.Pop()
	}
	edge(image.Pt(0, 0), image.Pt(w, thickness))                               // top
	edge(image.Pt(0, h-thickness), image.Pt(w, thickness))                     // bottom
	edge(image.Pt(0, thickness), image.Pt(thickness, h-2*thickness))           // left
	edge(image.Pt(w-thickness, thickness), image.Pt(thickness, h-2*thickness)) // right
}

// FocusRingRRect draws the 1px Accent focus ring around a w×h rounded rect
// (ui.md §2). Exported because the shell's toolbar buttons live in the app
// package, and the radius-4 convention is a ui-package rule.
func FocusRingRRect(gtx layout.Context, w, h, radius int, c colorNRGBA) {
	strokeRRect(gtx, w, h, radius, c)
}

// drawChevron draws a small filled triangle at (x, cy) pointing right (collapsed)
// or down (expanded). The triangle is vertically centered at cy with the given size.
func drawChevron(gtx layout.Context, x, cy, size int, collapsed bool, col colorNRGBA) {
	half := size / 2
	var path clip.Path
	path.Begin(gtx.Ops)
	if collapsed {
		// Right-pointing triangle: ▸
		path.MoveTo(gf32.Point{X: float32(x), Y: float32(cy - half)})
		path.LineTo(gf32.Point{X: float32(x + size), Y: float32(cy)})
		path.LineTo(gf32.Point{X: float32(x), Y: float32(cy + half)})
	} else {
		// Down-pointing triangle: ▾
		path.MoveTo(gf32.Point{X: float32(x - half), Y: float32(cy)})
		path.LineTo(gf32.Point{X: float32(x), Y: float32(cy + half)})
		path.LineTo(gf32.Point{X: float32(x + half), Y: float32(cy)})
	}
	path.Close()
	defer clip.Outline{Path: path.End()}.Op().Push(gtx.Ops).Pop()
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// drawSortArrow draws a filled triangle pointing up (asc) or down (desc)
// at (x, cy) with the given size and color.
func drawSortArrow(gtx layout.Context, x, cy, size int, asc bool, col colorNRGBA) {
	half := size / 2
	var path clip.Path
	path.Begin(gtx.Ops)
	if asc {
		// Up-pointing triangle: ▲
		path.MoveTo(gf32.Point{X: float32(x), Y: float32(cy - half)})
		path.LineTo(gf32.Point{X: float32(x + half), Y: float32(cy + half)})
		path.LineTo(gf32.Point{X: float32(x - half), Y: float32(cy + half)})
	} else {
		// Down-pointing triangle: ▼
		path.MoveTo(gf32.Point{X: float32(x - half), Y: float32(cy - half)})
		path.LineTo(gf32.Point{X: float32(x + half), Y: float32(cy - half)})
		path.LineTo(gf32.Point{X: float32(x), Y: float32(cy + half)})
	}
	path.Close()
	defer clip.Outline{Path: path.End()}.Op().Push(gtx.Ops).Pop()
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// drawCloseX draws two crossed lines forming an X at (x, cy) with given half-size and color.
func drawCloseX(gtx layout.Context, x, cy, half int, col colorNRGBA) {
	w := float32(gtx.Dp(unit.Dp(1)))
	// Line from top-left to bottom-right
	var p1 clip.Path
	p1.Begin(gtx.Ops)
	p1.MoveTo(gf32.Point{X: float32(x - half), Y: float32(cy - half)})
	p1.LineTo(gf32.Point{X: float32(x + half), Y: float32(cy + half)})
	p1.Close()
	defer clip.Stroke{Path: p1.End(), Width: w}.Op().Push(gtx.Ops).Pop()
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)

	// Line from top-right to bottom-left
	var p2 clip.Path
	p2.Begin(gtx.Ops)
	p2.MoveTo(gf32.Point{X: float32(x + half), Y: float32(cy - half)})
	p2.LineTo(gf32.Point{X: float32(x - half), Y: float32(cy + half)})
	p2.Close()
	defer clip.Stroke{Path: p2.End(), Width: w}.Op().Push(gtx.Ops).Pop()
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}
