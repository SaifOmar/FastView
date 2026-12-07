package ui

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

var sslModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}

type connectForm struct {
	sqlitePath      string
	sqliteErr       string
	pgHost          string
	pgPort          string
	pgDatabase      string
	pgUser          string
	pgPassword      string
	pgSSLMode       string
	pgConnectionURL string
	pgPendingURL    string
	connectionName  string
	busy            bool
	pgErr           string
	testOK          bool
	testMsg         string
}

func (u *UI) renderConnectView(c *ui.Context, tab *TabState) {
	t := c.Theme()

	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(28).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(1100).Gap(20).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, "Connect to a Database").FontSize(24).Bold()
					ui.Text(c, "Open a local SQLite file or connect to a PostgreSQL database.").TextColor(t.TextMuted)
				})
				ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(16).Children(func() {
					ui.Box(c).Grow(1).Children(func() { u.renderSQLiteCard(c, tab, t) })
					ui.Box(c).Grow(1).Children(func() { u.renderPostgresCard(c, tab, t) })
				})
				u.renderSavedConnections(c, tab, t)
			})
		})
	})
}

func (u *UI) renderSQLiteCard(c *ui.Context, tab *TabState, t *ui.Theme) {
	ui.Column(c).FillWidth().Gap(10).Padding(16).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Text(c, "SQLite").FontSize(16).Bold()
		var submitted bool
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInput(c, &tab.connect.sqlitePath).
				Label("SQLite Path").
				Placeholder("/path/to/database.db").
				Disabled(tab.connect.busy).
				Grow(1)
			submitted = in.Submitted()
			if ui.Button(c, "Browse…").Disabled(tab.connect.busy).Clicked() {
				u.browseSQLite(c.Services(), tab)
			}
			if ui.PrimaryButton(c, "Open").Disabled(tab.connect.busy || strings.TrimSpace(tab.connect.sqlitePath) == "").Clicked() {
				u.openSQLite(c.Services(), tab)
			}
		})
		if submitted && !tab.connect.busy && strings.TrimSpace(tab.connect.sqlitePath) != "" {
			u.openSQLite(c.Services(), tab)
		}
		if tab.connect.sqliteErr != "" {
			ui.Text(c, tab.connect.sqliteErr).TextColor(t.Danger)
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &tab.connect.connectionName).Placeholder("Connection name").Disabled(tab.connect.busy).Grow(1)
			if ui.Button(c, "Save").Disabled(tab.connect.busy || strings.TrimSpace(tab.connect.connectionName) == "" || strings.TrimSpace(tab.connect.sqlitePath) == "").Clicked() {
				u.saveConnection(tab, core.SavedConnection{Driver: "sqlite", Path: strings.TrimSpace(tab.connect.sqlitePath)})
			}
		})

		sqliteRecents := u.recentsByKind("sqlite")
		if len(sqliteRecents) > 0 {
			ui.Text(c, "Recent SQLite").FontSize(12).TextColor(t.TextMuted)
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for i, r := range sqliteRecents {
					c.Key(fmt.Sprintf("sq-recent-%d", i))
					label := r.Path
					if label == "" {
						label = r.Label
					}
					if ui.Button(c, label).Disabled(tab.connect.busy).FillWidth().Clicked() {
						tab.connect.sqlitePath = r.Path
						u.openSQLite(c.Services(), tab)
					}
				}
			})
		}
	})
}

