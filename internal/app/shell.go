// Shell composition: connect screen pre-connection; toolbar | sidebar | grid
// (+filter row, detail pane) | statusbar once browsing. Placeholder chrome
// from P1-A2 is replaced here by C's real widgets (gate G1).
package app

import (
	"image"
	"image/color"
	"strconv"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"fastview/internal/db"
	"fastview/internal/ui"
	"fastview/internal/ui/theme"
)

type shellWidgets struct {
	btnOpen    widget.Clickable
	btnExport  widget.Clickable
	btnRefresh widget.Clickable
	// Row and cell actions (P5-C3, mouse-first). The write path is reachable
	// from the toolbar so a user who never right-clicks can still do
	// everything; the context menu is the faster route once discovered.
	btnInfo   widget.Clickable
	btnInsert widget.Clickable
	btnDelete widget.Clickable
}

// toolbarButtons is the toolbar's activation order for the keyboard cursor
// (ui.md §7). Must stay in sync with the button layout in layoutToolbar.
var toolbarButtons = []string{"open", "export", "refresh", "info", "insert", "delete"}

func (a *App) layoutShell(gtx layout.Context) layout.Dimensions {
	// The app's clock. Everything time-driven outside a layout — a status message
	// posted from a worker, an export filename — reads this, so the whole app
	// runs on the frame clock. It has to be set here: without it a.ShowMessage
	// stamps the zero time, messageAlpha sees a ~2000-year-old message, returns
	// 0, and the status bar silently paints nothing at all. Every refusal the app
	// reports — "name is NOT NULL", "select a row first", a filter rejection —
	// was invisible because of that one missing assignment.
	a.now = gtx.Now
	// Mouse gestures are applied at the top of the frame, before anything reads
	// input. They used to be applied just after the grid's layout, and that made
	// the field unfocusable: a key.FocusCmd issued mid-frame is overtaken by the
	// events already being delivered, because Gio snapshots the input state for
	// each of them and the last snapshot wins (io/input/router.go:326). A click
	// therefore loaded the value into the bar and left it unable to receive a
	// keystroke. Issuing the focus change before the frame's events are read is
	// what the keyboard paths already do, and it is the only ordering that
	// sticks.
	a.applyMouseGestures(gtx)
	a.handleKeys(gtx)
	snap := a.state.Snapshot()
	if snap.View == viewConnect || !snap.Connected {
		// Focus the path field whenever the connect screen is up, and the card
		// takes focus on its own as soon as the app opens. The field's FocusCmd
		// is issued here, at the top of a frame, because a focus command issued
		// from inside a layout is overtaken by the input-state snapshots Gio takes
		// for the events already in flight.
		if !gtx.Focused(a.connect.EditorTag()) {
			gtx.Execute(key.FocusCmd{Tag: a.connect.EditorTag()})
		}
		// The status bar comes with the connect screen. A failed open reports
		// through it, and without this a connection error was reported into a
		// status bar that was never laid out — so opening the wrong file, or a
		// directory, or a truncated one, rendered a frame identical to the one
		// before the click. The user got no signal at all.
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, a.layoutConnectScreen),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.layoutStatusbar(gtx, snap)
			}),
		)
	}
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(a.layoutToolbar),
		layout.Flexed(1, a.layoutBody),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.layoutStatusbar(gtx, snap)
		}),
	)
	// The context menu paints over the whole shell (P5-C3), and the confirm
	// dialog over that, so the two never stack.
	menuWasOpen := a.menu.IsOpen()
	a.menu.Layout(gtx, a.th)
	// A click on the scrim closes the menu. Read after Layout because the scrim's
	// area is only registered by it; the menu stays open when the press landed on
	// one of its own rows, which claim the event first.
	if menuWasOpen && a.menu.HandleDismiss(gtx, a.menu.ScrimTag()) {
		a.win.Invalidate()
	}
	a.confirm.Layout(gtx, a.th)
	// Menu clicks are dispatched here, after layout, where the clipboard and
	// editor calls have a layout.Context to work with.
	if i, ok := a.menu.TakePending(); ok {
		a.dispatchMenu(gtx, i)
	}
	return dims
}

// handleKeys processes the window-level keyboard map (ui.md §7). Every
// zone-scoped binding is gated on the active focus zone, so grid keys never
// fire while the filter editor holds focus, and Gio's own Tab traversal is
// deliberately superseded: the platform walks every registered event.Op tag
// (app/window.go:685), which here would mean every visible grid row.
func (a *App) handleKeys(gtx layout.Context) {
	// An open confirm dialog captures everything. This must come first: the
	// Delete key that opened it would otherwise reach the grid and re-fire.
	if a.confirm.Open() {
		a.confirm.HandleKeys(gtx)
		return
	}
	// An open context menu is transient: Escape and the arrow keys move within
	// it, and nothing behind it responds to a stray Enter.
	if a.menu.IsOpen() {
		if a.pressed(gtx, key.Filter{Name: key.NameEscape}) {
			a.menu.Close()
			a.win.Invalidate()
		}
		return
	}
	// The editor bar's field captures Enter and Escape, and the arrow keys, so
	// they act on the caret rather than moving the grid's selection.
	if gtx.Focused(a.editorBar.EditorTag()) {
		a.handleEditorKeys(gtx)
		return
	}
	// Clicking the filter editor gives it Gio focus directly, bypassing the Tab
	// ring. Syncing here keeps the zone and the real focus in agreement, so grid
	// arrow keys are never typed into the fragment box.
	if gtx.Focused(a.filterRow.EditorTag()) {
		a.zone = zoneFilter
	}
	a.handleGlobalKeys(gtx)
	if snap := a.state.Snapshot(); snap.View == viewConnect || !snap.Connected {
		return // shell zones do not exist on the connect screen
	}
	switch a.zone {
	case zoneToolbar:
		a.handleToolbarKeys(gtx)
	case zoneSidebar:
		a.handleSidebarKeys(gtx)
	case zoneGrid:
		a.handleGridKeys(gtx)
	}
}

