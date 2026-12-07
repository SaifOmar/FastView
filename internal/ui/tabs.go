package ui

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"fastview/internal/core"
)

type TabState struct {
	id              string
	sessionID       string
	title           string
	driver          string
	readOnlyWarning string
	catalog         []core.WireNode
	connect         connectForm
	selected        int
	selection       ui.Selection[int]
	TableState      ui.ListState
	activeKey       string
	activeNode      core.WireNode
	layouts         map[string]ui.TableLayout
	hiddenColumns   map[string]map[string]bool
	sidebarWidth    float32
	inspectorWidth  float32
	inspectorOpen   bool
	edit            editState
	insert          insertState
	deleteConfirm   deleteState
	viewer          cellViewerState
	rows            map[int][]*string
	requested       map[int]bool
	totalRows       int
	totalFinal      bool
	generation      int
	lastStreamGen   int
	loading         bool
	loadError       string
	filterText      string
	sidebarFilter   string
	filter          string
	filterError     string
	statusText      string
	statusIsErr     bool
	filterHandle    ui.Handle
	lastSort        ui.SortOrder
	lastSortSet     bool
	sort            ui.SortOrder
	mode            int
	queryReadWrite  bool
	QueryEditor     editor.State
	queryColumns    []core.WireColumn
	queryRows       map[int][]*string
	queryTotal      int
	queryFinal      bool
	queryGeneration int
	queryStream     bool
	queryRunning    bool
	queryError      string
	queryStarted    time.Time
	queryElapsed    time.Duration
	queryTableState ui.ListState
	querySelected   int
	querySelection  ui.Selection[int]
	querySplit      float32
	queryHistory    []queryHistoryEntry
	historyOpen     bool
	structure       core.TableStructure
	structureKey    string
	structures      map[string]core.TableStructure
	structureLoads  map[string]bool
	structureError  string
	schemaLoading   bool
	structureEditor editor.State
	structTable     ui.ListState
}

type queryHistoryEntry struct {
	SQL  string
	At   time.Time
	Rows int
}

func (t *TabState) connected() bool {
	return t.sessionID != ""
}

func (u *UI) createTab() *TabState {
	u.tabSeq++
	t := &TabState{
		id:             fmt.Sprintf("tab-%d", u.tabSeq),
		title:          "New tab",
		selected:       -1,
		layouts:        make(map[string]ui.TableLayout),
		hiddenColumns:  make(map[string]map[string]bool),
		structures:     make(map[string]core.TableStructure),
		structureLoads: make(map[string]bool),
		sidebarWidth:   240,
		inspectorWidth: 320,
		rows:           make(map[int][]*string),
		queryRows:      make(map[int][]*string),
		querySplit:     280,
		requested:      make(map[int]bool),
		connect: connectForm{
			pgPort:    "5432",
			pgSSLMode: "prefer",
			myPort:    "3306",
			myTLS:     "preferred",
		},
	}
	t.QueryEditor.Buffer = editor.NewBuffer("")
	t.QueryEditor.Buffer.SetLanguage(editor.LanguageFor("query.sql"))
	t.QueryEditor.OnCompletion = func(req editor.CompletionRequest) {
		t.QueryEditor.ShowCompletions(req.Offset-len(req.Prefix), SQLCompletions(t, req.Prefix))
	}
	t.structureEditor.Buffer = editor.NewBuffer("")
	t.structureEditor.Buffer.SetLanguage(editor.LanguageFor("schema.sql"))
	t.structureEditor.ReadOnly = true
	t.TableState = ui.ListState{Selected: &t.selected, Selection: &t.selection, CellSelect: true}
	t.queryTableState = ui.ListState{Selected: &t.querySelected, Selection: &t.querySelection, CellSelect: true}
	return t
}

func (u *UI) newConnectTab() *TabState {
	tab := u.createTab()
	u.tabs = append(u.tabs, tab)
	u.activeTabID = tab.id
	return tab
}

func (u *UI) activeTab() *TabState {
	for _, tab := range u.tabs {
		if tab.id == u.activeTabID {
			return tab
		}
	}
	if len(u.tabs) > 0 {
		return u.tabs[0]
	}
	return nil
}

func (u *UI) tabBySession(sessionID string) *TabState {
	if sessionID == "" {
		return nil
	}
	for _, tab := range u.tabs {
		if tab.sessionID == sessionID {
			return tab
		}
	}
	return nil
}

func (u *UI) hasTab(id string) bool {
	for _, tab := range u.tabs {
		if tab.id == id {
			return true
		}
	}
	return false
}

