// Write path wiring for row edit, insert and delete (P5-A1).
//
// Three rules hold throughout:
//   - The UI thread never blocks. Every statement runs on a goroutine from the
//     write scope and reports back through a.post, per plans §3.
//   - A write uses State.writeScope, not App.Go. Go installs a query scope,
//     which cancels the page load filling the grid.
//   - After a successful write the cached pages are stale, so the stream is
//     reloaded and the row selection re-established (selectHow).
package app

import (
	"context"
	"errors"
	"fmt"

	"gioui.org/io/key"
	"gioui.org/layout"

	"fastview/internal/db"
	"fastview/internal/ui"
)

// errNoWriter is reported when the open connection cannot be written. SQLite
// implements db.Writer; a connection that does not (Postgres today, and any
// read-only handle) degrades to browsing with a clear message.
var errNoWriter = errors.New("this connection is read-only")

// writer asserts the write side of the current connection.
func (a *App) writer() (db.Writer, bool) {
	c := a.state.Conn()
	if c == nil {
		return nil, false
	}
	w, ok := c.(db.Writer)
	return w, ok
}

// editableCell reports whether the cell cursor is on a cell that can be edited,
// and why not when it cannot. The reason is what the statusbar shows, so a key
// is never silently dead.
func (a *App) editableCell(snap Snapshot) (db.Column, bool, string) {
	cols := snap.SelNode.Columns
	if snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
		return db.Column{}, false, "select a row first"
	}
	if a.cellCol < 0 || a.cellCol >= len(cols) {
		return db.Column{}, false, "select a column first"
	}
	col := cols[a.cellCol]
	if !ui.EditableCell(col) {
		return col, false, col.Name + " is a binary column and cannot be edited as text"
	}
	if _, ok := db.Editable(snap.SelNode); !ok {
		return col, false, snap.SelNode.Name + " has no single-column primary key, so its rows cannot be identified"
	}
	return col, true, ""
}

// beginCellEdit focuses the editor bar on the current cell.
func (a *App) beginCellEdit(gtx layout.Context, replace bool) {
	snap := a.state.Snapshot()
	a.editTarget(ui.GridTarget{Row: snap.SelRow, Col: a.cellCol, Replace: replace}, snap, gtx)
}

// editTarget moves the selection to a clicked cell and loads it into the editor
// bar (P5-C4). A double-click does this, and so does F2 or a menu item; they
// differ only in whether the field starts empty.
//
// The bar is always visible and always shows the selected cell, so there is no
// "open the editor" state to enter — the user just clicks a cell and types.
func (a *App) editTarget(t ui.GridTarget, snap Snapshot, gtx layout.Context) {
	if t.Row < 0 || t.Row >= len(snap.Rows) {
		return
	}
	cols := snap.SelNode.Columns
	if t.Col < 0 || t.Col >= len(cols) {
		return
	}
	// Move the selection and cell cursor, so the bar, the grid highlight, the row
	// detail pane and any later write all refer to the same cell.
	a.state.SetSelRow(t.Row)
	a.cellCol = t.Col
	a.grid.EnsureRowVisible(t.Row)
	a.grid.EnsureCellVisible(t.Col)

	var value []byte
	if t.Col < len(snap.Rows[t.Row]) {
		value = snap.Rows[t.Row][t.Col]
	}
	a.editorBar.SyncError("")
	if t.Replace {
		a.editorBar.ClearField()
	} else {
		a.editorBar.SetValue(value)
	}
	a.editDirty = false
	// Focus the field so the user can type straight away, which is the whole
	// point of double-click-to-edit.
	gtx.Execute(key.FocusCmd{Tag: a.editorBar.EditorTag()})
	a.win.Invalidate()
}

