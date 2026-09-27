// Grid v1 per .docs/ui.md §4.1: visible-rows-only rendering, fixed 28px rows,
// sticky header (drawn once above the scrolling viewport), hard clip at column
// edges, NULL/blob cell rendering. Sort cycling lives in P1-C3.
package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"fastview/internal/db"
	"fastview/internal/ui/theme"
)

// GridProps is the UI-side seam defined in plans.md §4.
// Shape updated 2026-08-26 via Contract Changelog proposal #1 (A+C LGTM):
// Rows is rows-of-cells; nil cell = SQL NULL.
// Col/Focused/TableKey added 2026-09-27 for the P4-C1 keyboard map and
// P4-C2 column widths (plans.md §6 changelog).
type GridProps struct {
	Columns  []db.Column
	Rows     [][][]byte // exactly what's on screen
	SortCol  string
	SortDir  db.SortDir
	Selected int  // row index within visible set, -1 = none
	Col      int  // cell cursor column, -1 = none
	Focused  bool // grid holds focus → paint the cell cursor ring
	TableKey string
	OnSort   func(col string, dir db.SortDir)
	OnSelect func(rowIdx int)
	OnFilter func(fragment string)
	OnExport func()
}

// rowTag is a per-row input tag; value identity makes event lookup stable.
type rowTag int

// Grid is the grid's persistent widget state; one instance per mounted grid.
type Grid struct {
	list layout.List

	lastPress       time.Time
	lastPressRow    int
	hoverCol        int // header column under the pointer, -1 = none
	PendingActivate int // row index of last double-click; consumer reads and resets to -1
}

// NewGrid returns grid state ready for Layout.
func NewGrid() *Grid {
	return &Grid{list: layout.List{Axis: layout.Vertical}, hoverCol: -1, PendingActivate: -1}
}

// VisibleRows reports how many rows fit the viewport, used by the shell to
// translate PgUp/PgDn into a row delta. Returns 0 before the first Layout.
func (g *Grid) VisibleRows() int { return g.list.Position.Count }

// EnsureRowVisible scrolls the minimum amount to bring row i into view, so
// arrow-key navigation follows the selection. A no-op when the row is already
// visible. Must be called before Layout — layout.List reads Position during
// layout, so mutating it mid-frame would be clobbered.
func (g *Grid) EnsureRowVisible(i int) {
	first := g.list.Position.First
	count := g.list.Position.Count
	if count <= 0 {
		return
	}
	switch {
	case i < first:
		g.list.ScrollTo(i)
	case i >= first+count:
		// Land the row at the bottom edge of the viewport.
		g.list.ScrollTo(i - count + 1)
	}
}

// ScrollRows moves the vertical viewport by n rows (PgUp/PgDn).
func (g *Grid) ScrollRows(n int) { g.list.ScrollBy(float32(n)) }

const doubleClickWindow = 300 * time.Millisecond

// DefaultWidths returns spec'd column widths (ui.md §4.1): first text-ish
// column gets 220dp, everything else 120dp. Resize is P4-C2.
func DefaultWidths(cols []db.Column) []unit.Dp {
	w := make([]unit.Dp, len(cols))
	for i := range cols {
		if i == 0 && textish(cols[0].DBType) {
			w[i] = unit.Dp(220)
			continue
		}
		w[i] = unit.Dp(120)
	}
	return w
}

func textish(dbType string) bool {
	t := strings.ToUpper(dbType)
	for _, marker := range []string{"TEXT", "CHAR", "CLOB", "JSON"} {
		if strings.Contains(t, marker) {
			return true
		}
	}
	return false
}

// FormatCell maps a raw db cell to display text. NULL ⇒ faint italic "NULL";
// BLOB-typed columns render as `<blob N B>` regardless of payload (ui.md §4.1).
func FormatCell(col db.Column, raw []byte) (txt string, isNull bool) {
	if len(raw) == 0 {
		return "NULL", true
	}
	if strings.Contains(strings.ToUpper(col.DBType), "BLOB") ||
		strings.Contains(strings.ToUpper(col.DBType), "BINARY") {
		return fmt.Sprintf("<blob %d B>", len(raw)), false
	}
	return string(raw), false
}

