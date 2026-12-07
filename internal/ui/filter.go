package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func (u *UI) renderFilter(c *ui.Context, tab *TabState) {
	t := c.Theme()
	node := tab.activeNode
	label := node.Name
	if node.Schema != "" && node.Schema != "main" && node.Schema != "public" {
		label = node.Schema + "." + node.Name
	}
	pageInfo := ""
	first, last := tab.TableState.Visible()
	if tab.totalRows > 0 {
		pageInfo = fmt.Sprintf("%d–%d of %d", min(first+1, tab.totalRows), min(last, tab.totalRows), tab.totalRows)
	}
	focusedCol := focusedColIndex(tab)
	_, rowLoaded := tab.rows[tab.selected]
	hasRow := tab.selected >= 0 && tab.selected < tab.totalRows && rowLoaded
	canEdit := hasRow && canEditCell(node, focusedCol)
	canInsert := node.Writable && len(node.Columns) > 0
	delRows := selectedRowIndices(tab)
	canDelete := node.Writable && node.PKCol != "" && len(delRows) > 0
	canViewCell := hasRow && focusedCol >= 0 && focusedCol < len(node.Columns)
	var focusedFK *core.ForeignKeyInfo
	var focusedFKValue *string
	if canViewCell {
		focusedFK = foreignKeyForColumn(tab, node.Columns[focusedCol].Name)
		if row, ok := tab.rows[tab.selected]; ok && focusedCol < len(row) {
			focusedFKValue = row[focusedCol]
		}
	}
	hiddenCount := len(hiddenColumnNames(node, tab.hiddenColumns[node.Key]))

	ui.Column(c).FillWidth().Gap(4).Padding(5, 8).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			u.renderModeControl(c, tab)
			ui.Divider(c).Height(20)
			ui.Text(c, label).Bold().SingleLine()
			ui.Text(c, pageInfo).TextColor(t.TextMuted).SingleLine()
			if hiddenCount > 0 {
				if ui.Button(c, fmt.Sprintf("%d hidden", hiddenCount)).Tooltip("Show all columns").Clicked() {
					tab.hiddenColumns[node.Key] = make(map[string]bool)
				}
			}
			ui.Spacer(c)
			if tab.mode == 2 {
				ui.Text(c, "Table structure").TextColor(t.TextMuted)
			} else if ui.Button(c, "Refresh").Tooltip("Refresh (F5 or Cmd+R)").Clicked() {
				u.refresh(tab)
			}
			if tab.mode != 2 {
				if ui.Button(c, "Export CSV").Disabled(tab.activeKey == "").Tooltip("Export current view or selected rows (Cmd+E)").Clicked() {
					u.exportCSV(c, tab)
				}
				if ui.Button(c, "Edit").Disabled(!canEdit).Tooltip("Edit focused cell (F2)").Clicked() {
					u.startInlineEdit(tab, tab.selected, focusedCol)
				}
				if ui.Button(c, "Insert").Disabled(!canInsert).Tooltip("Insert row (Cmd+I)").Clicked() {
					u.openInsertModal(tab)
				}
				if ui.Button(c, "Delete").Disabled(!canDelete).Tooltip("Delete selected row(s)").Clicked() {
					u.openDeleteConfirm(tab, delRows)
				}
				if ui.Button(c, "View Cell").Disabled(!canViewCell).Clicked() {
					u.openCellViewer(tab, tab.selected, focusedCol)
				}
				if focusedFK != nil && focusedFKValue != nil {
					label := fmt.Sprintf("Go to %s (%s = %s)", focusedFK.RefTable, focusedFK.RefColumn, *focusedFKValue)
					if ui.Button(c, label).Clicked() {
						u.jumpToForeignKey(c, tab, *focusedFK, focusedFKValue)
					}
				}
				if tab.inspectorOpen {
					if ui.PrimaryButton(c, "Inspector").Tooltip("Toggle row inspector (Enter)").Clicked() {
						tab.inspectorOpen = false
					}
				} else {
					if ui.Button(c, "Inspector").Tooltip("Toggle row inspector (Enter)").Clicked() {
						tab.inspectorOpen = true
					}
				}
			}
		})
		if tab.mode != 2 {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "WHERE").Font("monospace").FontSize(12).TextColor(t.TextMuted)
				in := ui.TextInput(c, &tab.filterText).Ref(&tab.filterHandle).Placeholder("Filter rows…").Grow(1)
				in.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
						tab.filterText = tab.filter
						tab.filterError = ""
						return true
					}
					return false
				})
				if in.Submitted() {
					u.applyFilter(tab, tab.filterText)
				}
				if ui.PrimaryButton(c, "Apply").Tooltip("Apply filter (Enter)").Clicked() {
					u.applyFilter(tab, tab.filterText)
				}
				if ui.Button(c, "Clear").Disabled(tab.filter == "" && tab.filterText == "").Clicked() {
					u.applyFilter(tab, "")
				}
			})
		}
	})
	if tab.mode != 2 && tab.filterError != "" {
		ui.Text(c, tab.filterError).FontSize(12).TextColor(t.Danger).Padding(4, 8)
	}
	if tab.mode != 2 && tab.loading {
		ui.Text(c, "Loading rows…").FontSize(11).TextColor(t.TextMuted).Padding(2, 8)
	}
	if tab.mode != 2 && tab.loadError != "" {
		ui.Text(c, tab.loadError).FontSize(12).TextColor(t.Danger).Padding(4, 8)
	}
	if tab.mode != 2 {
		c.OnWindowShortcut(ui.Cmd, ui.KeyF, func() { tab.filterHandle.Focus(c) })
		c.OnWindowShortcut(0, ui.KeyF5, func() { u.refresh(tab) })
		c.OnWindowShortcut(ui.Cmd, ui.KeyR, func() { u.refresh(tab) })
		c.OnWindowShortcut(ui.Cmd, ui.KeyE, func() { u.exportCSV(c, tab) })
		c.OnWindowShortcut(ui.Cmd, ui.KeyI, func() {
			if canInsert && !tab.hasModalOpen() {
				u.openInsertModal(tab)
				c.Invalidate()
			}
		})
	}
}