func (u *UI) renderPostgresCard(c *ui.Context, tab *TabState, t *ui.Theme) {
	ui.Column(c).FillWidth().Gap(10).Padding(16).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Text(c, "Postgres").FontSize(16).Bold()
		var parseURL func(string)
		parseURL = func(raw string) {
			params, password, ok := parsePostgresURL(raw)
			if !ok {
				return
			}
			tab.connect.pgHost = params.Host
			tab.connect.pgPort = strconv.Itoa(params.Port)
			tab.connect.pgDatabase = params.Database
			tab.connect.pgUser = params.User
			tab.connect.pgPassword = password
			tab.connect.pgSSLMode = params.SSLMode
			tab.connect.pgErr = ""
		}
		if tab.connect.pgPendingURL != "" {
			parseURL(tab.connect.pgPendingURL)
			tab.connect.pgPendingURL = ""
		}
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			in := ui.TextInput(c, &tab.connect.pgConnectionURL).Label("Connection URL").Placeholder("postgres://user:pass@host:5432/db?sslmode=require").Disabled(tab.connect.busy).Grow(1).
				OnPaste(func(raw string) bool {
					trimmed := strings.TrimSpace(raw)
					if strings.HasPrefix(strings.ToLower(trimmed), "postgres://") || strings.HasPrefix(strings.ToLower(trimmed), "postgresql://") {
						tab.connect.pgPendingURL = raw
					}
					return false
				})
			if in.Changed() || in.Submitted() {
				raw := strings.TrimSpace(tab.connect.pgConnectionURL)
				if strings.HasPrefix(strings.ToLower(raw), "postgres://") || strings.HasPrefix(strings.ToLower(raw), "postgresql://") {
					parseURL(raw)
				}
			}
			if ui.Button(c, "Parse").Disabled(tab.connect.busy).Clicked() {
				parseURL(tab.connect.pgConnectionURL)
			}
		})
		ui.Form(c, func() {
			ui.Field(c, "Host", func() {
				ui.TextInput(c, &tab.connect.pgHost).Placeholder("localhost").Disabled(tab.connect.busy).FillWidth().OnPaste(func(raw string) bool {
					trimmed := strings.TrimSpace(raw)
					if strings.HasPrefix(strings.ToLower(trimmed), "postgres://") || strings.HasPrefix(strings.ToLower(trimmed), "postgresql://") {
						tab.connect.pgPendingURL = trimmed
						return true
					}
					return false
				})
			})
			ui.Field(c, "Port", func() {
				ui.TextInput(c, &tab.connect.pgPort).Placeholder("5432").Disabled(tab.connect.busy).FillWidth()
			})
			ui.Field(c, "Database", func() {
				ui.TextInput(c, &tab.connect.pgDatabase).Placeholder("postgres").Disabled(tab.connect.busy).FillWidth()
			})
			ui.Field(c, "User", func() {
				ui.TextInput(c, &tab.connect.pgUser).Placeholder("postgres").Disabled(tab.connect.busy).FillWidth()
			})
			ui.Field(c, "Password", func() {
				ui.TextInput(c, &tab.connect.pgPassword).Password().Placeholder("password").Disabled(tab.connect.busy).FillWidth()
			})
			ui.Field(c, "SSL Mode", func() {
				ui.Select(c, &tab.connect.pgSSLMode, sslModes).Disabled(tab.connect.busy).FillWidth()
			})
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Test").Disabled(tab.connect.busy).Clicked() {
				u.testPostgres(c.Services(), tab)
			}
			if ui.PrimaryButton(c, "Connect").Disabled(tab.connect.busy || strings.TrimSpace(tab.connect.pgHost) == "").Clicked() {
				u.openPostgres(c.Services(), tab)
			}
		})
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &tab.connect.connectionName).Placeholder("Connection name").Disabled(tab.connect.busy).Grow(1)
			if ui.Button(c, "Save").Disabled(tab.connect.busy || strings.TrimSpace(tab.connect.connectionName) == "" || strings.TrimSpace(tab.connect.pgHost) == "").Clicked() {
				params, err := parsePostgresParams(tab.connect)
				if err != nil {
					tab.connect.pgErr = err.Error()
				} else {
					params.Password = ""
					u.saveConnection(tab, core.SavedConnection{Driver: "postgres", Postgres: &params})
				}
			}
		})

		if tab.connect.testMsg != "" {
			col := t.Danger
			if tab.connect.testOK {
				col = t.Success
			}
			ui.Text(c, tab.connect.testMsg).TextColor(col)
		}
		if tab.connect.pgErr != "" {
			ui.Text(c, tab.connect.pgErr).TextColor(t.Danger)
		}

		pgRecents := u.recentsByKind("postgres")
		if len(pgRecents) > 0 {
			ui.Text(c, "Recent Postgres").FontSize(12).TextColor(t.TextMuted)
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for i, r := range pgRecents {
					c.Key(fmt.Sprintf("pg-recent-%d", i))
					label := r.Label
					if label == "" {
						label = fmt.Sprintf("%s:%d/%s", r.Host, r.Port, r.Database)
					}
					if ui.Button(c, label).Disabled(tab.connect.busy).FillWidth().Clicked() {
						prefillPostgres(&tab.connect, r)
					}
				}
			})
		}
	})
}

