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
	"gioui.org/widget"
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
	// OnInvalidate asks the shell for a repaint. The grid uses it while a
	// column-resize drag is live, because a bare pointer drag does not schedule
	// a frame on its own.
	OnInvalidate func()
	OnSort       func(col string, dir db.SortDir)
	OnSelect     func(rowIdx int)
	OnFilter     func(fragment string)
	OnExport     func()
}

// rowTag is a per-row input tag; value identity makes event lookup stable.
type rowTag int

// GridTarget is a cell a mouse gesture landed on.
type GridTarget struct {
	Row, Col int
	// Replace asks for an editor that starts empty, so typing overwrites the
	// cell instead of appending to it. Set for double-click; a click or F2
	// prefills instead.
	Replace bool
	// At is the window-space position of the gesture, for placing a popup.
	At image.Point
}

// colTag identifies a column edge for resize and sort input.
// nullToken is what the inline editor shows for, and accepts as, SQL NULL.
// The dbeaver and sqlite3 CLI both use this convention; it is the first thing a
// database-literate user will try. The trade-off is that the literal 4-character
// string "NULL" cannot be stored through the editor.
const nullToken = "NULL"

// parseEditValue converts editor text to a cell value. A bare NULL in any case,
// on a nullable column, becomes SQL NULL; anything else is stored verbatim as
// text, including the empty string.
//
// notNull reports the refusal case: typing NULL into a NOT NULL column is far
// more likely a slip than an intent, and silently storing the string "NULL"
// would be worse than saying so.
// ParseEditValue is parseEditValue, for the app layer which needs to turn editor
// text into a cell value before handing it to the database.
func ParseEditValue(text string, nullable bool) (val []byte, notNull bool) {
	return parseEditValue(text, nullable)
}

func parseEditValue(text string, nullable bool) (val []byte, notNull bool) {
	if strings.EqualFold(text, nullToken) {
		if !nullable {
			return nil, true
		}
		return nil, false
	}
	return []byte(text), false
}

type colTag int

// Grid is the grid's persistent widget state; one instance per mounted grid.
type Grid struct {
	list  layout.List
	hList widget.List // horizontal scroller wrapping header + rows (P4-C2)

	lastPress    time.Time
	lastPressRow int
	hoverCol     int // header column under the pointer, -1 = none

	// PendingEdit and PendingMenu are one-frame requests from a mouse gesture
	// to the shell (P5-C3). The grid is a renderer and does not start an edit or
	// open a menu itself: the shell owns the write path, the editor's Gio focus,
	// and the menu's dismissal. RowValid false means "nothing pending".
	PendingEdit GridTarget
	PendingMenu GridTarget
	RowValid    bool
	MenuValid   bool

	// Column widths, per table, for the session (ui.md §4.1: in memory, never
	// on disk). Keyed by GridProps.TableKey so switching tables restores what
	// the user set up last time.
	widths  map[string][]unit.Dp
	curKey  string
	widthsD []unit.Dp // widths in effect this frame, for the resize handlers

	drag      resizeDrag
	hoverGrip int // column edge under the pointer, -1 = none

	// Inline cell editor (P5-C2). One editor for the whole grid, since only one
	// cell can be edited at a time; editing says which.
	editor     widget.Editor
	editing    bool // an edit is in progress; the shell drives commit/cancel
	editRow    int
	editCol    int
	editStart  string // the value the edit began with, for cancel-to-revert
	editCancel bool   // a cancel is pending; the editor still needs the event

	// Last frame's geometry, kept so EnsureCellVisible can be called outside
	// Layout (before it, since the scroller reads Position during layout).
	metric    unit.Metric
	viewportW int

	// bodyTag covers the row viewport. A right-click anywhere in it is delivered
	// with coordinates relative to this op, so the cell under the pointer is a
	// division and a column walk, not a tag per cell (P5-C3).
	bodyTag struct{}
	// lastRowCount is how many rows were painted last frame. It bounds a click
	// from landing on empty space below the data.
	lastRowCount int

	onInvalidate func() // repaint hook, set per-frame from GridProps
}