// handleGlobalKeys handles the bindings that work in any zone. Ctrl+E and
// F5/Ctrl+R are here rather than in the grid zone because ui.md §7 does not
// scope them to the grid, and exporting or refreshing from the sidebar is
// what a user reaching for those keys expects.
func (a *App) handleGlobalKeys(gtx layout.Context) {
	snap := a.state.Snapshot()
	dataReady := snap.Connected && snap.HasSel

	// Tab name must be explicit: Gio only matches side-effect keys such as Tab
	// through a filter that names them (io/key/key.go:30). One filter with Shift
	// optional, then branch on what was actually held: two filters would both
	// match a plain Tab, and the zone would advance and immediately come back.
	if mods, ok := a.pressedMods(gtx, key.Filter{Name: key.NameTab, Optional: key.ModShift}); ok {
		a.cycleZone(gtx, mods&key.ModShift != 0)
	}
	if a.pressed(gtx, key.Filter{Name: "O", Required: key.ModShortcut}) {
		a.state.SetView(viewConnect)
		// Release the editor field. Every cell click focuses it, and
		// handleKeys returns early while it holds focus, so without this the
		// connect card came up with the keyboard still in the (now invisible)
		// field and nothing could be typed into the path box.
		gtx.Execute(key.FocusCmd{Tag: nil})
		a.win.Invalidate()
	}
	if a.pressed(gtx, key.Filter{Name: "F", Required: key.ModShortcut}) {
		a.setZone(gtx, zoneFilter)
	}
	if a.pressed(gtx, key.Filter{Name: "E", Required: key.ModShortcut}) && dataReady {
		a.exportCSV()
	}
	if a.pressed(gtx, key.Filter{Name: key.NameF5}) ||
		a.pressed(gtx, key.Filter{Name: "R", Required: key.ModShortcut, Optional: key.ModShift}) {
		a.refreshCurrent()
	}
}

// cycleZone moves the Tab ring one step and syncs real Gio focus, which only
// the filter editor needs — elsewhere the shell handles keys directly.
func (a *App) cycleZone(gtx layout.Context, back bool) {
	a.setZone(gtx, nextZone(a.zone, back))
}

// setZone applies a zone change: the filter editor gains Gio focus on entry so
// it receives text, and loses it on exit so arrow keys reach the grid instead
// of being typed into the fragment box.
func (a *App) setZone(gtx layout.Context, z focusZone) {
	a.zone = z
	if z == zoneFilter {
		gtx.Execute(key.FocusCmd{Tag: a.filterRow.EditorTag()})
	} else {
		gtx.Execute(key.FocusCmd{Tag: nil})
	}
	a.win.Invalidate()
}

// pressed drains a key filter and reports whether a key press (not release)
// matched. Draining in a loop matters: two filters can both match one event,
// and Gio delivers to every match.
func (a *App) pressed(gtx layout.Context, f key.Filter) bool {
	_, hit := a.pressedMods(gtx, f)
	return hit
}

// pressedMods drains a key filter and reports the modifiers carried by the press
// it matched.
//
// This exists because Gio's key.Filter cannot express "Shift must not be held".
// A modifier in Optional is *allowed but not required* (io/input/key.go:274), so
// {Name:"C", Required:ModShortcut, Optional:ModShift} also matches a plain Ctrl+C
// and, checked first, shadows the filter meant for Ctrl+C alone. That made Tab a
// no-op — plain Tab matched both the forward and the backward filter, so the zone
// advanced and came straight back — and made plain Ctrl+C copy the whole row
// instead of the cell under the cursor. Reading the modifiers off the matched
// event is the only way to tell those chords apart.
func (a *App) pressedMods(gtx layout.Context, f key.Filter) (key.Modifiers, bool) {
	var mods key.Modifiers
	hit := false
	for {
		ev, ok := gtx.Event(f)
		if !ok {
			break
		}
		if e, isKey := ev.(key.Event); isKey && e.State == key.Press {
			// Prefer the modifiers of a press: a release of the same chord also
			// matches the filter, and taking the last one read would let a bare
			// release of an unmodified key overwrite a shifted press.
			mods, hit = e.Modifiers, true
		}
	}
	return mods, hit
}

// handleToolbarKeys drives the toolbar button cursor (ui.md §7 amendment).
//
// The arrow-key path is a keyboard convenience over a toolbar that is
// mouse-first: every button is a real widget.Clickable, so clicking always
// works and this only adds Enter activation for the focused one.
func (a *App) handleToolbarKeys(gtx layout.Context) {
	enabled := a.toolbarEnabled()
	if a.pressed(gtx, key.Filter{Name: key.NameDownArrow}) ||
		a.pressed(gtx, key.Filter{Name: key.NameRightArrow}) {
		a.moveToolbarCursor(1, enabled)
	}
	if a.pressed(gtx, key.Filter{Name: key.NameUpArrow}) ||
		a.pressed(gtx, key.Filter{Name: key.NameLeftArrow}) {
		a.moveToolbarCursor(-1, enabled)
	}
	if a.pressed(gtx, key.Filter{Name: key.NameReturn}) ||
		a.pressed(gtx, key.Filter{Name: key.NameEnter}) {
		a.activateToolbar(gtx, a.toolbarIdx)
		a.win.Invalidate()
	}
}

