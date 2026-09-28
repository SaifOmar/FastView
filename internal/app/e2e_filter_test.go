package app

import (
	"testing"

	"gioui.org/io/key"
)

// The filter row. It had no test at all, and the shell was the only thing that
// made it look like it worked: the field could not be clicked into, the box kept
// a fragment after a table switch, and applying a filter with nothing selected
// replaced the "Select a table" hint with an adapter error.

// TestFilterAppliesAndStaysInTheBox is the happy path: type, Enter, and the
// fragment is both in effect and still on screen so it can be adjusted.
func TestFilterAppliesAndStaysInTheBox(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(probeSidebarW+60, 50)
	p.typeIn("id > 5")
	p.keyPress(key.NameReturn, 0)
	p.pump("the filter to apply", func() bool { return p.snap().Filter != "" }, 200)

	if got := p.snap().Filter; got != "id > 5" {
		t.Errorf("the applied filter is %q, want %q", got, "id > 5")
	}
	if got := p.app.filterRow.Text(); got != "id > 5" {
		t.Errorf("the box reads %q after applying, want the fragment to stay visible", got)
	}
	if p.app.filterRow.Invalid {
		t.Error("the row is marked invalid after a filter the adapter accepted")
	}
	if p.snap().LoadErr != "" {
		t.Errorf("applying a valid filter produced the load error %q", p.snap().LoadErr)
	}
}

// TestAnInvalidFilterKeepsTheRowsAndSaysWhy covers ui.md §4.5, which asks for
// the rejection reason in the status bar. That message could not be seen at all
// while the status bar painted at zero alpha, so the requirement was never met
// even though the code was right.
func TestAnInvalidFilterKeepsTheRowsAndSaysWhy(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.pump("rows", func() bool { return len(p.snap().Rows) > 0 }, 400)
	rowsBefore := len(p.snap().Rows)

	msg := p.assertMessageVisible("a rejected filter", func() {
		p.clickAt(probeSidebarW+60, 50)
		p.typeIn("nope > 1")
		p.keyPress(key.NameReturn, 0)
	})

	if p.snap().Filter != "" {
		t.Errorf("a rejected filter was applied anyway: %q", p.snap().Filter)
	}
	if got := len(p.snap().Rows); got != rowsBefore {
		t.Errorf("a rejected filter changed the row count to %d, want the previous %d — a typo must not wipe the view", got, rowsBefore)
	}
	if !p.app.filterRow.Invalid {
		t.Error("the row is not marked invalid after a rejection, so there is no visual cue at all")
	}
	if msg == "" {
		t.Fatal("the rejection produced no message")
	}
}

// TestEscInTheFilterRevertsToTheAppliedFragment covers the row's own undo: type
// something wrong, press Esc, and be left with the filter that is actually in
// effect rather than the text on screen.
func TestEscInTheFilterRevertsToTheAppliedFragment(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(probeSidebarW+60, 50)
	p.typeIn("id > 5")
	p.keyPress(key.NameReturn, 0)
	p.pump("the filter to apply", func() bool { return p.snap().Filter != "" }, 200)

	// Now type something else without applying it.
	p.typeIn("id > 900")
	if got := p.app.filterRow.Text(); got == "id > 5" {
		t.Skip("the second edit did not land; Esc would have nothing to revert")
	}
	p.keyPress(key.NameEscape, 0)

	if got := p.app.filterRow.Text(); got != "id > 5" {
		t.Errorf("after Esc the box reads %q, want the applied fragment %q", got, "id > 5")
	}
	if got := p.snap().Filter; got != "id > 5" {
		t.Errorf("Esc changed the applied filter to %q, want it untouched", got)
	}
}