// resizeDrag is the in-flight state of a column-edge drag.
type resizeDrag struct {
	active  bool
	col     int
	grabOff int // pointer offset inside the grip, px
	startW  unit.Dp
}

// NewGrid returns grid state ready for Layout.
func NewGrid() *Grid {
	g := &Grid{
		list:      layout.List{Axis: layout.Vertical},
		hList:     widget.List{Axis: layout.Horizontal},
		widths:    map[string][]unit.Dp{},
		hoverCol:  -1,
		hoverGrip: -1,
		drag:      resizeDrag{col: -1},
		editRow:   -1,
		editCol:   -1,
	}
	g.PendingEdit.Col = -1
	g.PendingMenu.Col = -1
	g.editor.SingleLine = true
	g.editor.Submit = true
	return g
}

// CellEdit identifies the cell an inline edit targets. The shell decides what is
// editable; the grid only knows where the editor goes.
type CellEdit struct {
	Row, Col int
	// Value is the current cell bytes, or nil for SQL NULL. The editor shows
	// "NULL" for nil rather than an empty box, so a blank editor is never
	// ambiguous about what committing it would write.
	Value []byte
	// Nullable reports whether SQL NULL is an allowed value for this column,
	// which decides whether the NULL token is honoured.
	Nullable bool
	// ReadOnly marks a cell that cannot be edited at all — a BLOB column, or a
	// column of a table with no writable identity.
	ReadOnly bool
}

// EditableCell reports whether a column can be edited at all. BLOB and binary
// columns render as "<blob N B>" and have no text round-trip: modernc maps a
// []byte argument to the BLOB type, so binding the displayed text would store
// the wrong type. Postgres bytea is worse — it arrives as \x hex.
func EditableCell(col db.Column) bool {
	t := strings.ToUpper(col.DBType)
	return !strings.Contains(t, "BLOB") && !strings.Contains(t, "BINARY")
}

// BeginEdit opens the inline editor on a cell. prefill seeds it with the
// current value; pass false to start from an empty box (type-to-replace).
func (g *Grid) BeginEdit(e CellEdit, prefill bool) {
	g.editor.SingleLine = true
	g.editor.Submit = true
	g.editing, g.editRow, g.editCol = true, e.Row, e.Col
	g.editStart = string(e.Value)
	if prefill {
		g.editor.SetText(string(e.Value))
	} else {
		g.editor.SetText("")
	}
}

// EndEdit closes the editor and reports the text with whether it should be
// committed. committed is false when the edit was cancelled.
func (g *Grid) EndEdit(commit bool) (text string, committed bool) {
	if !g.editing {
		return "", false
	}
	text = g.editor.Text()
	g.editing = false
	g.editRow, g.editCol = -1, -1
	return text, commit
}

// Editing reports whether an inline edit is in progress, so the shell can route
// keys to the editor instead of the grid.
func (g *Grid) Editing() bool { return g.editing }

// EditPos returns the row and column under edit, or (-1, -1) when closed.
func (g *Grid) EditPos() (int, int) { return g.editRow, g.editCol }

// EditorTag is the focus tag for the inline editor. The shell hands it to Gio
// when an edit begins and clears focus when it ends, so arrow keys are not
// typed into the cell.
func (g *Grid) EditorTag() event.Tag { return &g.editor }

// Editable reports whether the column at index i is editable, so the shell can
// refuse a write with a message instead of opening an editor that cannot commit.
func Editable(cols []db.Column, i int) bool {
	if i < 0 || i >= len(cols) {
		return false
	}
	return EditableCell(cols[i])
}

