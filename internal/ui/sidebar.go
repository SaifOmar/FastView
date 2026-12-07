package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
	"fastview/internal/db"
)

func (u *UI) renderSidebar(c *ui.Context, tab *TabState) {
	t := c.Theme()
	tables, views := make([]core.WireNode, 0), make([]core.WireNode, 0)
	for _, node := range tab.catalog {
		switch node.Kind {
		case "table":
			tables = append(tables, node)
		case "view":
			views = append(views, node)
		}
	}
	ui.Column(c).Fill().Padding(8).Gap(10).Children(func() {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				u.renderNodeGroup(c, tab, "Tables", tables, t)
				u.renderNodeGroup(c, tab, "Views", views, t)
			})
		})
	})
}

func (u *UI) renderNodeGroup(c *ui.Context, tab *TabState, title string, nodes []core.WireNode, t *ui.Theme) {
	if len(nodes) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Text(c, title).FontSize(12).Bold().TextColor(t.TextMuted)
		for _, node := range nodes {
			active := tab.activeKey == node.Key
			bg := t.Background
			if active {
				bg = t.SurfacePressed
			}
			label := node.Name
			if node.Schema != "" && node.Schema != "main" && node.Schema != "public" {
				label = node.Schema + "." + node.Name
			}
			meta := ""
			if node.EstRows >= 0 {
				meta = fmt.Sprintf("%d rows", node.EstRows)
			}
			if ui.Button(c, label).FillWidth().Background(bg).Tooltip(meta).Clicked() {
				u.selectNode(tab, node)
			}
			ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).Padding(2, 8)
		}
	})
}

func (u *UI) selectNode(tab *TabState, node core.WireNode) {
	if err := u.svc.SelectTable(tab.sessionID, node.Schema, node.Name); err != nil {
		tab.loadError = err.Error()
		u.setStatus(err.Error(), true)
		return
	}
	tab.activeKey = node.Key
	tab.activeNode = node
	tab.totalRows = min(max(int(node.EstRows), db.PageSize), core.MaxPages*db.PageSize)
	tab.totalFinal = false
	tab.rows = make(map[int][]*string)
	tab.requested = map[int]bool{0: true}
	tab.loading = true
	tab.loadError = ""
	tab.filter = ""
	tab.filterText = ""
	tab.filterError = ""
	tab.lastSortSet = false
	tab.TableState.Sort = nil
	tab.TableState.Columns = tab.layouts[node.Key]
	tab.selected = -1
	tab.selection.Clear()
	tab.edit = editState{}
	tab.insert = insertState{}
	tab.deleteConfirm = deleteState{}
	tab.viewer = cellViewerState{}
}
