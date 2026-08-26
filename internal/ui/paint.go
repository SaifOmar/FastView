// Shared painting primitives for UI components (Agent C).
package ui

import (
	"image"
	"image/color"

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
