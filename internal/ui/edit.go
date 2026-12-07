package ui

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

type editState struct {
	active bool
	row    int
	col    int
	text   string
	isNull bool
	err    string
	handle ui.Handle
}

type insertState struct {
	open   bool
	values []string
	nulls  []bool
	err    string
}

type deleteState struct {
	open bool
	rows []int
	refs []core.RowRef
}

func (t *TabState) hasModalOpen() bool {
	return t.insert.open || t.deleteConfirm.open || t.viewer.open
}

func colMeta(node core.WireNode, col int) core.WireColumn {
	if col >= 0 && col < len(node.Columns) {
		return node.Columns[col]
	}
	return core.WireColumn{}
}

func colIndexByName(node core.WireNode, name string) int {
	for i, c := range node.Columns {
		if c.Name == name {
			return i
		}
	}
	return -1
}

func canEditCell(node core.WireNode, col int) bool {
	if !node.Writable || node.PKCol == "" || col < 0 || col >= len(node.Columns) {
		return false
	}
	c := node.Columns[col]
	return c.Editable && c.Encoding != core.EncBase64
}

func focusedColIndex(tab *TabState) int {
	if tab == nil || len(tab.activeNode.Columns) == 0 {
		return -1
	}
	if cur := tab.TableState.Cells.Cursor; cur != "" {
		if idx := colIndexByName(tab.activeNode, cur); idx >= 0 && !tab.hiddenColumns[tab.activeKey][cur] {
			return idx
		}
	}
	for i, col := range tab.activeNode.Columns {
		if !tab.hiddenColumns[tab.activeKey][col.Name] {
			return i
		}
	}
	return -1
}

func selectedRowIndices(tab *TabState) []int {
	if tab == nil {
		return nil
	}
	var out []int
	for idx := range tab.selection.All() {
		if idx >= 0 && idx < tab.totalRows {
			if _, ok := tab.rows[idx]; ok {
				out = append(out, idx)
			}
		}
	}
	if len(out) == 0 && tab.selected >= 0 && tab.selected < tab.totalRows {
		if _, ok := tab.rows[tab.selected]; ok {
			out = append(out, tab.selected)
		}
	}
	slices.Sort(out)
	return out
}

func (u *UI) tryStartInlineEdit(c *ui.Context, tab *TabState, row, col int) {
	if tab == nil || row < 0 {
		return
	}
	if !tab.activeNode.Writable || tab.activeNode.PKCol == "" {
		msg := fmt.Sprintf("%s has no single-column primary key and cannot be edited", tab.activeNode.Name)
		u.setStatus(msg, true)
		c.Toast(msg)
		return
	}
	colInfo := colMeta(tab.activeNode, col)
	if !colInfo.Editable || colInfo.Encoding == core.EncBase64 {
		msg := fmt.Sprintf("%s is binary and cannot be edited as text", colInfo.Name)
		u.setStatus(msg, true)
		c.Toast(msg)
		return
	}
	if _, ok := tab.rows[row]; !ok {
		return
	}
	u.startInlineEdit(tab, row, col)
	c.Invalidate()
}

func (u *UI) startInlineEdit(tab *TabState, row, col int) {
	rowData, ok := tab.rows[row]
	if !ok || col < 0 || col >= len(rowData) {
		return
	}
	tab.edit = editState{
		active: true,
		row:    row,
		col:    col,
	}
	if rowData[col] == nil {
		tab.edit.isNull = true
	} else {
		tab.edit.text = *rowData[col]
	}
}

func (u *UI) cancelInlineEdit(tab *TabState, c *ui.Context) {
	tab.edit = editState{}
	tab.TableState.Focus(c)
	c.Invalidate()
}