func (u *UI) applyOpenResult(tab *TabState, res core.OpenResult) {
	if !u.hasTab(tab.id) {
		if res.ID != "" {
			_ = u.svc.CloseSession(res.ID)
		}
		return
	}
	tab.sessionID = res.ID
	tab.title = res.Label
	tab.driver = res.Kind
	tab.readOnlyWarning = res.ReadOnlyWarning
	if res.Catalog != nil {
		tab.catalog = res.Catalog
	}
	tab.rows = make(map[int][]*string)
	tab.requested = make(map[int]bool)
	tab.totalRows = 0
	tab.loading = false
	tab.loadError = ""
	tab.edit = editState{}
	tab.insert = insertState{}
	tab.deleteConfirm = deleteState{}
	tab.viewer = cellViewerState{}
	tab.inspectorOpen = false
	tab.TableState = ui.ListState{Selected: &tab.selected, Selection: &tab.selection, CellSelect: true}
	if res.ReadOnlyWarning != "" {
		u.setStatus(res.ReadOnlyWarning, true)
	} else {
		u.setStatus("Connected to "+res.Label, false)
	}
}

func (u *UI) closeTab(id string) {
	idx := -1
	for i, tab := range u.tabs {
		if tab.id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	tab := u.tabs[idx]
	if tab.sessionID != "" {
		if err := u.svc.CloseSession(tab.sessionID); err != nil {
			u.setStatus(err.Error(), true)
		}
	}
	next := make([]*TabState, 0, len(u.tabs)-1)
	next = append(next, u.tabs[:idx]...)
	next = append(next, u.tabs[idx+1:]...)
	u.tabs = next
	if len(u.tabs) == 0 {
		fresh := u.createTab()
		u.tabs = []*TabState{fresh}
		u.activeTabID = fresh.id
		return
	}
	if u.activeTabID == id {
		if idx >= len(u.tabs) {
			idx = len(u.tabs) - 1
		}
		u.activeTabID = u.tabs[idx].id
	}
}

func (u *UI) renderTabBar(c *ui.Context) {
	t := c.Theme()
	var closeID string
	ui.Row(c).FillWidth().Height(42).AlignItems(ui.Center).Gap(8).Padding(4, 12).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, "FastView").FontSize(14).Bold()
		ui.Divider(c).Height(20)
		ui.ScrollHorizontal(c).Grow(1).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
				for _, tab := range u.tabs {
					active := tab.id == u.activeTabID
					bg := t.Background
					if active {
						bg = t.SurfacePressed
					}
					dot := t.TextMuted
					if tab.connected() {
						dot = t.Success
					}
					ui.Row(c.Key(tab.id)).AlignItems(ui.Center).Gap(4).Padding(3, 8).Radius(6).Background(bg).Children(func() {
						btn := ui.ButtonBase(c).Label(tab.title).Padding(2, 4).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
								ui.Box(c).Size(8, 8).Radius(4).Background(dot)
								txt := ui.Text(c, tab.title).FontSize(13)
								if active {
									txt.Bold()
								}
							})
						})
						if btn.Clicked() {
							u.activeTabID = tab.id
						}
						if ui.Button(c, "×").Label("Close "+tab.title).Padding(2, 6).Clicked() {
							closeID = tab.id
						}
					})
				}
			})
		})
		if ui.Button(c, "+").Tooltip("New tab (Ctrl+O)").Clicked() {
			u.newConnectTab()
		}
		if ui.Button(c, "Ctrl+K").Tooltip("Quick Switcher (Ctrl+K)").Clicked() {
			u.palette.Open = true
		}
		ui.Divider(c).Height(20)
		hasOmarchy := u.hasOmarchyTheme()
		labels := []string{"System", "Light", "Dark"}
		themes := []string{"system", "light", "dark"}
		if hasOmarchy {
			labels = []string{"Omarchy", "System", "Light", "Dark"}
			themes = []string{"omarchy", "system", "light", "dark"}
		}
		selectedTheme := 0
		pref := u.svc.ThemePreference()
		for i, name := range themes {
			if name == pref {
				selectedTheme = i
				break
			}
		}
		if pref == "" && hasOmarchy {
			selectedTheme = 0
		}
		if ui.Segmented(c, &selectedTheme, labels...).Label("Theme").Changed() {
			u.svc.SetThemePreference(themes[selectedTheme])
			c.Invalidate()
		}
	})
	if closeID != "" {
		u.closeTab(closeID)
	}
}
