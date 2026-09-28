// Package app owns FastView's UI-thread event loop and application state.
//
// Threading rule (plans.md §3): nothing here may block. All database work
// runs on goroutines launched via (*App).Go; results are posted back with
// (*App).post and applied on the UI thread before the next frame.
package app

import (
	"context"
	"errors"
	"image/color"
	"path/filepath"
	"strconv"
	"time"

	gioapp "gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"fastview/internal/db"
	"fastview/internal/db/sqlite"
	"fastview/internal/ui"
	"fastview/internal/ui/theme"
)

const (
	pageSize = 500
	maxPages = 200 // 100k-row flick-scroll cap for G1; infinite scroll lands with C's scroll callbacks
)

type App struct {
	win   *gioapp.Window
	ops   op.Ops
	th    *material.Theme
	w     shellWidgets
	state State

	// Keyboard navigation state (ui.md §7). The app owns the cursors; the
	// widgets render them from props. zone is the Tab ring position.
	zone       focusZone
	toolbarIdx int
	sidebarKey string
	cellCol    int

	actions chan func()

	recents *Recents
	cache   *db.RowCache
	connSeq int

	grid      *ui.Grid
	sidebar   *ui.Sidebar
	statusbar *ui.Statusbar
	connect   *ui.Connect
	detail    *ui.RowDetail
	filterRow *ui.FilterRow
	errPanel  *ui.ErrorPanel
	confirm   *ui.ConfirmPanel
	menu      *ui.ContextMenu

	// hoverToolbar is the label of the toolbar button the pointer is over this
	// frame, "" for none. Read by HoveredToolbarButton, which exists for the
	// headless end-to-end tests so they can click a button by name.
	hoverToolbar string

	// editorBar is the always-visible cell editor at the foot of the grid
	// (P5-C4): an input field plus Save / Revert / Delete for the selected row.
	editorBar *ui.EditorBar
	// editDirty tracks whether the field differs from the stored value, so the
	// bar only offers Save when there is something to save.
	editDirty bool
	// editBusy is set while a save is in flight, to block a second submit.
	editBusy bool
	// menuItems mirrors what openRowMenu built, so dispatchMenu can act on the
	// clicked index without rebuilding the list (P5-C3).
	menuItems []ui.MenuItem

	// pendingAdvance is the row-selection nudge a committed edit applies once
	// the reloaded stream lands: 1 for Enter, -1 for Shift+Tab.
	pendingAdvance int

	// focusNewRow asks applyMouseGestures to point the field at the pending row
	// on the next frame. It cannot be done inline: insertRow runs during the
	// toolbar's layout, and a focus command issued mid-frame is overtaken by the
	// input-state snapshots Gio takes for the events already in flight.
	focusNewRow bool

	// editNewRow asks for the row a write just added to be adopted into the
	// editor bar and focused, once its rows have arrived. Inserting a row nobody
	// can then type into is half a feature, and the field does not take focus by
	// itself the way a click on a cell does.
	editNewRow bool

	// now is the app's clock: the frame time of the most recent layout. Anything
	// that needs a timestamp outside a layout — posting a status message, say —
	// uses this, so the whole app runs on one clock.
	now time.Time

	openArg string
}

// New builds the app; openArg is an optional datasource path from the CLI.
func New(win *gioapp.Window, openArg string) *App {
	a := &App{
		win:       win,
		th:        newTheme(),
		actions:   make(chan func(), 32),
		recents:   &Recents{},
		grid:      ui.NewGrid(),
		sidebar:   ui.NewSidebar(),
		statusbar: ui.NewStatusbar(),
		connect:   ui.NewConnect(),
		detail:    ui.NewRowDetail(),
		filterRow: ui.NewFilterRow(),
		errPanel:  ui.NewErrorPanel(),
		confirm:   ui.NewConfirmPanel(),
		menu:      ui.NewContextMenu(),
		editorBar: ui.NewEditorBar(),
		openArg:   openArg,
	}
	if r, err := LoadRecents(); err == nil {
		a.recents = r
	}
	a.cache = db.NewRowCache(a.fetchPage, 64)
	return a
}

// newTheme builds the material theme with FastView's warm dark palette
// so stock widgets (buttons, editors) match the custom-painted chrome.
//
// The shaper is not left as material.NewTheme's zero value. A zero text.Shaper
// builds itself with SYSTEM fonts only, and Gio's embedded collection is never
// loaded — so theme.FaceMono ("Go Mono") did not resolve and every grid cell,
// row-detail value, filter field and editor-bar field rendered in whatever
// proportional system font happened to be installed. ui.md §3 requires the
// embedded Go fonts, and pinning them here is also what makes rendering
// deterministic across machines, which the headless golden tests depend on.
//
// NoSystemFonts matters as much as the collection: with system fonts loaded the
// output would differ per machine, so goldens would never be stable.
func newTheme() *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(
		text.NoSystemFonts(),
		text.WithCollection(gofont.Collection()),
	)
	th.Palette.Bg = color.NRGBA(theme.Bg)
	th.Palette.Fg = color.NRGBA(theme.Text)
	th.Palette.ContrastBg = color.NRGBA(theme.Accent)
	th.Palette.ContrastFg = color.NRGBA(theme.Bg)
	return th
}

