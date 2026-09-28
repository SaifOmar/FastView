// Sidebar schema tree per .docs/ui.md §4.2: collapsible Tables/Views/Indexes
// groups with state memory, lazy children via OnExpand, item select callback.
package ui

import (
	"fmt"
	"image"
	"strconv"
	"time"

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

// SidebarProps wires the sidebar to app state (C consumes; A integrates).
// Focused added 2026-09-27 for the P4-C1 keyboard cursor (plans.md §6).
type SidebarProps struct {
	Nodes       []db.Node // catalog entries, any order — grouping is internal
	Selected    string    // "schema.name" key of the selected node, "" = none
	Focused     string    // row key under the keyboard cursor, "" = none
	LoadingNode string    // node whose children are loading → spinner char
	OnSelect    func(node db.Node)
	OnExpand    func(node db.Node) []db.Column // lazy children when Columns empty
}

type rowKind uint8

const (
	rowGroup rowKind = iota
	rowItem
	rowChild
)

// sidebarRow is one flattened line of the tree for a frame.
type sidebarRow struct {
	key       string // stable identity: group label / "schema.name" / item#childIdx
	kind      rowKind
	depth     int
	label     string
	dim       string // schema prefix rendered TextDim, if any
	right     string // EstRows hint, right-aligned faint
	node      db.Node
	child     string // child type label when kind == rowChild
	spinner   bool   // show loading spinner instead of chevron
	collapsed bool   // for rowGroup: whether the group is collapsed
}

var groupOrder = []struct {
	label string
	kind  db.NodeKind
}{
	{"Tables", db.KindTable},
	{"Views", db.KindView},
	{"Indexes", db.KindIndex},
}

func nodeKey(n db.Node) string {
	if n.Schema == "" {
		return n.Name
	}
	return n.Schema + "." + n.Name
}

// flatten computes the visible rows from catalog nodes + collapse/expand state.
func (s *Sidebar) flatten(p SidebarProps) []sidebarRow {
	var rows []sidebarRow
	for _, g := range groupOrder {
		var items []db.Node
		for _, n := range p.Nodes {
			if n.Kind == g.kind {
				items = append(items, n)
			}
		}
		rows = append(rows, sidebarRow{
			key: g.label, kind: rowGroup, depth: 0,
			label: g.label, collapsed: s.collapsedGroups[g.label],
		})
		if s.collapsedGroups[g.label] {
			continue
		}
		for _, n := range items {
			key := nodeKey(n)
			row := sidebarRow{
				key: key, kind: rowItem, depth: 1,
				label: n.Name,
				node:  n,
			}
			if n.Schema != "" {
				row.dim = n.Schema + "." // dimmed prefix per ui.md §4.2
			}
			if n.EstRows > 0 {
				row.right = formatEstRows(n.EstRows)
			}
			row.spinner = p.LoadingNode == key
			rows = append(rows, row)

			if !s.expandedNodes[key] {
				continue
			}
			cols := n.Columns
			if len(cols) == 0 && p.OnExpand != nil {
				cols = p.OnExpand(n)
			}
			for ci, c := range cols {
				label := c.Name
				typ := c.DBType
				if c.IsPK {
					label += " ·PK"
				}
				rows = append(rows, sidebarRow{
					key: key + "#" + strconv.Itoa(ci), kind: rowChild, depth: 2,
					label: label, child: typ, node: n,
				})
			}
		}
	}
	return rows
}

// chevronSize is the pixel size of the drawn chevron triangles.
const chevronSize = 8

// formatEstRows renders a compact row estimate ("1k", "1.2k", "3.4M").
func formatEstRows(n int64) string {
	switch {
	case n >= 1_000_000:
		v := float64(n) / 1_000_000
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10) + "M"
		}
		return fmt.Sprintf("%.1fM", v)
	case n >= 1000:
		v := float64(n) / 1000
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10) + "k"
		}
		return fmt.Sprintf("%.1fk", v)
	default:
		return strconv.FormatInt(n, 10)
	}
}

// SpinnerChar picks a braille frame ~120ms apart; loading indicator only.
func SpinnerChar(now time.Time) string {
	const frames = "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	return string(frames[(now.UnixMilli()/120)%int64(len(frames))])
}

// Sidebar holds the tree's persistent widget/session state.
type Sidebar struct {
	list            layout.List
	collapsedGroups map[string]bool
	expandedNodes   map[string]bool
	hoverKey        string
}

func NewSidebar() *Sidebar {
	return &Sidebar{
		list:            layout.List{Axis: layout.Vertical},
		collapsedGroups: map[string]bool{},
		expandedNodes:   map[string]bool{},
	}
}