// toolbarEnabled reports, per toolbar button, whether its action can apply
// right now. The keyboard cursor skips disabled buttons so Enter cannot fire a
// no-op; the buttons themselves render greyed but stay clickable so a
// right-click-style explanation can be shown.
func (a *App) toolbarEnabled() map[int]bool {
	snap := a.state.Snapshot()
	dataReady := snap.Connected && snap.HasSel
	hasRow := dataReady && snap.SelRow >= 0 && snap.SelRow < len(snap.Rows)
	_, writable := db.Editable(snap.SelNode)
	return map[int]bool{
		0: true,               // Open…
		1: dataReady,          // Export CSV
		2: dataReady,          // Refresh
		3: hasRow,             // Row info
		4: writable,           // Insert row
		5: writable && hasRow, // Delete row
	}
}

// activateToolbar performs button idx's action. Shared by the click handler and
// the Enter key so the two cannot drift apart.
func (a *App) activateToolbar(gtx layout.Context, idx int) {
	snap := a.state.Snapshot()
	enabled := a.toolbarEnabled()
	if idx < 0 || idx >= len(toolbarButtons) || !enabled[idx] {
		return
	}
	switch toolbarButtons[idx] {
	case "open":
		a.state.SetView(viewConnect)
	case "export":
		a.exportCSV()
	case "refresh":
		a.refreshCurrent()
	case "info":
		a.toggleDetail()
	case "insert":
		a.insertRow(gtx)
	case "delete":
		a.deleteSelectedRow(gtx)
	}
	_ = snap
}

func (a *App) moveToolbarCursor(delta int, enabled map[int]bool) {
	next := a.toolbarIdx
	for range toolbarButtons {
		next = clampInt(next+delta, 0, len(toolbarButtons)-1)
		if enabled[next] {
			break
		}
		// Reached an end without finding an enabled button: stay put rather
		// than parking the cursor on something Enter cannot activate.
		if (delta > 0 && next == len(toolbarButtons)-1) ||
			(delta < 0 && next == 0) {
			return
		}
	}
	a.toolbarIdx = next
	a.win.Invalidate()
}

// handleSidebarKeys drives the sidebar row cursor (ui.md §7 amendment).
func (a *App) handleSidebarKeys(gtx layout.Context) {
	props := a.sidebarProps()
	if a.pressed(gtx, key.Filter{Name: key.NameDownArrow}) {
		a.stepSidebar(1, props)
	}
	if a.pressed(gtx, key.Filter{Name: key.NameUpArrow}) {
		a.stepSidebar(-1, props)
	}
	if a.pressed(gtx, key.Filter{Name: key.NameHome}) {
		a.setSidebarKey(a.sidebar.CursorEdge(props, false))
	}
	if a.pressed(gtx, key.Filter{Name: key.NameEnd}) {
		a.setSidebarKey(a.sidebar.CursorEdge(props, true))
	}
	if a.pressed(gtx, key.Filter{Name: key.NameRightArrow}) {
		a.sidebar.CursorToggle(props, a.sidebarKey)
		a.win.Invalidate()
	}
	if a.pressed(gtx, key.Filter{Name: key.NameLeftArrow}) {
		a.sidebar.CursorToggle(props, a.sidebarKey)
		a.win.Invalidate()
	}
	if a.pressed(gtx, key.Filter{Name: key.NameReturn}) ||
		a.pressed(gtx, key.Filter{Name: key.NameEnter}) {
		if n, ok := a.sidebar.CursorActivate(props, a.sidebarKey); ok {
			a.selectNode(n)
		}
	}
}

// setSidebarKey moves the keyboard cursor to an explicit row, as Home/End do.
// An empty key means the tree has no rows to point at, so the cursor stays put.
func (a *App) setSidebarKey(key string) {
	if key == "" || key == a.sidebarKey {
		return
	}
	a.sidebarKey = key
	a.win.Invalidate()
}

// stepSidebar moves the sidebar cursor, seeding it onto the first row when
// nothing is under it yet.
func (a *App) stepSidebar(delta int, props ui.SidebarProps) {
	if a.sidebarKey == "" {
		a.setSidebarKey(a.sidebar.CursorEdge(props, false))
		return
	}
	a.setSidebarKey(a.sidebar.CursorStep(props, a.sidebarKey, delta))
}

// handleEditorKeys routes keys while the editor bar's field holds focus
// (P5-C4). The field itself owns the caret keys, so this only adds the two
// form-style shortcuts: Enter saves, Escape reverts.
func (a *App) handleEditorKeys(gtx layout.Context) {
	if a.pressed(gtx, key.Filter{Name: key.NameReturn}) ||
		a.pressed(gtx, key.Filter{Name: key.NameEnter}) {
		a.saveFromBar(gtx, 0)
		return
	}
	if a.pressed(gtx, key.Filter{Name: key.NameEscape}) {
		a.revertFromBar(gtx)
		gtx.Execute(key.FocusCmd{Tag: nil})
	}
}

