package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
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
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(8).Children(func() {
		ui.Text(c, label).Bold().SingleLine()
		ui.Text(c, pageInfo).TextColor(t.TextMuted).SingleLine()
		if ui.Button(c, "Refresh").Tooltip("Refresh (F5 or Cmd+R)").Clicked() {
			u.refresh(tab)
		}
		ui.Text(c, "WHERE").TextColor(t.TextMuted)
		in := ui.TextInput(c, &tab.filterText).Ref(&tab.filterHandle).Placeholder("e.g. price > 10 AND name LIKE 'a%'").Grow(1)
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
	if tab.filterError != "" {
		ui.Text(c, tab.filterError).FontSize(12).TextColor(t.Danger).Padding(4, 8)
	}
	if tab.loading {
		ui.Text(c, "Loading rows…").FontSize(11).TextColor(t.TextMuted).Padding(2, 8)
	}
	if tab.loadError != "" {
		ui.Text(c, tab.loadError).FontSize(12).TextColor(t.Danger).Padding(4, 8)
	}
	c.OnWindowShortcut(ui.Cmd, ui.KeyF, func() { tab.filterHandle.Focus(c) })
	c.OnWindowShortcut(0, ui.KeyF5, func() { u.refresh(tab) })
	c.OnWindowShortcut(ui.Cmd, ui.KeyR, func() { u.refresh(tab) })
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
}

func (u *UI) refresh(tab *TabState) {
	if tab == nil || !tab.connected() {
		return
	}
	if err := u.svc.Refresh(tab.sessionID); err != nil {
		tab.loadError = err.Error()
		u.setStatus(err.Error(), true)
	}
}
