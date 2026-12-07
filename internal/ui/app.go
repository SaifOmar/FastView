package ui

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"fastview/internal/core"
)

type Service interface {
	SetWindow(*mygo.Window)
	SetOnEvent(func(string, any))
	ThemePreference() string
	SetThemePreference(string)
	StartupArg() string
	Recents() []core.RecentEntry
	SavedConnections() []core.SavedConnection
	SaveConnection(core.SavedConnection) ([]core.SavedConnection, error)
	DeleteConnection(string) ([]core.SavedConnection, error)
	OpenFileDialog() (string, error)
	OpenSQLite(path string) (core.OpenResult, error)
	TestPostgres(core.PostgresParams) error
	TestMySQL(core.MySQLParams) error
	OpenPostgres(core.PostgresParams) (core.OpenResult, error)
	OpenMySQL(core.MySQLParams) (core.OpenResult, error)
	CloseSession(sessionID string) error
	SelectTable(sessionID, schema, name string) error
	TableStructure(sessionID, schema, name string) (core.TableStructure, error)
	RequestPage(sessionID string, offset int) error
	SetSort(sessionID, column string, desc bool) error
	SetFilter(sessionID, where string) error
	Refresh(sessionID string) error
	UpdateCell(sessionID, pkCol string, pkVal *string, col string, val *string) (*core.WriteResult, error)
	InsertRow(sessionID string, cols []string, vals []*string) error
	DeleteRows(sessionID string, refs []core.RowRef) (int, error)
	RunSQL(sessionID, sql string, allowWrite bool) error
	ExportCSV(sessionID, table string, selectedRows [][]*string) (string, error)
	ExportQueryResult(defaultName, format string, columns []core.WireColumn, rows [][]*string) (string, error)
}

type UI struct {
	svc Service
	mu  sync.RWMutex
	win *mygo.Window

	pendingMu     sync.Mutex
	pending       []func()
	pendingToasts []string

	tabs        []*TabState
	activeTabID string
	tabSeq      int

	recents          []core.RecentEntry
	savedConnections []core.SavedConnection
	statusText       string
	statusIsErr      bool
	palette          command.State
	themeMu          sync.RWMutex
	omarchyTheme     *ui.Theme
	themeWatchOnce   sync.Once
}

func New(svc Service) *UI {
	u := &UI{svc: svc}
	first := u.createTab()
	u.tabs = []*TabState{first}
	u.activeTabID = first.id
	u.recents = svc.Recents()
	u.savedConnections = svc.SavedConnections()
	u.reloadOmarchyTheme()

	svc.SetOnEvent(u.handleEvent)

	if arg := svc.StartupArg(); arg != "" {
		res, err := svc.OpenSQLite(arg)
		if err != nil {
			first.connect.sqlitePath = arg
			first.connect.sqliteErr = err.Error()
			u.setStatus(err.Error(), true)
		} else {
			u.applyOpenResult(first, res)
			u.recents = svc.Recents()
		}
	}
	return u
}

func (u *UI) ConfigureTheme() {
	mygo.Theme.SetSource(mygo.ThemeSystem)
	mygo.Theme.OnUpdated(func() {
		u.update()
	})
	path, mod, size := themeFileState()
	u.reloadOmarchyTheme()
	u.themeWatchOnce.Do(func() {
		go u.watchOmarchyTheme(path, mod, size)
	})
}

func (u *UI) SetWindow(win *mygo.Window) {
	u.mu.Lock()
	u.win = win
	u.mu.Unlock()
	u.svc.SetWindow(win)
}

func (u *UI) update() {
	u.mu.RLock()
	win := u.win
	u.mu.RUnlock()
	if win != nil {
		win.Update(func() {})
	}
}

func (u *UI) runOnUI(svc ui.Services, fn func()) {
	u.mu.RLock()
	win := u.win
	u.mu.RUnlock()
	if win != nil {
		win.Update(fn)
		return
	}
	u.pendingMu.Lock()
	u.pending = append(u.pending, fn)
	u.pendingMu.Unlock()
	svc.Invalidate()
}

func (u *UI) queueUI(fn func()) {
	u.mu.RLock()
	win := u.win
	u.mu.RUnlock()
	if win != nil {
		win.Update(fn)
		return
	}
	u.pendingMu.Lock()
	u.pending = append(u.pending, fn)
	u.pendingMu.Unlock()
}

func (u *UI) drainPending(c *ui.Context) {
	u.pendingMu.Lock()
	fns := u.pending
	u.pending = nil
	toasts := u.pendingToasts
	u.pendingToasts = nil
	u.pendingMu.Unlock()

	for _, fn := range fns {
		fn()
	}
	for _, msg := range toasts {
		c.Toast(msg)
	}
}

func (u *UI) queueToast(msg string) {
	if msg == "" {
		return
	}
	u.pendingMu.Lock()
	u.pendingToasts = append(u.pendingToasts, msg)
	u.pendingMu.Unlock()
}

