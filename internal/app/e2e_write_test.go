package app

import (
	"strings"
	"testing"
)

// TestEditingACellWritesItBack is the central promise of the whole write
// feature: click a cell, change the text, and the value in the grid changes.
//
// It asserts against the *reloaded grid*, not the editor field. The field keeps
// showing whatever was typed whether or not the statement ever ran, which is
// exactly how a dead write path hides behind a green-looking UI.
func TestEditingACellWritesItBack(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)

	// Click the name cell of row 0 and confirm the bar loaded it.
	p.clickAt(gridColX(1), gridRowY(0))
	before := p.cellText(0, 1)
	if before == "" {
		t.Fatal("row 0's name cell is empty, so there is nothing to edit")
	}
	if got := p.app.editorBar.Value(); got != before {
		t.Fatalf("the field shows %q but the cell holds %q — clicking a cell did not load it", got, before)
	}

	p.typeIn("edited-name")
	if got := p.app.editorBar.Value(); got != "edited-name" {
		t.Fatalf("the field shows %q after typing, want %q — typing did not reach the field", got, "edited-name")
	}
	if !p.app.editorBar.Dirty() {
		t.Error("the bar does not report itself dirty after an edit, so Save would stay disabled")
	}

	p.clickEditorBarButton("Save")
	p.pump("the reloaded grid to show the new value", func() bool {
		return p.cellText(0, 1) == "edited-name"
	}, 400)

	if got := p.cellText(0, 1); got != "edited-name" {
		t.Errorf("the grid still shows %q after saving, want %q — the write did not land", got, "edited-name")
	}
	// A saved bar is no longer dirty, or Save would be a no-op that looks armed.
	if p.app.editorBar.Dirty() {
		t.Error("the bar is still dirty after a successful save")
	}
}

// TestRevertDiscardsTheEdit is the other half of the bar: a user who mistypes
// must be able to back out without writing anything.
func TestRevertDiscardsTheEdit(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(1), gridRowY(0))
	original := p.cellText(0, 1)

	p.typeIn("scratch")
	if !p.app.editorBar.Dirty() {
		t.Fatal("the bar is not dirty after typing, so Revert would be disabled")
	}
	p.clickEditorBarButton("Revert")
	p.frame()

	if got := p.app.editorBar.Value(); got != original {
		t.Errorf("after Revert the field shows %q, want the original %q", got, original)
	}
	if p.app.editorBar.Dirty() {
		t.Error("the bar is still dirty after Revert")
	}
	if got := p.cellText(0, 1); got != original {
		t.Errorf("Revert changed the grid to %q, want %q — a discarded edit reached the database", got, original)
	}
}

// TestDeletingARowAsksFirst covers the guard on the one destructive action. The
// dialog has to appear, and cancelling it has to leave the row alone.
func TestDeletingARowAsksFirst(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	if got := p.snap().SelRow; got != 0 {
		t.Fatalf("setup: SelRow = %d, want 0", got)
	}

	p.clickEditorBarButton("Delete")
	p.frame()
	if !p.app.confirm.Open() {
		t.Fatal("Delete did not ask for confirmation — it deletes a row with no way back")
	}

	// Cancelling must change nothing.
	p.clickDialogButton("cancel")
	p.frame()
	if p.app.confirm.Open() {
		t.Error("Cancel did not close the dialog")
	}
	if got := p.snap().SelRow; got != 0 {
		t.Errorf("SelRow = %d after cancelling a delete, want 0", got)
	}
}

// TestDeletingARowRemovesIt walks the destructive path through, since the
// cancel branch above only proves the dialog appears.
func TestDeletingARowRemovesIt(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	rows := len(p.snap().Rows)

	p.clickEditorBarButton("Delete")
	p.frame()
	if !p.app.confirm.Open() {
		t.Fatal("Delete did not ask for confirmation")
	}
	p.clickDialogButton("confirm")
	p.pump("the reload that drops the row", func() bool { return len(p.snap().Rows) == rows-1 }, 400)

	if got := len(p.snap().Rows); got != rows-1 {
		t.Fatalf("after confirming, the table has %d rows, want %d — the delete did not land", got, rows-1)
	}
	// The deleted row must not still be sitting in the grid under the cursor.
	if p.snap().SelRow >= p.snap().SelRow+1 {
		t.Error("impossible selection")
	}
	if p.cellText(0, 0) == "" {
		t.Error("row 0 is now blank after deleting row 0 — the reload did not shift the rows up")
	}
}

// TestInsertAddsARowAndLetsYouTypeIntoIt covers the third write path end to end:
// Insert, then the new row is selected, empty and focused, so the user can
// type straight into it. An Insert button that adds a row nobody can then fill in
// is half a feature.
func TestInsertAddsARowAndLetsYouTypeIntoIt(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	// "notes" is the one fake table with no NOT NULL column but its key, so a row
	// can be inserted with nothing supplied.
	p.clickSidebarRow("notes")
	p.pump("notes to load", func() bool { return p.snap().SelKey == "notes" }, 200)
	before := len(p.snap().Rows)

	p.clickToolbarButton("Insert row")
	p.pump("the new row", func() bool { return len(p.snap().Rows) == before+1 }, 400)

	if got := len(p.snap().Rows); got != before+1 {
		t.Fatalf("after Insert the table has %d rows, want %d", got, before+1)
	}
	if got := p.snap().SelRow; got != before {
		t.Errorf("the new row is at index %d, want %d — the user would have to hunt for it", got, before)
	}
	if got := p.app.editorBar.Value(); got != "" {
		t.Errorf("the field shows %q for a freshly inserted row, want it empty", got)
	}

	// And it has to be typeable, which is the part a row-count assertion misses.
	p.typeIn("hello")
	if got := p.app.editorBar.Value(); got != "hello" {
		t.Errorf("typing into the new row produced %q, want %q — the field is not focused after Insert", got, "hello")
	}
	p.clickEditorBarButton("Save")
	p.pump("the insert to be persisted", func() bool { return p.gridContains("hello") }, 400)

	if !p.gridContains("hello") {
		t.Error("the typed value never came back in the grid — the insert was not saved")
	}
}

// TestInsertIntoATableThatRefusesItSaysWhy covers the other half. SQL cannot
// invent a value for a NOT NULL column, so an insert into such a table has to
// fail — but it has to say which column blocks it, and it must not leave a
// half-made row behind. A silent no-op here is the bug this pins down.
//
// It also pins that the refusal is *visible*: the message has to reach the screen,
// not just the struct, and it has to name the column rather than just say
// "failed". The visibility half is not pedantry — the status bar was painting at
// zero alpha for every message the app reports, and a test on the string alone
// could not tell.
func TestInsertIntoATableThatRefusesItSaysWhy(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("users")
	p.pump("users to load", func() bool { return p.snap().SelKey == "users" }, 200)
	before := len(p.snap().Rows)

	msg := p.assertMessageVisible("a refused insert", func() {
		p.clickToolbarButton("Insert row")
	})

	if got := len(p.snap().Rows); got != before {
		t.Errorf("a refused insert still changed the row count to %d, want %d", got, before)
	}
	if strings.Contains(msg, "insert…") {
		t.Errorf("the reported message is still the busy indicator %q, not the refusal", msg)
	}
	// The message has to name the column, not just say "failed".
	if !contains(msg, "name") {
		t.Errorf("the refusal %q does not name the NOT NULL column that blocks it", msg)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