// handleGridKeys drives row and cell cursors plus the grid-scoped copy
// shortcuts (ui.md §7). Keys that ui.md leaves unscoped (export, refresh,
// connect, filter focus) are handled globally instead. The filter zone has no
// bindings of its own: Esc deliberately stays with the filter row, which
// reverts a pending edit and clears the filter (ui.md §4.5). Giving Esc a
// second meaning would fire both, since Gio delivers an event to every
// matching filter.
func (a *App) handleGridKeys(gtx layout.Context) {
	snap := a.state.Snapshot()
	rows := len(snap.Rows)
	cols := len(snap.SelNode.Columns)

	switch {
	case a.pressed(gtx, key.Filter{Name: key.NameDownArrow}):
		a.setSelRow(clampRow(snap.SelRow, 1, rows))
	case a.pressed(gtx, key.Filter{Name: key.NameUpArrow}):
		a.setSelRow(clampRow(snap.SelRow, -1, rows))
	// Paging moves the *selection*, not just the viewport. Scrolling the view alone
	// did nothing observable: EnsureRowVisible pulls the view straight back to the
	// selection on the next frame, so both keys were dead. Moving the selection is
	// also what a spreadsheet does, and what makes the keys worth having.
	case a.pressed(gtx, key.Filter{Name: key.NamePageDown}):
		a.setSelRow(clampRow(snap.SelRow, a.grid.VisibleRows(), rows))
	case a.pressed(gtx, key.Filter{Name: key.NamePageUp}):
		a.setSelRow(clampRow(snap.SelRow, -a.grid.VisibleRows(), rows))
	case a.pressed(gtx, key.Filter{Name: key.NameHome}):
		a.setSelRow(0)
	case a.pressed(gtx, key.Filter{Name: key.NameEnd}):
		a.setSelRow(rows - 1)
	case a.pressed(gtx, key.Filter{Name: key.NameRightArrow}):
		a.setCellCol(clampCol(a.cellCol, 1, cols))
	case a.pressed(gtx, key.Filter{Name: key.NameLeftArrow}):
		a.setCellCol(clampCol(a.cellCol, -1, cols))
	case a.pressed(gtx, key.Filter{Name: key.NameF2}):
		a.beginCellEdit(gtx, false) // edit the cursor cell, prefilled
	// Gio has no key.NameInsert: xkb_unix.go maps the numpad key to
	// NameDeleteForward and explicitly does not support XKB_KEY_KP_Insert.
	// The Insert key is not a named key in Gio at all, so Ctrl+I is the
	// binding — the one chord that reaches the same intent on every layout.
	case a.pressed(gtx, key.Filter{Name: "I", Required: key.ModShortcut}):
		if a.editBusy {
			// A write is in flight. The bar's Save and Delete grey out for this
			// reason; the keys were not gated, so a second write could be queued
			// behind the first and the two would race for the reload.
			a.postMsg("wait for the current write to finish", true)
			break
		}
		a.insertRow(gtx)
	// NameDeleteForward is the forward Delete key (not Backspace), which is
	// what "delete this row" should mean. Backspace keeps its text-editing role
	// inside the inline editor.
	case a.pressed(gtx, key.Filter{Name: key.NameDeleteForward}):
		if a.editBusy {
			a.postMsg("wait for the current write to finish", true)
			break
		}
		a.deleteSelectedRow(gtx)
	case a.pressed(gtx, key.Filter{Name: key.NameReturn}),
		a.pressed(gtx, key.Filter{Name: key.NameEnter}):
		// Enter opens the row inspector, the keyboard counterpart to the
		// toolbar's Row info button and the context menu's "Row info". Enter
		// deliberately does NOT edit a cell: double-click is the mouse path for
		// that, and Enter while editing still commits, so giving Enter two
		// meanings in the same zone would be ambiguous.
		if snap.SelRow >= 0 {
			a.toggleDetail()
		}
	// One filter with Shift optional, then branch on it. Checked as two
	// filters, the Shift-optional one matches a plain Ctrl+C first and Ctrl+C
	// ends up copying the whole row.
	case func() bool {
		mods, ok := a.pressedMods(gtx, key.Filter{Name: "C", Required: key.ModShortcut, Optional: key.ModShift})
		if !ok {
			return false
		}
		if mods&key.ModShift != 0 {
			a.copySelectedRow(gtx) // Shift+Ctrl+C: whole row as TSV
		} else {
			a.copySelectedCell(gtx) // Ctrl+C: the cell under the cursor
		}
		return true
	}():
	}
}

// setSelRow moves the row selection and scrolls it into view. A no-op when the
// index does not change, so holding an arrow key does not repaint forever.
// discardPendingIfLeavingRow drops an unfinished row when the selection moves off
// it. Leaving the row is the user changing their mind, exactly as Revert is, and
// silently doing it keeps the promise that an unfinished row is never written.
func (a *App) discardPendingIfLeavingRow(next int) {
	p := a.state.PendingRow()
	if p < 0 || next == p {
		return
	}
	if row, ok := a.state.EndInsert(); ok {
		a.cellCol = -1
		a.state.SetSelRow(row)
		a.editorBar.ClearField()
	}
}

func (a *App) setSelRow(i int) {
	snap := a.state.Snapshot()
	if i == snap.SelRow {
		return
	}
	a.discardPendingIfLeavingRow(i)
	a.state.SetSelRow(i)
	// The detail pane is left open and follows the selection: layoutDetail reads
	// the selected row every frame, so it already tracks a move. Closing it was
	// the only thing that happened, which meant the one gesture a user reaches
	// for to look at the next row destroyed the pane.
	a.grid.EnsureRowVisible(i)
	a.win.Invalidate()
}

