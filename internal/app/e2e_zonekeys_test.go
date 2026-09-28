package app

import (
	"testing"

	"gioui.org/io/key"
)

// The keyboard map's zone-scoped bindings. handleKeys was untested as a whole —
// only the pure nextZone helper was table-tested, which cannot catch a binding
// that never fires, fires in the wrong zone, or fires twice. Tab and Ctrl+C were
// both broken in exactly that blind spot.

// TestTabReachesEveryZone is the Tab ring's contract: a full cycle returns to
// where it started, visiting every zone once. It is also the regression for a Tab
// that matched two filters and so advanced and immediately came back.
func TestTabReachesEveryZone(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(1), gridRowY(0))
	p.releaseFieldToGrid()
	start := p.app.zone

	// There are four zones, so three presses visit the other three and the fourth
	// returns to the start. Starting at grid: filter, toolbar, sidebar, grid.
	seen := map[focusZone]bool{start: true}
	for i := 0; i < 3; i++ {
		p.keyPress(key.NameTab, 0)
		z := p.app.zone
		if seen[z] {
			t.Fatalf("Tab revisited %v after %d presses — the ring is not visiting every zone", z, i+1)
		}
		seen[z] = true
	}
	if len(seen) != 4 {
		t.Errorf("the ring visited %d zones over 3 presses, want all 4: %v", len(seen), seen)
	}
	// One more press completes the cycle.
	p.keyPress(key.NameTab, 0)
	if p.app.zone != start {
		t.Errorf("after a full cycle the zone is %v, want the original %v", p.app.zone, start)
	}
}

// TestSidebarKeysMoveAndLoad covers the only keyboard route to a table: without
// a pointer, Tab to the sidebar and Enter.
func TestSidebarKeysMoveAndLoad(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	// Reach the sidebar with the keyboard rather than a click, so the test is
	// about the keyboard route.
	for p.app.zone != zoneSidebar {
		p.keyPress(key.NameTab, 0)
	}
	// The fixture already points at a table, so the keyboard route is: reach the
	// sidebar and press Enter on the row under the cursor.
	key0 := p.app.sidebarKey
	if key0 == "" {
		t.Fatal("the sidebar cursor is not on a row")
	}
	// Move to a different row first, so Enter has somewhere to go.
	p.keyPress(key.NameDownArrow, 0)
	if p.app.sidebarKey == key0 {
		p.keyPress(key.NameDownArrow, 0)
	}
	key0 = p.app.sidebarKey
	p.keyPress(key.NameReturn, 0)
	p.pump("the table to load", func() bool { return p.snap().SelKey == key0 }, 400)

	if p.snap().SelKey != key0 {
		t.Errorf("Enter left the table selection on %q while the cursor is on %q", p.snap().SelKey, key0)
	}
	if p.snap().SelKey == "" {
		t.Error("the keyboard never selected a table")
	}
}

// TestToolbarKeysMoveOverEnabledButtons covers the toolbar cursor skipping
// greyed buttons. A cursor that lands on a disabled button makes Enter fire
// something that only reports why it cannot work, which reads as broken.
func TestToolbarKeysMoveOverEnabledButtons(t *testing.T) {
	p := newProbe(t, probeW, probeH)
	p.connectNoSelection() // nothing selected, so most buttons are greyed
	for p.app.zone != zoneToolbar {
		p.keyPress(key.NameTab, 0)
	}
	// Walk the whole toolbar and make sure the cursor never sits on a button that
	// cannot be pressed.
	for i := 0; i < 8; i++ {
		enabled := p.app.toolbarEnabled()
		idx := p.app.toolbarIdx
		if idx < 0 || idx >= len(enabled) {
			t.Fatalf("the toolbar cursor is at %d, outside the %d buttons", idx, len(enabled))
		}
		if !enabled[idx] {
			t.Errorf("the toolbar cursor is resting on a disabled button (%d)", idx)
		}
		p.keyPress(key.NameRightArrow, 0)
	}
}

// TestPagingKeysScrollTheGrid covers PageUp and PageDown, which scale by the row
// count measured during the *previous* frame's layout.
func TestPagingKeysScrollTheGrid(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.pump("rows", func() bool { return len(p.snap().Rows) > 0 }, 400)
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	if p.snap().SelRow != 0 {
		t.Fatalf("setup: SelRow = %d, want 0", p.snap().SelRow)
	}

	p.keyPress(key.NamePageDown, 0)
	down := p.snap().SelRow
	if down == 0 {
		t.Error("PageDown did not move the selection")
	}
	p.keyPress(key.NamePageUp, 0)
	if got := p.snap().SelRow; got != 0 {
		t.Errorf("PageUp left the selection at %d, want 0 — the two did not undo each other", got)
	}
	// And the view must not run past the loaded rows.
	p.keyPress(key.NamePageDown, 0)
	p.keyPress(key.NamePageDown, 0)
	p.keyPress(key.NamePageDown, 0)
	if got, rows := p.snap().SelRow, len(p.snap().Rows); got >= rows {
		t.Errorf("paging left the selection at %d, past the last of %d rows", got, rows)
	}
}
