package app

import (
	"image"
	"testing"

	"gioui.org/io/key"

	"fastview/internal/db"
)

// The state the shell keeps in step with the selection: which zone has the
// keyboard, what the filter box says, and what the status bar claims about timing.
// All three could disagree with what was on screen.

// TestClickingATablePutsTheKeyboardInTheSidebar covers a zone that was only ever
// set by clicking a cell. After clicking a table in the sidebar, arrow keys moved
// the *toolbar* cursor and Enter fired a toolbar button, because the zone was
// still the zero value. Every grid test had papered over it by clicking a cell
// first.
func TestClickingATablePutsTheKeyboardInTheSidebar(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("orders")
	p.pump("orders to load", func() bool { return p.snap().SelKey == "orders" }, 200)

	if p.app.zone != zoneSidebar {
		t.Fatalf("after clicking a table in the sidebar the focus zone is %v, want the sidebar — the arrow keys would drive the toolbar", p.app.zone)
	}
	// And the keys must actually do something sidebar-shaped: the selection moves
	// to the next table rather than the toolbar cursor.
	before := p.app.sidebarKey
	p.keyPress(key.NameDownArrow, 0)
	if p.app.sidebarKey == before {
		t.Error("Down in the sidebar did not move the table selection")
	}
}

// TestSwitchingTablesClearsTheFilterBox covers a WHERE fragment that stayed on
// screen after State.Select had already dropped it: the grid showed every row
// while the box still read the previous table's clause, and Esc would have
// "reverted" to that stale fragment.
func TestSwitchingTablesClearsTheFilterBox(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)

	p.pump("rows", func() bool { return len(p.snap().Rows) > 0 }, 400)
	total := len(p.snap().Rows)

	// Click into the box and type — the way a mouse-first user filters. Clicking
	// the field used to do nothing at all, because Gio's Editor does not focus
	// itself and the only routes to it were Ctrl+F and the Tab ring.
	p.clickAt(probeSidebarW+60, 50)
	if !p.gtx.Focused(p.app.filterRow.EditorTag()) {
		t.Fatal("clicking the filter box did not focus it — the field is unreachable with the mouse")
	}
	p.typeIn("id < 3")
	p.keyPress(key.NameReturn, 0)
	p.pump("the filter to apply", func() bool { return p.snap().Filter != "" }, 200)
	if p.snap().Filter == "" {
		t.Fatal("the filter was never applied, so the rest of the test would prove nothing")
	}
	if got := p.app.filterRow.Text(); got != "id < 3" {
		t.Fatalf("the filter box reads %q after typing, want %q", got, "id < 3")
	}

	// Switch tables. The box must not keep showing a clause that no longer applies.
	p.clickSidebarRow("orders")
	p.pump("orders to load", func() bool { return p.snap().SelKey == "orders" }, 400)

	if got := p.app.filterRow.Text(); got != "" {
		t.Errorf("after switching tables the filter box still reads %q, but the applied filter is %q — the box shows a clause that is not in effect", got, p.snap().Filter)
	}
	if p.snap().Filter != "" {
		t.Errorf("the applied filter is still %q after switching tables", p.snap().Filter)
	}
	if got := len(p.snap().Rows); got != total {
		t.Errorf("the new table loaded %d rows, want its full %d — a stale filter was carried over", got, total)
	}
}

// TestFilteringWithNoTableSelectedKeepsTheHint covers a filter applied with
// nothing selected: SetFilter skips validation when there is no selection and
// still returns a generation, so the loader was re-issued for the empty table
// name and the adapter's "unknown table" error replaced the grid's
// "Select a table" hint with an error panel.
func TestFilteringWithNoTableSelectedKeepsTheHint(t *testing.T) {
	p := newProbe(t, probeW, probeH)
	// Connected and catalogued, but nothing selected.
	p.connectNoSelection()

	if p.snap().HasSel {
		t.Fatal("setup: a table is already selected")
	}
	// Apply a filter with no table selected.
	p.app.state.SetFilter("id > 0", db.ValidateFilterFor)
	gen := p.app.state.Gen()
	p.app.restartStreamGen(gen)
	for i := 0; i < 5; i++ {
		p.frame()
	}

	if p.snap().LoadErr != "" {
		t.Errorf("filtering with no table selected produced the load error %q, which replaces the \"Select a table\" hint", p.snap().LoadErr)
	}
}

// TestStatusbarOmitsTimingBeforeAnyFetch covers a status bar that confidently
// reported "0 ms" for a database it had not loaded a single page from.
// StatusbarProps documents a negative FetchMS as "unknown" and right() honours
// it; the shell was passing the zero straight through.
func TestStatusbarOmitsTimingBeforeAnyFetch(t *testing.T) {
	p := newProbe(t, probeW, probeH)
	p.connectNoSelection()

	if got := p.snap().LastMS; got != 0 {
		t.Skipf("setup: a fetch already happened (%d ms), so this test cannot observe the unknown case", got)
	}
	// The right-hand slot is the only place the timing is drawn.
	right := image.Rect(probeW-320, probeH-26, probeW-8, probeH-2)
	if n := p.litCount(right); n != 0 {
		t.Errorf("the status bar's right slot has %d pixels painted before any fetch, want none — it is claiming a timing it does not have", n)
	}
}
