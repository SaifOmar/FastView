package ui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"fastview/internal/core"
)

func (u *UI) renderPalette(c *ui.Context) {
	actions := []command.Item{
		{ID: "mode:data", Title: "Mode: Data", Detail: "Action", Keywords: "table rows"},
		{ID: "mode:structure", Title: "Mode: Structure", Detail: "Action", Keywords: "schema ddl"},
		{ID: "mode:query", Title: "Mode: Query", Detail: "Action", Keywords: "sql console"},
		{ID: "new-tab", Title: "New Tab", Detail: "Action", Keywords: "connect database"},
		{ID: "refresh", Title: "Refresh", Detail: "Action", Keywords: "reload"},
		{ID: "inspector", Title: "Toggle Row Inspector", Detail: "Action", Keywords: "details"},
		{ID: "export-csv", Title: "Export CSV", Detail: "Action", Keywords: "download"},
		{ID: "theme:system", Title: "Theme: System", Detail: "Action"},
		{ID: "theme:light", Title: "Theme: Light", Detail: "Action"},
		{ID: "theme:dark", Title: "Theme: Dark", Detail: "Action"},
	}
	if u.hasOmarchyTheme() {
		actions = append(actions, command.Item{ID: "theme:omarchy", Title: "Theme: Omarchy", Detail: "Action"})
	}
	items := make([]command.Item, 0, len(actions)+8)
	tab := u.activeTab()
	if tab != nil && tab.connected() {
		for _, node := range tab.catalog {
			if node.Kind != "table" && node.Kind != "view" {
				continue
			}
			label := node.Name
			if node.Schema != "" && node.Schema != "main" && node.Schema != "public" {
				label = node.Schema + "." + label
			}
			category := "Table"
			if node.Kind == "view" {
				category = "View"
			}
			items = append(items, command.Item{ID: "table:" + node.Key, Title: label, Detail: category, Keywords: "table view"})
		}
	}
	items = append(items, actions...)
	for _, saved := range u.savedConnections {
		items = append(items, command.Item{
			ID:       "connection:" + saved.ID,
			Title:    saved.Name,
			Detail:   "Saved",
			Keywords: "saved connection database " + saved.Driver,
		})
	}
	u.palette.Height = 360
	chosen, ok := command.Palette(c, &u.palette, items)
	if ok {
		u.runPaletteCommand(c, chosen)
	}
}

func (u *UI) runPaletteCommand(c *ui.Context, id string) {
	tab := u.activeTab()
	switch id {
	case "mode:data":
		if tab != nil {
			tab.mode = 0
		}
	case "mode:structure":
		if tab != nil {
			tab.mode = 2
			if tab.activeKey != "" {
				u.loadStructure(c, tab)
			}
		}
	case "mode:query":
		if tab != nil {
			tab.mode = 1
		}
	case "new-tab":
		u.newConnectTab()
	case "refresh":
		u.refresh(tab)
	case "inspector":
		if tab != nil && tab.connected() {
			tab.inspectorOpen = !tab.inspectorOpen
		}
	case "export-csv":
		u.exportCSV(c, tab)
	case "theme:system", "theme:omarchy", "theme:light", "theme:dark":
		theme := id[len("theme:"):]
		u.svc.SetThemePreference(theme)
		c.Invalidate()
	default:
		if len(id) > len("table:") && id[:len("table:")] == "table:" && tab != nil {
			key := id[len("table:"):]
			if node, ok := activeNode(tab.catalog, key); ok {
				tab.mode = 0
				u.selectNode(c, tab, node)
			}
			return
		}
		if len(id) > len("connection:") && id[:len("connection:")] == "connection:" {
			connectionID := id[len("connection:"):]
			for _, saved := range u.savedConnections {
				if saved.ID == connectionID {
					u.openSavedConnection(c, saved)
					return
				}
			}
		}
	}
}

func (u *UI) openSavedConnection(c *ui.Context, saved core.SavedConnection) {
	tab := u.newConnectTab()
	if saved.Driver == "sqlite" {
		tab.connect.sqlitePath = saved.Path
		u.openSQLite(c.Services(), tab)
		return
	}
	if saved.Driver == "mysql" && saved.MySQL != nil {
		p := *saved.MySQL
		prefillMySQL(&tab.connect, p)
		return
	}
	if saved.Postgres == nil {
		return
	}
	params := *saved.Postgres
	label := fmt.Sprintf("%s:%d/%s", params.Host, params.Port, params.Database)
	prefillPostgres(&tab.connect, core.RecentEntry{
		Kind: "postgres", Label: label, Host: params.Host, Port: params.Port,
		Database: params.Database, User: params.User, SSLMode: params.SSLMode,
	})
}