func (u *UI) renderInlineEditor(c *ui.Context, tab *TabState, colInfo core.WireColumn) {
	t := c.Theme()
	ui.Row(c.Key(fmt.Sprintf("cell-edit-%d-%d", tab.edit.row, tab.edit.col))).
		FillWidth().
		AlignItems(ui.Center).
		Gap(4).
		OnShortcut(0, ui.KeyEscape, func() {
			u.cancelInlineEdit(tab, c)
		}).
		Children(func() {
			placeholder := ""
			if tab.edit.isNull {
				placeholder = "NULL"
			}
			in := ui.TextInput(c, &tab.edit.text).
				Ref(&tab.edit.handle).
				Placeholder(placeholder).
				AutoFocus().
				Grow(1)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
					u.cancelInlineEdit(tab, c)
					return true
				}
				return false
			})
			if in.Changed() {
				tab.edit.isNull = false
				tab.edit.err = ""
			}
			if in.Submitted() {
				u.commitInlineEdit(tab, c)
				return
			}
			if colInfo.Nullable {
				cb := ui.Checkbox(c, &tab.edit.isNull, "NULL")
				if cb.Changed() {
					if tab.edit.isNull {
						tab.edit.text = ""
					}
					tab.edit.err = ""
					tab.edit.handle.Focus(c)
				}
			}
			if tab.edit.err != "" {
				ui.Text(c, "!").TextColor(t.Danger).Tooltip(tab.edit.err)
			}
		})
}

func (u *UI) commitInlineEdit(tab *TabState, c *ui.Context) {
	row, col := tab.edit.row, tab.edit.col
	node := tab.activeNode
	colInfo := colMeta(node, col)
	if tab.edit.isNull && !colInfo.Nullable {
		msg := fmt.Sprintf("%s is NOT NULL; NULL is not allowed", colInfo.Name)
		tab.edit.err = msg
		u.setStatus(msg, true)
		c.Toast(msg)
		return
	}
	rowData, ok := tab.rows[row]
	if !ok || col < 0 || col >= len(rowData) {
		u.cancelInlineEdit(tab, c)
		return
	}
	pkIdx := colIndexByName(node, node.PKCol)
	if pkIdx < 0 || pkIdx >= len(rowData) {
		msg := fmt.Sprintf("primary key column %s not found", node.PKCol)
		tab.edit.err = msg
		u.setStatus(msg, true)
		c.Toast(msg)
		return
	}
	var newVal *string
	if !tab.edit.isNull {
		v := tab.edit.text
		newVal = &v
	}
	if cellsEqual(rowData[col], newVal) {
		tab.edit = editState{}
		u.stepSelectionDown(tab)
		tab.TableState.Focus(c)
		c.Invalidate()
		return
	}
	res, err := u.svc.UpdateCell(tab.sessionID, node.PKCol, rowData[pkIdx], colInfo.Name, newVal)
	if err != nil {
		tab.edit.err = err.Error()
		u.setStatus(err.Error(), true)
		c.Toast(err.Error())
		return
	}
	if res != nil && res.Verified && res.Row != nil {
		tab.rows[row] = res.Row
	} else {
		rowData[col] = newVal
	}
	tab.edit = editState{}
	tab.statusText = "Saved"
	tab.statusIsErr = false
	u.setStatus("Saved", false)
	u.stepSelectionDown(tab)
	tab.TableState.Focus(c)
	c.Invalidate()
}

func (u *UI) stepSelectionDown(tab *TabState) {
	if tab.edit.row+1 < tab.totalRows {
		next := tab.edit.row + 1
		if _, ok := tab.rows[next]; ok {
			tab.selected = next
			tab.selection.Clear()
			tab.selection.Add(next)
			tab.TableState.ScrollIntoView(next)
		}
	}
}

func cellsEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (u *UI) openInsertModal(tab *TabState) {
	if tab == nil || !tab.activeNode.Writable || len(tab.activeNode.Columns) == 0 {
		return
	}
	n := len(tab.activeNode.Columns)
	tab.insert = insertState{
		open:   true,
		values: make([]string, n),
		nulls:  make([]bool, n),
	}
}