// Layout draws the grid for this frame and routes clicks to p.OnSelect /
// PendingActivate. It never blocks and lays out only visible rows.
func (g *Grid) Layout(gtx layout.Context, mt *material.Theme, p GridProps) layout.Dimensions {
	widths := DefaultWidths(p.Columns)

	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return g.header(gtx, mt, p, widths)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			var seen []rowTag
			dims := g.list.Layout(gtx, len(p.Rows), func(gtx layout.Context, i int) layout.Dimensions {
				tag := rowTag(i)
				seen = append(seen, tag)
				return g.row(gtx, mt, p, widths, i, tag)
			})
			g.handleRowEvents(gtx, p, seen)
			return dims
		}),
	)

	// Horizontal scroll fade: when columns extend past the viewport, draw a
	// subtle gradient fade at the right edge so users know there's more data.
	totalW := 0
	for _, w := range widths {
		totalW += gtx.Dp(w)
	}
	if totalW > dims.Size.X && dims.Size.X > 0 {
		fadeW := gtx.Dp(unit.Dp(24))
		fadeLeft := dims.Size.X - fadeW
		stack := clip.Rect{
			Min: image.Pt(fadeLeft, 0),
			Max: image.Pt(dims.Size.X, dims.Size.Y),
		}.Push(gtx.Ops)
		for i := 0; i < fadeW; i++ {
			alpha := uint8(float64(i) / float64(fadeW) * float64(theme.Bg.A))
			row := clip.Rect{
				Min: image.Pt(i, 0),
				Max: image.Pt(i+1, dims.Size.Y),
			}.Push(gtx.Ops)
			paint.ColorOp{Color: color.NRGBA{R: theme.Bg.R, G: theme.Bg.G, B: theme.Bg.B, A: alpha}}.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			row.Pop()
		}
		stack.Pop()
	}

	return dims
}

func (g *Grid) header(gtx layout.Context, mt *material.Theme, p GridProps, widths []unit.Dp) layout.Dimensions {
	h := gtx.Dp(theme.GridHeaderH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))

	stack := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Push(gtx.Ops)
	paintRect(gtx, image.Pt(gtx.Constraints.Max.X, h), theme.Surface)

	var seen []colTag
	x := 0
	for i, col := range p.Columns {
		if i >= len(widths) || x >= gtx.Constraints.Max.X {
			break // clip-at-column-edge: never lay out off-screen columns
		}
		wpx := min(gtx.Dp(widths[i]), gtx.Constraints.Max.X-x)
		tag := colTag(i)

		labelColor := theme.TextDim
		activeSort := hasSortGlyph(p.SortCol, p.SortDir, col.Name)
		if activeSort {
			labelColor = theme.Accent // active sort column in Accent (ui.md §4.1)
		}
		if g.hoverCol == i {
			paintRect(gtx, image.Pt(wpx, h), theme.SurfaceHi) // hover tint (snap per ui.md §6)
			if labelColor == theme.TextDim {
				labelColor = theme.Text
			}
		}
		drawClippedLabel(gtx, mt, labelOpts{
			txt: col.Name, face: font.Font{}, size: theme.SizeCaption,
			color: labelColor, w: wpx - sortArrowSize - gtx.Dp(theme.Sp4), h: h,
		})
		// Draw sort arrow programmatically (Go fonts lack ▲/▼ glyphs).
		if activeSort {
			cy := h / 2
			cx := x + wpx - sortArrowSize - gtx.Dp(theme.Sp4)/2
			drawSortArrow(gtx, cx, cy, sortArrowSize, sortAsc(p.SortDir), theme.Accent)
		}

		event.Op(gtx.Ops, tag)
		pointer.CursorPointer.Add(gtx.Ops)
		seen = append(seen, tag)
		x += wpx
	}
	g.handleHeaderEvents(gtx, p, seen)
	stack.Pop()
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// NextSort cycles SortNone → SortAsc → SortDesc → SortNone (ui.md §4.1).
func NextSort(cur db.SortDir) db.SortDir {
	switch cur {
	case db.SortNone:
		return db.SortAsc
	case db.SortAsc:
		return db.SortDesc
	default:
		return db.SortNone
	}
}

