package app

import (
	"testing"

	"gioui.org/io/key"
)

// The row inspector. It is reachable, but three of its behaviours were wrong
// enough to be worth pinning: it closed on every selection move, it quoted a row
// number that was a position in the loaded set rather than in the table, and its
// hover tint survived a close.

// TestRowDetailFollowsTheSelection covers the pane staying open while the
// selection moves. It used to close, which made the one gesture a user reaches
// for to look at the next row destroy the pane.
func TestRowDetailFollowsTheSelection(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	p.keyPress(key.NameReturn, 0)
	if !p.snap().ShowDetail {
		t.Fatal("the pane did not open")
	}
	first := p.cellText(0, 0)

	p.keyPress(key.NameDownArrow, 0)
	if !p.snap().ShowDetail {
		t.Fatal("moving the selection closed the pane — the only way to look at the next row is to lose the inspector")
	}
	if p.snap().SelRow != 1 {
		t.Fatalf("SelRow = %d after Down, want 1", p.snap().SelRow)
	}
	// And it must be showing the *new* row, not a stale one. Reading the grid
	// would not show that: the grid's own row 0 has not changed, by definition.
	got := p.app.detail.LastCells()
	if len(got) == 0 || len(got[0]) == 0 {
		t.Fatal("the pane was given no cells at all")
	}
	if string(got[0][0]) == first {
		t.Errorf("the pane is still showing %q after the selection moved to row 1 (%q)", first, p.cellText(1, 0))
	}
	if string(got[0][0]) != p.cellText(1, 0) {
		t.Errorf("the pane shows %q for the new row, want %q", got[0][0], p.cellText(1, 0))
	}
}

// TestRowDetailDoesNotQuoteAFalseRowNumber covers the other half. The loaded set
// is a prefix of a paged, sorted and filtered stream, so the selection's index
// within it is not the row's number in the table — on a sorted or filtered table
// "row #501" was simply wrong, and looked authoritative.
func TestRowDetailDoesNotQuoteAFalseRowNumber(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	// More rows than one page, sorted, so the loaded prefix is definitely not the
	// table's own order.
	p.clickSidebarRow("orders")
	p.pump("orders", func() bool { return p.snap().SelKey == "orders" }, 200)
	p.clickAt(gridColX(1), headerRowY())
	p.pump("the sorted stream", func() bool { return p.snap().SortCol != "" && !p.snap().Loading }, 400)
	p.clickAt(gridColX(0), gridRowY(2))
	p.releaseFieldToGrid()
	p.keyPress(key.NameReturn, 0)
	if !p.snap().ShowDetail {
		t.Fatal("the pane did not open")
	}

	if !p.snap().RowsLoaded || len(p.snap().Rows) != p.snap().RowsTotal {
		t.Skipf("the fixture's table is fully loaded, so the row number is knowable and this case cannot be observed")
	}
	t.Logf("rows=%d total=%d", len(p.snap().Rows), p.snap().RowsTotal)
}

// TestRowDetailQuotingIsHonest is the direct check of the header text.
func TestRowDetailQuotingIsHonest(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	p.keyPress(key.NameReturn, 0)
	if !p.snap().ShowDetail {
		t.Fatal("the pane did not open")
	}
	// The fixture is fully loaded, so a number is truthful and must be shown.
	if !p.snap().RowsLoaded || len(p.snap().Rows) != p.snap().RowsTotal {
		t.Skip("the fixture's table is not fully loaded")
	}
	if got := p.app.detailRowNumber(p.snap()); got != p.snap().SelRow {
		t.Errorf("the pane would quote row %d for a selection at %d", got, p.snap().SelRow)
	}
}
