package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// headless drives a real Gio frame with a real input.Router, so widget layout
// and input plumbing are exercised rather than stubbed.
type headless struct {
	gtx    layout.Context
	router *input.Router
}

func newHeadless(t *testing.T, w, h int) *headless {
	t.Helper()
	router := new(input.Router)
	gtx := layout.Context{
		Ops:         new(op.Ops),
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(w, h)),
		Now:         time.Now(),
	}
	return &headless{gtx: gtx, router: router}
}

// frame advances the clock, commits the input areas the preceding layout
// registered, and resets ops for the next one — Gio's own frame sequence.
func (hl *headless) frame() {
	hl.gtx.Now = hl.gtx.Now.Add(time.Millisecond)
	hl.router.Frame(hl.gtx.Ops)
	hl.gtx.Ops.Reset()
	hl.gtx.Source = hl.router.Source()
}

// testTheme is a minimal theme for headless layout: the widgets only need a
// palette, and a headless frame has no window to resolve one from.
func testTheme() *material.Theme { return material.NewTheme() }
