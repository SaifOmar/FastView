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

// beginCellEdit opens the inline editor on the cursor cell. replace starts from
// an empty box (type-to-replace) rather than prefilling the current value.
func (a *App) beginCellEdit(gtx layout.Context, replace bool) {
	a.editTarget(ui.GridTarget{Row: a.state.Snapshot().SelRow, Col: a.cellCol, Replace: replace}, a.state.Snapshot())
}

// editTarget opens the editor on an explicit cell, for a double-click (P5-C3).
// The row is the selection the click just made, so a double-click on a cell
// that is not the selected row still edits the cell the user actually hit.
func (a *App) editTarget(t ui.GridTarget, snap Snapshot) {
	if t.Row < 0 || t.Row >= len(snap.Rows) {
		return
	}
	cols := snap.SelNode.Columns
	if t.Col < 0 || t.Col >= len(cols) {
		return
	}
	// Move the selection and cell cursor to the target, so the editor, the row
	// detail pane and any later write all refer to the same cell.
	a.state.SetSelRow(t.Row)
	a.cellCol = t.Col
	a.grid.EnsureRowVisible(t.Row)
	a.grid.EnsureCellVisible(t.Col)

	col := cols[t.Col]
	if !ui.EditableCell(col) {
		a.postMsg(col.Name+" is a binary column and cannot be edited as text", true)
		a.win.Invalidate()
		return
	}
	if _, ok := db.Editable(snap.SelNode); !ok {
		a.postMsg(snap.SelNode.Name+" has no single-column primary key, so its rows cannot be edited", true)
		a.win.Invalidate()
		return
	}
	var value []byte
	if t.Col < len(snap.Rows[t.Row]) {
		value = snap.Rows[t.Row][t.Col]
	}
	a.grid.BeginEdit(ui.CellEdit{
		Row:      t.Row,
		Col:      t.Col,
		Value:    value,
		Nullable: col.Nullable,
	}, !t.Replace)
	a.win.Invalidate()
}

// commitCellEdit applies the editor's contents to the database.
func (a *App) commitCellEdit(gtx layout.Context, advance int) {
	snap := a.state.Snapshot()
	row, col := a.grid.EditPos()
	text, _ := a.grid.EndEdit(true)
	gtx.Execute(key.FocusCmd{Tag: nil})
	if row < 0 || row >= len(snap.Rows) {
		a.win.Invalidate()
		return
	}
	cols := snap.SelNode.Columns
	if col < 0 || col >= len(cols) {
		a.win.Invalidate()
		return
	}
	column := cols[col]
	val, notNull := ui.ParseEditValue(text, column.Nullable)
	if notNull {
		a.postMsg(column.Name+" is NOT NULL; NULL is not allowed", true)
		a.win.Invalidate()
		return
	}
	pk, ok := db.Editable(snap.SelNode)
	if !ok {
		a.postMsg(snap.SelNode.Name+" has no single-column primary key", true)
		a.win.Invalidate()
		return
	}
	id, ok := db.Identity(pk, cols, snap.Rows[row])
	if !ok {
		a.postMsg("cannot identify that row", true)
		a.win.Invalidate()
		return
	}
	w, ok := a.writer()
	if !ok {
		a.postMsg(errNoWriter.Error(), true)
		a.win.Invalidate()
		return
	}
	node := snap.SelNode
	connID := snap.ConnID
	a.runWrite("update", func(ctx context.Context) error {
		return w.UpdateCell(ctx, nodeKey(node), id.Col, id.Val, column.Name, val)
	}, connID, afterKeep, advance)
}

// cancelCellEdit discards the edit.
func (a *App) cancelCellEdit(gtx layout.Context) {
	a.grid.EndEdit(false)
	gtx.Execute(key.FocusCmd{Tag: nil})
	a.win.Invalidate()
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
	w, ok := a.writer()
	if !ok {
		a.postMsg(errNoWriter.Error(), true)
		return
	}
	// Every column is supplied so table defaults do not silently apply; a
	// non-nullable column therefore gets a typed value from the user next.
	names := make([]string, len(cols))
	vals := make([][]byte, len(cols))
	for i, c := range cols {
		names[i] = c.Name
		vals[i] = nil
	}
	node := snap.SelNode
	connID := snap.ConnID
	a.runWrite("insert", func(ctx context.Context) error {
		return w.InsertRow(ctx, nodeKey(node), names, vals)
	}, connID, afterEnd, 0)
}

// deleteSelectedRow asks for confirmation, then deletes. The dialog is what
// makes a Delete key on a writable connection safe.
func (a *App) deleteSelectedRow(gtx layout.Context) {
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
	defer done()
	a.busyWrite(kind)
	go func() {
		err := do(ctx)
		if ctx.Err() != nil {
			return // cancelled: table switch or connection close
		}
		a.post(func() {
			a.busyDone()
			if err != nil {
				a.postMsg(kind+" failed: "+err.Error(), true)
				a.win.Invalidate()
				return
			}
			a.postMsg(kind+" ok", false)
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
func (a *App) busyWrite(kind string) { a.statusbar.ShowMessage(kind+"…", false) }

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
		{Label: "Insert row below", Shortcut: "Ctrl+I", Disabled: !writable},
		{Label: "Delete row", Shortcut: "Del", Disabled: !writable, Danger: true},
	}
	a.menuItems = items
	a.menu.Open(items, t.At)
	a.win.Invalidate()
}

// dispatchMenu runs the item the user clicked. Menu order must match the items
// built in openRowMenu.
func (a *App) dispatchMenu(gtx layout.Context, i int) {
	snap := a.state.Snapshot()
	switch i {
	case 0: // Edit cell — prefill, so an existing value can be tweaked
		a.editTarget(ui.GridTarget{Row: snap.SelRow, Col: a.cellCol}, snap)
	case 1:
		a.copySelectedCell(gtx)
	case 2:
		a.copySelectedRow(gtx)
	case 3:
		a.toggleDetail()
	case 4:
		a.insertRow(gtx)
	case 5:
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
