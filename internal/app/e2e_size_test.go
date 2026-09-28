package app

import (
	"strings"
	"testing"

	"gioui.org/io/key"
)

// Window sizes. Every other test in this suite renders at exactly one size, so
// the app's own declared minimum had never been drawn. At that size the editor
// bar's arithmetic does not fit:
//
//	window            1024
//	sidebar           -280
//	row detail (opt)  -320
//	bar padding       -24   (12 each side)
//	row label         -220  (capped at inner*2/5)
//	three buttons     -256  (3x80, plus two 8dp gaps)
//	                  ----
//	                   344  left for a field, of which max(.., 120dp) applies
//
// The field clamps to a 120dp minimum rather than shrinking, so it is drawn at
// 180..300 while the buttons occupy 156..412: the app's only input for a value
// sits entirely underneath the buttons, at the size the app says it supports.

// appMinW/appMinH are the size the app declares as its floor (app.go).
const appMinW, appMinH = 1024, 640

// minFieldW is the narrowest a text field is any use to a user.
const minFieldW = 48

// TestEditorFieldIsClearOfTheButtons is the regression, stated as the layout
// invariant rather than as a click. A click-based test cannot establish it: a
// click on the grid focuses the field too, so "I could focus it" proves nothing
// about whether the field's own pixels are reachable.
func TestEditorFieldIsClearOfTheButtons(t *testing.T) {
	sizes := []struct {
		name          string
		w, h          int
		detailVisible bool
	}{
		{"declared minimum", appMinW, appMinH, false},
		{"minimum with row detail", appMinW, appMinH, true},
		{"narrow", 1100, 700, false},
		{"default", probeW, probeH, false},
		{"default with row detail", probeW, probeH, true},
		{"wide", 1600, 900, true},
	}
	for _, s := range sizes {
		t.Run(s.name, func(t *testing.T) {
			p := newProbeWithFake(t, s.w, s.h)
			if s.detailVisible {
				p.clickAt(gridColX(0), gridRowY(0))
				p.releaseFieldToGrid()
				p.keyPress(key.NameReturn, 0)
				if !p.snap().ShowDetail {
					t.Fatal("setup: the row detail pane did not open")
				}
			}
			p.editorBarMustExposeAField(t)
		})
	}
}

// editorBarMustExposeAField is the invariant, checked against the bar's own
// recorded layout.
func (p *probe) editorBarMustExposeAField(t *testing.T) {
	t.Helper()
	field := p.app.editorBar.FieldBox()
	if field.Dx() == 0 {
		t.Fatal("the editor bar did not record a field, so this test cannot see the layout")
	}
	if field.Dx() < minFieldW {
		t.Errorf("the editor field is %dpx wide, under the %dpx below which it is unusable", field.Dx(), minFieldW)
	}
	for label, box := range p.app.editorBar.ButtonBoxes() {
		if field.Overlaps(box) {
			t.Errorf("the field %v is covered by the %s button %v — the app's only input for a value is unreachable",
				field, label, box)
		}
	}
}

// TestEditorFieldTakesTypingAtEverySupportedSize is the user-visible half of the
// same property: a field that is visible but cannot be typed into is no better
// than one under the buttons.
func TestEditorFieldTakesTypingAtEverySupportedSize(t *testing.T) {
	for _, s := range []struct {
		name string
		w, h int
	}{{"declared minimum", appMinW, appMinH}, {"default", probeW, probeH}} {
		t.Run(s.name, func(t *testing.T) {
			p := newProbeWithFake(t, s.w, s.h)
			p.clickAt(gridColX(1), gridRowY(0))
			p.typeIn("x")
			if got := p.app.editorBar.Value(); !strings.HasSuffix(got, "x") {
				t.Errorf("typing produced %q, want the cell's value with an x appended", got)
			}
		})
	}
}
