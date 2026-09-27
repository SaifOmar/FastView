package app

import (
	"image"
	"testing"

	"gioui.org/font"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

// The theme must resolve the two faces ui.md §3 names.
//
// material.NewTheme leaves Shaper as a zero text.Shaper, which builds itself
// with SYSTEM fonts only (text/shaper.go:277) and never loads Gio's embedded
// collection. So theme.FaceMono ("Go Mono") silently fell back to a
// proportional system face, and every grid cell, row-detail value, filter field
// and editor-bar field rendered in the wrong typeface — with no error anywhere,
// which is why it survived every review.
func TestThemeResolvesBothFaces(t *testing.T) {
	th := newTheme()
	if th.Shaper == nil {
		t.Fatal("the theme has no shaper")
	}
	for _, face := range []font.Font{theme.FaceSans, theme.FaceMono} {
		if !faceLoads(t, th, face) {
			t.Errorf("face %q does not load; it is not in the shaper's collection", face.Typeface)
		}
	}
}

// faceLoads reports whether the shaper can render anything at all in this face.
func faceLoads(t *testing.T, th *material.Theme, face font.Font) bool {
	t.Helper()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(400, 60)),
	}
	gtx.Constraints.Min = gtx.Constraints.Max
	l := material.Body2(th, "iiiiiiiiii")
	l.Font = face
	l.MaxLines = 1
	dims := l.Layout(gtx)
	return dims.Size.X > 0
}

// The pixel-level check: FaceSans and FaceMono must render differently. A
// shape-level assertion can pass while the painted glyphs are identical, if the
// shaper names a face it does not actually have.
func TestMonoIsVisuallyDistinctFromSans(t *testing.T) {
	win, err := headless.NewWindow(400, 60)
	if err != nil {
		t.Skipf("headless rendering unavailable: %v", err)
	}
	defer win.Release()
	th := newTheme()

	sansImg := renderFace(t, win, th, theme.FaceSans)
	monoImg := renderFace(t, win, th, theme.FaceMono)
	if !imagesDiffer(sansImg, monoImg) {
		t.Error("FaceSans and FaceMono render identically — the mono face is not applied")
	}
}

func renderFace(t *testing.T, win *headless.Window, th *material.Theme, face font.Font) *image.RGBA {
	t.Helper()
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(400, 60)),
	}
	gtx.Constraints.Min = gtx.Constraints.Max
	l := material.Body2(th, "iiiiiiiiii mmm")
	l.Font = face
	l.MaxLines = 1
	l.Layout(gtx)
	if err := win.Frame(&ops); err != nil {
		t.Fatalf("frame: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 400, 60))
	if err := win.Screenshot(img); err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	ops.Reset()
	return img
}

// TestFontFixIsLoadBearing guards the fix itself: if the pinned shaper rendered
// the same as the old zero-value one, the change would be cosmetic and could be
// reverted by anyone who did not notice.
func TestFontFixIsLoadBearing(t *testing.T) {
	win, err := headless.NewWindow(400, 60)
	if err != nil {
		t.Skipf("headless rendering unavailable: %v", err)
	}
	defer win.Release()

	// Exactly what newTheme used to produce: material's zero-value shaper.
	old := material.NewTheme()
	old.Palette.Bg = newTheme().Palette.Bg

	before := renderFace(t, win, old, theme.FaceMono)
	after := renderFace(t, win, newTheme(), theme.FaceMono)
	if !imagesDiffer(before, after) {
		t.Error("the pinned shaper renders identically to material's zero value; the fix is not load-bearing")
	}
}

func imagesDiffer(a, b *image.RGBA) bool {
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return true
			}
		}
	}
	return false
}