func (u *UI) renderModeControl(c *ui.Context, tab *TabState) {
	if ui.Segmented(c, &tab.mode, "Data", "Query", "Structure").Label("View").Changed() && tab.mode == 2 {
		u.loadStructure(c, tab)
	}
}

func (u *UI) exportCSV(c *ui.Context, tab *TabState) {
	if tab == nil || !tab.connected() || tab.activeKey == "" {
		return
	}
	var rows [][]*string
	for _, row := range selectedRowIndices(tab) {
		if values, ok := tab.rows[row]; ok {
			rows = append(rows, values)
		}
	}
	if len(rows) == 0 {
		rows = nil
	}
	selection := len(rows) > 0
	label := tab.activeNode.Name
	svc := c.Services()
	go func() {
		path, err := u.svc.ExportCSV(tab.sessionID, label, rows)
		u.runOnUI(svc, func() {
			if err != nil {
				tab.statusText = err.Error()
				tab.statusIsErr = true
				u.setStatus(err.Error(), true)
				u.queueToast(err.Error())
				return
			}
			if path == "" {
				return
			}
			kind := "current view"
			if selection {
				kind = fmt.Sprintf("%d selected rows", len(rows))
			}
			tab.statusText = "Exporting " + kind + " to " + path
			tab.statusIsErr = false
			u.setStatus(tab.statusText, false)
		})
	}()
}

func (u *UI) applyFilter(tab *TabState, where string) {
	if err := u.svc.SetFilter(tab.sessionID, where); err != nil {
		tab.filterError = err.Error()
		u.setStatus(err.Error(), true)
		return
	}
	tab.filter = where
	tab.filterText = where
	tab.filterError = ""
	tab.rows = make(map[int][]*string)
	tab.requested = map[int]bool{0: true}
	tab.loading = true
	tab.edit = editState{}
	tab.selected = -1
	tab.selection.Clear()
}

func (u *UI) refresh(tab *TabState) {
	if tab == nil || !tab.connected() {
		return
	}
	tab.edit = editState{}
	if err := u.svc.Refresh(tab.sessionID); err != nil {
		tab.loadError = err.Error()
		u.setStatus(err.Error(), true)
	}
}
