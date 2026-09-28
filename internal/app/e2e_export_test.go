package app

import (
	"encoding/csv"
	"os"
	"strings"
	"testing"

	"fastview/internal/db"
)

// The export path had no test at all, and two real defects:
//
//   - it ignored the grid's sort and filter, so the file was the whole table
//     unsorted while the status bar reported it as the view;
//   - it ran through a.Go, whose query scope cancels whatever read is in flight,
//     so exporting mid-load cancelled the page load and left `loading` true — the
//     "Loading…" chip stayed on screen for the rest of the session.

// exportTo runs an export with HOME pointed at a scratch dir and returns the
// path it wrote plus the rows.
func (p *probe) exportTo(t *testing.T) (string, [][]string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	before := p.app.statusbar.Message()

	p.clickToolbarButton("Export CSV")
	p.pump("the export to finish", func() bool {
		m := p.app.statusbar.Message()
		return m != before && m != "" && !p.app.editBusy
	}, 600)

	msg := p.app.statusbar.Message()
	if !strings.Contains(msg, "exported") && !strings.Contains(msg, "export:") {
		t.Fatalf("the export reported %q, which says nothing about what happened", msg)
	}
	if strings.Contains(msg, "export:") {
		t.Fatalf("the export failed: %s", msg)
	}
	path := lastToken(msg)
	if !strings.HasSuffix(path, ".csv") {
		t.Fatalf("the export message %q does not end in a .csv path, so the user cannot tell where the file went", msg)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open export: %v", err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("parse export: %v", err)
	}
	return path, recs
}

// TestExportWritesTheSortedView is the sort half of "export what I am looking
// at". Before the fix the file was the table in storage order no matter what the
// grid showed.
func TestExportWritesTheSortedView(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	rows := len(p.snap().Rows)

	// Sort by id, descending: the grid's first row must become the file's.
	p.clickAt(gridColX(0), headerRowY())
	p.pump("the sorted rows", func() bool { return !p.snap().Loading }, 400)
	if p.snap().SortDir != db.SortDesc {
		p.clickAt(gridColX(0), headerRowY()) // third click cycles to descending
		p.pump("the descending rows", func() bool { return p.snap().SortDir == db.SortDesc && !p.snap().Loading }, 400)
	}
	if p.snap().SortDir == db.SortNone {
		t.Fatal("could not get the grid into a sorted state")
	}
	gridFirst := p.cellText(0, 0)

	_, recs := p.exportTo(t)

	if len(recs) < 2 {
		t.Fatalf("the export has %d rows, want a header plus data", len(recs))
	}
	if got := recs[1][0]; got != gridFirst {
		t.Errorf("the file's first data row is %q but the grid's is %q — the export ignored the sort", got, gridFirst)
	}
	// The row count must still be the table's, since no filter is applied.
	if len(recs)-1 != rows {
		t.Errorf("the export wrote %d data rows, want the table's %d", len(recs)-1, rows)
	}
}

// TestExportDoesNotStrandTheGridLoading is the scope half. The export ran through
// a.Go, whose query scope cancels whatever read is in flight; the cancelled loader
// returns without ever clearing `loading`, so the "Loading…" chip stayed up for
// the rest of the session with no way to clear it but reconnecting.
//
// Paging is held open so the load is provably still in flight when the export
// runs. Without that this test races: a generated table pages in a frame or two,
// so it would pass whether or not the scopes were isolated.
func TestExportDoesNotStrandTheGridLoading(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)

	// Hold the next load open inside the adapter.
	p.conn.BlockPaging()
	p.clickSidebarRow("orders")
	p.pump("the load to start and block", func() bool { return p.snap().Loading }, 200)
	if !p.snap().Loading {
		t.Fatal("the load finished before it could be held open; the test is not exercising anything")
	}

	p.clickToolbarButton("Export CSV")
	p.conn.ReleasePaging()

	// Now the grid must settle. With the shared query scope the loader was
	// cancelled and nothing will ever clear the flag.
	p.pump("the grid to finish loading", func() bool { return !p.snap().Loading }, 600)
	if p.snap().Loading {
		t.Error("the grid is still loading after an export — the export cancelled the page load and nothing clears the flag")
	}
	if len(p.snap().Rows) == 0 {
		t.Error("the table has no rows after the export; the load never completed")
	}
}

// TestExportSaysWhereItWent pins that the user can find the file. There is no
// file dialog, so the status message is the only way to learn the path — and a
// message nobody can see would make export untraceable.
// lastToken is the final whitespace-delimited word of s, which is the path in
// "exported N rows -> path". Splitting on the arrow literal was needlessly
// fragile; the path is always the last thing in the message.
func lastToken(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

func TestExportSaysWhereItWent(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	msg := p.assertMessageVisible("the export", func() {
		p.clickToolbarButton("Export CSV")
	})
	path := lastToken(msg)
	if !strings.HasSuffix(path, ".csv") {
		t.Errorf("the export message %q does not name a .csv file", msg)
		return
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the export message names %q, which does not exist: %v", path, err)
	}
}
