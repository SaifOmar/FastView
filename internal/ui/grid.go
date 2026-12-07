package ui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
	"fastview/internal/db"
)

func (u *UI) renderGrid(c *ui.Context, tab *TabState) {
	t := c.Theme()
	node := tab.activeNode
	if tab.structureKey != tab.activeKey && !tab.structureLoads[tab.activeKey] {
		u.loadStructure(c, tab)
	}
	if tab.hiddenColumns[node.Key] == nil {
		tab.hiddenColumns[node.Key] = make(map[string]bool)
	}
	realColumns := make([]int, 0, len(node.Columns))
	for i, col := range node.Columns {
		if !tab.hiddenColumns[node.Key][col.Name] {
			realColumns = append(realColumns, i)
		}
	}
	columns := make([]ui.TableColumn, 0, len(realColumns)+1)
	columns = append(columns, ui.TableColumn{
		ID:        "__row",
		Width:     48,
		MinWidth:  40,
		MaxWidth:  72,
		Fixed:     true,
		Frozen:    true,
		RowHeader: true,
		Align:     ui.End,
	})
	for _, i := range realColumns {
		col := node.Columns[i]
		columns = append(columns, ui.TableColumn{
			Title:    col.Name,
			ID:       col.Name,
			Width:    180,
			MinWidth: 70,
			MaxWidth: 640,
			Sortable: true,
			Align:    ui.Start,
		})
	}
	if layout, ok := tab.layouts[node.Key]; ok {
		tab.TableState.Columns = layout
	}
	tab.TableState.Selected = &tab.selected
	tab.TableState.Selection = &tab.selection
	tab.TableState.CellSelect = true
	tab.TableState.VirtualColumns = true
	tab.TableState.RowHeight = 30
	tab.TableState.CellsStyle = ui.CellsStyle{
		Cell:     t.Accent,
		CellText: t.AccentText,
		Row:      t.Accent.Alpha(0.12),
		Stripe:   t.Text.Alpha(0.04),
	}
	tab.TableState.Sort = &tab.sort
	tab.TableState.HeaderCell = func(_ ui.Element, colIdx int) {
		dataIdx := colIdx - 1
		if dataIdx < 0 || dataIdx >= len(realColumns) {
			return
		}
		col := node.Columns[realColumns[dataIdx]]
		ui.Row(c).AlignItems(ui.Center).Gap(5).Margin(0, 0, 0, 6).Children(func() {
			if col.IsPK {
				ui.Text(c, "PK").FontSize(10).Bold().TextColor(t.Accent).SingleLine()
			}
			if foreignKeyForColumn(tab, col.Name) != nil {
				ui.Text(c, "FK").FontSize(10).Bold().TextColor(t.Warning).SingleLine()
			}
			if col.DBType != "" {
				ui.Text(c, col.DBType).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
		})
	}
	tab.TableState.HeaderMenu = func(m *ui.Menu, colIdx int) {
		dataIdx := colIdx - 1
		if dataIdx >= 0 && dataIdx < len(realColumns) {
			real := realColumns[dataIdx]
			name := node.Columns[real].Name
			visibleCount := len(realColumns)
			if m.Item("Hide \"" + name + "\"").Disabled(visibleCount <= 1).Chosen() {
				if visibleCount > 1 {
					tab.hiddenColumns[node.Key][name] = true
					tab.edit = editState{}
				}
			}
			m.Separator()
		}
		hidden := hiddenColumnNames(node, tab.hiddenColumns[node.Key])
		if len(hidden) > 0 {
			if m.Item("Show all columns").Chosen() {
				tab.hiddenColumns[node.Key] = make(map[string]bool)
			}
			for _, name := range hidden {
				if m.Item("Show \"" + name + "\"").Chosen() {
					delete(tab.hiddenColumns[node.Key], name)
				}
			}
		}
	}
	if !tab.lastSortSet {
		tab.sort = ui.SortOrder{}
		tab.lastSort = tab.sort
		tab.lastSortSet = true
	}
	total := tab.totalRows
	justStartedEdit := false
	table := ui.Table(c.Key("grid-"+node.Key), &tab.TableState, columns, total, func(row, tableCol int) {
		if tableCol == 0 {
			ui.Row(c).Fill().AlignItems(ui.Center).Justify(ui.End).Children(func() {
				ui.Text(c, strconv.Itoa(row+1)).FontSize(12).TextColor(t.TextMuted).SingleLine()
			})
			return
		}
		visibleCol := tableCol - 1
		if visibleCol < 0 || visibleCol >= len(realColumns) {
			return
		}
		col := realColumns[visibleCol]
		if tab.edit.active && tab.edit.row == row && tab.edit.col == col && col < len(node.Columns) {
			u.renderInlineEditor(c, tab, node.Columns[col])
			return
		}
		cell := ui.Row(c).Fill().AlignItems(ui.Center).Children(func() {
			if rowData, ok := tab.rows[row]; ok && col < len(rowData) {
				if rowData[col] == nil {
					nullColor := t.TextMuted
					if tab.TableState.CellSelected(row, tableCol) && tab.TableState.Emphasized(c) {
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

func hiddenColumnNames(node core.WireNode, hidden map[string]bool) []string {
	var names []string
	for _, col := range node.Columns {
		if hidden[col.Name] {
			names = append(names, col.Name)
		}
	}
	return names
}

func foreignKeyForColumn(tab *TabState, column string) *core.ForeignKeyInfo {
	if tab == nil || tab.structureKey != tab.activeKey {
		return nil
	}
	for i := range tab.structure.ForeignKeys {
		if tab.structure.ForeignKeys[i].Column == column {
			return &tab.structure.ForeignKeys[i]
		}
	}
	return nil
}

func (u *UI) jumpToForeignKey(c *ui.Context, tab *TabState, key core.ForeignKeyInfo, value *string) {
	if tab == nil || value == nil {
		return
	}
	var target *core.WireNode
	for i := range tab.catalog {
		node := &tab.catalog[i]
		if node.Kind == "table" && node.Name == key.RefTable {
			if target == nil || node.Schema == tab.activeNode.Schema {
				target = node
			}
			if node.Schema == tab.activeNode.Schema {
				break
			}
		}
	}
	if target == nil {
		return
	}
	quote := `"`
	if tab.driver == "mysql" {
		quote = "`"
	}
	where := quote + strings.ReplaceAll(key.RefColumn, quote, quote+quote) + quote + " = "
	targetType := ""
	for _, col := range target.Columns {
		if col.Name == key.RefColumn {
			targetType = strings.ToUpper(col.DBType)
			break
		}
	}
	numericType := strings.Contains(targetType, "INT") || strings.Contains(targetType, "REAL") || strings.Contains(targetType, "NUM") || strings.Contains(targetType, "DECIMAL") || strings.Contains(targetType, "FLOAT") || strings.Contains(targetType, "DOUBLE")
	if numericType {
		if _, err := strconv.ParseFloat(*value, 64); err == nil {
			where += *value
		} else {
			where += "'" + strings.ReplaceAll(*value, "'", "''") + "'"
		}
	} else {
		where += "'" + strings.ReplaceAll(*value, "'", "''") + "'"
	}
	u.selectNode(c, tab, *target)
	u.applyFilter(tab, where)
	if c != nil {
		c.Invalidate()
	}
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