// widthsFor returns the widths in effect for this frame: the user's stored
// widths for p.TableKey when they still match the column count, otherwise the
// spec defaults. A column-count mismatch means the schema changed under us
// (F5 after an ALTER), so the stale store is dropped rather than misaligned.
func (g *Grid) widthsFor(p GridProps) []unit.Dp {
	if stored, ok := g.widths[p.TableKey]; ok && len(stored) == len(p.Columns) {
		return stored
	}
	return DefaultWidths(p.Columns)
}

// setColWidth records a resized column for the active table. The whole slice
// is re-stored because a resize invalidates the previous snapshot.
func (g *Grid) setColWidth(i int, w unit.Dp) {
	if i < 0 || i >= len(g.widthsD) {
		return
	}
	g.widthsD[i] = clampColW(w)
	g.widths[g.curKey] = append([]unit.Dp(nil), g.widthsD...)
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
// column gets 220dp, everything else 120dp. These are the seed values; user
// resizes live in the Grid's per-table store.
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

// Column resize bounds per ui.md §4.1 (6px hit area, min 48px). The maximum
// is not spec'd; it exists only so a drag cannot produce an absurd width that
// makes the grid unusable.
const (
	MinColW     = unit.Dp(48)
	MaxColW     = unit.Dp(2000)
	ResizeHitW  = 6
	ResizeGripW = 1
)

// cellBounds returns the pixel x offset and width of column i given the
// column widths in dp. Pure, so the geometry is testable without a layout
// context. The width is not clamped against a viewport here: callers clip,
// and the full width is what the scroller needs to size its content.
func cellBounds(widths []unit.Dp, i int, metric unit.Metric) (x, w int) {
	if i < 0 {
		return 0, 0
	}
	for _, d := range widths[:min(i, len(widths))] {
		x += metric.Dp(d)
	}
	if i >= len(widths) {
		return x, 0
	}
	return x, metric.Dp(widths[i])
}

// totalWidth is the content width of all columns in pixels.
func totalWidth(widths []unit.Dp, metric unit.Metric) int {
	w := 0
	for _, d := range widths {
		w += metric.Dp(d)
	}
	return w
}

// clampColW holds a dragged width inside [MinColW, MaxColW].
func clampColW(w unit.Dp) unit.Dp {
	return min(max(w, MinColW), MaxColW)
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
//
// The NULL test is `raw == nil`, not `len(raw) == 0`, and that distinction is
// load-bearing since 2026-09-28. db.go defines a nil cell as SQL NULL and the
// adapters honour it (internal/db/sqlite/page_impl.go skips nil, so row[i] stays
// nil), but a zero-length non-nil slice is the empty string — a real, distinct
// value. With the old length test the editor could never write "": the value
// round-tripped to the database correctly and then rendered as NULL.
func FormatCell(col db.Column, raw []byte) (txt string, isNull bool) {
	if raw == nil {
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
//
// Header and rows live inside a single horizontally-scrolled element, so they
// stay in lockstep without offset bookkeeping — the outer list owns the x
// scroll, the inner layout.List owns the y scroll, and each declares interest
// in only its own axis (layout/list.go:265), so the wheel splits cleanly
// between them.
func (g *Grid) Layout(gtx layout.Context, mt *material.Theme, p GridProps) layout.Dimensions {
	g.curKey = p.TableKey
	g.onInvalidate = p.OnInvalidate
	g.metric = gtx.Metric
	g.widthsD = g.widthsFor(p)
	widths := g.widthsD
	contentW := totalWidth(widths, gtx.Metric)

	body := func(gtx layout.Context) layout.Dimensions {
		// Min.X pins the element to the full content width; without it the
		// list would squeeze the columns to the viewport and never scroll.
		gtx.Constraints.Min.X = contentW
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return g.header(gtx, mt, p, widths)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				// Register the viewport as one input target, so a right-click
				// anywhere in the data resolves to its cell through CellAt rather
				// than needing a tag per cell (P5-C3). Gio delivers a pointer event
				// to the topmost interested area, so this coexists with the per-row
				// tags below: the rows sit inside it and win for their own bounds,
				// while empty space beside and below them falls here.
				event.Op(gtx.Ops, &g.bodyTag)
				var seen []rowTag
				dims := g.list.Layout(gtx, len(p.Rows), func(gtx layout.Context, i int) layout.Dimensions {
					tag := rowTag(i)
					seen = append(seen, tag)
					return g.row(gtx, mt, p, widths, i, tag)
				})
				g.lastRowCount = len(p.Rows)
				g.handleRowEvents(gtx, p, seen)
				g.handleBodyEvents(gtx)
				return dims
			}),
		)
	}

	// Restyled to the ui.md palette: material's default indicator is blue,
	// which §2 forbids. The bar occupies a reserved strip at the bottom so it
	// never covers the last row, matching the §1 wireframe.
	lst := material.List(mt, &g.hList)
	lst.Indicator.Color = theme.Border
	lst.Indicator.HoverColor = theme.TextDim
	lst.Indicator.MinorWidth = unit.Dp(4)
	lst.Track.Color = colorTransparent
	lst.AnchorStrategy = material.Occupy
	viewportW := gtx.Constraints.Max.X
	dims := lst.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return body(gtx)
	})
	// Occupy reserves the bar's thickness inside the content, so the scrollable
	// width is what the caller offered minus the indicator.
	g.viewportW = max(viewportW-gtx.Dp(lst.Width()), 0)

	// Right-edge fade, drawn in viewport space (outside the scroller) so it
	// stays pinned while the content scrolls under it. It is the cue for
	// "columns continue to the right" now that a real scrollbar exists.
	if contentW > dims.Size.X && dims.Size.X > 0 {
		fadeW := min(gtx.Dp(unit.Dp(24)), dims.Size.X)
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
	var grips []gripTag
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

		// Resize grip on the column's right edge. Registered after the sort
		// target so it sits on top: Gio hands a pointer event to the topmost
		// interested area, and the 6px grip wins over the rest of the column.
		// Positions arrive in the grip's local space, which is what the drag
		// handler needs.
		gripHot := g.hoverGrip == i || (g.drag.active && g.drag.col == i)
		gripX := x + wpx - ResizeHitW/2
		grip := op.Offset(image.Pt(gripX, 0)).Push(gtx.Ops)
		gt := gripTag(i)
		event.Op(gtx.Ops, gt)
		if gripHot {
			pointer.CursorColResize.Add(gtx.Ops)
			gripCol := theme.TextDim
			if g.drag.active && g.drag.col == i {
				gripCol = theme.Accent
			}
			// The 1px line sits at the edge itself; the hit area stays the
			// full 6px.
			line := op.Offset(image.Pt(ResizeHitW/2, 0)).Push(gtx.Ops)
			paintRect(gtx, image.Pt(ResizeGripW, h), gripCol)
			line.Pop()
		}
		grip.Pop()
		grips = append(grips, gt)

		x += wpx
	}
	g.handleHeaderEvents(gtx, p, seen)
	g.handleGripEvents(gtx, grips)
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

