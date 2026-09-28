package app

import (
	"testing"

	"gioui.org/io/key"
)

// The key-filter composition bugs. Each of these was invisible to the suite
// because the pure helper it touches (nextZone, the row cursors) is correct —
// what was wrong was the key.Filter that decides which event reaches it.
//
// Gio's matcher treats a modifier in Optional as *allowed but not required*
// (io/input/key.go:274), so a filter written for Shift+Ctrl+C also matches a
// plain Ctrl+C, and one written for Shift+Tab also matches a plain Tab.

// TestPlainTabMovesTheZoneForward is the regression for a Tab that advanced the
// zone and then immediately came back, so it did nothing at all.
func TestPlainTabMovesTheZoneForward(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	start := p.app.zone

	p.keyPress(key.NameTab, 0)
	if p.app.zone == start {
		t.Errorf("Tab left the focus zone at %v — a plain Tab matched both the forward and the backward filter and cancelled itself out", p.app.zone)
	}
	if got, want := p.app.zone, nextZone(start, false); got != want {
		t.Errorf("Tab moved the zone to %v, want %v", got, want)
	}
}

// TestShiftTabMovesTheZoneBackward is the other half, to prove the branch on the
// held modifier is real rather than always-forward.
func TestShiftTabMovesTheZoneBackward(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	start := p.app.zone

	p.keyPress(key.NameTab, key.ModShift)
	if got, want := p.app.zone, nextZone(start, true); got != want {
		t.Errorf("Shift+Tab moved the zone to %v, want %v", got, want)
	}
}

// TestPlainCtrlCCopiesTheCellNotTheRow pins the chord that was shadowed: the
// Shift-optional filter matched a plain Ctrl+C first, so Ctrl+C copied the whole
// row and the cell case was unreachable.
func TestPlainCtrlCCopiesTheCellNotTheRow(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(1), gridRowY(0))
	p.releaseFieldToGrid()

	sn := p.snap()
	cell := string(sn.Rows[0][1])
	row := TSV(sn.Rows[0])

	p.keyPress("C", key.ModShortcut)
	if got := LastCopy(); got != cell {
		t.Errorf("Ctrl+C put %q on the clipboard, want the cell under the cursor %q — it copied the row instead", got, cell)
	}
	if got := LastCopy(); got == row {
		t.Errorf("Ctrl+C put the whole row on the clipboard (%q)", got)
	}
}

// TestShiftCtrlCCopiesTheRow proves the branch is not simply always-cell.
func TestShiftCtrlCCopiesTheRow(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(1), gridRowY(0))
	p.releaseFieldToGrid()
	want := TSV(p.snap().Rows[0])

	p.keyPress("C", key.ModShortcut|key.ModShift)
	if got := LastCopy(); got != want {
		t.Errorf("Shift+Ctrl+C put %q on the clipboard, want the whole row %q", got, want)
	}
}
