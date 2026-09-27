package ui

import "testing"

// A destructive dialog must not have Delete as its default: the whole point is
// that the user cannot fire it by reflex.
func TestConfirmStartsOnCancel(t *testing.T) {
	c := NewConfirmPanel()
	c.Show(ConfirmPanelProps{Title: "Delete row?", Destructive: true})
	if !c.Open() {
		t.Fatal("Show did not open the panel")
	}
	if c.FocusConfirm() {
		t.Error("Enter is focused on the destructive action by default")
	}
}

func TestConfirmShowHide(t *testing.T) {
	c := NewConfirmPanel()
	if c.Open() {
		t.Error("a fresh panel should be closed")
	}
	c.Show(ConfirmPanelProps{Title: "t"})
	if !c.Open() {
		t.Error("Show did not open the panel")
	}
	c.Hide()
	if c.Open() {
		t.Error("Hide did not close the panel")
	}
}

// Hide must not fire a callback — it is for dismissing without deciding.
func TestConfirmHideFiresNothing(t *testing.T) {
	c := NewConfirmPanel()
	confirmed, cancelled := false, false
	c.Show(ConfirmPanelProps{
		OnConfirm: func() { confirmed = true },
		OnCancel:  func() { cancelled = true },
	})
	c.Hide()
	if confirmed || cancelled {
		t.Errorf("Hide fired callbacks: confirm=%v cancel=%v", confirmed, cancelled)
	}
}

// Each Show starts from the safe default, so a previous confirmation cannot
// leave the destructive button armed.
func TestConfirmResetsFocusOnEachShow(t *testing.T) {
	c := NewConfirmPanel()
	c.Show(ConfirmPanelProps{Title: "first"})
	c.focusConfirm = true
	c.Show(ConfirmPanelProps{Title: "second", Destructive: true})
	if c.FocusConfirm() {
		t.Error("a second Show did not reset focus to Cancel")
	}
}
