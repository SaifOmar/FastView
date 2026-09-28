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
	"gioui.org/widget/material"

	"fastview/internal/db"
	"fastview/internal/ui/theme"
)

// DetailHeaderText builds the pane header, e.g. "row #5 · users".
// LastCells is what the pane was last given, and LastIndex the row number it was
// told to quote. Exported for the headless end-to-end tests: the pane is a
// drawing, so "is it showing the row the selection is on" is otherwise only
// answerable by reading the grid — which by definition has not moved.
func (d *RowDetail) LastCells() [][]byte { return d.lastCells }

// LastIndex is the row number the pane last quoted; negative means it quoted
// none, because the absolute number was not knowable.
func (d *RowDetail) LastIndex() int { return d.lastIndex }

// DetailHeaderText is the pane's title. rowIndex is the row's position in the
// whole table, or negative when that is not knowable — the loaded set is a
// prefix of a paged, sorted and filtered stream, so a position within it is not
// a position in the table. A negative index drops the number rather than
// printing one that reads as authoritative and is not.
func DetailHeaderText(table string, rowIndex int) string {
	if rowIndex < 0 {
		return table
	}
	return fmt.Sprintf("row #%d · %s", rowIndex+1, table)
}

// RowDetailProps feeds the pane for the current frame.
type RowDetailProps struct {
	Table    string
	RowIndex int // 0-based within the table; negative = not knowable
	Columns  []db.Column
	// Cells carries the row's values. A nil entry is SQL NULL and a
	// zero-length non-nil entry is the empty string — the pane must not
	// collapse the two, or it contradicts the grid.
	Cells   [][]byte
	OnClose func()
}

// RowDetail holds the pane's persistent state.
type RowDetail struct {
	list layout.List

	closeTag   struct{}
	closeHover bool
	hoverKey   int

	// lastCells and lastIndex record what the pane was given, for the headless
	// tests. See LastCells.
	lastCells [][]byte
	lastIndex int
}

func NewRowDetail() *RowDetail {
	return &RowDetail{list: layout.List{Axis: layout.Vertical}, hoverKey: -1}
}

func (d *RowDetail) Layout(gtx layout.Context, mt *material.Theme, p RowDetailProps) layout.Dimensions {
	d.lastCells, d.lastIndex = p.Cells, p.RowIndex
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return d.header(gtx, mt, p)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			// List is inset inside the pane; the header stays full-bleed so
			// the Surface band reads as chrome.
			return layout.Inset{
				Left: theme.Sp12, Right: theme.Sp12, Top: theme.Sp4, Bottom: theme.Sp8,
			}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				n := len(p.Columns)
				return d.list.Layout(gtx, n, func(gtx layout.Context, i int) layout.Dimensions {
					return d.kvRow(gtx, mt, p, i)
				})
			})
		}),
	)
}

func (d *RowDetail) header(gtx layout.Context, mt *material.Theme, p RowDetailProps) layout.Dimensions {
	h := gtx.Dp(theme.GridHeaderH)
	rowW := gtx.Constraints.Max.X
	gtx.Constraints = layout.Exact(image.Pt(rowW, h))
	stack := clip.Rect{Max: image.Pt(rowW, h)}.Push(gtx.Ops)
	paintRect(gtx, image.Pt(rowW, h), theme.Surface)

	const closeW = 28
	drawClippedLabel(gtx, mt, labelOpts{
		txt:  DetailHeaderText(p.Table, p.RowIndex),
		face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextDim, w: rowW - gtx.Dp(theme.Sp12) - closeW, h: h,
	})

	// Close ✕ — top-right hit area, tinted only while hovered.
	cz := op.Offset(image.Pt(rowW-closeW, 0)).Push(gtx.Ops)
	hit := clip.Rect{Max: image.Pt(closeW, h)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &d.closeTag)
	pointer.CursorPointer.Add(gtx.Ops)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.closeTag, Kinds: pointer.Press | pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		e, isP := ev.(pointer.Event)
		if !isP {
			continue
		}
		switch e.Kind {
		case pointer.Enter:
			d.closeHover = true
		case pointer.Leave:
			d.closeHover = false
		case pointer.Press:
			if p.OnClose != nil {
				p.OnClose()
			}
		}
	}
	hit.Pop()
	if d.closeHover {
		paintRect(gtx, image.Pt(closeW, h), theme.SurfaceHi)
	}
	// Draw close X programmatically (Go fonts lack ✕ glyph).
	xColor := theme.TextDim
	if d.closeHover {
		xColor = theme.Text
	}
	cx := closeW / 2
	cy := h / 2
	drawCloseX(gtx, cx, cy, 5, xColor)
	cz.Pop()

	stack.Pop()
	return layout.Dimensions{Size: image.Pt(rowW, h)}
}

func (d *RowDetail) kvRow(gtx layout.Context, mt *material.Theme, p RowDetailProps, i int) layout.Dimensions {
	h := gtx.Dp(theme.GridRowH)
	rowW := gtx.Constraints.Max.X
	gtx.Constraints = layout.Exact(image.Pt(rowW, h))
	stack := clip.Rect{Max: image.Pt(rowW, h)}.Push(gtx.Ops)

	if i == d.hoverKey {
		paintRect(gtx, image.Pt(rowW, h), theme.SurfaceHi)
	}

	col := p.Columns[i]
	keyW := rowW * 2 / 5 // key column = left 40% (ui.md §4.6)

	// Column name in TextDim; type suffix one step fainter.
	nameOpts := labelOpts{
		txt: col.Name, face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextDim, w: keyW, h: h,
	}
	nw := measureLabel(gtx, mt, nameOpts) + gtx.Dp(theme.Sp4)
	typeTxt := col.DBType
	tw := keyW - nw
	if tw < gtx.Dp(theme.Sp16) {
		// Name fills the key column; type folds into the name's clip.
		nameOpts.txt = col.Name + " " + typeTxt
		nw, typeTxt, tw = keyW, "", 0
	}
	drawClippedLabel(gtx, mt, nameOpts)
	if typeTxt != "" {
		top := op.Offset(image.Pt(nw, 0)).Push(gtx.Ops)
		drawClippedLabel(gtx, mt, labelOpts{
			txt: typeTxt, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextFaint, w: tw, h: h,
		})
		top.Pop()
	}

	opts := labelOpts{
		face: theme.FaceMono, size: theme.SizeMono,
		color: theme.Text, w: rowW - keyW, h: h,
	}
	if i >= len(p.Cells) || p.Cells[i] == nil {
		// Missing or nil: SQL NULL. A zero-length non-nil cell is the empty
		// string and falls through to the else branch.
		opts.txt, opts.color, opts.italic = "NULL", theme.TextFaint, true
	} else {
		opts.txt = string(p.Cells[i])
	}
	drawClippedLabel(gtx, mt, opts)

	tag := kvTag(i)
	event.Op(gtx.Ops, tag)
	d.handleHover(gtx, tag)
	stack.Pop()
	return layout.Dimensions{Size: image.Pt(rowW, h)}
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