// gripTag identifies a column edge's resize hit area.
type gripTag int

// handleGripEvents drives hover feedback and the resize drag (ui.md §4.1:
// 6px hit area, min 48px). On drag the pointer's grip-local x becomes the new
// column width: the grab offset is subtracted so the edge does not jump to the
// cursor on press, and the result is clamped by setColWidth.
func (g *Grid) handleGripEvents(gtx layout.Context, seen []gripTag) {
	// While a drag is live the grip also listens for Drag/Release, so the drag
	// survives the pointer leaving the 6px hit area.
	kinds := pointer.Enter | pointer.Leave
	if g.drag.active {
		kinds |= pointer.Drag | pointer.Release
	}
	for _, tag := range seen {
		i := int(tag)
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: kinds})
			if !ok {
				break
			}
			e, isPointer := ev.(pointer.Event)
			if !isPointer {
				continue
			}
			switch e.Kind {
			case pointer.Enter:
				g.hoverGrip = i
			case pointer.Leave:
				if g.hoverGrip == i {
					g.hoverGrip = -1
				}
			case pointer.Drag:
				if !g.drag.active || g.drag.col != i {
					continue
				}
				newPx := float32(gtx.Dp(g.drag.startW)) - float32(g.drag.grabOff) + e.Position.X
				g.setColWidth(i, gtx.Metric.PxToDp(int(newPx)))
				if p := g.onInvalidate; p != nil {
					p() // a bare pointer drag does not schedule a frame on its own
				}
			case pointer.Release:
				g.drag = resizeDrag{col: -1}
			}
		}
	}
	// Press is only listened for outside an active drag, so a second grip
	// cannot hijack a drag in progress.
	if g.drag.active {
		return
	}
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
			if i < 0 || i >= len(g.widthsD) {
				continue
			}
			g.drag = resizeDrag{
				active:  true,
				col:     i,
				grabOff: int(e.Position.X),
				startW:  g.widthsD[i],
			}
		}
	}
}