// saveFromBar commits the editor bar's field to the database (P5-C4). advance
// moves the row selection after the reload: 1 to step down, 0 to stay.
func (a *App) saveFromBar(gtx layout.Context, advance int) {
	// A row the user is still filling in is written here, and only here. Every
	// other path in this file addresses rows that already exist.
	if a.state.PendingRow() >= 0 {
		a.savePendingInsert(gtx)
		return
	}
	snap := a.state.Snapshot()
	row, col := a.cellRowCol(snap)
	if row < 0 {
		a.postMsg("select a row to save", true)
		return
	}
	cols := snap.SelNode.Columns
	if col < 0 || col >= len(cols) {
		a.postMsg("select a column to save", true)
		return
	}
	column := cols[col]
	text := a.editorBar.Value()
	val, notNull := ui.ParseFieldValue(text, column.Nullable)
	if notNull {
		// Keep the text so the value can be corrected, and say why.
		a.editorBar.SyncError(column.Name + " is NOT NULL")
		a.postMsg(column.Name+" is NOT NULL; NULL is not allowed", true)
		a.win.Invalidate()
		return
	}
	pk, ok := db.Editable(snap.SelNode)
	if !ok {
		a.postMsg(snap.SelNode.Name+" has no single-column primary key", true)
		return
	}
	id, ok := db.Identity(pk, cols, snap.Rows[row])
	if !ok {
		a.postMsg("cannot identify that row", true)
		return
	}
	w, ok := a.writer()
	if !ok {
		a.postMsg(errNoWriter.Error(), true)
		return
	}
	a.editorBar.SyncError("")
	// The field now holds the value being written, so it is the clean baseline.
	// Without this the bar would stay dirty after a successful save, leaving Save
	// armed and giving the next repaint no value to re-sync from.
	a.editorBar.MarkSynced()
	a.editDirty = false
	node := snap.SelNode
	connID := snap.ConnID
	gtx.Execute(key.FocusCmd{Tag: nil})
	a.runWrite("update", func(ctx context.Context) error {
		return w.UpdateCell(ctx, nodeKey(node), id.Col, id.Val, column.Name, val)
	}, connID, afterKeep, advance)
}

// revertFromBar discards the unsaved edit by reloading the selected cell's
// value into the field.
func (a *App) revertFromBar(gtx layout.Context) {
	// Discarding an unfinished row is not an edit to undo — nothing was ever
	// written — so it drops out of the view rather than being restored.
	if row, ok := a.state.EndInsert(); ok {
		a.cellCol = -1
		a.state.SetSelRow(row)
		a.editorBar.ClearField()
		a.editorBar.SyncError("")
		a.editDirty = false
		a.win.Invalidate()
		return
	}
	snap := a.state.Snapshot()
	row, col := a.cellRowCol(snap)
	if row < 0 || col < 0 || col >= len(snap.Rows[row]) {
		a.editorBar.ClearField()
	} else {
		// Restore, not SetValue: the cell still equals the field's last synced
		// value, so SetValue's guard would skip it and leave the edit on screen.
		a.editorBar.Restore(snap.Rows[row][col])
	}
	a.editorBar.SyncError("")
	a.editDirty = false
	a.win.Invalidate()
}

// cellRowCol resolves the selected cell from the app's row and column cursors.
func (a *App) cellRowCol(snap Snapshot) (row, col int) {
	row = snap.SelRow
	col = a.cellCol
	if row < 0 || row >= len(snap.Rows) {
		return -1, col
	}
	return row, col
}

// editorBarProps builds the footer's state for this frame. It is a pure function
// of the selection plus the bar's own dirty state, so the bar cannot disagree
// with the grid about which cell is selected.
func (a *App) editorBarProps() ui.EditorBarProps {
	snap := a.state.Snapshot()
	cols := snap.SelNode.Columns
	p := ui.EditorBarProps{
		Table: snap.SelNode.Name,
		Busy:  a.editBusy,
	}
	row, col := a.cellRowCol(snap)
	if row < 0 || col < 0 || col >= len(cols) {
		p.DisabledReason = "select a row and a column"
		return p
	}
	column := cols[col]
	p.RowLabel = "row " + humanCount(int64(row)+1)
	p.Column = column.Name
	p.Nullable = column.Nullable
	if col < len(snap.Rows[row]) {
		p.Value = snap.Rows[row][col]
	}
	p.Dirty = a.editDirty

	if !ui.EditableCell(column) {
		p.DisabledReason = column.Name + " is binary and cannot be edited as text"
		return p
	}
	if _, ok := db.Editable(snap.SelNode); !ok {
		p.DisabledReason = snap.SelNode.Name + " has no single-column primary key"
		return p
	}
	if _, ok := a.writer(); !ok {
		p.DisabledReason = "this connection is read-only"
		return p
	}
	p.Editable = true
	return p
}