// sortArrowSize is the pixel size of the drawn sort arrow triangles.
const sortArrowSize = 7

// hasSortGlyph reports whether the column is the active sort column.
func hasSortGlyph(activeCol string, dir db.SortDir, col string) bool {
	return col == activeCol && dir != db.SortNone
}

// sortAsc reports whether the active sort direction is ascending.
func sortAsc(dir db.SortDir) bool { return dir == db.SortAsc }

type colTag int

func (g *Grid) handleHeaderEvents(gtx layout.Context, p GridProps, seen []colTag) {
	for _, tag := range seen {
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Enter | pointer.Leave})
			if !ok {
				break
			}
			e, isPointer := ev.(pointer.Event)
			if !isPointer {
				continue
			}
			i := int(tag)
			switch e.Kind {
			case pointer.Enter:
				g.hoverCol = i
			case pointer.Leave:
				if g.hoverCol == i {
					g.hoverCol = -1
				}
			case pointer.Press:
				if p.OnSort == nil || i >= len(p.Columns) {
					continue
				}
				col := p.Columns[i]
				cur := db.SortNone
				if col.Name == p.SortCol {
					cur = p.SortDir
				}
				p.OnSort(col.Name, NextSort(cur))
			}
		}
	}
}

func (g *Grid) row(gtx layout.Context, mt *material.Theme, p GridProps, widths []unit.Dp, i int, tag rowTag) layout.Dimensions {
	h := gtx.Dp(theme.GridRowH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))

	selected := i == p.Selected

	stack := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Push(gtx.Ops)
	bg := colorTransparent
	if selected {
		bg = accent18
	}
	paintRect(gtx, image.Pt(gtx.Constraints.Max.X, h), bg)
	if selected {
		// 2px left edge bar, painted after the tint so it stays full-strength
		// Accent (ui.md §2).
		paintRect(gtx, image.Pt(gtx.Dp(2), h), theme.Accent)
	}

	cells := p.Rows[i]
	x := 0
	for c := range widths {
		if c >= len(p.Columns) || x >= gtx.Constraints.Max.X {
			break
		}
		col := p.Columns[c]
		wpx := min(gtx.Dp(widths[c]), gtx.Constraints.Max.X-x)
		raw := []byte(nil)
		if c < len(cells) {
			raw = []byte(cells[c])
		}
		opts := labelOpts{
			face: theme.FaceMono, size: theme.SizeMono,
			color: theme.Text, w: wpx, h: h,
		}
		if txt, isNull := FormatCell(col, raw); isNull {
			opts.txt, opts.color, opts.italic = txt, theme.TextFaint, true
		} else {
			opts.txt = txt
		}
		drawClippedLabel(gtx, mt, opts)
		// Cell cursor: a 1px Accent ring around the focused cell of the
		// selected row (ui.md §2 focus ring).
		if p.Focused && selected && c == p.Col {
			ring := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
			fillRing(gtx, wpx, h, 1, theme.Accent)
			ring.Pop()
		}
		x += wpx
	}

	// Input target: press = select, double-press = activate (row detail later).
	event.Op(gtx.Ops, tag)
	pointer.CursorPointer.Add(gtx.Ops)
	stack.Pop()

	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

// handleRowEvents processes press events for rows visible this frame.
func (g *Grid) handleRowEvents(gtx layout.Context, p GridProps, seen []rowTag) {
	now := gtx.Now
	for _, tag := range seen {
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
			if !ok {
				break
			}
			e, isPointer := ev.(pointer.Event)
			if !isPointer || e.Kind != pointer.Press {
				continue
			}
			i := int(tag)
			if p.OnSelect != nil {
				p.OnSelect(i)
			}
			if now.Sub(g.lastPress) <= doubleClickWindow && g.lastPressRow == i {
				g.PendingActivate = i
				g.lastPress = time.Time{}
			} else {
				g.lastPress = now
				g.lastPressRow = i
			}
		}
	}
}
