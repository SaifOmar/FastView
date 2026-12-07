package ui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"fastview/internal/core"
)

func (u *UI) loadStructure(c *ui.Context, tab *TabState) {
	if tab == nil || !tab.connected() || tab.activeKey == "" {
		return
	}
	sessionID, schema, name, key := tab.sessionID, tab.activeNode.Schema, tab.activeNode.Name, tab.activeKey
	if structure, ok := tab.structures[key]; ok {
		tab.structure = structure
		tab.structureKey = key
		tab.schemaLoading = false
		tab.structureError = ""
		tab.structureEditor.Buffer.Set(structure.DDL)
		return
	}
	if tab.structureLoads[key] {
		tab.schemaLoading = true
		return
	}
	if tab.structureKey == key && tab.structureError != "" {
		return
	}
	tab.structureLoads[key] = true
	tab.schemaLoading = true
	tab.structureError = ""
	svc := c.Services()
	go func() {
		structure, err := u.svc.TableStructure(sessionID, schema, name)
		u.runOnUI(svc, func() {
			if !u.hasTab(tab.id) || tab.sessionID != sessionID {
				return
			}
			delete(tab.structureLoads, key)
			if err != nil {
				if tab.activeKey == key {
					tab.schemaLoading = false
					tab.structureError = err.Error()
					tab.structure = core.TableStructure{}
					tab.structureKey = key
				}
				return
			}
			tab.structures[key] = structure
			if tab.activeKey != key {
				return
			}
			tab.schemaLoading = false
			tab.structure = structure
			tab.structureKey = key
			tab.structureEditor.Buffer.Set(structure.DDL)
			tab.structureEditor.Buffer.SetLanguage(editor.LanguageFor("schema.sql"))
		})
	}()
}

func (u *UI) renderStructure(c *ui.Context, tab *TabState) {
	t := c.Theme()
	if tab.structureKey != tab.activeKey && !tab.schemaLoading {
		u.loadStructure(c, tab)
	}
	if tab.schemaLoading {
		ui.Text(c, "Loading structure…").TextColor(t.TextMuted).Padding(12)
		return
	}
	if tab.structureError != "" {
		ui.Text(c, tab.structureError).TextColor(t.Danger).Padding(12)
		return
	}
	if tab.structureKey != tab.activeKey {
		ui.Text(c, "Loading structure…").TextColor(t.TextMuted).Padding(12)
		return
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(14).Padding(12).Children(func() {
			ui.Text(c, "Columns").FontSize(14).Bold()
			columns := []ui.TableColumn{
				{Title: "Name", Width: 180, MinWidth: 100},
				{Title: "Type", Width: 150, MinWidth: 100},
				{Title: "Nullable", Width: 90, MinWidth: 80},
				{Title: "Primary Key", Width: 110, MinWidth: 90},
				{Title: "Default", Width: 180, MinWidth: 100},
			}
			ui.Table(c, &tab.structTable, columns, len(tab.structure.Columns), func(row, col int) {
				column := tab.structure.Columns[row]
				value := ""
				switch col {
				case 0:
					value = column.Name
				case 1:
					value = column.Type
				case 2:
					if column.Nullable {
						value = "YES"
					} else {
						value = "NO"
					}
				case 3:
					if column.PrimaryKey {
						value = "PK"
					}
				case 4:
					value = column.Default
				}
				text := ui.Text(c, value).SingleLine().Ellipsis("…")
				if col == 1 {
					text.Font("monospace")
				}
			}).Height(190)

			ui.Text(c, "Indexes").FontSize(14).Bold()
			if len(tab.structure.Indexes) == 0 {
				ui.Text(c, "No indexes").TextColor(t.TextMuted)
			} else {
				ui.Column(c).FillWidth().Gap(5).Children(func() {
					for _, index := range tab.structure.Indexes {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(6, 8).Radius(5).Background(t.Surface).Children(func() {
							ui.Text(c, index.Name).Font("monospace").SingleLine()
							if index.Unique {
								ui.Text(c, "UNIQUE").FontSize(10).TextColor(t.Accent).Padding(2, 5).Radius(3).Background(t.Background)
							}
							detail := strings.Join(index.Columns, ", ")
							if detail == "" {
								detail = index.Definition
							}
							ui.Text(c, detail).Font("monospace").SingleLine().Ellipsis("…").TextColor(t.TextMuted)
						})
					}
				})
			}

			ui.Text(c, "Foreign Keys").FontSize(14).Bold()
			if len(tab.structure.ForeignKeys) == 0 {
				ui.Text(c, "No foreign keys").TextColor(t.TextMuted)
			} else {
				ui.Column(c).FillWidth().Gap(5).Children(func() {
					for _, key := range tab.structure.ForeignKeys {
						detail := key.Column + " -> " + key.RefTable + "(" + key.RefColumn + ")"
						if key.OnUpdate != "" && !strings.EqualFold(key.OnUpdate, "NO ACTION") {
							detail += " · ON UPDATE " + key.OnUpdate
						}
						if key.OnDelete != "" && !strings.EqualFold(key.OnDelete, "NO ACTION") {
							detail += " · ON DELETE " + key.OnDelete
						}
						ui.Text(c, detail).Font("monospace").SingleLine().Ellipsis("…").Padding(6, 8).Radius(5).Background(t.Surface)
					}
				})
			}

			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, "DDL").FontSize(14).Bold()
				ui.Spacer(c)
				if ui.Button(c, "Copy DDL").Disabled(tab.structure.DDL == "").Clicked() {
					c.WriteClipboard(tab.structure.DDL)
				}
			})
			tab.structureEditor.ReadOnly = true
			tab.structureEditor.SoftWrap = true
			editor.View(c, &tab.structureEditor).Height(280)
		})
	})
}
