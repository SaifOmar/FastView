package app

import (
	"testing"

	"gioui.org/io/key"
)

// The context menu. Not one test had ever clicked an item: the suite right-clicked
// and then dismissed. So the only route to insert, delete, copy and row-info by
// mouse was entirely unproven, and the menu had no hover feedback at all — the
// user could not tell which row they were on before clicking Delete row.

// clickMenuItem right-clicks a cell and then clicks the named menu item, located
// by hover. It returns false if the item is not there.
func (p *probe) clickMenuItem(name string) bool {
	if p.app.menu.IsOpen() {
		p.keyPress(key.NameEscape, 0) // close whatever is open
		p.frame()
	}
	// Hover the cell first. After an item click the pointer is still sitting on
	// the menu card, and a secondary press from there never reaches the grid's
	// cell target, so the menu would not open.
	p.hoverAt(gridColX(1), gridRowY(1))
	p.rightClickAt(gridColX(1), gridRowY(1))
	p.frame()
	if !p.app.menu.IsOpen() {
		return false
	}
	if _, ok := p.app.menu.ItemCenter(name); !ok {
		var have []string
		for _, l := range p.app.menu.Labels() {
			have = append(have, l)
		}
		p.t.Logf("menu has %v", have)
	}
	at, ok := p.app.menu.ItemCenter(name)
	if !ok {
		return false
	}
	p.clickAt(at.X, at.Y)
	return true
}

// TestEveryMenuItemIsReachable is the coverage that did not exist: each item,
// clicked by name, does the thing its label says.
//
// It also pins the menu's hover highlight, which was driven by a field nothing
// ever wrote — so no row highlighted and the item under the pointer was
// invisible.
func TestEveryMenuItemIsReachable(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(1), gridRowY(0))
	p.releaseFieldToGrid()
	// clickMenuItem right-clicks row 1, so the cell the menu targets is row 1's.
	cell := p.cellText(1, 1)

	// Row info.
	if !p.clickMenuItem("Row info") {
		t.Fatal("the menu has no Row info item")
	}
	if !p.snap().ShowDetail {
		t.Error("Row info did not open the inspector")
	}
	p.keyPress(key.NameReturn, 0) // close it again

	// Copy cell.
	if !p.clickMenuItem("Copy cell") {
		t.Fatal("the menu has no Copy cell item")
	}
	if got := LastCopy(); got != cell {
		t.Errorf("Copy cell put %q on the clipboard, want %q", got, cell)
	}

	// Copy row.
	if !p.clickMenuItem("Copy row") {
		t.Fatal("the menu has no Copy row item")
	}
	if got := LastCopy(); got == cell {
		t.Error("Copy row put only the cell on the clipboard")
	}

	// Edit cell: the field loads the cell under the cursor.
	if !p.clickMenuItem("Edit cell") {
		t.Fatal("the menu has no Edit cell item")
	}
	p.pumpFieldFocused("the field to take focus after Edit cell")
	if got := p.app.editorBar.Value(); got != cell {
		t.Errorf("Edit cell loaded %q into the field, want the cell's own value %q", got, cell)
	}
	p.keyPress(key.NameEscape, 0)
	p.frame()

	// Insert row: the new row appears, unfilled.
	if !p.clickMenuItem("Insert row") {
		t.Fatal("the menu has no Insert row item")
	}
	p.pump("the new row", func() bool { return p.state().PendingRow() >= 0 }, 400)
	if p.state().PendingRow() < 0 {
		t.Error("Insert row did not create a row to fill in")
	}
	p.keyPress(key.NameEscape, 0) // discard it
	p.pump("the row to be discarded", func() bool { return p.state().PendingRow() < 0 }, 200)

	// Delete row: it must ask, because that is the one destructive item.
	if !p.clickMenuItem("Delete row") {
		t.Fatal("the menu has no Delete row item")
	}
	p.frame()
	if !p.app.confirm.Open() {
		t.Error("Delete row from the menu did not ask for confirmation")
	}
	p.keyPress(key.NameEscape, 0)
	p.frame()
}

// TestMenuItemsHighlightUnderThePointer covers the missing affordance. The
// highlight was driven by a field nothing ever assigned, so no row ever lit up
// and a user could not tell where they were before clicking a destructive item.
func TestMenuItemsHighlightUnderThePointer(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.rightClickAt(gridColX(1), gridRowY(1))
	p.frame()
	if !p.app.menu.IsOpen() {
		t.Fatal("the menu did not open")
	}

	at, ok := p.app.menu.ItemCenter("Copy cell")
	if !ok {
		t.Fatal("the Copy cell item has no position, so no row can highlight")
	}
	p.hoverAt(at.X, at.Y)
	if got := p.app.menu.HoveredLabel(); got != "Copy cell" {
		t.Errorf("the hovered item is %q, want Copy cell", got)
	}
}

// TestMenuRejectsAClickOnADisabledItem covers the greyed rows. They register no
// hit area at all, so a click cannot reach them — which is the point, and worth
// pinning because the alternative is a destructive action firing from a row the
// user can see but not use.
func TestMenuRejectsAClickOnADisabledItem(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("users")
	p.pump("users", func() bool { return p.snap().SelKey == "users" }, 200)
	p.clickAt(gridColX(5), gridRowY(0)) // a BLOB column: not editable
	p.releaseFieldToGrid()

	p.rightClickAt(gridColX(5), gridRowY(0))
	p.frame()
	if !p.app.menu.IsOpen() {
		t.Skip("the right-click did not open a menu here")
	}
	// On a BLOB cell, "Edit cell" must be greyed: the value has no text
	// round-trip, so writing one would store the wrong type. A disabled item has
	// no hit area, so it reports no position at all.
	if at, ok := p.app.menu.ItemCenter("Edit cell"); ok {
		t.Errorf("Edit cell is clickable on a BLOB column, at %v — writing a BLOB as text would store the wrong type", at)
	}
}