func (u *UI) handleEvent(name string, payload any) {
	switch name {
	case core.EventCatalog:
		cat, ok := payload.(core.WireCatalog)
		if !ok {
			return
		}
		u.queueUI(func() {
			if tab := u.tabBySession(cat.Session); tab != nil {
				tab.catalog = cat.Nodes
				if tab.title == "" || tab.title == "New tab" {
					tab.title = cat.Label
				}
				if tab.driver == "" {
					tab.driver = cat.Kind
				}
			}
		})
	case core.EventStream:
		stream, ok := payload.(core.WireStream)
		if !ok {
			return
		}
		u.queueUI(func() {
			if tab := u.tabBySession(stream.Session); tab != nil {
				if stream.Reason == core.ReasonQuery {
					tab.queryStream = true
					tab.queryGeneration = stream.Gen
					tab.queryRows = make(map[int][]*string)
					tab.queryTotal = 0
					tab.queryFinal = false
					tab.querySelected = -1
					tab.querySelection.Clear()
					return
				}
				if (stream.NodeKey != "" && stream.NodeKey != tab.activeKey) || stream.Gen <= tab.lastStreamGen {
					return
				}
				tab.queryStream = false
				tab.generation = stream.Gen
				tab.lastStreamGen = stream.Gen
				tab.loading = true
				tab.loadError = ""
				tab.totalFinal = false
				tab.requested = map[int]bool{0: true}
				tab.edit = editState{}
				if stream.Replace {
					tab.rows = make(map[int][]*string)
					tab.totalRows = 0
				}
			}
		})
	case core.EventPage:
		page, ok := payload.(core.WirePage)
		if !ok {
			return
		}
		u.queueUI(func() {
			if tab := u.tabBySession(page.Session); tab != nil && tab.queryStream && page.Gen == tab.queryGeneration {
				for i, row := range page.Rows {
					tab.queryRows[page.Offset+i] = row
				}
				if page.Final {
					tab.queryTotal = page.Offset + len(page.Rows)
					tab.queryFinal = true
					if len(tab.queryHistory) > 0 {
						tab.queryHistory[0].Rows = tab.queryTotal
					}
				} else if page.Loaded > tab.queryTotal {
					tab.queryTotal = page.Loaded
				}
				tab.queryRunning = false
				tab.queryElapsed = time.Since(tab.queryStarted)
				return
			}
			if tab := u.tabBySession(page.Session); tab != nil && page.Gen == tab.generation {
				for i, row := range page.Rows {
					tab.rows[page.Offset+i] = row
				}
				tab.loading = false
				if page.Final {
					tab.totalRows = page.Offset + len(page.Rows)
					tab.totalFinal = true
					if page.Replace {
						for k := range tab.rows {
							if k >= tab.totalRows {
								delete(tab.rows, k)
							}
						}
					}
				} else if page.Loaded > tab.totalRows {
					tab.totalRows = page.Loaded
				}
				delete(tab.requested, page.Offset)
			}
		})
	case core.EventLoading:
		loading, ok := payload.(core.WireLoading)
		if !ok {
			return
		}
		u.queueUI(func() {
			if tab := u.tabBySession(loading.Session); tab != nil {
				if tab.queryRunning {
					tab.queryRunning = loading.Loading
				} else {
					tab.loading = loading.Loading
				}
			}
		})
	case core.EventColumns:
		columns, ok := payload.(core.WireColumns)
		if !ok {
			return
		}
		u.queueUI(func() {
			if tab := u.tabBySession(columns.Session); tab != nil {
				tab.queryColumns = columns.Columns
				tab.queryError = ""
			}
		})
	case core.EventError:
		event, ok := payload.(core.WireError)
		if !ok {
			return
		}
		u.queueUI(func() {
			if tab := u.tabBySession(event.Session); tab != nil && tab.queryRunning {
				tab.queryRunning = false
				tab.queryElapsed = time.Since(tab.queryStarted)
				tab.queryError = event.Text
				return
			}
			if tab := u.tabBySession(event.Session); tab != nil && event.Gen == tab.generation {
				tab.loading = false
				tab.loadError = event.Text
				tab.requested = make(map[int]bool)
			}
		})
	case core.EventStatus:
		ws, ok := payload.(core.WireStatus)
		if !ok {
			return
		}
		u.queueUI(func() {
			if ws.Text == "" {
				return
			}
			if ws.Session != "" {
				if tab := u.tabBySession(ws.Session); tab != nil {
					tab.statusText = ws.Text
					tab.statusIsErr = ws.IsError
				}
			}
			u.setStatus(ws.Text, ws.IsError)
			if ws.IsError {
				u.queueToast(ws.Text)
			}
		})
	default:
		u.update()
	}
}

func (u *UI) setStatus(text string, isErr bool) {
	u.statusText = text
	u.statusIsErr = isErr
}