// insertRow appends a row and leaves the cursor on it. NOT NULL columns cannot
// be left empty, so the new row is filled with NULL and edited in place; the
// constraint surfaces as a statusbar message if the user commits it early.
func (a *App) insertRow(gtx layout.Context) {
	snap := a.state.Snapshot()
	cols := snap.SelNode.Columns
	if len(cols) == 0 {
		a.postMsg("that table has no columns", true)
		return
	}
	if _, ok := db.Editable(snap.SelNode); !ok {
		a.postMsg(snap.SelNode.Name+" has no single-column primary key, so rows cannot be added", true)
		return
	}
	if _, ok := a.writer(); !ok {
		a.postMsg(errNoWriter.Error(), true)
		return
	}

	// The row is created in the view, not in the database. Writing it here with
	// NULLs could only ever fail on a NOT NULL column, and then there would be
	// nothing to type into — which is what this used to do, and why Insert did
	// nothing on most real tables. The row lands in the table when the user
	// saves it (see savePendingInsert).
	row, ok := a.state.BeginInsert(nodeKey(snap.SelNode), cols)
	if !ok {
		a.postMsg("finish the row you are already adding first", true)
		return
	}
	_ = row

	// Point the field at the first column that is not the key. The key already
	// holds a value the database will assign, so landing there would invite the
	// user to overwrite an identity they never chose.
	col := 0
	if pk, ok := db.Editable(snap.SelNode); ok {
		for i, c := range cols {
			if c.Name != pk.Name && ui.EditableCell(c) {
				col = i
				break
			}
		}
	}
	a.cellCol = col
	a.grid.EnsureRowVisible(a.state.PendingRow())
	a.grid.EnsureCellVisible(col)
	a.editorBar.SyncError("")
	a.editorBar.ClearField()
	a.editDirty = false
	// The field is focused on the next frame, by applyMouseGestures. Doing it here
	// would be a focus command issued from inside the toolbar's layout, and those
	// get overtaken by the input-state snapshots Gio takes for the events already
	// in flight — which is exactly why a cell click could not focus the field
	// before that was moved to the top of the frame.
	a.focusNewRow = true
	a.win.Invalidate()
}

// capturePendingCell copies the field's contents into the pending row, under the
// column the cell cursor is on. Called at every point a value could otherwise be
// lost — saving, and moving the cursor off the cell — so a row filled in over
// several columns keeps them all.
func (a *App) capturePendingCell(snap Snapshot) bool {
	row := a.state.PendingRow()
	if row < 0 {
		return true
	}
	col := a.cellCol
	cols := snap.SelNode.Columns
	if col < 0 || col >= len(cols) {
		return true
	}
	text := a.editorBar.Value()
	val, notNull := ui.ParseFieldValue(text, cols[col].Nullable)
	if notNull {
		a.editorBar.SyncError(cols[col].Name + " is NOT NULL")
		a.postMsg(cols[col].Name+" is NOT NULL; NULL is not allowed", true)
		return false
	}
	a.editorBar.SyncError("")
	a.state.SetPendingValue(cols[col].Name, val)
	return true
}

// savePendingInsert writes the row the user filled in. The key is left out of
// the statement so the database assigns it, and only the columns actually typed
// are sent: a column the user did not touch is left to the column's default,
// which is the difference between "add a row" and "add a row of nulls".
func (a *App) savePendingInsert(gtx layout.Context) {
	snap := a.state.Snapshot()
	if !a.capturePendingCell(snap) {
		return
	}
	table := a.state.PendingTable()
	values := a.state.PendingValues()
	w, ok := a.writer()
	if !ok {
		a.postMsg(errNoWriter.Error(), true)
		return
	}

	// Only typed columns, in table order, so the statement is deterministic.
	names := make([]string, 0, len(values))
	vals := make([][]byte, 0, len(values))
	for _, c := range snap.SelNode.Columns {
		if v, ok := values[c.Name]; ok {
			names = append(names, c.Name)
			vals = append(vals, v)
		}
	}
	if len(names) == 0 {
		a.postMsg("type something into the new row before saving", true)
		return
	}

	a.editorBar.MarkSynced()
	a.editDirty = false
	connID := snap.ConnID
	a.runWrite("insert", func(ctx context.Context) error {
		return w.InsertRow(ctx, table, names, vals)
	}, connID, afterEnd, 0)
}

