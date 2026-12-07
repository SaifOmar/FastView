package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (u *UI) renderConsole(c *ui.Context, tab *TabState) {
	c.OnWindowShortcut(ui.Cmd, ui.KeyEnter, func() { u.runQuery(c, tab) })
	theme := c.Theme()
	ui.SplitVertical(c, &tab.querySplit, func() {
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(6, 8).Children(func() {
				ui.Text(c, "One read statement: SELECT, WITH, VALUES or EXPLAIN.").TextColor(theme.TextMuted)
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
				if ui.PrimaryButton(c, "Run").Disabled(tab.queryRunning).Tooltip("Run query (Cmd+Enter)").Clicked() {
					u.runQuery(c, tab)
				}
			})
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
