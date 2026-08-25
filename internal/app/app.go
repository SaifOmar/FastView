// Package app owns FastView's UI-thread event loop and application state.
//
// Threading rule (plans.md §3): nothing here may block. All database work
// runs on goroutines launched via (*App).Go; results mutate State under its
// lock, and completion calls win.Invalidate().
package app

import (
	"context"

	"gioui.org/app"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"fastview/internal/db"
)

type App struct {
	win   *app.Window
	ops   op.Ops
	th    *material.Theme
	w     shellWidgets
	state State
}

func New(win *app.Window) *App {
	return &App{win: win, th: material.NewTheme()}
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
			a.state.CloseConn()
			return e.Err
		case app.FrameEvent:
			gtx := app.NewContext(&a.ops, e)
			a.layoutShell(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// Go runs fn off the UI goroutine inside the current query scope; switching
// tables or closing the connection canciles prior scopes. fn must only touch
// State under lock. Invalidate fires when it returns so mutations repaint.
func (a *App) Go(fn func(ctx context.Context)) {
	ctx, done := a.state.queryScope()
	go func() {
		defer done()
		fn(ctx)
		a.win.Invalidate()
	}()
}

// OpenConn adopts a live connection and makes it current, cancelling any
// in-flight queries of the previous one. UI-thread only.
func (a *App) OpenConn(c db.Conn, dsLabel string) {
	a.state.OpenConn(c, dsLabel)
	a.SetTitle(dsLabel)
	a.win.Invalidate()
}

// SelectNode switches the active catalog node (table/view), cancelling any
// in-flight queries for the previous one. UI-thread only.
func (a *App) SelectNode(n db.Node) {
	a.state.Select(n)
	a.win.Invalidate()
}

// SetTitle updates the window title, e.g. "FastView — chinook.db".
func (a *App) SetTitle(dataSource string) {
	t := "FastView"
	if dataSource != "" {
		t = "FastView — " + dataSource
	}
	a.win.Option(app.Title(t))
}