func (u *UI) renderInsertModal(c *ui.Context, tab *TabState) {
	if !tab.insert.open {
		return
	}
	t := c.Theme()
	node := tab.activeNode
	modal := ui.Modal(c, &tab.insert.open, func() {
		ui.Column(c).Width(520).MaxHeight(560).Padding(16).Gap(12).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("Insert row into %s", node.Name)).FontSize(16).Bold()
				ui.Spacer(c)
				if ui.Button(c, "×").Label("Close Insert").Clicked() {
					tab.insert.open = false
				}
			})
			ui.Scroll(c).FillWidth().Grow(1).Children(func() {
				ui.Form(c, func() {
					firstFocus := true
					for i, col := range node.Columns {
						c.Key(fmt.Sprintf("ins-%s-%d", col.Name, i))
						ui.Field(c, col.Name, func() {
							if !col.Editable || col.Encoding == core.EncBase64 {
								ui.Text(c, "<binary — default>").Italic().TextColor(t.TextMuted)
								return
							}
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
								ph := col.DBType
								if col.IsPK {
									ph += " (auto/blank)"
								}
								in := ui.TextInput(c, &tab.insert.values[i]).Placeholder(ph).Grow(1)
								if firstFocus && !col.IsPK {
									in.AutoFocus()
									firstFocus = false
								}
								if in.Changed() {
									tab.insert.nulls[i] = false
									tab.insert.err = ""
								}
								if in.Submitted() {
									u.submitInsertModal(c, tab)
								}
								if col.Nullable {
									cb := ui.Checkbox(c, &tab.insert.nulls[i], "NULL")
									if cb.Changed() && tab.insert.nulls[i] {
										tab.insert.values[i] = ""
										tab.insert.err = ""
									}
								}
							})
						})
					}
				})
			})
			if tab.insert.err != "" {
				ui.Text(c, tab.insert.err).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, "Cancel").Clicked() {
					tab.insert.open = false
				}
				if ui.PrimaryButton(c, "Insert Row").Clicked() {
					u.submitInsertModal(c, tab)
				}
			})
		})
	})
	if modal.Dismissed() {
		tab.insert.err = ""
	}
}

func (u *UI) submitInsertModal(c *ui.Context, tab *TabState) {
	node := tab.activeNode
	cols := make([]string, 0, len(node.Columns))
	vals := make([]*string, 0, len(node.Columns))
	for i, col := range node.Columns {
		if !col.Editable || col.Encoding == core.EncBase64 {
			continue
		}
		isNull := i < len(tab.insert.nulls) && tab.insert.nulls[i]
		val := ""
		if i < len(tab.insert.values) {
			val = tab.insert.values[i]
		}
		if col.IsPK && val == "" && !isNull {
			continue
		}
		cols = append(cols, col.Name)
		if isNull {
			vals = append(vals, nil)
		} else {
			v := val
			vals = append(vals, &v)
		}
	}
	if err := u.svc.InsertRow(tab.sessionID, cols, vals); err != nil {
		tab.insert.err = err.Error()
		u.setStatus(err.Error(), true)
		c.Toast(err.Error())
		return
	}
	tab.insert = insertState{}
	tab.statusText = "Row inserted"
	tab.statusIsErr = false
	u.setStatus("Row inserted", false)
	tab.TableState.Focus(c)
	c.Invalidate()
}

func (u *UI) openDeleteConfirm(tab *TabState, rows []int) {
	if tab == nil || !tab.activeNode.Writable || tab.activeNode.PKCol == "" || len(rows) == 0 {
		return
	}
	pkIdx := colIndexByName(tab.activeNode, tab.activeNode.PKCol)
	if pkIdx < 0 {
		return
	}
	refs := make([]core.RowRef, 0, len(rows))
	validRows := make([]int, 0, len(rows))
	for _, r := range rows {
		rowData, ok := tab.rows[r]
		if !ok || pkIdx >= len(rowData) {
			continue
		}
		refs = append(refs, core.RowRef{Col: tab.activeNode.PKCol, Val: rowData[pkIdx]})
		validRows = append(validRows, r)
	}
	if len(refs) == 0 {
		return
	}
	tab.deleteConfirm = deleteState{
		open: true,
		rows: validRows,
		refs: refs,
	}
}

func (u *UI) renderDeleteDialog(c *ui.Context, tab *TabState) {
	if !tab.deleteConfirm.open {
		return
	}
	title := fmt.Sprintf("Delete this row from %s?", tab.activeNode.Name)
	if len(tab.deleteConfirm.refs) > 1 {
		title = fmt.Sprintf("Delete %d rows from %s?", len(tab.deleteConfirm.refs), tab.activeNode.Name)
	}
	res := ui.AlertDialogWith(
		c,
		&tab.deleteConfirm.open,
		title,
		"This cannot be undone.",
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true},
	)
	if res == 1 {
		u.confirmDelete(c, tab)
	} else if res == 0 || res == ui.AlertDismissed {
		tab.deleteConfirm = deleteState{}
		tab.TableState.Focus(c)
		c.Invalidate()
	}
}

