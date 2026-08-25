// Package app owns FastView's UI-thread event loop and application state.
//
// Threading rule (plans.md §3): nothing here may block. All database work
// runs on goroutines launched via (*App).Go and mutates State under its
// lock before calling win.Invalidate().
package app

import (
	"image/color"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

type App struct {
	win *app.Window
	ops op.Ops
}

func New(win *app.Window) *App {
	return &App{win: win}
}

// Run drives the Gio event loop until the window is destroyed.
func (a *App) Run() error {
	a.win.Option(
		app.Title("FastView"),
		app.Size(unit.Dp(1440), unit.Dp(900)),
		app.MinSize(unit.Dp(1024), unit.Dp(640)),
	)
	for {
		switch e := a.win.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.FrameEvent:
			gtx := app.NewContext(&a.ops, e)
			a.layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// layout renders one frame. The full shell composition lands in P1-A2 (shell.go).
func (a *App) layout(gtx layout.Context) layout.Dimensions {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, color.NRGBA{R: 0x14, G: 0x16, B: 0x1A, A: 0xFF})
	return layout.Dimensions{Size: gtx.Constraints.Max}
}
