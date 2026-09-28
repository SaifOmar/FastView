package app

import (
	"image"
	"image/color"
	"testing"

	"fastview/internal/db"
	"fastview/internal/ui/theme"
	"gioui.org/io/key"
)

// TestProbeGeometryIsCurrent verifies the coordinate helpers against a real
// render. It is the guard that stops the click tests from silently aiming at the
// wrong thing after a layout change: if this fails, the constants above are
// stale and the E2E results are not trustworthy.
func TestProbeGeometryIsCurrent(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	sn := p.snap()
	if len(sn.Rows) < 4 {
		t.Fatalf("the fake table produced %d rows, want at least 4 for a geometry check", len(sn.Rows))
	}

	// Each data row must select when clicked at its computed centre, and the
	// rows must come back in order.
	for n := 0; n < 4; n++ {
		p.clickAt(gridColX(1), gridRowY(n))
		if got := p.snap().SelRow; got != n {
			t.Fatalf("clicking at y=%d selected row %d, want %d — the geometry constants are stale", gridRowY(n), got, n)
		}
	}

	// Each column must set the cell cursor when clicked.
	for c := 0; c < 4; c++ {
		p.clickAt(gridColX(c), gridRowY(0))
		if got := p.app.cellCol; got != c {
			t.Errorf("clicking at x=%d set cellCol=%d, want %d — the geometry constants are stale", gridColX(c), got, c)
		}
	}
}

// TestClickingAGroupRowCollapsesItsChildren covers the sidebar's group rows by
// name, since a group row and a table row are told apart only by what a click
// does to the tree. It also pins the important half of that: a collapsed group
// must stop hit-testing its children, not merely draw a closed chevron.
func TestClickingAGroupRowCollapsesItsChildren(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)

	// Where "users" sits while the group is expanded. Captured before the
	// collapse, because the point of the collapse is that the row is gone.
	usersY := p.sidebarRowY("users")

	p.clickSidebarRow("Tables")
	if !p.app.sidebar.IsCollapsed("Tables") {
		t.Fatal("clicking the Tables group did not collapse it")
	}
	// Collapsed must actually hide the children. The y that used to be "users"
	// now lands on whatever took its place, so the old row must not respond.
	p.hoverAt(120, usersY)
	if got := p.app.sidebar.HoverKey(); got == "users" {
		t.Error("a collapsed group still hit-tests its children")
	}

	// Clicking the group again puts its children back.
	p.clickSidebarRow("Tables")
	if p.app.sidebar.IsCollapsed("Tables") {
		t.Error("clicking the collapsed group did not expand it again")
	}
	if got := p.sidebarRowY("users"); got != usersY {
		t.Errorf("the users row came back at y=%d, want %d — re-expanding moved the rows", got, usersY)
	}
}

// TestClickingASidebarTableLoadsItsRows is the sidebar's core job.
func TestClickingASidebarTableLoadsItsRows(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	if got := p.snap().SelKey; got != "users" {
		t.Fatalf("setup: the probe starts on %q, want users", got)
	}

	p.clickSidebarRow("orders")
	p.pump("the orders table to load", func() bool { return p.snap().SelKey == "orders" }, 200)
	p.pump("the orders rows", func() bool { return len(p.snap().Rows) > 0 }, 400)

	sn := p.snap()
	if sn.SelKey != "orders" {
		t.Fatalf("clicking the orders table left the selection on %q", sn.SelKey)
	}
	if len(sn.Rows) == 0 {
		t.Error("selecting orders produced no rows")
	}
	// A new table must reset the cursor, or the field shows a cell that does not
	// exist in the new table.
	if sn.SelRow != -1 {
		t.Errorf("SelRow = %d after switching tables, want -1 (no row picked yet)", sn.SelRow)
	}
}

// --- read-side surfaces ---------------------------------------------------