func parsePostgresURL(raw string) (core.PostgresParams, string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Opaque != "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return core.PostgresParams{}, "", false
	}
	params := core.PostgresParams{Host: u.Hostname(), Port: 5432, SSLMode: "prefer"}
	if u.User != nil {
		params.User = u.User.Username()
	}
	password := ""
	if u.User != nil {
		password, _ = u.User.Password()
	}
	if sslMode := u.Query().Get("sslmode"); sslMode != "" {
		params.SSLMode = sslMode
	}
	params.Database = strings.TrimPrefix(u.Path, "/")
	if port := u.Port(); port != "" {
		parsed, err := strconv.Atoi(port)
		if err != nil || parsed <= 0 || parsed > 65535 {
			return core.PostgresParams{}, "", false
		}
		params.Port = parsed
	}
	return params, password, true
}

func (u *UI) renderSavedConnections(c *ui.Context, tab *TabState, t *ui.Theme) {
	ui.Column(c).FillWidth().Gap(8).Padding(14).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Text(c, "Saved Connections").FontSize(15).Bold()
		if len(u.savedConnections) == 0 {
			ui.Text(c, "Connections you save will appear here.").FontSize(12).TextColor(t.TextMuted)
			return
		}
		for _, saved := range u.savedConnections {
			c.Key("saved-connection-" + saved.ID)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				subtitle := saved.Path
				if saved.Driver == "postgres" && saved.Postgres != nil {
					p := saved.Postgres
					subtitle = fmt.Sprintf("%s@%s:%d/%s", p.User, p.Host, p.Port, p.Database)
				}
				button := ui.ButtonBase(c).Label("Open saved connection "+saved.Name).Disabled(tab.connect.busy).Grow(1).Padding(6, 8).Children(func() {
					ui.Column(c).AlignItems(ui.Start).Gap(2).Children(func() {
						ui.Text(c, saved.Name).Bold().SingleLine()
						ui.Text(c, subtitle).FontSize(11).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
					})
				})
				if button.Clicked() {
					if saved.Driver == "sqlite" {
						tab.connect.sqlitePath = saved.Path
						u.openSQLite(c.Services(), tab)
					} else {
						prefillSavedPostgres(&tab.connect, saved)
					}
				}
				ui.Text(c, strings.ToUpper(saved.Driver)).FontSize(10).TextColor(t.TextMuted).Padding(2, 6).Radius(4).Background(t.Background)
				if ui.Button(c, "×").Label("Delete "+saved.Name).Tooltip("Delete saved connection").Padding(2, 6).Clicked() {
					items, err := u.svc.DeleteConnection(saved.ID)
					if err != nil {
						u.setStatus(err.Error(), true)
					} else {
						u.savedConnections = items
					}
				}
			})
		}
	})
}

func (u *UI) saveConnection(tab *TabState, saved core.SavedConnection) {
	saved.Name = strings.TrimSpace(tab.connect.connectionName)
	items, err := u.svc.SaveConnection(saved)
	if err != nil {
		u.setStatus(err.Error(), true)
		return
	}
	u.savedConnections = items
	tab.connect.connectionName = ""
	u.setStatus("Saved connection "+saved.Name, false)
}

func prefillSavedPostgres(f *connectForm, saved core.SavedConnection) {
	if saved.Postgres == nil {
		return
	}
	p := saved.Postgres
	prefillPostgres(f, core.RecentEntry{Kind: "postgres", Host: p.Host, Port: p.Port, Database: p.Database, User: p.User, SSLMode: p.SSLMode})
}

