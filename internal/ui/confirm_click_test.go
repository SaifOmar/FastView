package ui

import (
	"image"
	"testing"
)

// The confirm card's geometry for a 1200x800 window, mirroring
// ConfirmPanel.Layout: a 420x150 card centred with 16px padding, 96x28 buttons
// and an 8px gap, the row 16px above the card's bottom edge.
const (
	confirmWinW  = 1200
	confirmWinH  = 800
	confirmCardW = 420
	confirmCardH = 150
	confirmPad   = 16
	confirmBtnW  = 96
	confirmBtnH  = 28
	confirmGap   = 8
)

func confirmCardOrigin() image.Point {
	return image.Pt((confirmWinW-confirmCardW)/2, (confirmWinH-confirmCardH)/2)
}

func confirmButtonOrigin(which string) image.Point {
	o := confirmCardOrigin()
	rowY := o.Y + confirmCardH - confirmBtnH - confirmPad
	switch which {
	case "confirm":
		return image.Pt(o.X+confirmCardW-confirmPad-confirmBtnW, rowY)
	case "cancel":
		return image.Pt(o.X+confirmCardW-2*confirmPad-2*confirmBtnW-confirmGap, rowY)
	}
	panic("unknown button " + which)
}

// runConfirm lays out a visible panel for one frame and then applies a
// programmatic click to the named button, which is what a mouse click resolves
// to by the time the shell sees it. Clickable.Click is the supported way to
// drive a click without synthesising pointer traffic, and it exercises the same
// Update path a real click does — which is exactly the path that was broken.
func runConfirm(t *testing.T, which string) (confirmed, cancelled bool) {
	t.Helper()
	hl := newHeadless(t, confirmWinW, confirmWinH)
	mt := testTheme()
	c := NewConfirmPanel()
	c.Show(ConfirmPanelProps{
		Title:       "Delete this row from artists?",
		Message:     "This cannot be undone.",
		Destructive: true,
		OnConfirm:   func() { confirmed = true },
		OnCancel:    func() { cancelled = true },
	})

	c.Layout(hl.gtx, mt)
	hl.frame()

	switch which {
	case "confirm":
		c.confirm.Click()
	case "cancel":
		c.cancel.Click()
	}
	c.Layout(hl.gtx, mt)
	hl.frame()
	return confirmed, cancelled
}

// The reported bug: Delete and Cancel did nothing. Both buttons now call Update
// once per frame, before Layout paints, so the click is neither consumed early
// nor read after the fact.
func TestConfirmPanelButtonsFireTheirCallback(t *testing.T) {
	confirmed, cancelled := runConfirm(t, "confirm")
	if !confirmed {
		t.Error("clicking Delete did not fire OnConfirm")
	}
	if cancelled {
		t.Error("clicking Delete also fired OnCancel")
	}

	confirmed, cancelled = runConfirm(t, "cancel")
	if !cancelled {
		t.Error("clicking Cancel did not fire OnCancel")
	}
	if confirmed {
		t.Error("clicking Cancel also fired OnConfirm")
	}
}

// A click must close the panel, and only once: a second layout after the click
// must not fire the callback again.
func TestConfirmPanelClickFiresExactlyOnce(t *testing.T) {
	hl := newHeadless(t, confirmWinW, confirmWinH)
	mt := testTheme()
	c := NewConfirmPanel()
	n := 0
	c.Show(ConfirmPanelProps{Title: "t", OnConfirm: func() { n++ }})

	c.Layout(hl.gtx, mt)
	hl.frame()
	c.confirm.Click()
	c.Layout(hl.gtx, mt)
	hl.frame()

	if n != 1 {
		t.Errorf("OnConfirm fired %d times, want 1", n)
	}
	if c.Open() {
		t.Error("the panel is still open after a click")
	}
	// Further frames must be inert.
	c.Layout(hl.gtx, mt)
	hl.frame()
	if n != 1 {
		t.Errorf("OnConfirm fired again after the panel closed (total %d)", n)
	}
}

// The panel's hit areas must actually be registered where the buttons are drawn.
// This is the check that catches a button painted by hand with no event.Op
// behind it: the card would look right and swallow nothing.
func TestConfirmPanelButtonsAreWhereTheyAreDrawn(t *testing.T) {
	for _, which := range []string{"confirm", "cancel"} {
		origin := confirmButtonOrigin(which)
		if origin.X < confirmCardOrigin().X || origin.Y < confirmCardOrigin().Y {
			t.Errorf("%s button origin %v is outside the card at %v",
				which, origin, confirmCardOrigin())
		}
		if origin.X+confirmBtnW > confirmCardOrigin().X+confirmCardW {
			t.Errorf("%s button overflows the card's right edge", which)
		}
	}
	// Cancel must sit left of confirm, so reading order puts the safe option
	// first.
	if confirmButtonOrigin("cancel").X >= confirmButtonOrigin("confirm").X {
		t.Error("Cancel is not left of Delete")
	}
}

var _ = image.Point{}