func (u *UI) confirmDelete(c *ui.Context, tab *TabState) {
	rows := tab.deleteConfirm.rows
	refs := tab.deleteConfirm.refs
	tab.deleteConfirm = deleteState{}

	deleted, err := u.svc.DeleteRows(tab.sessionID, refs)
	if err != nil {
		u.setStatus(err.Error(), true)
		tab.statusText = err.Error()
		tab.statusIsErr = true
		c.Toast(err.Error())
		if rErr := u.svc.Refresh(tab.sessionID); rErr != nil {
			tab.loadError = rErr.Error()
		}
		c.Invalidate()
		return
	}

	dropSet := make(map[int]bool, len(rows))
	for _, r := range rows {
		dropSet[r] = true
	}
	maxIdx := -1
	for k := range tab.rows {
		if k > maxIdx {
			maxIdx = k
		}
	}
	compacted := make(map[int][]*string, max(0, len(tab.rows)-len(rows)))
	nextIdx := 0
	for i := 0; i <= maxIdx; i++ {
		if dropSet[i] {
			continue
		}
		if rowData, ok := tab.rows[i]; ok {
			compacted[nextIdx] = rowData
			nextIdx++
		}
	}
	tab.rows = compacted
	if deleted <= 0 {
		deleted = len(rows)
	}
	tab.totalRows = max(0, tab.totalRows-deleted)
	tab.selection.Clear()
	if tab.totalRows == 0 {
		tab.selected = -1
	} else {
		sel := min(rows[0], tab.totalRows-1)
		tab.selected = sel
		tab.selection.Add(sel)
	}
	if !tab.totalFinal && len(tab.rows) < tab.totalRows {
		_ = u.svc.Refresh(tab.sessionID)
	}
	msg := fmt.Sprintf("Deleted %d row", deleted)
	if deleted != 1 {
		msg += "s"
	}
	tab.statusText = msg
	tab.statusIsErr = false
	u.setStatus(msg, false)
	tab.TableState.Focus(c)
	c.Invalidate()
}

func (u *UI) copyFocusedCell(c *ui.Context, tab *TabState) {
	if tab == nil || tab.selected < 0 {
		return
	}
	col := focusedColIndex(tab)
	rowData, ok := tab.rows[tab.selected]
	if !ok || col < 0 || col >= len(rowData) {
		return
	}
	val := ""
	if rowData[col] != nil {
		val = *rowData[col]
	}
	c.WriteClipboard(val)
	u.setStatus("Copied cell", false)
	c.Toast("Copied cell")
}

func (u *UI) copySelectedRowsTSV(c *ui.Context, tab *TabState) {
	indices := selectedRowIndices(tab)
	if len(indices) == 0 {
		return
	}
	rows := make([][]*string, 0, len(indices))
	for _, idx := range indices {
		if rowData, ok := tab.rows[idx]; ok {
			rows = append(rows, rowData)
		}
	}
	if len(rows) == 0 {
		return
	}
	c.WriteClipboard(formatTSVRows(rows))
	msg := "Copied row as TSV"
	if len(rows) > 1 {
		msg = fmt.Sprintf("Copied %d rows as TSV", len(rows))
	}
	u.setStatus(msg, false)
	c.Toast(msg)
}

func formatTSVCell(cell *string) string {
	if cell == nil {
		return ""
	}
	s := *cell
	if !strings.ContainsAny(s, "\t\n\r") && !strings.HasPrefix(s, "=") {
		return s
	}
	if strings.HasPrefix(s, "=") {
		s = "'" + s
	}
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\t', '\n', '\r':
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
		default:
			b.WriteByte(s[i])
			inSpace = false
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func formatTSVRows(rows [][]*string) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = formatTSVCell(cell)
		}
		lines[i] = strings.Join(cells, "\t")
	}
	return strings.Join(lines, "\n")
}

func formatRowsJSON(cols []core.WireColumn, rows [][]*string) string {
	objects := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		obj := make(map[string]any, len(cols))
		for i, col := range cols {
			if i >= len(row) || row[i] == nil {
				obj[col.Name] = nil
			} else {
				obj[col.Name] = *row[i]
			}
		}
		objects = append(objects, obj)
	}
	b, _ := json.MarshalIndent(objects, "", "  ")
	return string(b)
}