func (u *UI) recentsByKind(kind string) []core.RecentEntry {
	var out []core.RecentEntry
	for _, r := range u.recents {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

func prefillPostgres(f *connectForm, r core.RecentEntry) {
	f.pgHost = r.Host
	if r.Port > 0 {
		f.pgPort = strconv.Itoa(r.Port)
	} else {
		f.pgPort = "5432"
	}
	f.pgDatabase = r.Database
	f.pgUser = r.User
	f.pgPassword = ""
	if r.SSLMode != "" {
		f.pgSSLMode = r.SSLMode
	} else {
		f.pgSSLMode = "prefer"
	}
	f.sqliteErr = ""
	f.pgErr = ""
	f.testMsg = ""
}

func parsePostgresParams(f connectForm) (core.PostgresParams, error) {
	port := 5432
	if raw := strings.TrimSpace(f.pgPort); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p <= 0 || p > 65535 {
			return core.PostgresParams{}, errors.New("port must be a valid TCP port")
		}
		port = p
	}
	return core.PostgresParams{
		Host:     strings.TrimSpace(f.pgHost),
		Port:     port,
		Database: strings.TrimSpace(f.pgDatabase),
		User:     strings.TrimSpace(f.pgUser),
		Password: f.pgPassword,
		SSLMode:  strings.TrimSpace(f.pgSSLMode),
	}, nil
}

func (u *UI) browseSQLite(svc ui.Services, tab *TabState) {
	if tab.connect.busy {
		return
	}
	go func() {
		path, err := u.svc.OpenFileDialog()
		u.runOnUI(svc, func() {
			if err != nil {
				tab.connect.sqliteErr = err.Error()
				u.setStatus(err.Error(), true)
				return
			}
			if path != "" {
				tab.connect.sqlitePath = path
				tab.connect.sqliteErr = ""
			}
		})
	}()
}

func (u *UI) openSQLite(svc ui.Services, tab *TabState) {
	if tab.connect.busy {
		return
	}
	path := strings.TrimSpace(tab.connect.sqlitePath)
	if path == "" {
		return
	}
	tab.connect.busy = true
	tab.connect.sqliteErr = ""
	go func() {
		res, err := u.svc.OpenSQLite(path)
		u.runOnUI(svc, func() {
			tab.connect.busy = false
			if err != nil {
				tab.connect.sqliteErr = err.Error()
				u.setStatus(err.Error(), true)
				return
			}
			u.applyOpenResult(tab, res)
			u.recents = u.svc.Recents()
		})
	}()
}

func (u *UI) testPostgres(svc ui.Services, tab *TabState) {
	if tab.connect.busy {
		return
	}
	params, err := parsePostgresParams(tab.connect)
	if err != nil {
		tab.connect.testOK = false
		tab.connect.testMsg = err.Error()
		return
	}
	tab.connect.busy = true
	tab.connect.testMsg = ""
	tab.connect.pgErr = ""
	go func() {
		err := u.svc.TestPostgres(params)
		u.runOnUI(svc, func() {
			tab.connect.busy = false
			if err != nil {
				tab.connect.testOK = false
				tab.connect.testMsg = err.Error()
				return
			}
			tab.connect.testOK = true
			tab.connect.testMsg = "Connected"
		})
	}()
}

func (u *UI) openPostgres(svc ui.Services, tab *TabState) {
	if tab.connect.busy {
		return
	}
	params, err := parsePostgresParams(tab.connect)
	if err != nil {
		tab.connect.pgErr = err.Error()
		u.setStatus(err.Error(), true)
		return
	}
	tab.connect.busy = true
	tab.connect.pgErr = ""
	tab.connect.testMsg = ""
	go func() {
		res, err := u.svc.OpenPostgres(params)
		u.runOnUI(svc, func() {
			tab.connect.busy = false
			if err != nil {
				tab.connect.pgErr = err.Error()
				u.setStatus(err.Error(), true)
				return
			}
			u.applyOpenResult(tab, res)
			u.recents = u.svc.Recents()
		})
	}()
}
