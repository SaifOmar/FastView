package ui

import (
	"fmt"
	"strings"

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
	ui.Column(c).Fill().Padding(8).Gap(8).Background(t.Surface).Children(func() {
		ui.TextInput(c, &tab.sidebarFilter).Placeholder("Filter tables…").FillWidth()
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				u.renderNodeGroup(c, tab, "TABLES", tables, "T", t)
				u.renderNodeGroup(c, tab, "VIEWS", views, "V", t)
			})
		})
	})
}

func (u *UI) renderNodeGroup(c *ui.Context, tab *TabState, title string, nodes []core.WireNode, badge string, t *ui.Theme) {
	filtered := make([]core.WireNode, 0, len(nodes))
	query := strings.ToLower(strings.TrimSpace(tab.sidebarFilter))
	for _, node := range nodes {
		if strings.Contains(strings.ToLower(node.Name), query) || strings.Contains(strings.ToLower(node.Schema), query) {
			filtered = append(filtered, node)
		}
	}
	if len(filtered) == 0 && query != "" {
		return
	}
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Text(c, fmt.Sprintf("%s (%d)", title, len(filtered))).FontSize(11).Bold().TextColor(t.TextMuted).Padding(4, 4)
		for i, node := range filtered {
			active := tab.activeKey == node.Key
			bg := t.Surface
			if active {
				bg = t.SurfacePressed
			}
			label := node.Name
			if node.Schema != "" && node.Schema != "main" && node.Schema != "public" {
				label = node.Schema + "." + node.Name
			}
			meta := ""
			if node.EstRows > 0 {
				meta = fmt.Sprintf("%d rows", node.EstRows)
			}
			btn := ui.ButtonBase(c.Key(fmt.Sprintf("node-%s-%d", title, i))).Label(label).FillWidth().Padding(5, 6).Radius(5).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
					accent := ui.Transparent
					if active {
						accent = t.Accent
					}
					ui.Box(c).Size(2, 18).Radius(1).Background(accent)
					ui.Text(c, badge).Font("monospace").FontSize(11).TextColor(t.TextMuted).Padding(2, 4).Radius(3).Background(t.Background)
					ui.Text(c, label).SingleLine().Ellipsis("…").Grow(1)
					if meta != "" {
						ui.Text(c, meta).FontSize(10).TextColor(t.TextMuted).SingleLine()
					}
				})
			})
			if btn.Hovered() {
				btn.Background(t.SurfacePressed)
			} else {
				btn.Background(bg)
			}
			if btn.Clicked() {
				u.selectNode(c, tab, node)
			}
		}
	})
}

func (u *UI) selectNode(c *ui.Context, tab *TabState, node core.WireNode) {
	tab.generation = -1
	tab.activeKey = node.Key
	tab.rows = make(map[int][]*string)
	tab.totalRows = 0
	tab.totalFinal = false
	tab.requested = make(map[int]bool)
	tab.structureKey = ""
	tab.structure = core.TableStructure{}
	tab.structureError = ""
	tab.schemaLoading = false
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
	tab.TableState.ScrollTo(0, ui.Start)
	tab.selected = -1
	tab.selection.Clear()
	tab.edit = editState{}
	tab.insert = insertState{}
	tab.deleteConfirm = deleteState{}
	tab.viewer = cellViewerState{}
	if err := u.svc.SelectTable(tab.sessionID, node.Schema, node.Name); err != nil {
		tab.loading = false
		tab.loadError = err.Error()
		u.setStatus(err.Error(), true)
		return
	}
	u.loadStructure(c, tab)
}
