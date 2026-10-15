// Command fastview is a fast database viewer for SQLite and Postgres.
//
// The window is a webview (Wails): the shell, the grid and every widget are
// TypeScript in frontend/, and this binary owns the connections, the queries
// and the native dialogs behind them.
package main

import (
	"embed"
	"log"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"fastview/internal/core"
)

//go:embed all:frontend/dist
var assets embed.FS

// version is stamped at build time via -ldflags "-X main.version=…". It must
// be a var, not a const: the linker silently ignores -X for constants, leaving
// a build that reports a stale version with no error.
var version = "0.1.0"

// windowWriteDelay is how long a drag has to settle before the geometry is
// written out. A resize fires hundreds of events and the file write is the only
// slow part.
const windowWriteDelay = 500 * time.Millisecond

func main() {
	svc := NewApp()
	stored := svc.windowState()

	app := application.New(application.Options{
		Name:        "FastView",
		Description: "A fast database viewer for SQLite and Postgres",
		Services:    []application.Service{application.NewService(svc)},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	svc.attach(app)

	width, height := core.DefaultWidth, core.DefaultHeight
	if stored.Width >= core.MinWidth && stored.Height >= core.MinHeight {
		width, height = stored.Width, stored.Height
	}

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "FastView",
		Width:     width,
		Height:    height,
		MinWidth:  core.MinWidth,
		MinHeight: core.MinHeight,
		// The window background matches the dark palette's Bg so a resize or a
		// slow first paint shows the app's own colour rather than white.
		BackgroundColour: application.NewRGB(0x12, 0x11, 0x10),
		URL:              "/",
	})

	// Window geometry is captured from the native events rather than reported by
	// the frontend: the webview cannot see a move it was not told about, and it
	// has no reason to be polling.
	save := debounce(func() {
		x, y := win.Position()
		w, h := win.Size()
		svc.saveWindowState(core.WindowState{
			X: x, Y: y, Width: w, Height: h, Placed: true,
			LastDir: svc.lastExportDir(),
		})
	}, windowWriteDelay)
	win.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) { save() })
	win.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) { save() })
	win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { save() })
	win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		// Restoring a position before the window manager has placed the window
		// is how you end up with one at 0,0; wait until it is realised.
		if stored.Placed {
			win.SetPosition(stored.X, stored.Y)
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// debounce collapses a burst of calls into one on the trailing edge: the last
// call within d is the one that runs.
func debounce(fn func(), d time.Duration) func() {
	var mu sync.Mutex
	var timer *time.Timer
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if timer != nil {
			timer.Stop()
		}
		timer = time.AfterFunc(d, fn)
	}
}