// TestClickSelectsRowAndLoadsTheField is the headline mouse test. One click
// must move the row selection, move the cell cursor, and load that cell into the
// editor field. They are wired separately, so a partial pass is exactly the class
// of bug this suite exists to catch — and "I cannot edit" was exactly that.
func TestClickSelectsRowAndLoadsTheField(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	sn := p.snap()
	if sn.SelRow != -1 {
		t.Fatalf("a row was already selected (%d)", sn.SelRow)
	}

	p.clickAt(gridColX(2), gridRowY(1))

	sn = p.snap()
	if sn.SelRow != 1 {
		t.Fatalf("SelRow = %d, want 1", sn.SelRow)
	}
	if p.app.cellCol != 2 {
		t.Errorf("cellCol = %d, want 2", p.app.cellCol)
	}
	want := string(sn.Rows[1][2])
	if got := p.app.editorBar.Value(); got != want {
		t.Errorf("the field shows %q, want the clicked cell's value %q", got, want)
	}
}

// TestColumnHighlightFollowsTheCellCursor checks the visual feedback the user
// asked for: the selected column is tinted down its whole height, so the pixel
// far from the cursor but in the same column must differ from a column that is
// not selected.
func TestColumnHighlightFollowsTheCellCursor(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)

	// Pick column 1 and read two pixels down the column, in different rows.
	p.clickAt(gridColX(1), gridRowY(0))
	selectedCol := p.at(gridColX(1), gridRowY(3))
	otherCol := p.at(gridColX(3), gridRowY(3))
	if selectedCol == otherCol {
		t.Error("the selected column renders identically to an unselected one — the column highlight is missing")
	}

	// Move the cursor to the other column and require the tint to move with it.
	p.clickAt(gridColX(3), gridRowY(0))
	if nowCol := p.at(gridColX(3), gridRowY(3)); nowCol == otherCol {
		t.Error("moving the cell cursor did not move the column highlight")
	}
}

// TestSortByHeaderClick checks the sort affordance still works by mouse.
func TestSortByHeaderClick(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	if p.snap().SortDir != db.SortNone {
		t.Fatalf("the table starts sorted (dir=%v), want unsorted", p.snap().SortDir)
	}
	// The header sits directly above the first data row.
	p.clickAt(gridColX(1), headerRowY())
	p.frame() // the header click sets state; one more frame for the reload
	if p.snap().SortCol == "" {
		t.Error("clicking a column header did not set a sort column")
	}
	p.pump("the sorted rows", func() bool { return !p.snap().Loading }, 200)
	if p.snap().SortDir == db.SortNone {
		t.Error("sorting set a column but left the direction unsorted")
	}
}

// TestKeyboardMovesSelection covers the keyboard map on the grid zone.
func TestKeyboardMovesSelection(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(2))
	if p.snap().SelRow != 2 {
		t.Fatalf("setup failed: SelRow = %d, want 2", p.snap().SelRow)
	}
	// The click focused the field, so the grid only sees keys once it is released.
	p.releaseFieldToGrid()
	p.keyPress(key.NameDownArrow, 0)
	if got := p.snap().SelRow; got != 3 {
		t.Errorf("Down moved SelRow to %d, want 3", got)
	}
	p.keyPress(key.NameUpArrow, 0)
	if got := p.snap().SelRow; got != 2 {
		t.Errorf("Up moved SelRow to %d, want 2", got)
	}
	p.keyPress(key.NameRightArrow, 0)
	if p.app.cellCol != 1 {
		t.Errorf("Right moved cellCol to %d, want 1", p.app.cellCol)
	}
	p.keyPress(key.NameHome, 0)
	if got := p.snap().SelRow; got != 0 {
		t.Errorf("Home moved SelRow to %d, want 0", got)
	}
	p.keyPress(key.NameEnd, 0)
	if got := p.snap().SelRow; got != len(p.snap().Rows)-1 {
		t.Errorf("End moved SelRow to %d, want the last row %d", got, len(p.snap().Rows)-1)
	}
}