func (u *UI) View(c *ui.Context) {
	u.drainPending(c)
	preference := u.svc.ThemePreference()
	switch preference {
	case "light":
		c.SetTheme(ui.LightTheme().WithPreferences(c.Preferences()))
	case "dark":
		c.SetTheme(ui.DarkTheme().WithPreferences(c.Preferences()))
	case "omarchy":
		u.themeMu.RLock()
		theme := u.omarchyTheme
		u.themeMu.RUnlock()
		if theme != nil {
			c.SetTheme(theme)
		}
	}

	c.OnWindowShortcut(ui.Cmd, ui.KeyO, func() {
		u.newConnectTab()
	})
	c.OnWindowShortcut(ui.Cmd, ui.KeyK, func() { u.palette.Open = true })
	c.OnWindowShortcut(ui.Cmd, ui.KeyP, func() { u.palette.Open = true })

	t := c.Theme()
	tab := u.activeTab()

	ui.Column(c).Fill().Children(func() {
		u.renderTabBar(c)

		ui.Box(c).Fill().Children(func() {
			if tab != nil {
				c.Key(tab.id)
				if tab.connected() {
					u.renderConnectedBody(c, tab)
				} else {
					u.renderConnectView(c, tab)
				}
			}
		})

		u.renderStatusBar(c, tab, t)
	})
	u.renderPalette(c)
}

func (u *UI) renderConnectedBody(c *ui.Context, tab *TabState) {
	if node, ok := activeNode(tab.catalog, tab.activeKey); ok {
		tab.activeNode = node
	}
	ui.Split(c, &tab.sidebarWidth, func() {
		u.renderSidebar(c, tab)
	}, func() {
		ui.Column(c).Fill().Children(func() {
			if tab.mode == 1 {
				ui.Row(c).FillWidth().Padding(5, 8).Background(c.Theme().Surface).Children(func() {
					u.renderModeControl(c, tab)
				})
			}
			if tab.mode == 1 {
				u.renderConsole(c, tab)
				return
			}
			if tab.activeKey == "" {
				ui.Row(c).FillWidth().Padding(5, 8).Background(c.Theme().Surface).Children(func() {
					u.renderModeControl(c, tab)
				})
				ui.Text(c, "Select a table or view").Padding(20).TextColor(c.Theme().TextMuted)
				return
			}
			u.renderFilter(c, tab)
			if tab.mode == 2 {
				u.renderStructure(c, tab)
				return
			}
			if tab.inspectorOpen {
				ui.Split(c, &tab.inspectorWidth, func() {
					u.renderGrid(c, tab)
				}, func() {
					u.renderInspector(c, tab)
				}).SplitSecond().SplitLimits(ui.SplitLimits{FirstMin: 240, SecondMin: 220, SecondMax: 520}).Fill()
			} else {
				u.renderGrid(c, tab)
			}
			u.renderInsertModal(c, tab)
			u.renderDeleteDialog(c, tab)
			u.renderCellViewer(c, tab)
		})
	}).Fill()
}

func (u *UI) runQuery(c *ui.Context, tab *TabState) {
	if tab.queryRunning || strings.TrimSpace(tab.QueryEditor.Buffer.String()) == "" {
		return
	}
	tab.queryRunning = true
	tab.queryError = ""
	tab.queryStarted = time.Now()
	tab.queryRows = make(map[int][]*string)
	tab.queryColumns = nil
	tab.queryTotal = 0
	tab.queryFinal = false
	stmt := tab.QueryEditor.SelectedText()
	if strings.TrimSpace(stmt) == "" {
		stmt = tab.QueryEditor.Buffer.String()
	}
	if err := u.svc.RunSQL(tab.sessionID, stmt, tab.queryReadWrite); err != nil {
		tab.queryRunning = false
		tab.queryError = err.Error()
		u.setStatus(err.Error(), true)
	} else {
		sql := stmt
		entries := make([]queryHistoryEntry, 0, len(tab.queryHistory)+1)
		entries = append(entries, queryHistoryEntry{SQL: sql, At: time.Now()})
		for _, entry := range tab.queryHistory {
			if entry.SQL != sql {
				entries = append(entries, entry)
			}
		}
		if len(entries) > 50 {
			entries = entries[:50]
		}
		tab.queryHistory = entries
	}
	c.Invalidate()
}

func (u *UI) renderStatusBar(c *ui.Context, tab *TabState, t *ui.Theme) {
	leftText := "Ready"
	leftColor := t.TextMuted
	if u.statusText != "" {
		leftText = u.statusText
		if u.statusIsErr {
			leftColor = t.Danger
		}
	} else if tab != nil && tab.statusText != "" {
		leftText = tab.statusText
		if tab.statusIsErr {
			leftColor = t.Danger
		}
	} else if tab != nil && tab.readOnlyWarning != "" {
		leftText = tab.readOnlyWarning
		leftColor = t.Warning
	}

	rightText := "No database connected"
	if tab != nil && tab.connected() {
		rightText = fmt.Sprintf("%s · %s", tab.driver, tab.title)
	}

	ui.Row(c).FillWidth().Height(28).Shrink(0).AlignItems(ui.Center).Gap(10).Padding(3, 12).Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, leftText).TextColor(leftColor)
		ui.Spacer(c)
		ui.Text(c, rightText).TextColor(t.TextMuted).Padding(2, 6).Radius(4).Background(t.Background)
		ui.Text(c, "Ctrl+O New Tab · Ctrl+K Quick Switcher · Ctrl+F Filter · Ctrl+E Export").FontSize(11).TextColor(t.TextMuted)
	})
}
