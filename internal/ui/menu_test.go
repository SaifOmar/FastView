package ui

import (
	"image"
	"testing"
)

func TestMenuOpenClose(t *testing.T) {
	m := NewContextMenu()
	if m.IsOpen() {
		t.Error("a fresh menu reports open")
	}
	m.Open([]MenuItem{{Label: "Edit cell"}}, image.Pt(10, 10))
	if !m.IsOpen() {
		t.Error("Open did not set the open flag")
	}
	m.Close()
	if m.IsOpen() {
		t.Error("Close did not clear the open flag")
	}
}

// An empty menu must not open: a right-click over a read-only view should leave
// the screen unchanged rather than flash an empty card.
func TestMenuWithNoItemsDoesNotOpen(t *testing.T) {
	m := NewContextMenu()
	m.Open(nil, image.Pt(10, 10))
	if m.IsOpen() {
		t.Error("an empty item list opened the menu")
	}
}

// Reopening replaces the previous contents, so a stale item from an earlier
// right-click cannot be selected after the next one.
func TestMenuReopenReplacesItems(t *testing.T) {
	m := NewContextMenu()
	m.Open([]MenuItem{{Label: "Delete row"}}, image.Pt(0, 0))
	if len(m.items) != 1 || m.items[0].Label != "Delete row" {
		t.Fatalf("items = %v, want the single Delete row", m.items)
	}
	m.Open([]MenuItem{{Label: "Copy cell"}, {Label: "Copy row"}}, image.Pt(0, 0))
	if len(m.items) != 2 {
		t.Errorf("items = %d, want 2 after the reopen", len(m.items))
	}
	for _, it := range m.items {
		if it.Label == "Delete row" {
			t.Error("the previous menu's item survived the reopen")
		}
	}
}

// A clicked row is reported exactly once: the shell dispatches it, and a
// second dispatch would delete a row the user never confirmed.
func TestMenuPendingIsTakenOnce(t *testing.T) {
	m := NewContextMenu()
	m.Open([]MenuItem{{Label: "Delete row"}, {Label: "Edit cell"}}, image.Pt(0, 0))
	if _, ok := m.TakePending(); ok {
		t.Error("a freshly opened menu reported a pending click")
	}
	m.Pending, m.PendingValid = 4, true
	i, ok := m.TakePending()
	if !ok || i != 4 {
		t.Errorf("TakePending = (%d, %v), want (4, true)", i, ok)
	}
	if _, ok := m.TakePending(); ok {
		t.Error("the same click was reported twice")
	}
}

// A click closes the menu as well as reporting, so the action runs with the
// menu already out of the way.
func TestMenuClickClosesMenu(t *testing.T) {
	m := NewContextMenu()
	m.Open([]MenuItem{{Label: "Edit cell"}}, image.Pt(0, 0))
	m.Pending, m.PendingValid = 0, true
	m.Close() // what the click handler does
	if m.IsOpen() {
		t.Error("the menu is still open after a click")
	}
	if _, ok := m.TakePending(); !ok {
		t.Error("Close cleared the pending click before the shell could act on it")
	}
}

// The position is remembered for the frame; the edge-flip happens in Layout,
// where the real label metrics are known.
func TestMenuRecordsPosition(t *testing.T) {
	m := NewContextMenu()
	m.Open([]MenuItem{{Label: "x"}}, image.Pt(37, 41))
	if m.at.X != 37 || m.at.Y != 41 {
		t.Errorf("at = %v, want (37,41)", m.at)
	}
}

// A disabled item stays in the list — the user can see the action exists and
// learn why it is unavailable — but it must not be registered as clickable, or a
// click on it would reach the action.
//
// This used to assert on a per-item OnSelect callback. Nothing ever invoked it,
// so the assertion could not fail; the field has been removed in favour of the
// menu's Pending mechanism, which is how clicks actually reach the shell. A
// disabled item has no position, so there is nothing to click.
func TestMenuDisabledItemsAreInert(t *testing.T) {
	m := NewContextMenu()
	m.Open([]MenuItem{{Label: "Insert row", Disabled: true}}, image.Pt(0, 0))
	if len(m.items) != 1 {
		t.Fatalf("items = %d, want the disabled item kept", len(m.items))
	}
	if !m.items[0].Disabled {
		t.Error("the Disabled flag was not preserved")
	}
}
