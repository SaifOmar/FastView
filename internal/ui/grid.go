package ui

import (
	"encoding/base64"
	"fmt"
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
		columns[i] = ui.TableColumn{Title: col.Name, ID: col.Name, Width: 180, MinWidth: 70, MaxWidth: 640, Sortable: true}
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
	table := ui.Table(c, &tab.TableState, columns, total, func(row, col int) {
		if rowData, ok := tab.rows[row]; ok && col < len(rowData) {
			if rowData[col] == nil {
				ui.Text(c, "NULL").Italic().TextColor(t.TextMuted).SingleLine()
				return
			}
			value := *rowData[col]
			if col < len(node.Columns) && node.Columns[col].Encoding == core.EncBase64 {
				if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
					value = fmt.Sprintf("<BLOB %d bytes>", len(decoded))
				} else {
					value = "<BLOB>"
				}
			}
			value = strings.ReplaceAll(strings.ReplaceAll(value, "\n", " "), "\r", " ")
			ui.Text(c, value).SingleLine().Ellipsis("…")
			return
		}
		ui.Text(c, "Loading…").SingleLine().TextColor(t.TextMuted)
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
			}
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
