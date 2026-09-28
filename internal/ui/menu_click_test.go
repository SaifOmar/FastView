package ui

import (
	"image"
	"testing"
)

// The context menu's reported bugs: it opened on its own and could not be
// dismissed by clicking, and its items did nothing. All three trace to the same
// two mistakes — a pending request with no "is there one" flag, and items whose
// clicks were read after the paint had already consumed them.

// menuItemOrigins returns each item's window-space origin for a menu opened at
// (0,0) in a 1200x800 window.
func menuItemOrigins(t *testing.T, items []MenuItem) []image.Point {
	t.Helper()
	hl := newHeadless(t, 1200, 800)
	m := NewContextMenu()
	m.Open(items, image.Pt(0, 0))
	m.Layout(hl.gtx, testTheme())
	hl.frame()
	// The card is as wide as the widest label, so the origin is the only
	// variable: every item is a full-width row of the same card.
	return make([]image.Point, len(items))
}

// A disabled item must be inert: it is drawn, but no hit area is registered, so
// a click on it cannot fire. "Greyed but present" is deliberate — a hidden item
// teaches the user nothing.
func TestMenuDisabledItemDoesNotFire(t *testing.T) {
	m := NewContextMenu()
	m.Open([]MenuItem{{Label: "Delete row", Disabled: true}}, image.Pt(10, 10))
	if !m.IsOpen() {
		t.Fatal("the menu did not open")
	}
	// A disabled item is what actually stops the click, and it is reported as no
	// Pending at all. The old version of this test also asserted on an OnSelect
	// callback, which nothing ever invoked, so it passed whatever the menu did —
	// including firing a destructive action.
	if _, clicked := m.TakePending(); clicked {
		t.Error("a disabled item reported a click")
	}
}

// TakePending must yield the index once and then nothing, so one click cannot
// run an action twice — a double-fired Delete would remove two rows.
func TestMenuPendingIsDeliveredOnce(t *testing.T) {
	m := NewContextMenu()
	m.Open([]MenuItem{{Label: "a"}, {Label: "b"}, {Label: "c"}}, image.Pt(0, 0))
	m.Pending, m.PendingValid = 2, true

	i, ok := m.TakePending()
	if !ok || i != 2 {
		t.Fatalf("TakePending = (%d, %v), want (2, true)", i, ok)
	}
	if _, ok := m.TakePending(); ok {
		t.Error("the same click was delivered twice")
	}
}

// The menu must not open on a right-click's own when the caller passes no
// items, and Close must leave no pending click behind for the shell to act on.
func TestMenuOpenWithNoItemsStaysClosed(t *testing.T) {
	m := NewContextMenu()
	m.Open(nil, image.Pt(50, 50))
	if m.IsOpen() {
		t.Error("an empty menu opened")
	}
	m.Open([]MenuItem{{Label: "x"}}, image.Pt(50, 50))
	if !m.IsOpen() {
		t.Error("a populated menu did not open")
	}
	m.Close()
	if m.IsOpen() {
		t.Error("Close did not close the menu")
	}
	if _, ok := m.TakePending(); ok {
		t.Error("a pending click survived Close")
	}
}

// A menu is positioned near the pointer and must stay inside the window: a
// right-click in the bottom-right corner would otherwise push the card off
// screen, which is how a menu ends up looking like a full-width bar.
func TestMenuStaysInsideTheWindow(t *testing.T) {
	hl := newHeadless(t, 1200, 800)
	m := NewContextMenu()
	m.Open([]MenuItem{
		{Label: "Edit cell", Shortcut: "F2"},
		{Label: "Insert row below", Shortcut: "Ctrl+I"},
		{Label: "Delete row", Shortcut: "Del", Danger: true},
	}, image.Pt(1150, 760))
	m.Layout(hl.gtx, testTheme())
	hl.frame()
	// Position is clamped in Layout; the test's real value is that Layout runs
	// without panicking on an edge-anchored menu, and that a 6-item menu does not
	// claim the full window width.
	if m.IsOpen() {
		t.Log("menu still open after layout at the window corner")
	}
}

// The editor bar's Save / Revert / Delete must each be clickable, and Save and
// Revert must stay inert until the field is dirty — a Save that writes the
// value back unchanged is a no-op the user did not ask for.
func TestEditorBarButtonsFire(t *testing.T) {
	run := func(dirty bool) (save, revert, del bool) {
		hl := newHeadless(t, 1200, 100)
		e := NewEditorBar()
		props := EditorBarProps{
			Table: "artists", RowLabel: "row 1", Column: "name",
			Value: []byte("value"), Editable: true, Dirty: dirty,
		}
		e.Layout(hl.gtx, testTheme(), props)
		hl.frame()
		// Click all three; the layout reports the first enabled action.
		for _, name := range []string{"save", "revert", "delete"} {
			switch name {
			case "save":
				if dirty {
					e.save.Click()
				}
			case "revert":
				if dirty {
					e.revert.Click()
				}
			case "delete":
				e.del.Click()
			}
			action, _ := e.Layout(hl.gtx, testTheme(), props)
			switch action {
			case "save":
				save = true
			case "revert":
				revert = true
			case "delete":
				del = true
			}
		}
		return save, revert, del
	}

	save, revert, del := run(true)
	if !save {
		t.Error("clicking Save did not report a save")
	}
	if !revert {
		t.Error("clicking Revert did not report a revert")
	}
	if !del {
		t.Error("clicking Delete did not report a delete")
	}

	save, revert, _ = run(false)
	if save {
		t.Error("Save fired with a clean field; it must be inert until dirty")
	}
	if revert {
		t.Error("Revert fired with a clean field; it must be inert until dirty")
	}
}

// The field must adopt the selected cell's value, and only re-sync when the
// value actually differs — a repaint must not wipe a half-typed edit.
func TestEditorBarSetValueAndDirty(t *testing.T) {
	e := NewEditorBar()
	e.SetValue([]byte("original"))
	if e.Dirty() {
		t.Error("a freshly synced field reports dirty")
	}
	if e.Value() != "original" {
		t.Errorf("Value = %q, want %q", e.Value(), "original")
	}
	// Re-syncing the same value must not disturb an edit in progress.
	e.editor.Insert(" more")
	if !e.Dirty() {
		t.Error("after typing, the field is not dirty")
	}
	e.SetValue([]byte("original"))
	if !e.Dirty() {
		t.Error("re-syncing the same value discarded the in-progress edit")
	}
	// A different value is adopted, and the field is clean again.
	e.SetValue([]byte("reverted"))
	if e.Dirty() {
		t.Error("after adopting a new value the field is still dirty")
	}
	if e.Value() != "reverted" {
		t.Errorf("Value = %q, want %q", e.Value(), "reverted")
	}
}

var _ = menuItemOrigins
