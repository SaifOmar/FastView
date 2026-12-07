package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func SQLCompletions(tab *TabState, prefix string) []editor.Completion {
	words := []string{"SELECT", "FROM", "WHERE", "JOIN", "LEFT JOIN", "RIGHT JOIN", "ORDER BY", "GROUP BY", "LIMIT", "INSERT INTO", "UPDATE", "DELETE FROM", "VALUES", "SET", "CREATE TABLE", "ALTER TABLE", "DROP TABLE", "AND", "OR", "AS", "ON", "HAVING", "UNION", "EXPLAIN"}
	for _, node := range tab.catalog {
		words = append(words, node.Name)
	}
	for _, col := range tab.structure.Columns {
		words = append(words, col.Name)
	}
	if structure, ok := tab.structures[tab.activeKey]; ok {
		for _, col := range structure.Columns {
			words = append(words, col.Name)
		}
	}
	seen := make(map[string]bool)
	out := make([]editor.Completion, 0, len(words))
	prefix = strings.ToLower(prefix)
	for _, word := range words {
		key := strings.ToLower(word)
		if seen[key] || prefix != "" && !strings.HasPrefix(key, prefix) {
			continue
		}
		seen[key] = true
		out = append(out, editor.Completion{Label: word, Kind: editor.CompletionText})
	}
	return out
}

func (u *UI) renderConsole(c *ui.Context, tab *TabState) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyEnter, func() { u.runQuery(c, tab) })
	theme := c.Theme()
	ui.SplitVertical(c, &tab.querySplit, func() {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(8).Padding(6, 8).Children(func() {
				ui.Text(c, "One read statement: SELECT, WITH, VALUES or EXPLAIN.").TextColor(theme.TextMuted)
				ui.Text(c, "Read-only").TextColor(theme.TextMuted)
				ui.Checkbox(c, &tab.queryReadWrite, "Read-write")
				ui.Spacer(c)
				status := "Ready"
				if tab.queryRunning {
					status = fmt.Sprintf("Running · %s", time.Since(tab.queryStarted).Round(time.Millisecond))
				} else if tab.queryFinal {
					unit := "rows"
					if tab.queryTotal == 1 {
						unit = "row"
					}
					status = fmt.Sprintf("%d %s · %s", tab.queryTotal, unit, tab.queryElapsed.Round(time.Millisecond))
				}
				ui.Text(c, status).TextColor(theme.TextMuted)
				runLabel := "Run"
				if !tab.QueryEditor.Selection().Empty() {
					runLabel = "Run Selection"
				}
				if ui.PrimaryButton(c, runLabel).Disabled(tab.queryRunning).Tooltip("Run query (Cmd+Enter)").Clicked() {
					u.runQuery(c, tab)
				}
				if ui.Button(c, "History").Clicked() {
					tab.historyOpen = !tab.historyOpen
				}
				if tab.queryFinal && len(tab.queryColumns) > 0 {
					if ui.Button(c, "Export CSV").Clicked() {
						u.exportQuery(c, tab, "csv")
					}
					if ui.Button(c, "Export JSON").Clicked() {
						u.exportQuery(c, tab, "json")
					}
				}
			})
			if tab.historyOpen {
				u.renderQueryHistory(c, tab)
			}
			if tab.readOnlyWarning != "" {
				ui.Text(c, tab.readOnlyWarning).FontSize(12).TextColor(theme.Warning).Padding(4, 8)
			}
			if tab.queryError != "" {
				ui.Text(c, tab.queryError).FontSize(12).TextColor(theme.Danger).Padding(4, 8)
			}
			editor.View(c, &tab.QueryEditor).Fill()
		})
	}, func() {
		u.renderQueryResults(c, tab)
	}).Fill()
}

func (u *UI) renderQueryHistory(c *ui.Context, tab *TabState) {
	ui.Column(c).FillWidth().Padding(8).Gap(4).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Recent queries").Bold()
			ui.Spacer(c)
			if ui.Button(c, "Clear").Clicked() {
				tab.queryHistory = nil
			}
		})
		for i, entry := range tab.queryHistory {
			label := fmt.Sprintf("%s · %d rows", entry.SQL, entry.Rows)
			if ui.Button(c.Key(fmt.Sprintf("history-%d", i)), label).FillWidth().Clicked() {
				tab.QueryEditor.Buffer.Set(entry.SQL)
				tab.historyOpen = false
			}
		}
	})
}

func (u *UI) exportQuery(c *ui.Context, tab *TabState, format string) {
	rows := make([][]*string, 0, len(tab.queryRows))
	indices := make([]int, 0, len(tab.queryRows))
	for i := range tab.queryRows {
		indices = append(indices, i)
	}
	sort.Ints(indices)
	for _, i := range indices {
		rows = append(rows, tab.queryRows[i])
	}
	path, err := u.svc.ExportQueryResult("query-results", format, tab.queryColumns, rows)
	if err != nil {
		u.setStatus(err.Error(), true)
		c.Toast(err.Error())
		return
	}
	if path == "" {
		return
	}
	msg := "Exported query results to " + path
	u.setStatus(msg, false)
	c.Toast(msg)
}

func (u *UI) renderQueryResults(c *ui.Context, tab *TabState) {
	columns := make([]ui.TableColumn, len(tab.queryColumns))
	for i, col := range tab.queryColumns {
		columns[i] = ui.TableColumn{Title: col.Name, ID: col.Name, Width: 180, MinWidth: 70, MaxWidth: 640}
	}
	tab.queryTableState.Selected = &tab.querySelected
	tab.queryTableState.Selection = &tab.querySelection
	tab.queryTableState.CellSelect = true
	tab.queryTableState.VirtualColumns = true
	total := tab.queryTotal
	if !tab.queryFinal && len(tab.queryRows) > total {
		total = len(tab.queryRows)
	}
	ui.Table(c, &tab.queryTableState, columns, total, func(row, col int) {
		ui.Box(c).FillWidth().Children(func() {
			cells, ok := tab.queryRows[row]
			if !ok || col >= len(cells) {
				ui.Text(c, "Loading…").SingleLine().TextColor(c.Theme().TextMuted)
				return
			}
			meta := tab.queryColumns[col]
			ui.Text(c, formatGridCell(cells[col], meta)).SingleLine().Ellipsis("…")
		})
	}).Fill()
}
