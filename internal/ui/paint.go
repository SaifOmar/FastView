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
	colorTransparent = theme.Bg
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
// current transform, then advances the transform by w on the x axis.
// Text is never ellipsized — density over prettiness (ui.md §4.1).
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
	l.Layout(cgtx)
	call := macro.Stop()

	stack := clip.Rect{Max: image.Pt(o.w, o.h)}.Push(gtx.Ops)
	call.Add(gtx.Ops)
	stack.Pop()
	op.Offset(image.Pt(o.w, 0)).Add(gtx.Ops)
}