// deleteSelectedRow asks for confirmation, then deletes. The dialog is what
// makes a Delete key on a writable connection safe.
func (a *App) deleteSelectedRow(gtx layout.Context) {
	// An unfinished row was never written, so there is nothing to delete and
	// nothing to confirm: asking "delete this row?" about a row the database has
	// never seen would be a lie.
	if row, ok := a.state.EndInsert(); ok {
		a.cellCol = -1
		a.state.SetSelRow(row)
		a.editorBar.ClearField()
		a.editDirty = false
		a.win.Invalidate()
		return
	}
	snap := a.state.Snapshot()
	cols := snap.SelNode.Columns
	if snap.SelRow < 0 || snap.SelRow >= len(snap.Rows) {
		a.postMsg("select a row first", true)
		return
	}
	pk, ok := db.Editable(snap.SelNode)
	if !ok {
		a.postMsg(snap.SelNode.Name+" has no single-column primary key, so rows cannot be deleted", true)
		return
	}
	id, ok := db.Identity(pk, cols, snap.Rows[snap.SelRow])
	if !ok {
		a.postMsg("cannot identify that row", true)
		return
	}
	node := snap.SelNode
	w, ok := a.writer()
	if !ok {
		a.postMsg(errNoWriter.Error(), true)
		return
	}
	a.confirm.Show(ui.ConfirmPanelProps{
		Title:       fmt.Sprintf("Delete this row from %s?", snap.SelNode.Name),
		Message:     "This cannot be undone.",
		Destructive: true,
		OnCancel:    func() { a.win.Invalidate() },
		OnConfirm: func() {
			a.runWrite("delete", func(ctx context.Context) error {
				return w.DeleteRow(ctx, nodeKey(node), id.Col, id.Val)
			}, snap.ConnID, afterShiftUp, 0)
		},
	})
	a.win.Invalidate()
}

// runWrite executes one statement off the UI thread, then reloads the view.
//
// advance moves the row selection after a successful commit: 1 for Enter
// committing downward, -1 for Shift+Tab. Zero means leave it alone.
func (a *App) runWrite(kind string, do func(context.Context) error, connID string, how selectHow, advance int) {
	ctx, done := a.state.writeScope()
	a.busyWrite(kind)
	// done() cancels the write scope, so it must run when the WRITE finishes, not
	// when runWrite returns. A `defer done()` here fired the moment this function
	// returned — microseconds after the goroutine was spawned — and the write ran
	// against a dead context, was discarded by the ctx.Err() check below, and
	// reported nothing. Every insert, edit and delete was a silent no-op.
	go func() {
		defer done()
		err := do(ctx)
		if ctx.Err() != nil {
			// Cancelled, so nothing was applied and there is nothing to report.
			a.post(func() { a.editBusy = false; a.win.Invalidate() })
			return
		}
		a.post(func() {
			a.busyDone()
			a.editBusy = false
			if err != nil {
				a.postMsg(kind+" failed: "+err.Error(), true)
				a.win.Invalidate()
				return
			}
			a.postMsg(kind+" ok", false)
			if kind == "insert" {
				// Consume it once the reloaded rows are in, so the new row can be
				// typed into.
				a.editNewRow = true
			}
			// Every cached page predates the write, so drop them all for this
			// connection and reload from page zero.
			a.cache.InvalidateConn(connID)
			a.state.selectAfter(how)
			gen := a.state.Refresh()
			snap := a.state.Snapshot()
			if !snap.HasSel {
				a.win.Invalidate()
				return
			}
			a.loadPages(snap.SelNode, snap.SortCol, snap.SortDir, snap.Filter, connID, gen)
			if advance != 0 {
				a.pendingAdvance = advance
			}
			a.win.Invalidate()
		})
	}()
}

