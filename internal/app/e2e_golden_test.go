package app

import (
	"image"
	"testing"

	"gioui.org/io/key"
)

// The golden tests. Each pins one screen's rendered pixels, because a layout or
// palette change that no state assertion would notice still shows up here.
//
// Two rules keep them useful rather than annoying:
//
//   - They are generated, not eyeballed. GOLDEN_UPDATE=1 writes the baseline,
//     and a human decides whether the new pixels are the intended change.
//   - The probe is hermetic — a fixed window, the in-memory fake catalog, no
//     clock or filesystem input — so the same run produces the same frame. The
//     font is the embedded Gio collection, not a system font, because a
//     different system font would change every glyph.

// TestGoldenConnectScreen pins the first thing anyone sees.
func TestGoldenConnectScreen(t *testing.T) {
	p := newProbe(t, probeW, probeH)
	p.warm()
	p.assertGolden("connect")
}

// TestGoldenBrowseShell pins the main working screen with a table loaded: the
// sidebar's groups, the toolbar, the column header, rows, the footer editor and
// the status bar all in one frame.
func TestGoldenBrowseShell(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(1), gridRowY(1))
	p.releaseFieldToGrid()
	p.warm()
	p.assertGolden("browse")
}

// TestGoldenContextMenu pins the menu over the grid, because it is an overlay
// whose placement is easy to break and impossible to see from state alone.
func TestGoldenContextMenu(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.rightClickAt(gridColX(1), gridRowY(2))
	p.warm()
	if !p.app.menu.IsOpen() {
		t.Fatal("the menu did not open, so the golden would pin a frame without it")
	}
	p.assertGolden("context-menu")
}

// TestGoldenConfirmDialog pins the dialog that guards a delete.
func TestGoldenConfirmDialog(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.clickEditorBarButton("Delete")
	p.warm()
	if !p.app.confirm.Open() {
		t.Fatal("the dialog did not open, so the golden would pin a frame without it")
	}
	p.assertGolden("confirm-delete")
}

// TestGoldenRowDetail pins the row inspector, which replaces the double-click
// affordance and is therefore easy to leave unreachable.
func TestGoldenRowDetail(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	p.keyPress(key.NameReturn, 0)
	p.warm()
	if !p.snap().ShowDetail {
		t.Fatal("the row detail pane did not open")
	}
	p.assertGolden("row-detail")
}

// TestGoldenColumnHighlight pins the selected-column tint down the grid. It is
// the user's main cue for which column a write will land in, and it is drawn, not
// state, so nothing else would notice it disappearing.
func TestGoldenColumnHighlight(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(2), gridRowY(0))
	p.warm()
	p.assertGolden("column-highlight")
}

// TestGoldenStatusMessage pins a frame with a status-bar message in it. The
// message slot was painting at zero alpha for every message the app reports, and
// no other golden or assertion could see that: the string was in the struct while
// the screen showed nothing. The message's opacity comes from the frame clock, so
// pinning it also pins that clock.
func TestGoldenStatusMessage(t *testing.T) {
	p := newProbeWithFake(t, probeW, probeH)
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	p.warm()

	// A rejected filter fragment is the reachable way to make the app report a
	// reason. Insert used to serve here, but it no longer refuses: it hands the
	// user a row to fill in rather than attempting a write it knows will fail.
	p.clickAt(probeSidebarW+60, 50)
	p.typeIn("nope > 1")
	p.keyPress(key.NameReturn, 0)
	p.pump("the refusal", func() bool {
		return p.app.statusbar.Message() != "" && !p.app.editBusy
	}, 200)
	if n := p.statusMessagePainted(); n == 0 {
		t.Fatal("the message reached the struct but nothing was painted, so the golden would pin an empty slot")
	}
	p.assertGolden("status-message")
}

// TestGoldenEditorBarWrapped pins the two-row editor bar. It is a second layout,
// not a variation: below the width where a field and three buttons fit on one
// line, the field takes its own row and the buttons move beneath it. The bar's
// layout is asserted structurally by TestEditorFieldIsClearOfTheButtons; this
// pins that the result looks deliberate.
func TestGoldenEditorBarWrapped(t *testing.T) {
	p := newProbeWithFake(t, appMinW, appMinH)
	// The row-detail pane is what makes the panel narrow enough to wrap.
	p.clickAt(gridColX(0), gridRowY(0))
	p.releaseFieldToGrid()
	p.keyPress(key.NameReturn, 0)
	if !p.snap().ShowDetail {
		t.Fatal("the row detail pane did not open, so the bar would not wrap")
	}
	p.warm()

	field := p.app.editorBar.FieldBox()
	if len(p.app.editorBar.ButtonBoxes()) == 0 {
		t.Fatal("the bar recorded no buttons, so the golden would pin an empty bar")
	}
	// Wrapped means stacked: the buttons start below the field, not beside it.
	var topBtn image.Rectangle
	for _, b := range p.app.editorBar.ButtonBoxes() {
		if topBtn.Empty() || b.Min.Y < topBtn.Min.Y {
			topBtn = b
		}
	}
	if topBtn.Min.Y < field.Max.Y {
		t.Errorf("the buttons start at y=%d while the field ends at y=%d — the bar is not wrapped, so the golden would pin the overlap instead",
			topBtn.Min.Y, field.Max.Y)
	}
	p.assertGolden("editor-bar-wrapped")
}