func formatRowsSQLInsert(tableName string, cols []core.WireColumn, rows [][]*string) string {
	quote := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
	columnNames := make([]string, len(cols))
	for i, col := range cols {
		columnNames[i] = quote(col.Name)
	}
	statements := make([]string, 0, len(rows))
	for _, row := range rows {
		values := make([]string, len(cols))
		for i, col := range cols {
			if i >= len(row) || row[i] == nil {
				values[i] = "NULL"
			} else if col.Encoding == core.EncBase64 {
				data, err := base64.StdEncoding.DecodeString(*row[i])
				if err == nil {
					values[i] = "X'" + fmt.Sprintf("%x", data) + "'"
				} else {
					values[i] = "X''"
				}
			} else {
				values[i] = "'" + strings.ReplaceAll(*row[i], "'", "''") + "'"
			}
		}
		statement := "INSERT INTO " + quote(tableName) + " (" + strings.Join(columnNames, ", ") + ") VALUES (" + strings.Join(values, ", ") + ");"
		statements = append(statements, statement)
	}
	return strings.Join(statements, "\n")
}

func (u *UI) copyRows(c *ui.Context, tab *TabState, fallback int, format string) {
	indices := selectedRowIndices(tab)
	if len(indices) == 0 {
		indices = []int{fallback}
	}
	rows := make([][]*string, 0, len(indices))
	for _, idx := range indices {
		if row, ok := tab.rows[idx]; ok {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return
	}
	text := formatRowsJSON(tab.activeNode.Columns, rows)
	label := "JSON"
	if format == "sql" {
		text = formatRowsSQLInsert(tab.activeNode.Name, tab.activeNode.Columns, rows)
		label = "SQL INSERT"
	}
	c.WriteClipboard(text)
	msg := "Copied rows as " + label
	u.setStatus(msg, false)
	c.Toast(msg)
}

func (u *UI) buildCellContextMenu(c *ui.Context, m *ui.Menu, tab *TabState, row, col int) {
	node := tab.activeNode
	_, rowLoaded := tab.rows[row]
	var fkValue *string
	if rowData, ok := tab.rows[row]; ok && col >= 0 && col < len(rowData) {
		fkValue = rowData[col]
	}
	if m.Item("Edit Cell").Disabled(!rowLoaded || !canEditCell(node, col)).Shortcut(0, ui.KeyF2).Chosen() {
		u.startInlineEdit(tab, row, col)
		c.Invalidate()
	}
	if m.Item("View Cell").Disabled(!rowLoaded).Chosen() {
		u.openCellViewer(tab, row, col)
		c.Invalidate()
	}
	if m.Item("Inspect Row").Disabled(!rowLoaded).Chosen() {
		tab.selected = row
		tab.inspectorOpen = true
		c.Invalidate()
	}
	m.Separator()
	if m.Item("Copy Cell").Disabled(!rowLoaded).Shortcut(ui.Cmd, ui.KeyC).Chosen() {
		tab.selected = row
		tab.TableState.Cells.Cursor = colMeta(node, col).Name
		u.copyFocusedCell(c, tab)
	}
	if m.Item("Copy Row(s) as TSV").Disabled(!rowLoaded).Shortcut(ui.Shift|ui.Cmd, ui.KeyC).Chosen() {
		if len(selectedRowIndices(tab)) == 0 {
			tab.selected = row
		}
		u.copySelectedRowsTSV(c, tab)
	}
	if m.Item("Copy as JSON").Disabled(!rowLoaded).Chosen() {
		u.copyRows(c, tab, row, "json")
	}
	if m.Item("Copy as SQL INSERT").Disabled(!rowLoaded).Chosen() {
		u.copyRows(c, tab, row, "sql")
	}
	if fk := foreignKeyForColumn(tab, colMeta(node, col).Name); fk != nil && rowLoaded && fkValue != nil {
		label := fmt.Sprintf("Go to %s (%s = %s)", fk.RefTable, fk.RefColumn, *fkValue)
		if m.Item(label).Chosen() {
			u.jumpToForeignKey(c, tab, *fk, fkValue)
		}
	}
	m.Separator()
	if m.Item("Insert Row").Disabled(!node.Writable || len(node.Columns) == 0).Shortcut(ui.Cmd, ui.KeyI).Chosen() {
		u.openInsertModal(tab)
		c.Invalidate()
	}
	delRows := selectedRowIndices(tab)
	if len(delRows) == 0 && rowLoaded {
		delRows = []int{row}
	}
	if m.Item("Delete Row(s)").Disabled(!node.Writable || node.PKCol == "" || len(delRows) == 0).Danger().Shortcut(0, ui.KeyDelete).Chosen() {
		u.openDeleteConfirm(tab, delRows)
		c.Invalidate()
	}
}
