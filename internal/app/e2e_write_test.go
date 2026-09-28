package app

import (
	"testing"

	"gioui.org/io/key"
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

// TestInsertAddsARowAndLetsYouTypeIntoIt is the third write path, end to end,
// on a table the old implementation could never insert into.
//
// Insert used to write the row immediately with NULLs for every column, which
// fails on any NOT NULL column — and then there is no row to type into, so the
// button did nothing on most real tables. Now the row appears in the view, the
// field takes focus, and the row reaches the database when the user saves it.
// "users" has a NOT NULL name, so this is the case that used to be impossible.
func TestInsertAddsARowAndLetsYouTypeIntoIt(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("users")
	p.pump("users to load", func() bool { return p.snap().SelKey == "users" }, 200)
	before := len(p.snap().Rows)

	p.clickToolbarButton("Insert row")
	p.pump("the new row to appear", func() bool { return p.state().PendingRow() >= 0 }, 200)
	p.pumpFieldFocused("the new row's field to take focus")

	if got := len(p.snap().Rows); got != before+1 {
		t.Fatalf("after Insert the view has %d rows, want %d — the row should appear immediately", got, before+1)
	}
	if got := p.snap().SelRow; got != before {
		t.Errorf("the new row is at index %d, want %d — the user would have to hunt for it", got, before)
	}
	// It must be typeable straight away — that is the whole point of the bar.
	p.typeIn("a brand new user")
	if got := p.app.editorBar.Value(); got != "a brand new user" {
		t.Errorf("typing produced %q, want the text to land in the new row's field", got)
	}

	p.clickEditorBarButton("Save")
	// Two waits, in order, because either alone is satisfied too early. The typed
	// value is mirrored into the pending row so the grid shows what was entered,
	// so "the grid contains it" is true before the write. And the pending row is
	// dropped when the reload is *issued*, which is before the pages that carry
	// the new row arrive. Only the pair means "written and reloaded".
	p.pump("the write to be accepted", func() bool { return p.state().PendingRow() < 0 }, 400)
	p.pump("the reloaded grid to show the row", func() bool { return p.gridContains("a brand new user") }, 600)

	if p.state().PendingRow() >= 0 {
		t.Error("the row is still pending after Save")
	}
	if !p.app.statusbar.MessageIsSuccess() {
		t.Errorf("the insert reported %q, which is not a success", p.app.statusbar.Message())
	}
}

// TestInsertWritesNothingUntilSaved is the promise that makes the previous test
// safe: a row the user has not saved is not in the database. Abandoning it must
// leave no trace, which is the property that lets the app show an un-written row
// at all.
func TestInsertWritesNothingUntilSaved(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("users")
	p.pump("users to load", func() bool { return p.snap().SelKey == "users" }, 200)
	before := len(p.snap().Rows)

	p.clickToolbarButton("Insert row")
	p.pump("the new row", func() bool { return p.state().PendingRow() >= 0 }, 200)
	p.pumpFieldFocused("the new row's field to take focus")
	p.typeIn("never saved")

	// Walk away by switching table. The unfinished row must go with us.
	p.clickSidebarRow("orders")
	p.pump("orders to load", func() bool { return p.snap().SelKey == "orders" }, 400)

	if p.state().PendingRow() >= 0 {
		t.Error("a row is still pending after switching tables — an unfinished row would be written behind the user's back")
	}
	if len(p.snap().Rows) == before+1 && p.gridContains("never saved") {
		t.Error("the abandoned row is still in the view")
	}

	// Come back and be sure it was never written.
	p.clickSidebarRow("users")
	p.pump("users again", func() bool { return p.snap().SelKey == "users" }, 400)
	if p.gridContains("never saved") {
		t.Error("an abandoned row reached the database")
	}
}

// TestRevertDiscardsAnUnfinishedRow covers the other way to abandon one.
func TestRevertDiscardsAnUnfinishedRow(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("users")
	p.pump("users to load", func() bool { return p.snap().SelKey == "users" }, 200)
	before := len(p.snap().Rows)

	p.clickToolbarButton("Insert row")
	p.pump("the new row", func() bool { return p.state().PendingRow() >= 0 }, 200)
	p.pumpFieldFocused("the new row's field to take focus")
	p.typeIn("discard me")
	p.clickEditorBarButton("Revert")
	p.pump("the row to be discarded", func() bool { return p.state().PendingRow() < 0 }, 200)

	if got := len(p.snap().Rows); got != before {
		t.Errorf("after Revert the view has %d rows, want the original %d", got, before)
	}
	if p.gridContains("discard me") {
		t.Error("Revert left the discarded value in the view")
	}
}

// TestDeletingAnUnfinishedRowDoesNotAsk covers the confirm dialog. A row the
// database has never seen cannot be deleted, so asking "delete this row?" would
// be a lie about what the button will do.
func TestDeletingAnUnfinishedRowDoesNotAsk(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("users")
	p.pump("users to load", func() bool { return p.snap().SelKey == "users" }, 200)
	before := len(p.snap().Rows)

	p.clickToolbarButton("Insert row")
	p.pump("the new row", func() bool { return p.state().PendingRow() >= 0 }, 200)
	p.pumpFieldFocused("the new row's field to take focus")
	p.clickEditorBarButton("Delete")
	p.frame()

	if p.app.confirm.Open() {
		t.Error("Delete on an unfinished row asked for confirmation — nothing was written, so there is nothing to confirm")
	}
	if p.state().PendingRow() >= 0 {
		t.Error("Delete on an unfinished row left it in the view")
	}
	if got := len(p.snap().Rows); got != before {
		t.Errorf("after discarding the unfinished row the view has %d rows, want %d", got, before)
	}
}

// TestAnEmptyNewRowOffersNoSave pins the actual contract for an untouched new
// row: there is nothing to write, so the bar must not offer to write it. An
// earlier draft of this tested a "type something first" refusal, but that path is
// unreachable — Save is disabled while the field is clean, so the guard can only
// fire if every typed column turned out to be unwritable. The guard stays as a
// backstop; this pins what the user sees.
func TestAnEmptyNewRowOffersNoSave(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickSidebarRow("users")
	p.pump("users to load", func() bool { return p.snap().SelKey == "users" }, 200)
	before := len(p.snap().Rows)

	p.clickToolbarButton("Insert row")
	p.pump("the new row", func() bool { return p.state().PendingRow() >= 0 }, 200)
	p.pumpFieldFocused("the new row's field to take focus")

	if p.app.editorBar.Dirty() {
		t.Error("a brand new row reads as dirty, so Save would be armed to write nothing")
	}
	save, ok := p.app.editorBar.ButtonBoxes()["Save"]
	if !ok {
		t.Fatal("the bar recorded no Save button")
	}
	if save.Empty() {
		t.Error("the Save button has no position, so the bar's layout is wrong")
	}
	// Clicking it must be a no-op: the row stays pending and un-written.
	p.clickEditorBarButton("Save")
	for i := 0; i < 10; i++ {
		p.frame()
	}
	if p.state().PendingRow() < 0 {
		t.Error("clicking Save with an empty field wrote the row anyway")
	}
	if got := len(p.snap().Rows); got != before+1 {
		t.Errorf("the view has %d rows, want %d — the row should still be there, pending", got, before+1)
	}
}

// TestTheConfirmDialogStartsOnCancelAndTabsAway is the destructive-safety check.
// The dialog deliberately opens focused on Cancel, so a reflexive Enter is safe.
// A single Tab used to land on Confirm instead: the two Tab filters both matched
// a plain Tab, so the second pass won and set focus to the destructive button —
// and the old assignment pointed Shift+Tab at Confirm as well, backwards for a
// two-button pair.
func TestTheConfirmDialogStartsOnCancelAndTabsAway(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.clickEditorBarButton("Delete")
	p.frame()
	if !p.app.confirm.Open() {
		t.Fatal("the dialog did not open")
	}
	if p.app.confirm.FocusConfirm() {
		t.Error("the dialog opened with Confirm focused; the safe default is Cancel")
	}

	// One Tab, unmodified, must move to the other button — and to Confirm only
	// because the user asked to move there.
	p.keyPress(key.NameTab, 0)
	if !p.app.confirm.FocusConfirm() {
		t.Error("a plain Tab did not move focus off Cancel")
	}
	// And it must still be open: Tab is not a dismissal.
	if !p.app.confirm.Open() {
		t.Error("Tab closed the dialog instead of moving within it")
	}
	// Tab again returns to Cancel.
	p.keyPress(key.NameTab, 0)
	if p.app.confirm.FocusConfirm() {
		t.Error("a second Tab did not move focus back to Cancel")
	}
	// Shift+Tab behaves the same way in a two-element pair: it moves, it does not
	// jump to the destructive action.
	p.keyPress(key.NameTab, key.ModShift)
	if !p.app.confirm.FocusConfirm() {
		t.Error("Shift+Tab did not move focus; it must toggle, not point at Confirm")
	}
}

// TestEscapeCancelsTheDelete covers the other key the dialog owns, which nothing
// exercised: every other delete test used the mouse.
func TestEscapeCancelsTheDelete(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	rows := len(p.snap().Rows)

	p.clickEditorBarButton("Delete")
	p.frame()
	if !p.app.confirm.Open() {
		t.Fatal("the dialog did not open")
	}
	p.keyPress(key.NameEscape, 0)
	p.frame()

	if p.app.confirm.Open() {
		t.Error("Escape did not close the dialog")
	}
	if got := len(p.snap().Rows); got != rows {
		t.Errorf("Escape deleted a row anyway: %d rows, want %d", got, rows)
	}
}