// EnsureCellVisible scrolls horizontally so column i is inside the viewport,
// by the minimum amount. P4-C2: the P4-C1 cell cursor needs this now that
// columns can sit off-screen. Called before Layout — layout.List reads its
// Position during layout, so a later mutation would be clobbered.
func (g *Grid) EnsureCellVisible(i int) {
	viewport := g.viewportW
	if g.hList.Position.Length <= 0 || viewport <= 0 || i < 0 || i >= len(g.widthsD) {
		return
	}
	x, w := cellBounds(g.widthsD, i, g.metric)
	// layout.Position is a value type, so g.hList.Position is mutated through a
	// pointer rather than through a local copy.
	pos := &g.hList.Position
	if x >= pos.Offset && x+w <= pos.Offset+viewport {
		return // fully visible: never nudge the viewport under the user
	}
	const slack = 8 // px of breathing room so the focus ring is not flush to the edge
	maxOff := max(pos.Length-viewport, 0)
	switch {
	case x < pos.Offset:
		pos.Offset = max(x-slack, 0) // off to the left
	default: // off to the right
		pos.Offset = min(x+w+slack-viewport, maxOff)
	}
	pos.Offset = min(max(pos.Offset, 0), maxOff)
	pos.BeforeEnd = true
}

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
		// The cell being edited is drawn by the editor, not a label.
		if g.editing && i == g.editRow && c == g.editCol {
			g.drawCellEditor(gtx, mt, wpx, h, raw)
			x += wpx
			continue
		}
		drawClippedLabel(gtx, mt, opts)
		// Cell cursor: a 1px Accent ring around the focused cell of the
		// selected row (ui.md §2 focus ring). Suppressed while editing that
		// cell, where the editor's own outline takes over.
		if p.Focused && selected && c == p.Col && !(g.editing && i == g.editRow && c == g.editCol) {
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

// drawCellEditor paints the inline editor over one cell. raw is the cell's
// current value, used only to decide whether to show the NULL hint while the
// editor is still empty.
//
// The editor is single-line and clipped exactly like a data label, so an edit
// cannot change the grid's geometry or push the row taller.
func (g *Grid) drawCellEditor(gtx layout.Context, mt *material.Theme, w, h int, raw []byte) {
	ed := material.Editor(mt, &g.editor, " ")
	ed.Font = theme.FaceMono
	ed.TextSize = theme.SizeMono
	// A NULL cell shows the word NULL rather than an empty box, so committing
	// an untouched editor is never ambiguous about what it would write.
	if g.editor.Len() == 0 && raw == nil {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: nullToken, face: theme.FaceMono, size: theme.SizeMono,
			color: theme.TextFaint, italic: true, w: w, h: h,
		})
	}
	vt := op.Offset(image.Pt(0, (h-gtx.Sp(theme.SizeMono))/2)).Push(gtx.Ops)
	ed.Layout(gtx)
	vt.Pop()
}