// TestRowInfoTogglesTheDetailPane covers the replacement for double-click-to-row-detail.
func TestRowInfoTogglesTheDetailPane(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	if p.snap().ShowDetail {
		t.Fatal("the detail pane is already open")
	}
	// Enter in the focused field saves, so the field has to be released first for
	// Enter to reach the grid and open the inspector.
	p.releaseFieldToGrid()
	p.keyPress(key.NameReturn, 0)
	if !p.snap().ShowDetail {
		t.Error("Enter did not open the row detail pane")
	}
	p.keyPress(key.NameReturn, 0)
	if p.snap().ShowDetail {
		t.Error("Enter again did not close the row detail pane")
	}
}

// TestGridIsPainted guards against the whole grid silently disappearing — a
// regression that a state assertion would not notice.
func TestGridIsPainted(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	// The grid body must contain text and rules, not a flat fill.
	region := image.Rect(probeSidebarW, probeGridBodyTop, probeW, probeGridBodyTop+200)
	if n := p.litCount(region); n < 200 {
		t.Errorf("the grid body has only %d non-background pixels in its first 200 rows; the grid looks unpainted", n)
	}
	// And the editor bar strip at the foot must be painted too.
	bar := image.Rect(probeSidebarW, probeH-50, probeW, probeH-10)
	if p.litCount(bar) == 0 {
		t.Error("the editor bar strip is a flat fill — the footer editor is not drawn")
	}
}

// TestConnectScreenIsTheFirstThing is a smoke test for the pre-connection view.
func TestConnectScreenIsTheFirstThing(t *testing.T) {
	p := newProbe(t, probeW, probeH)
	p.warm()
	if p.snap().Connected {
		t.Error("a fresh probe is already connected")
	}
	bg := theme.Bg
	p.assertPixel(4, 4, color.RGBA{R: bg.R, G: bg.G, B: bg.B, A: bg.A}, "connect screen background")
	if p.litCount(p.img.Bounds()) == 0 {
		t.Error("the connect screen rendered as a single flat colour")
	}
}

// TestDraggingAHeaderEdgeResizesTheColumn is the third affordance that the dead
// header input took down with it. Dragging a column edge is the only way to
// widen a column, so if the grips do not respond the table is stuck at its
// defaults.
func TestDraggingAHeaderEdgeResizesTheColumn(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)

	// The grip sits on the right edge of column 1, within the 6px hit area.
	edgeX := gridColX(1) + 60 - 1 // gridColX(1) is the centre, so +60 is the edge
	before := p.app.grid.ColWidth(1)
	if before == 0 {
		t.Fatal("column 1 reports a zero width")
	}

	p.hoverAt(edgeX, headerRowY())
	if p.app.grid.HoverGrip() != 1 {
		t.Fatalf("hovering column 1's edge gives HoverGrip=%d, want 1 — the grip hit area is wrong", p.app.grid.HoverGrip())
	}

	p.dragFromTo(edgeX, headerRowY(), edgeX+80, headerRowY())
	after := p.app.grid.ColWidth(1)
	if after <= before {
		t.Errorf("dragging the edge right left column 1 at %v, was %v — the resize did not take", after, before)
	}

	// The grid must stay internally consistent: the row hit-test has to agree
	// with the new widths, or clicks would land in the wrong column.
	p.clickAt(gridColX(1), gridRowY(0))
	if p.app.cellCol != 1 {
		t.Errorf("after resizing, clicking column 1's centre gave cellCol=%d, want 1", p.app.cellCol)
	}
}

