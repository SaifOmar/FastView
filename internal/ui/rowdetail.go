// Row detail pane per .docs/ui.md §4.6: key/value list (column name TextDim
// left 40%, mono value), scrollable, header "row #N · table", close ✕.
package ui

import (
	"fmt"
	"image"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"fastview/internal/db"
	"fastview/internal/ui/theme"
)

// DetailHeaderText builds the pane header, e.g. "row #5 · users".
func DetailHeaderText(table string, rowIndex int) string {
	return fmt.Sprintf("row #%d · %s", rowIndex+1, table)
}

// RowDetailProps feeds the pane for the current frame.
type RowDetailProps struct {
	Table    string
	RowIndex int // 0-based within table; displayed as #N+1
	Columns  []db.Column
	Cells    []string // display-ready values; shorter than Columns → NULL
	OnClose  func()
}

// RowDetail holds the pane's persistent state.
type RowDetail struct {
	list layout.List

	closeTag struct{}
	hoverKey int
}

func NewRowDetail() *RowDetail {
	return &RowDetail{list: layout.List{Axis: layout.Vertical}, hoverKey: -1}
}

func (d *RowDetail) Layout(gtx layout.Context, mt *material.Theme, p RowDetailProps) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return d.header(gtx, mt, p)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			n := len(p.Columns)
			return d.list.Layout(gtx, n, func(gtx layout.Context, i int) layout.Dimensions {
				return d.kvRow(gtx, mt, p, i)
			})
		}),
	)
}

func (d *RowDetail) header(gtx layout.Context, mt *material.Theme, p RowDetailProps) layout.Dimensions {
	h := gtx.Dp(theme.GridHeaderH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	stack := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Push(gtx.Ops)
	paintRect(gtx, image.Pt(gtx.Constraints.Max.X, h), theme.Surface)

	drawClippedLabel(gtx, mt, labelOpts{
		txt:  DetailHeaderText(p.Table, p.RowIndex),
		face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextDim, w: gtx.Constraints.Max.X - gtx.Dp(unit.Dp(32)), h: h,
	})

	// Close ✕ — top-right hit area.
	x := gtx.Constraints.Max.X - gtx.Dp(unit.Dp(28))
	op.Offset(image.Pt(x, 0)).Add(gtx.Ops)
	closeStack := clip.Rect{Max: image.Pt(gtx.Dp(unit.Dp(28)), h)}.Push(gtx.Ops)
	paintRect(gtx, image.Pt(gtx.Dp(unit.Dp(28)), h), theme.SurfaceHi)
	event.Op(gtx.Ops, &d.closeTag)
	pointer.CursorPointer.Add(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt: "✕", face: font.Font{}, size: theme.SizeBody,
		color: theme.TextDim, w: gtx.Dp(unit.Dp(28)), h: h,
	})
	closeStack.Pop()

	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.closeTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, isP := ev.(pointer.Event); isP && e.Kind == pointer.Press && p.OnClose != nil {
			p.OnClose()
		}
	}

	stack.Pop()
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func (d *RowDetail) kvRow(gtx layout.Context, mt *material.Theme, p RowDetailProps, i int) layout.Dimensions {
	h := gtx.Dp(theme.GridRowH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	stack := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Push(gtx.Ops)

	if i == d.hoverKey {
		paintRect(gtx, image.Pt(gtx.Constraints.Max.X, h), theme.SurfaceHi)
	}

	col := p.Columns[i]
	keyW := gtx.Constraints.Max.X * 2 / 5 // key column = left 40% (ui.md §4.6)

	drawClippedLabel(gtx, mt, labelOpts{
		txt:  col.Name + "  " + col.DBType,
		face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextDim, w: keyW, h: h,
	})

	val := ""
	isNull := true
	if i < len(p.Cells) {
		val = p.Cells[i]
		isNull = val == ""
	}
	opts := labelOpts{
		face: theme.FaceMono, size: theme.SizeMono,
		color: theme.Text, w: gtx.Constraints.Max.X - keyW, h: h,
	}
	if isNull {
		opts.txt, opts.color, opts.italic = "NULL", theme.TextFaint, true
	} else {
		opts.txt = val
	}
	drawClippedLabel(gtx, mt, opts)

	tag := kvTag(i)
	event.Op(gtx.Ops, tag)
	d.handleHover(gtx, tag)
	stack.Pop()
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

type kvTag int

func (d *RowDetail) handleHover(gtx layout.Context, tag kvTag) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		e, isP := ev.(pointer.Event)
		if !isP {
			continue
		}
		switch e.Kind {
		case pointer.Enter:
			d.hoverKey = int(tag)
		case pointer.Leave:
			if d.hoverKey == int(tag) {
				d.hoverKey = -1
			}
		}
	}
}