// ToggleGroup flips a group's collapse state (exported for keyboard map later).
func (s *Sidebar) ToggleGroup(label string) {
	s.collapsedGroups[label] = !s.collapsedGroups[label]
}

// ExpandNode sets/clears a node's children visibility.
func (s *Sidebar) ExpandNode(key string, expand bool) {
	s.expandedNodes[key] = expand
}

// CursorStep returns the key delta rows away from key in the current flattened
// order, or "" when the move runs off either end. The app owns the cursor (it
// owns SelRow too); the tree owns the ordering, so the two halves meet here.
func (s *Sidebar) CursorStep(p SidebarProps, key string, delta int) string {
	rows := s.flatten(p)
	idx, ok := s.rowIndex(rows, key)
	if !ok {
		return ""
	}
	next := idx + delta
	if next < 0 || next >= len(rows) {
		return ""
	}
	return rows[next].key
}

// CursorEdge returns the first or last row key of the flattened tree, seeding
// from an empty key. Used by Home/End, which must land exactly on the end row
// rather than guessing a delta large enough to overshoot it.
func (s *Sidebar) CursorEdge(p SidebarProps, last bool) string {
	rows := s.flatten(p)
	if len(rows) == 0 {
		return ""
	}
	if last {
		return rows[len(rows)-1].key
	}
	return rows[0].key
}

// rowIndex locates a key in the flattened rows. An empty key is not in the
// tree, so it reports false rather than pretending to be row zero.
func (s *Sidebar) rowIndex(rows []sidebarRow, key string) (int, bool) {
	if key == "" {
		return 0, false
	}
	for i, r := range rows {
		if r.key == key {
			return i, true
		}
	}
	return 0, false
}

// CursorActivate reports the node under key when it is a table or view, so the
// shell can load it exactly as a click would (ui.md §4.2). Groups and column
// children are not activatable.
func (s *Sidebar) CursorActivate(p SidebarProps, key string) (db.Node, bool) {
	for _, r := range s.flatten(p) {
		if r.key != key {
			continue
		}
		if r.kind != rowItem {
			return db.Node{}, false
		}
		return r.node, true
	}
	return db.Node{}, false
}

// CursorToggle collapses/expands the group under key, or shows/hides the
// column children of the node under it — the keyboard equivalent of a click.
func (s *Sidebar) CursorToggle(p SidebarProps, key string) {
	for _, r := range s.flatten(p) {
		if r.key != key {
			continue
		}
		switch r.kind {
		case rowGroup:
			s.ToggleGroup(r.key)
		case rowItem:
			s.expandedNodes[r.key] = !s.expandedNodes[r.key]
		}
		return
	}
}

func (s *Sidebar) Layout(gtx layout.Context, mt *material.Theme, p SidebarProps) layout.Dimensions {
	rows := s.flatten(p)

	var seen []string
	dims := s.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		r := rows[i]
		seen = append(seen, r.key)
		return s.drawRow(gtx, mt, p, r, gtx.Now)
	})
	s.handleEvents(gtx, p, rows, seen)
	return dims
}