// fetchPage routes cache misses to the current connection.
func (a *App) fetchPage(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	c := a.state.Conn()
	if c == nil {
		return nil, errors.New("no connection")
	}
	return c.Page(ctx, q)
}

// Run drives the Gio event loop until the window is destroyed.
func (a *App) Run() error {
	a.win.Option(
		gioapp.Title("FastView"),
		gioapp.Size(unit.Dp(1440), unit.Dp(900)),
		gioapp.MinSize(unit.Dp(1024), unit.Dp(640)),
	)
	if a.openArg != "" {
		a.openSQLite(a.openArg)
	}
	for {
		switch e := a.win.Event().(type) {
		case gioapp.DestroyEvent:
			a.state.CloseConn()
			return e.Err
		case gioapp.FrameEvent:
			a.drainActions()
			gtx := gioapp.NewContext(&a.ops, e)
			a.layoutShell(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// Go runs fn off the UI goroutine inside the current query scope; switching
// tables or closing the connection cancels prior scopes.
func (a *App) Go(fn func(ctx context.Context)) {
	ctx, done := a.state.queryScope()
	go func() {
		defer done()
		fn(ctx)
	}()
}

// post schedules fn to run on the UI thread before the next frame.
func (a *App) post(fn func()) {
	select {
	case a.actions <- fn:
	default:
		go func() { a.actions <- fn }()
	}
}

func (a *App) drainActions() {
	for {
		select {
		case fn := <-a.actions:
			fn()
		default:
			return
		}
	}
}

// openSQLite connects to a SQLite file and loads its catalog asynchronously.
func (a *App) openSQLite(path string) {
	a.Go(func(ctx context.Context) {
		c, err := sqlite.Open(ctx, path)
		if err != nil {
			a.postConnErr(err)
			return
		}
		nodes, err := c.Catalog(ctx)
		if err != nil {
			c.Close()
			a.postConnErr(err)
			return
		}
		// A cancelled open — the user picked a second file before the first
		// finished — must not install its connection. Without this check a slow
		// first open lands after the second and silently wins.
		if ctx.Err() != nil {
			c.Close()
			return
		}
		label := filepath.Base(path)
		a.post(func() {
			// The sequence is bumped here, on the UI goroutine, rather than on the
			// worker: it is plain state on App and was being written across
			// goroutines with nothing synchronising it.
			a.connSeq++
			a.state.OpenConn(c, strconv.Itoa(a.connSeq), label, nodes)
			a.recents.Add("sqlite", path, label)
			_ = a.recents.Save()
			a.win.Invalidate()
		})
	})
}

func (a *App) postConnErr(err error) {
	msg := err.Error()
	a.post(func() {
		a.statusbar.ShowMessage(a.now, msg, true)
		a.win.Invalidate()
	})
	a.scheduleMessageFadeInvalidate()
}

// scheduleMessageFadeInvalidate forces a repaint just after the statusbar
// message finishes its hold+fade window, so the fade completes even if no
// other frame happens. Without it the message lingers on screen forever.
func (a *App) scheduleMessageFadeInvalidate() {
	go func() {
		time.Sleep(6*time.Second + 300*time.Millisecond)
		a.win.Invalidate()
	}()
}

// loadPages fetches pages of the active stream sequentially until short page,
// cap, cancellation, or a newer generation. Cache prefetch runs ±2 ahead.
func (a *App) loadPages(node db.Node, sortCol string, dir db.SortDir, filter, connID string, gen int) {
	key := db.CacheKey{ConnID: connID, Table: nodeKey(node), SortCol: sortCol, SortDir: dir, Filter: filter}
	a.Go(func(ctx context.Context) {
		for p := 0; p < maxPages; p++ {
			// A row the user is filling in lives at the end of the loaded set, so
			// paging would slide it up as pages landed underneath. Paging resumes
			// when the row is written or discarded.
			if a.state.PendingRow() >= 0 {
				return
			}
			t0 := time.Now()
			pg, err := a.cache.Get(ctx, key, p)
			ms := time.Since(t0).Milliseconds()
			if ctx.Err() != nil || a.state.Gen() != gen {
				return
			}
			if err != nil {
				msg := err.Error()
				a.post(func() { a.state.SetLoadError(gen, msg); a.win.Invalidate() })
				return
			}
			final := len(pg.Rows) < pageSize || p == maxPages-1
			a.post(func() { a.state.AppendPage(gen, pg.Rows, ms, final); a.win.Invalidate() })
			if final {
				return
			}
		}
	})
}

// restartStream re-issues the loader for the current selection and params.
func (a *App) restartStream() {
	gen := a.state.Refresh()
	snap := a.state.Snapshot()
	if !snap.HasSel || !snap.Connected {
		return
	}
	a.loadPages(snap.SelNode, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
}

// SetTitle updates the window title, e.g. "FastView — chinook.db".
func (a *App) SetTitle(dataSource string) {
	t := "FastView"
	if dataSource != "" {
		t = "FastView — " + dataSource
	}
	a.win.Option(gioapp.Title(t))
}