// busyWrite / busyDone set the statusbar "saving" affordance so a slow write is
// not mistaken for a dropped keystroke.
// busyWrite marks the write in flight. editBusy also greys the editor bar's Save
// and Delete, so a second submit cannot be queued while the first is running.
func (a *App) busyWrite(kind string) {
	a.editBusy = true
	a.statusbar.ShowMessage(a.now, kind+"…", false)
}

func (a *App) busyDone() { a.statusbar.ClearMessage() }

// openRowMenu builds and shows the right-click menu for a cell (P5-C3).
//
// This is the primary way to reach insert and delete by mouse, so items carry
// their keyboard shortcuts only as right-aligned hints — a user who never
// learns a key can still do everything from here.
//
// The click is not acted on here: the menu reports the index and the shell
// dispatches it after layout, where the clipboard and editor calls have a
// layout.Context. See ui.ContextMenu.Pending.
func (a *App) openRowMenu(t ui.GridTarget) {
	snap := a.state.Snapshot()
	if t.Row < 0 || t.Row >= len(snap.Rows) {
		return
	}
	a.state.SetSelRow(t.Row)
	if t.Col >= 0 {
		a.cellCol = t.Col
	}
	// Keep the target on screen: a right-click near the bottom of the viewport
	// may be on a row that a reload just shifted out of view.
	a.grid.EnsureRowVisible(t.Row)
	if t.Col >= 0 {
		a.grid.EnsureCellVisible(t.Col)
	}

	cols := snap.SelNode.Columns
	_, writable := db.Editable(snap.SelNode)
	cellEditable := writable && t.Col >= 0 && t.Col < len(cols) && ui.EditableCell(cols[t.Col])
	row := snap.Rows[t.Row]
	hasCell := t.Col >= 0 && t.Col < len(row)

	items := []ui.MenuItem{
		{Label: "Edit cell", Shortcut: "F2", Disabled: !cellEditable},
		{Label: "Copy cell", Shortcut: "Ctrl+C", Disabled: !hasCell},
		{Label: "Copy row", Shortcut: "Shift+Ctrl+C"},
		{Label: "Row info"},
		{Label: "Insert row", Shortcut: "Ctrl+I", Disabled: !writable},
		{Label: "Delete row", Shortcut: "Del", Disabled: !writable, Danger: true},
	}
	a.menuItems = items
	_ = a.menuItems
	a.menu.Open(items, t.At)
	a.win.Invalidate()
}

// dispatchMenu runs the item the user clicked. Menu order must match the items
// built in openRowMenu.
// dispatchMenu runs the item the user clicked.
//
// It switches on the item's label, not on its position. The items are built in
// openRowMenu and used to be matched by a hand-maintained index beside them, with
// aa.menuItems kept as a mirror that nothing read — so adding, removing or
// reordering one item in the menu silently ran a different action, and the
// compiler could not help. A label is the only identifier that cannot drift.
func (a *App) dispatchMenu(gtx layout.Context, i int) {
	if i < 0 || i >= len(a.menuItems) {
		return
	}
	snap := a.state.Snapshot()
	switch a.menuItems[i].Label {
	case "Edit cell": // prefill, so an existing value can be tweaked
		a.editTarget(ui.GridTarget{Row: snap.SelRow, Col: a.cellCol}, snap, gtx)
	case "Copy cell":
		a.copySelectedCell(gtx)
	case "Copy row":
		a.copySelectedRow(gtx)
	case "Row info":
		a.toggleDetail()
	case "Insert row":
		a.insertRow(gtx)
	case "Delete row":
		a.deleteSelectedRow(gtx)
	}
	a.win.Invalidate()
}

// toggleDetail flips the row detail pane, shared by the toolbar Info button and
// the context menu.
func (a *App) toggleDetail() {
	a.state.ToggleDetail()
	a.win.Invalidate()
}