// DrainEditor consumes the editor's own events. It returns the committed text
// when Enter was pressed, so the shell can commit and advance.
func (g *Grid) DrainEditor(gtx layout.Context) (text string, submitted bool) {
	return g.drainEditor(gtx)
}

func (g *Grid) drainEditor(gtx layout.Context) (text string, submitted bool) {
	for {
		ev, ok := g.editor.Update(gtx)
		if !ok {
			break
		}
		if sub, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			text, submitted = sub.Text, true
		}
	}
	return text, submitted
}

// handleRowEvents routes clicks and double-clicks for rows visible this frame
// (P5-C3: mouse-first). A single click selects; a double-click opens the editor
// on the cell under the pointer, which is what every spreadsheet and DB tool
// does. Row detail moved to the toolbar's Info button and the context menu,
// because double-click can only mean one thing.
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
			// A right-click inside a row is handled by the row tag only to select
			// it; the menu's cell resolution needs viewport-relative coordinates,
			// which this tag's local space does not provide. handleBodyEvents
			// covers the geometry.
			if e.Buttons.Contain(pointer.ButtonSecondary) {
				if p.OnSelect != nil {
					p.OnSelect(i)
				}
				continue
			}
			if !e.Buttons.Contain(pointer.ButtonPrimary) {
				continue
			}
			if p.OnSelect != nil {
				p.OnSelect(i)
			}
			if now.Sub(g.lastPress) <= doubleClickWindow && g.lastPressRow == i {
				g.PendingEdit = GridTarget{
					Row: i,
					Col: g.colAt(int(e.Position.X)),
					// A double-click replaces the cell, the way a spreadsheet
					// does; the alternative (prefill) needs F2 or a click into
					// the editor to reach.
					Replace: true,
				}
				g.lastPress = time.Time{}
			} else {
				g.lastPress = now
				g.lastPressRow = i
			}
		}
	}
}

// CellAt maps a point in the row viewport's own coordinates to a cell. That is
// the space a right-click is delivered in, since bodyTag is registered over the
// viewport. Returns ok=false for a point past the last row.
//
// Pure and tested, because getting it wrong means a delete aimed at the wrong
// row.
func (g *Grid) CellAt(p image.Point) (GridTarget, bool) {
	if len(g.widthsD) == 0 {
		return GridTarget{}, false
	}
	rowH := g.metric.Dp(theme.GridRowH)
	if rowH <= 0 || p.Y < 0 {
		return GridTarget{}, false
	}
	row := p.Y / rowH
	// Past the last loaded row: the click landed on empty space below the data.
	if row >= g.lastRowCount {
		return GridTarget{}, false
	}
	col := g.colAt(p.X)
	if col < 0 {
		return GridTarget{}, false
	}
	return GridTarget{Row: row, Col: col, At: p}, true
}

// handleBodyEvents resolves a right-click anywhere in the row viewport to the
// cell under the pointer (P5-C3). A right-click on empty space below the data
// opens nothing, which is why a cell must resolve first.
func (g *Grid) handleBodyEvents(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &g.bodyTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		e, isPointer := ev.(pointer.Event)
		if !isPointer || e.Kind != pointer.Press {
			continue
		}
		if !e.Buttons.Contain(pointer.ButtonSecondary) {
			continue
		}
		t, resolved := g.CellAt(image.Pt(int(e.Position.X), int(e.Position.Y)))
		if !resolved {
			continue
		}
		g.PendingMenu = t
	}
}

// colAt maps a row-local x offset to a column index, or -1 past the last column.
func (g *Grid) colAt(x int) int {
	if len(g.widthsD) == 0 {
		return -1
	}
	acc := 0
	for i, w := range g.widthsD {
		px := g.metric.Dp(w)
		if x < acc+px {
			return i
		}
		acc += px
	}
	return len(g.widthsD) - 1
}
