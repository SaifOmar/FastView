package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
	"fastview/internal/db"
)

func (u *UI) renderGrid(c *ui.Context, tab *TabState) {
	t := c.Theme()
	node := tab.activeNode
	columns := make([]ui.TableColumn, len(node.Columns))
	for i, col := range node.Columns {
		title := col.Name
		if col.IsPK {
			title += " · PK"
		}
		if col.DBType != "" {
			title += " · " + col.DBType
		}
		align := ui.Start
		typ := strings.ToUpper(col.DBType)
		if strings.Contains(typ, "INT") || strings.Contains(typ, "REAL") || strings.Contains(typ, "NUM") || strings.Contains(typ, "DECIMAL") || strings.Contains(typ, "FLOAT") {
			align = ui.End
		}
		columns[i] = ui.TableColumn{Title: title, ID: col.Name, Width: 180, MinWidth: 70, MaxWidth: 640, Sortable: true, Align: align}
	}
	if layout, ok := tab.layouts[node.Key]; ok {
		tab.TableState.Columns = layout
	}
	tab.TableState.Selected = &tab.selected
	tab.TableState.Selection = &tab.selection
	tab.TableState.CellSelect = true
	tab.TableState.VirtualColumns = true
	tab.TableState.Sort = &tab.sort
	if !tab.lastSortSet {
		tab.sort = ui.SortOrder{}
		tab.lastSort = tab.sort
		tab.lastSortSet = true
	}
	total := tab.totalRows
	if total == 0 && tab.loading {
		total = db.PageSize
	}
	justStartedEdit := false
	table := ui.Table(c, &tab.TableState, columns, total, func(row, col int) {
		if tab.edit.active && tab.edit.row == row && tab.edit.col == col && col < len(node.Columns) {
			u.renderInlineEditor(c, tab, node.Columns[col])
			return
		}
		cell := ui.Box(c).Fill().Margin(-t.Space(1.5), -t.Space(2.5)).Background(func() ui.Color {
			if row%2 == 1 {
				return t.Surface
			}
			return t.Background
		}()).Children(func() {
			if rowData, ok := tab.rows[row]; ok && col < len(rowData) {
				if rowData[col] == nil {
					nullColor := t.TextMuted
					if tab.TableState.CellSelected(row, col) && tab.TableState.Emphasized(c) {
						nullColor = t.AccentText
					}
					ui.Text(c, "NULL").Italic().TextColor(nullColor).SingleLine()
					return
				}
				value := formatGridCell(rowData[col], colMeta(node, col))
				txt := ui.Text(c, value).SingleLine().Ellipsis("…")
				if colMeta(node, col).Encoding == core.EncBase64 {
					txt.Font("monospace").FontSize(12)
				}
				return
			}
			ui.Text(c, "Loading…").SingleLine().TextColor(t.TextMuted)
		}).ContextMenu(func(m *ui.Menu) {
			u.buildCellContextMenu(c, m, tab, row, col)
		})
		if cell.RowDoubleClicked() {
			if _, ok := tab.rows[row]; ok {
				if canEditCell(node, col) {
					u.startInlineEdit(tab, row, col)
					justStartedEdit = true
					c.Invalidate()
				} else {
					u.openCellViewer(tab, row, col)
					justStartedEdit = true
					c.Invalidate()
				}
			}
		}
	}).Fill()
	if table.Changed() {
		tab.layouts[node.Key] = tab.TableState.Columns
	}
	if tab.TableState.Sort != nil && *tab.TableState.Sort != tab.lastSort {
		sort := *tab.TableState.Sort
		tab.lastSort = sort
		tab.sort = sort
		if sort.Column != "" {
			if err := u.svc.SetSort(tab.sessionID, sort.Column, sort.Descending); err != nil {
				tab.loadError = err.Error()
				u.setStatus(err.Error(), true)
			} else {
				tab.rows = make(map[int][]*string)
				tab.requested = map[int]bool{0: true}
				tab.loading = true
				tab.edit = editState{}
			}
		}
	}
	if tab.edit.active && !justStartedEdit && (tab.selected != tab.edit.row || focusedColIndex(tab) != tab.edit.col) {
		tab.edit = editState{}
	}
	if !c.FocusTakesText() && !tab.edit.active && !tab.hasModalOpen() {
		if table.Shortcut(0, ui.KeyF2) {
			if tab.selected >= 0 {
				u.tryStartInlineEdit(c, tab, tab.selected, focusedColIndex(tab))
			}
		}
		if table.Shortcut(0, ui.KeyDelete) {
			if rows := selectedRowIndices(tab); node.Writable && node.PKCol != "" && len(rows) > 0 {
				u.openDeleteConfirm(tab, rows)
				c.Invalidate()
			}
		}
		if table.Shortcut(ui.Shift|ui.Cmd, ui.KeyC) {
			u.copySelectedRowsTSV(c, tab)
		}
		if table.Shortcut(ui.Shift|ui.Cmd, ui.KeyJ) {
			u.copyRows(c, tab, tab.selected, "json")
		}
		if table.Shortcut(ui.Shift|ui.Cmd, ui.KeyI) {
			u.copyRows(c, tab, tab.selected, "sql")
		}
		if table.Shortcut(ui.Cmd, ui.KeyC) {
			u.copyFocusedCell(c, tab)
		}
		if !justStartedEdit && table.Submitted() && tab.selected >= 0 {
			tab.inspectorOpen = !tab.inspectorOpen
			c.Invalidate()
		}
	}
	first, last := tab.TableState.Visible()
	if total == 0 && tab.activeKey != "" && tab.loading {
		first, last = 0, 1
	}
	u.requestVisible(tab, first, last, total)
}

func (u *UI) requestVisible(tab *TabState, first, last, total int) {
	if tab == nil || tab.activeKey == "" {
		return
	}
	if tab.totalFinal && total == 0 {
		return
	}
	if last <= first {
		first, last = 0, 1
	}
	start := max(0, first/db.PageSize)
	end := max(start, max(first, last-1)/db.PageSize)
	if !tab.totalFinal && last >= (end+1)*db.PageSize-db.PageSize/4 {
		end++
	}
	if tab.totalFinal && total > 0 {
		end = min(end, (total-1)/db.PageSize)
	}
	for page := start; page <= end && page < core.MaxPages; page++ {
		offset := page * db.PageSize
		if tab.requested[offset] {
			continue
		}
		if _, ok := tab.rows[offset]; ok {
			continue
		}
		tab.requested[offset] = true
		tab.loading = true
		if err := u.svc.RequestPage(tab.sessionID, offset); err != nil {
			delete(tab.requested, offset)
			tab.loadError = err.Error()
			u.setStatus(err.Error(), true)
		}
	}
}

func activeNode(catalog []core.WireNode, key string) (core.WireNode, bool) {
	for _, node := range catalog {
		if node.Key == key {
			return node, true
		}
	}
	return core.WireNode{}, false
}