// setCellCol moves the cell cursor and scrolls it into view, now that columns
// can sit outside the viewport (P4-C2). A no-op when the column does not
// change, so holding an arrow key does not repaint forever.
func (a *App) setCellCol(i int) {
	if i == a.cellCol {
		return
	}
	// Moving off a cell of a row being filled in must not lose what was typed
	// into it, so the value is captured on the way out.
	if a.state.PendingRow() >= 0 {
		a.capturePendingCell(a.state.Snapshot())
	}
	a.cellCol = i
	a.grid.EnsureCellVisible(i)
	a.win.Invalidate()
}

// refreshCurrent re-issues the active stream, keeping sort and filter. The
// keyboard and toolbar paths share it so F5, Ctrl+R and the button cannot
// drift apart.
func (a *App) refreshCurrent() {
	snap := a.state.Snapshot()
	if !snap.Connected || !snap.HasSel {
		return
	}
	a.cache.InvalidateConn(snap.ConnID)
	gen := a.state.Refresh()
	a.loadPages(snap.SelNode, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
}

// copySelectedCell copies the single cell under the row/cell cursor (ui.md §7:
// Ctrl+C copies the selected cell). With no cell cursor it falls back to the
// first column rather than refusing to copy anything.
func (a *App) copySelectedCell(gtx layout.Context) {
	snap := a.state.Snapshot()
	if snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
		return
	}
	row := snap.Rows[snap.SelRow]
	if len(row) == 0 {
		return
	}
	col := a.cellCol
	if col < 0 || col >= len(row) {
		col = 0
	}
	CopyText(gtx, string(row[col]))
}

// clampInt is the shared [0, max] clamp used by the toolbar cursor.
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (a *App) copySelectedRow(gtx layout.Context) {
	snap := a.state.Snapshot()
	if snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
		return
	}
	CopyCellsTSV(gtx, snap.Rows[snap.SelRow])
}

func (a *App) layoutConnectScreen(gtx layout.Context) layout.Dimensions {
	recs := a.recents.List()
	entries := make([]ui.RecentEntry, len(recs))
	for i, r := range recs {
		entries[i] = ui.RecentEntry{Kind: r.Kind, Path: r.Path}
	}
	// Fill the entire window background before centering the card.
	fillRect(gtx, theme.Bg)
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// 512 so the card lands at its 480px spec width with 16px margins;
		// the card centers itself vertically inside (ui.md §4.3).
		gtx.Constraints.Max.X = min(gtx.Dp(unit.Dp(512)), gtx.Constraints.Max.X)
		return a.connect.Layout(gtx, a.th, ui.ConnectProps{
			Recents:        entries,
			Validate:       ui.ValidateSQLitePath,
			OnOpen:         a.openSQLite,
			OnSelectRecent: a.connect.SetPath,
		})
	})
}

func (a *App) layoutToolbar(gtx layout.Context) layout.Dimensions {
	h := gtx.Metric.Dp(theme.ToolbarH)
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Constraints.Max.X, h))
	fillRect(gtx, theme.Surface)

	enabled := a.toolbarEnabled()

	// Clicks dispatch through the same path as the Enter key, so a button and
	// its shortcut can never behave differently.
	clicks := []*widget.Clickable{
		&a.w.btnOpen, &a.w.btnExport, &a.w.btnRefresh,
		&a.w.btnInfo, &a.w.btnInsert, &a.w.btnDelete,
	}
	for i, b := range clicks {
		if !b.Clicked(gtx) {
			continue
		}
		// A greyed button still gets clicked, and says why rather than doing
		// nothing: the reason is usually "this table has no primary key", which
		// is the one thing a first-time user cannot guess.
		if !enabled[i] {
			a.postMsg(a.toolbarDisabledReason(i), true)
			a.win.Invalidate()
			continue
		}
		a.activateToolbar(gtx, i)
	}

	// Reset per frame: hoverToolbar is read by the headless tests, and a value
	// carried over from last frame would report a button as still hovered after
	// the pointer had left it.
	a.hoverToolbar = ""
	btn := func(c *widget.Clickable, label string, enabled, focused bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			if c.Hovered() {
				a.hoverToolbar = label
			}
			h := gtx.Dp(unit.Dp(28))
			gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
			bg := theme.SurfaceHi
			if enabled && c.Pressed() {
				bg = theme.Accent
			} else if enabled && c.Hovered() {
				bg = theme.Border
			}
			fg := theme.TextDim // disabled affordance until data is loaded
			if enabled {
				fg = theme.Text
			}
			if enabled && c.Pressed() {
				fg = theme.Bg
			}
			// Clickable owns the full button rect — no dead margin ring.
			c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
				fillRect(gtx, bg)
				stack.Pop()
				// Keyboard cursor ring (ui.md §2), drawn outside the fill
				// clip so it reads as a full 1px outline.
				if focused {
					ui.FocusRingRRect(gtx, gtx.Constraints.Max.X, h, gtx.Dp(theme.Radius), theme.Accent)
				}
				return ui.CenteredLabel(gtx, a.th, label, h, fg)
			})
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}
	}
	// Buttons sit on the 12px left margin, vertically centered in the 48dp
	// bar; the slot returns its full size so nothing downstream shifts.
	btnH := gtx.Dp(unit.Dp(28))
	rowY := (h - btnH) / 2
	focusedBtn := func(i int) bool { return a.zone == zoneToolbar && a.toolbarIdx == i }
	row := op.Offset(image.Pt(gtx.Dp(theme.Sp12), rowY)).Push(gtx.Ops)
	// Left group: connection and data. Right group: the row actions, pushed to
	// the far side of the toolbar so the write path reads as its own cluster.
	layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(90))
			return btn(&a.w.btnOpen, "Open…", true, focusedBtn(0))(gtx)
		}),
		layout.Rigid(gap(theme.Sp8)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(120))
			return btn(&a.w.btnExport, "Export CSV", enabled[1], focusedBtn(1))(gtx)
		}),
		layout.Rigid(gap(theme.Sp8)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(100))
			return btn(&a.w.btnRefresh, "Refresh", enabled[2], focusedBtn(2))(gtx)
		}),
		// Spacer pushes the row actions to the trailing edge. A Flexed gap
		// collapses to nothing when the window is too narrow, so the actions
		// stay reachable at any size.
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(0, 0)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(80))
			return btn(&a.w.btnInfo, "Row info", enabled[3], focusedBtn(3))(gtx)
		}),
		layout.Rigid(gap(theme.Sp8)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(100))
			return btn(&a.w.btnInsert, "Insert row", enabled[4], focusedBtn(4))(gtx)
		}),
		layout.Rigid(gap(theme.Sp8)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(unit.Dp(100))
			return btn(&a.w.btnDelete, "Delete row", enabled[5], focusedBtn(5))(gtx)
		}),
	)
	row.Pop()

	// 1px hairline separates the toolbar from the body below it.
	line := op.Offset(image.Pt(0, h-1)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, 1)}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, theme.Border)
	hr.Pop()
	line.Pop()

	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func (a *App) layoutBody(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(a.layoutSidebar),
		layout.Flexed(1, a.layoutMain),
		layout.Rigid(a.layoutDetail),
	)
}

