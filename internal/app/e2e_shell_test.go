package app

import (
	"image"
	"image/color"
	"testing"

	"fastview/internal/db"
	"fastview/internal/ui/theme"
)

// TestHarnessRendersAFrame is the floor: the probe must produce a real, mostly
// dark window with the connect screen's background painted. If headless
// rendering silently produced a blank or transparent frame, every later
// assertion would pass vacuously.
func TestHarnessRendersAFrame(t *testing.T) {
	p := newProbe(t, 1200, 800)
	p.warm()
	bg := theme.Bg
	p.assertPixel(4, 4, color.RGBA{R: bg.R, G: bg.G, B: bg.B, A: bg.A}, "connect screen background")
	// The window is not uniformly one colour, so something was actually drawn.
	whole := p.litCount(p.img.Bounds())
	if whole == 0 {
		t.Error("the frame is a single flat colour — nothing was rendered")
	}
}

// TestHarnessOpensTheFakeDatabase proves the async connect path completes under
// the probe: openSQLite runs on a goroutine and posts its result, so the probe
// has to pump frames for it to land.
func TestHarnessOpensTheFakeDatabase(t *testing.T) {
	p := newProbeWithFake(t, 1200, 800)
	p.pump("the fake connection to open", func() bool {
		return p.snap().Connected
	}, 200)

	sn := p.snap()
	if !sn.Connected {
		t.Fatal("not connected after pumping")
	}
	if sn.View != viewBrowse {
		t.Errorf("view = %v, want browse", sn.View)
	}
	if len(sn.Nodes) == 0 {
		t.Error("the catalog is empty")
	}
}

// firstEditable returns the first table the write path can address.
func firstEditable(nodes []db.Node) db.Node {
	for _, n := range nodes {
		if _, ok := db.Editable(n); ok {
			return n
		}
	}
	return db.Node{}
}

var _ = image.Point{}