func (s *Sidebar) drawRow(gtx layout.Context, mt *material.Theme, p SidebarProps, r sidebarRow, now time.Time) layout.Dimensions {
	h := gtx.Dp(theme.SidebarItemH)
	rowW := gtx.Constraints.Max.X
	gtx.Constraints = layout.Exact(image.Pt(rowW, h))

	stack := clip.Rect{Max: image.Pt(rowW, h)}.Push(gtx.Ops)

	selected := r.kind == rowItem && r.key == p.Selected
	bg := colorTransparent
	if selected || s.hoverKey == r.key {
		bg = theme.SurfaceHi
	}
	paintRect(gtx, image.Pt(rowW, h), bg)
	if selected {
		paintRect(gtx, image.Pt(gtx.Dp(2), h), theme.Accent)
	}
	// Keyboard cursor ring (ui.md §2). Drawn over the selection bar so the
	// cursor is always identifiable, including on the selected row.
	if p.Focused != "" && r.key == p.Focused {
		fillRing(gtx, rowW, h, gtx.Dp(1), theme.Accent)
	}

	face := font.Font{}
	size := theme.SizeBody
	color := theme.Text
	if r.kind == rowGroup {
		face.Weight = font.SemiBold
		color = theme.TextDim
	} else if r.kind == rowChild {
		size = theme.SizeCaption
		color = theme.TextDim
	}

	txt := r.label
	if r.spinner {
		txt = SpinnerChar(now) + " " + r.label
	}

	// Right zone: EstRows hint (52px + 12px gap) when present, else the
	// plain 48px reserve.
	reserve := gtx.Dp(unit.Dp(48))
	if r.right != "" {
		reserve = gtx.Dp(unit.Dp(72))
	}
	avail := rowW - gtx.Dp(theme.Sp8)*r.depth - reserve
	if avail < gtx.Dp(theme.Sp24) {
		avail = gtx.Dp(theme.Sp24)
	}

	in := op.Offset(image.Pt(gtx.Dp(theme.Sp8)*r.depth, 0)).Push(gtx.Ops)

	// Draw programmatic chevron for group rows (Go fonts lack ▸/▾ glyphs).
	if r.kind == rowGroup {
		cy := h / 2
		cx := gtx.Dp(theme.Sp8) + chevronSize/2
		chevronCol := theme.TextFaint
		if s.hoverKey == r.key {
			chevronCol = theme.TextDim
		}
		drawChevron(gtx, cx, cy, chevronSize, r.collapsed, chevronCol)
		// Shift label right to make room for the chevron.
		chevronSpace := gtx.Dp(theme.Sp8) + chevronSize + gtx.Dp(theme.Sp4)
		in.Pop()
		in = op.Offset(image.Pt(gtx.Dp(theme.Sp8)*r.depth+chevronSpace, 0)).Push(gtx.Ops)
		avail -= chevronSpace
		if avail < gtx.Dp(theme.Sp24) {
			avail = gtx.Dp(theme.Sp24)
		}
	}

	if r.dim != "" {
		// Schema prefix takes its measured width (+4px gap), not a fixed
		// column, so names align right after it.
		dimOpts := labelOpts{
			txt: r.dim, face: face, size: size,
			color: theme.TextFaint, w: avail, h: h,
		}
		dw := measureLabel(gtx, mt, dimOpts) + gtx.Dp(theme.Sp4)
		if dw > avail-gtx.Dp(theme.Sp24) {
			dw = avail / 2
		}
		dimOpts.w = dw
		drawClippedLabel(gtx, mt, dimOpts)
		avail -= dw
	}
	drawClippedLabel(gtx, mt, labelOpts{
		txt: txt, face: face, size: size, color: color, w: avail, h: h,
	})
	in.Pop()

	// Right-aligned faint EstRows hint.
	if r.right != "" {
		hint := op.Offset(image.Pt(rowW-gtx.Dp(unit.Dp(60)), 0)).Push(gtx.Ops)
		drawClippedLabel(gtx, mt, labelOpts{
			txt: r.right, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextFaint, w: gtx.Dp(unit.Dp(52)), h: h,
		})
		hint.Pop()
	}

	event.Op(gtx.Ops, r.key)
	pointer.CursorPointer.Add(gtx.Ops)
	stack.Pop()

	return layout.Dimensions{Size: image.Pt(rowW, h)}
}

func (s *Sidebar) handleEvents(gtx layout.Context, p SidebarProps, rows []sidebarRow, seen []string) {
	byKey := make(map[string]sidebarRow, len(rows))
	for _, r := range rows {
		byKey[r.key] = r
	}
	for _, key := range seen {
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: key, Kinds: pointer.Press | pointer.Enter | pointer.Leave})
			if !ok {
				break
			}
			e, isPointer := ev.(pointer.Event)
			if !isPointer {
				continue
			}
			switch e.Kind {
			case pointer.Enter:
				s.hoverKey = key
			case pointer.Leave:
				if s.hoverKey == key {
					s.hoverKey = ""
				}
			case pointer.Press:
				r, known := byKey[key]
				if !known {
					continue
				}
				switch r.kind {
				case rowGroup:
					s.ToggleGroup(r.key)
				case rowItem:
					// Click toggles children AND selects the node (ui.md §4.2).
					s.expandedNodes[r.key] = !s.expandedNodes[r.key]
					if p.OnSelect != nil {
						p.OnSelect(r.node)
					}
				}
			}
		}
	}
}

// IsCollapsed reports whether a group is currently collapsed. Exported for the
// headless end-to-end tests, which need to assert that a click landed on the
// row they aimed at rather than inferring it from a selection that may not have
// moved for other reasons.
func (s *Sidebar) IsCollapsed(label string) bool { return s.collapsedGroups[label] }

// HoverKey reports which row the pointer is currently over, or "" when the
// pointer is elsewhere. Exported for the headless end-to-end tests: they need to
// locate a row *by name* to click it, because hardcoded pixel offsets go stale
// the moment a spacing token changes — and because clicking a table row toggles
// its children, which moves the rows below it, so a fixed y cannot be trusted
// even within one test. Hovering is side-effect free, so it is safe to scan with.
func (s *Sidebar) HoverKey() string { return s.hoverKey }