// sidebarProps builds the sidebar's per-frame props. Shared by the renderer
// and the keyboard cursor so both see the same tree — the cursor walks the
// exact row order that was painted.
func (a *App) sidebarProps() ui.SidebarProps {
	snap := a.state.Snapshot()
	return ui.SidebarProps{
		Nodes:    snap.Nodes,
		Selected: selOrEmpty(snap),
		Focused:  a.sidebarKey,
		OnSelect: a.selectNode,
		OnExpand: func(n db.Node) []db.Column { return n.Columns },
	}
}

// selectNode makes a node the active table and loads it into the grid. The one
// path for both a sidebar click and a keyboard Enter, so the two cannot drift.
func (a *App) selectNode(n db.Node) {
	gen := a.state.Select(n)
	a.cellCol = -1 // column sets differ per table; the cell cursor resets
	a.sidebarKey = nodeKey(n)
	// Selecting from the sidebar puts the keyboard there. Without this the zone
	// stayed whatever it was — the toolbar, on a fresh connection — so arrow keys
	// moved the toolbar cursor and Enter fired a toolbar button while the user
	// was looking at the table they had just clicked in the sidebar. Only a click
	// on a cell was setting it, which is why the grid tests all cheated that way.
	a.zone = zoneSidebar
	// State.Select clears the filter; the field has to be told, or it keeps
	// showing a fragment that is no longer in effect.
	a.filterRow.Reset()
	snap := a.state.Snapshot()
	a.loadPages(n, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
	a.SetTitle(nodeKey(n))
}

func (a *App) layoutSidebar(gtx layout.Context) layout.Dimensions {
	w := gtx.Metric.Dp(theme.SidebarW)
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	fillRect(gtx, theme.Surface)

	// 1px hairline on the sidebar's right edge separates it from the grid.
	line := op.Offset(image.Pt(w-1, 0)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(1, gtx.Constraints.Max.Y)}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, theme.Border)
	hr.Pop()
	line.Pop()

	return a.sidebar.Layout(gtx, a.th, a.sidebarProps())
}

func (a *App) layoutMain(gtx layout.Context) layout.Dimensions {
	snap := a.state.Snapshot()
	fillRect(gtx, theme.Bg)
	main := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(a.layoutFilterRow(snap)),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				switch {
				case snap.LoadErr != "":
					a.errPanel.Update(snap.LoadErr, func() { a.restartStream() })
					return a.errPanel.Layout(gtx, a.th)
				case !snap.HasSel:
					return ui.EmptyHint(gtx, a.th, "Select a table")
				case len(snap.Rows) == 0 && snap.Loading:
					fillRect(gtx, theme.Bg)
					// Chip floats mid-panel like the other states, not pinned
					// to the top-left corner.
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return ui.LoadingChip(gtx, a.th)
					})
				case len(snap.Rows) == 0:
					return ui.EmptyHint(gtx, a.th, "No rows")
				default:
					return a.layoutGrid(gtx, snap)
				}
			}),
			// The editor bar is a fixed strip at the foot of the grid panel
			// (P5-C4), always in the same place, so editing does not depend on
			// entering a mode.
			layout.Rigid(a.layoutEditorBar),
		)
	}
	if snap.Loading && len(snap.Rows) > 0 {
		return ui.OverlayTopRight(gtx, main, func(gtx layout.Context) layout.Dimensions {
			return ui.LoadingChip(gtx, a.th)
		})
	}
	return main(gtx)
}