// TestHeaderHoverTintFollowsThePointer pins the other affordance the dead header
// input took down: moving across the header must tint the column under the
// pointer, because that tint is what tells the user the header is clickable.
func TestHeaderHoverTintFollowsThePointer(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)

	for _, c := range []int{0, 2, 4} {
		p.hoverAt(gridColX(c), headerRowY())
		if got := p.app.grid.HoverCol(); got != c {
			t.Errorf("hovering header column %d gave HoverCol=%d", c, got)
		}
	}
	// Moving down into the rows must clear it, or a stale column stays tinted.
	p.hoverAt(gridColX(2), gridRowY(0))
	if got := p.app.grid.HoverCol(); got != -1 {
		t.Errorf("hovering a row left HoverCol=%d, want -1 — the header tint is stale", got)
	}
}

// TestRightClickACellOpensTheRowMenu covers the context menu's only entry point.
// Its resolution code moved from the row viewport's own input target to the
// grid's content target, so the header offset has to come off before the cell is
// resolved — a click one row too low, or off by a column, is exactly the kind of
// error that makes Delete hit the wrong row.
func TestRightClickACellOpensTheRowMenu(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	if p.app.menu.IsOpen() {
		t.Fatal("a menu is already open before any click")
	}

	p.rightClickAt(gridColX(2), gridRowY(1))

	if !p.app.menu.IsOpen() {
		t.Fatal("right-clicking a cell did not open the row menu")
	}
	// The menu must target the cell that was clicked, and the right-click must
	// have moved the selection there so the actions apply to what was aimed at.
	if p.snap().SelRow != 1 {
		t.Errorf("SelRow = %d after right-clicking row 1, want 1", p.snap().SelRow)
	}
	if p.app.cellCol != 2 {
		t.Errorf("cellCol = %d after right-clicking column 2, want 2", p.app.cellCol)
	}

	// Clicking elsewhere must dismiss it, or the menu is a trap.
	p.clickAt(gridColX(0), headerRowY())
	if p.app.menu.IsOpen() {
		t.Error("clicking away did not dismiss the row menu")
	}
}

// TestRightClickEmptySpaceOpensNothing is the guard on the same resolution: a
// right-click past the last row must not open a menu aimed at a row that is not
// there, which is how a delete lands on the wrong record.
func TestRightClickEmptySpaceOpensNothing(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	rows := len(p.snap().Rows)

	// Well below the last row, inside the viewport.
	p.rightClickAt(gridColX(1), probeGridBodyTop+(rows+5)*28+10)

	if p.app.menu.IsOpen() {
		t.Errorf("right-clicking below the last row opened a menu aimed at nothing")
	}
}

// TestErrorPanelRetryReloads covers the error panel's only way out. The button
// called Update after Layout, and widget.Clickable.Layout drains the click
// itself, so Retry never fired: the app could show a load failure with no way to
// recover but opening a different table. It is the one place this package's
// documented Update-then-Layout rule was not followed.
func TestErrorPanelRetryReloads(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.pump("rows", func() bool { return len(p.snap().Rows) > 0 }, 400)

	// Force the panel up the way a real adapter failure would.
	p.app.state.SetLoadError(p.app.state.Gen(), "synthetic failure")
	p.warm()
	if p.snap().LoadErr == "" {
		t.Fatal("the load error did not take, so the panel was never shown")
	}
	// The panel replaces the grid, so the grid's rows must be gone from the
	// screen — otherwise this test would pass against the ordinary grid.
	if p.litCount(image.Rect(probeSidebarW, probeGridBodyTop, probeW, probeGridBodyTop+120)) > 400 {
		t.Error("the grid is still painted behind the error panel")
	}

	p.clickErrorRetry()
	p.pump("the retry to clear the error", func() bool { return p.snap().LoadErr == "" }, 200)

	if got := p.snap().LoadErr; got != "" {
		t.Errorf("Retry left the error %q on screen — the button did nothing", got)
	}
	p.pump("the rows to come back", func() bool { return len(p.snap().Rows) > 0 }, 400)
	if len(p.snap().Rows) == 0 {
		t.Error("Retry cleared the error but the table never reloaded")
	}
}
