// Keyboard map per .docs/ui.md §7 (amended 2026-09-27). This file holds the
// pure decision logic only — zone order and cursor arithmetic — so it can be
// table-tested without a Gio layout context. The event plumbing lives in
// shell.go.
package app

// focusZone is the Tab-cycle ring position (ui.md §7). Order is the cycle
// order: toolbar → sidebar → grid → filter → toolbar.
type focusZone uint8

const (
	zoneToolbar focusZone = iota
	zoneSidebar
	zoneGrid
	zoneFilter
	zoneCount
)

// String names the zone for statusbar hints and test failures.
func (z focusZone) String() string {
	switch z {
	case zoneToolbar:
		return "toolbar"
	case zoneSidebar:
		return "sidebar"
	case zoneGrid:
		return "grid"
	case zoneFilter:
		return "filter"
	}
	return "?"
}

// nextZone advances the Tab cycle, wrapping at both ends. back selects
// Shift+Tab. A zero-value zone is the toolbar, so the cycle has a defined
// starting point.
func nextZone(cur focusZone, back bool) focusZone {
	delta := 1
	if back {
		delta = -1
	}
	// The cast keeps the wrap arithmetic in int; % of a negative left operand
	// is negative in Go, so add zoneCount before reducing.
	n := (int(cur) + delta + int(zoneCount)) % int(zoneCount)
	return focusZone(n)
}

// clampRow moves a row cursor by delta, clamped to [0, count). An empty or
// single-row result set leaves the cursor at -1 (no selection) rather than
// pointing at a row that does not exist. Holding the arrow key at either end
// parks on the first/last row instead of wrapping — wrapping in a data grid
// loses the reader's place.
func clampRow(cur, delta, count int) int {
	if count <= 0 {
		return -1
	}
	next := cur + delta
	if next < 0 {
		next = 0
	}
	if next > count-1 {
		next = count - 1
	}
	return next
}

// clampCol moves the cell cursor by delta, clamped to [0, ncols). A negative
// ncols means "no columns" and yields -1.
func clampCol(cur, delta, ncols int) int {
	if ncols <= 0 {
		return -1
	}
	next := cur + delta
	if next < 0 {
		next = 0
	}
	if next > ncols-1 {
		next = ncols - 1
	}
	return next
}