// layoutEditorBar draws the footer editor and acts on whichever button was
// layoutEditorBar draws the footer editor and acts on whichever button was
// pressed (P5-C4).
func (a *App) layoutEditorBar(gtx layout.Context) layout.Dimensions {
	snap := a.state.Snapshot()

	// Dirty is the field's own state: it differs from the value it was last
	// synced to. When clean, re-sync from the selection so the bar always shows
	// the selected cell — including after the reload a save triggers. When dirty,
	// the sync is skipped so an unsaved edit is never overwritten by a repaint.
	dirty := a.editorBar.Dirty()
	if !dirty {
		if row, col := a.cellRowCol(snap); row >= 0 && col >= 0 && col < len(snap.Rows[row]) {
			a.editorBar.SetValue(snap.Rows[row][col])
		} else {
			a.editorBar.ClearField()
		}
		dirty = a.editorBar.Dirty()
	}

	props := a.editorBarProps()
	props.Dirty = dirty
	action, dims := a.editorBar.Layout(gtx, a.th, props)
	switch action {
	case "save":
		a.saveFromBar(gtx, 0)
	case "revert":
		a.revertFromBar(gtx)
	case "delete":
		a.deleteSelectedRow(gtx)
	}
	return dims
}

func (a *App) layoutGrid(gtx layout.Context, snap Snapshot) layout.Dimensions {
	dims := a.grid.Layout(gtx, a.th, ui.GridProps{
		Columns:  snap.SelNode.Columns,
		Rows:     snap.Rows,
		SortCol:  snap.SortCol,
		SortDir:  snap.SortDir,
		Selected: snap.SelRow,
		Col:      a.cellCol,
		Focused:  a.zone == zoneGrid,
		TableKey: snap.SelKey,
		OnInvalidate: func() {
			a.win.Invalidate()
		},
		OnSort: func(col string, dir db.SortDir) {
			gen := a.state.SetSort(col, dir)
			a.restartStreamGen(gen)
		},
		OnSelect: func(i int) {
			a.discardPendingIfLeavingRow(i)
			a.state.SetSelRow(i)
			// Clicking the grid takes the keyboard away from the filter editor,
			// which only a click could have given it. The focus change itself is
			// made below, not here: two FocusCmds in one frame do not compose —
			// Gio defers the second and the first wins, so a field that was
			// meant to take focus lost it again and the user could click a cell
			// and find that typing went nowhere.
			a.zone = zoneGrid
			a.win.Invalidate()
		},
	})
	return dims
}

// applyMouseGestures consumes the one-shot requests the grid's pointer handling
// recorded during the previous frame's layout, and needs a layout.Context because
// starting an edit has to hand Gio a focus command (P5-C3).
func (a *App) applyMouseGestures(gtx layout.Context) {
	snap := a.state.Snapshot()
	// A single click moves the cell cursor and loads that cell into the bar,
	// unless the user has unsaved changes — re-pointing the field mid-edit
	// would silently throw the edit away.
	if t, ok := a.grid.TakePendingCursor(); ok {
		if a.editorBar.Dirty() {
			// An unsaved edit keeps the field pointed where it is, but the
			// click still means the grid has the keyboard, so the arrow keys
			// move the selection instead of being typed into a stale value.
			gtx.Execute(key.FocusCmd{Tag: nil})
		} else {
			// The click adopts the cell into the field and focuses it, so the
			// user can just type. This is the whole point of the always-visible
			// bar: there is no separate "start editing" step.
			a.editTarget(t, snap, gtx)
		}
	}
	if t, ok := a.grid.TakePendingEdit(); ok {
		a.editTarget(t, snap, gtx)
	}
	if t, ok := a.grid.TakePendingMenu(); ok {
		a.openRowMenu(t)
	}
	// A row Insert just created is adopted into the field and focused, so the next
	// keystroke lands in it. Handled here rather than in insertRow for the reason
	// this whole block runs at the top of the frame: a focus command issued
	// mid-frame is overtaken.
	if a.focusNewRow {
		snap := a.state.Snapshot()
		if row := a.state.PendingRow(); row >= 0 && row < len(snap.Rows) && a.cellCol >= 0 {
			a.focusNewRow = false
			a.editTarget(ui.GridTarget{Row: row, Col: a.cellCol}, snap, gtx)
		}
	}
	// A row an insert just added is adopted into the field and focused, so the
	// next keystroke goes into it. Waiting for the reloaded rows is the point:
	// before they arrive there is no row to point the field at.
	if a.editNewRow {
		snap := a.state.Snapshot()
		if snap.HasSel && snap.SelRow >= 0 && snap.SelRow < len(snap.Rows) && !snap.Loading {
			a.editNewRow = false
			// Point the field at the first column that is not the key. The key
			// already holds a value the database assigned, so landing there would
			// invite the user to overwrite an identity they never chose; the first
			// ordinary column is the one they came to fill in.
			col := 0
			if pk, ok := db.Editable(snap.SelNode); ok {
				for i, c := range snap.SelNode.Columns {
					if c.Name != pk.Name && ui.EditableCell(c) {
						col = i
						break
					}
				}
			}
			a.editTarget(ui.GridTarget{Row: snap.SelRow, Col: col}, snap, gtx)
		}
	}
}

func (a *App) layoutFilterRow(snap Snapshot) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		// A click in the box is the obvious way to start filtering, and it did
		// nothing: Gio's Editor does not focus itself, and the only routes to the
		// field were Ctrl+F and the Tab ring. Focusing on click is also what
		// syncs the zone, so the arrow keys stop moving the grid afterwards.
		if a.filterRow.FieldClicked() && a.zone != zoneFilter {
			a.setZone(gtx, zoneFilter)
		}
		return a.filterRow.LayoutWithSep(gtx, a.th, ui.FilterRowProps{
			Invalid: a.filterRow.Invalid,
			Focused: a.zone == zoneFilter,
		}, func(fragment string) {
			gen, err := a.state.SetFilter(fragment, db.ValidateFilterFor)
			if err != nil {
				a.filterRow.SetInvalid(err.Error())
				// Rejection reason surfaces in the statusbar center per
				// ui.md §4.5 — the row itself only signals via red border.
				a.statusbar.ShowMessage(a.now, err.Error(), true)
				a.win.Invalidate()
				return // keep the previous filter and loaded rows
			}
			a.filterRow.ClearInvalid()
			a.restartStreamGen(gen)
		})
	}
}

func (a *App) layoutDetail(gtx layout.Context) layout.Dimensions {
	snap := a.state.Snapshot()
	if !snap.ShowDetail || snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
		return layout.Dimensions{}
	}
	// Cells pass through unchanged: the nil/empty distinction is what tells the
	// pane SQL NULL from the empty string, and copying them into strings here
	// is what used to destroy it.
	row := snap.Rows[snap.SelRow]
	w := gtx.Metric.Dp(theme.RowDetailW)
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	fillRect(gtx, theme.Surface)

	// 1px hairline on the pane's left edge separates it from the grid.
	line := op.Offset(image.Pt(0, 0)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(1, gtx.Constraints.Max.Y)}.Push(gtx.Ops)
	paint.Fill(gtx.Ops, theme.Border)
	hr.Pop()
	line.Pop()

	return a.detail.Layout(gtx, a.th, ui.RowDetailProps{
		Table:    snap.SelNode.Name,
		RowIndex: a.detailRowNumber(snap),
		Columns:  snap.SelNode.Columns,
		Cells:    row,
		OnClose: func() {
			a.state.ToggleDetail()
			a.win.Invalidate()
		},
	})
}

func (a *App) layoutStatusbar(gtx layout.Context, snap Snapshot) layout.Dimensions {
	rangeStr := ""
	if n := len(snap.Rows); n > 0 {
		rangeStr = humanCount(int64(n)) + " rows"
		if snap.Loading {
			rangeStr += " (loading…)"
		}
	}
	// LastMS is zero before the first page lands, and StatusbarProps documents a
	// negative FetchMS as "unknown" — which right() honours by omitting the
	// timing. Passing the zero straight through showed a confident "0 ms" for a
	// database that had not loaded anything yet.
	fetchMS := snap.LastMS
	if !snap.HasSel || fetchMS == 0 {
		fetchMS = -1
	}
	return a.statusbar.Layout(gtx, a.th, ui.StatusbarProps{
		Connected:  snap.Connected,
		Datasource: snap.DSLabel,
		FetchMS:    fetchMS,
		RowRange:   rangeStr,
	})
}

// restartStreamGen reloads with an already-obtained generation. The HasSel guard
// is not optional: SetFilter skips validation when no table is selected and still
// hands back a generation, so applying a filter with nothing selected re-issued
// the loader for the empty table name. The adapter's "unknown table" error then
// replaced the grid's "Select a table" hint with an error panel.
func (a *App) restartStreamGen(gen int) {
	snap := a.state.Snapshot()
	if !snap.HasSel || !snap.Connected {
		return
	}
	a.loadPages(snap.SelNode, snap.SortCol, snap.SortDir, snap.Filter, snap.ConnID, gen)
}

func selOrEmpty(snap Snapshot) string {
	if snap.HasSel {
		return snap.SelKey
	}
	return ""
}

// detailRowNumber is the row's position in the *table*, or 0 when that is not
// knowable.
//
// The loaded set is a prefix of a paged, optionally sorted and filtered stream, so
// SelRow is not the row's place in the table: on a sorted or filtered table
// "row #501" was simply wrong, and wrong in a way that looked authoritative.
// The app only knows the absolute number once the whole table is loaded, so that
// is the only case in which it claims one; otherwise it says how far into the
// result set the user is, which is true.
func (a *App) detailRowNumber(snap Snapshot) int {
	if snap.RowsLoaded && len(snap.Rows) == snap.RowsTotal {
		return snap.SelRow
	}
	return -1
}

// humanCount renders 1234567 as "1,234,567".
func humanCount(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b = append(b, ',')
		}
		b = append(b, c)
	}
	return string(b)
}

func fillRect(gtx layout.Context, col color.NRGBA) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
}

func gap(d unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Metric.Dp(d), 0)}
	}
}

// toolbarDisabledReason explains why a greyed toolbar button cannot act. The
// write actions are the ones that need it: "this table has no primary key" is
// not something a user can guess, and a button that does nothing on click
// looks broken.
// HoveredToolbarButton names the toolbar button the pointer is over, or "" when
// it is over none of them. Exported for the headless end-to-end tests, which aim
// at a button by name: the toolbar's buttons are laid out with token-derived
// offsets, so a hardcoded pixel would break on any spacing change.
func (a *App) HoveredToolbarButton() string { return a.hoverToolbar }

func (a *App) toolbarDisabledReason(idx int) string {
	snap := a.state.Snapshot()
	switch toolbarButtons[idx] {
	case "export", "refresh":
		return "select a table first"
	case "info":
		return "select a row first"
	case "insert", "delete":
		if snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
			return "select a row first"
		}
		return snap.SelNode.Name + " has no single-column primary key, so its rows cannot be changed"
	}
	return "not available"
}
