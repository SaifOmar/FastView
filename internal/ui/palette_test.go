package ui

import (
	"os"
	"path/filepath"
	"testing"

	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func TestQuickSwitcherOpensFiltersAndSelectsTable(t *testing.T) {
	var selected string
	svc := &testService{
		theme:      "system",
		startupArg: "/tmp/catalog.db",
		openSQLite: func(string) (core.OpenResult, error) {
			return core.OpenResult{
				ID: "session-1", Kind: "sqlite", Label: "catalog.db",
				Catalog: []core.WireNode{
					{Kind: "table", Name: "users", Key: "users"},
					{Kind: "view", Name: "user_summary", Key: "user_summary"},
					{Kind: "table", Name: "orders", Key: "orders"},
				},
			}, nil
		},
		selectTable: func(sessionID, schema, name string) error {
			selected = sessionID + ":" + schema + ":" + name
			return nil
		},
	}
	u := New(svc)
	tester := uitest.NewTester(u.View, 1400, 1400)

	tester.Key(uitest.Cmd, uitest.KeyK)
	if !u.palette.Open || !tester.HasText("Mode: Data") || !tester.HasText("user_summary") {
		t.Fatalf("Cmd+K did not open the palette: open=%v texts=%v", u.palette.Open, tester.Texts())
	}
	if !tester.HasText("Table") || !tester.HasText("View") || !tester.HasText("Action") {
		t.Fatalf("palette categories are missing: %v", tester.Texts())
	}
	texts := tester.Texts()
	userIndex, actionIndex := -1, -1
	for i, text := range texts {
		if text == "users" && userIndex < 0 {
			userIndex = i
		}
		if text == "Mode: Data" {
			actionIndex = i
		}
	}
	if userIndex < 0 || actionIndex < 0 || userIndex > actionIndex {
		t.Fatalf("active tables should precede global actions: %v", texts)
	}
	tester.Type("users")
	tester.Key(0, uitest.KeyEnter)
	if selected != "session-1::users" || u.activeTab().activeKey != "users" || u.activeTab().mode != 0 {
		t.Fatalf("filtered table was not selected in Data mode: selected=%q active=%q mode=%d", selected, u.activeTab().activeKey, u.activeTab().mode)
	}
}

func TestQuickSwitcherModeAndThemeCommands(t *testing.T) {
	stateDir := t.TempDir()
	themeDir := filepath.Join(stateDir, "omarchy", "current", "theme")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themeDir, "colors.toml"), []byte("mode = \"dark\"\nbackground = \"#062329\"\nforeground = \"#d1b897\"\naccent = \"#d1b897\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", stateDir)
	svc := &testService{theme: "system"}
	u := New(svc)
	tester := uitest.NewTester(u.View, 1000, 700)

	tester.Key(uitest.Cmd, uitest.KeyK)
	tester.Type("Mode: Query")
	tester.Key(0, uitest.KeyEnter)
	if u.activeTab().mode != 1 {
		t.Fatalf("Mode: Query set mode %d, want 1", u.activeTab().mode)
	}

	tester.Key(uitest.Cmd, uitest.KeyK)
	if !tester.HasText("Theme: Light") {
		t.Fatal("theme commands are missing from the palette")
	}
	for _, theme := range []struct{ command, preference string }{
		{"Theme: Omarchy", "omarchy"},
		{"Theme: System", "system"},
		{"Theme: Light", "light"},
		{"Theme: Dark", "dark"},
	} {
		tester.Type(theme.command)
		tester.Key(0, uitest.KeyEnter)
		if svc.theme != theme.preference {
			t.Fatalf("palette theme = %q, want %q", svc.theme, theme.preference)
		}
		tester.Key(uitest.Cmd, uitest.KeyK)
	}
}

func TestQuickSwitcherShowsSavedCategory(t *testing.T) {
	u := New(&testService{
		theme:            "system",
		savedConnections: []core.SavedConnection{{ID: "saved-1", Name: "Demo DB", Driver: "sqlite", Path: "/tmp/demo.db"}},
	})
	tester := uitest.NewTester(u.View, 1000, 700)
	tester.Key(uitest.Cmd, uitest.KeyK)
	if !tester.HasText("Saved") || !tester.HasText("Demo DB") {
		t.Fatalf("saved connection category is missing: %v", tester.Texts())
	}
}

func TestConnectScreenSavesAndDeletesNamedConnection(t *testing.T) {
	svc := &testService{theme: "system"}
	svc.saveConnection = func(connection core.SavedConnection) ([]core.SavedConnection, error) {
		connection.ID = "saved-1"
		svc.savedConnections = []core.SavedConnection{connection}
		return svc.savedConnections, nil
	}
	svc.deleteConnection = func(id string) ([]core.SavedConnection, error) {
		if id != "saved-1" {
			t.Fatalf("deleted id = %q, want saved-1", id)
		}
		svc.savedConnections = nil
		return nil, nil
	}
	u := New(svc)
	u.activeTab().connect.sqlitePath = "/tmp/named.db"
	u.activeTab().connect.connectionName = "Demo DB"
	tester := uitest.NewTester(u.View, 1400, 1400)

	if err := tester.Click("Save"); err != nil {
		t.Fatalf("save connection: %v", err)
	}
	if len(u.savedConnections) != 1 || u.savedConnections[0].Name != "Demo DB" || u.savedConnections[0].Path != "/tmp/named.db" {
		t.Fatalf("saved connections = %+v", u.savedConnections)
	}
	if !tester.HasText("Saved Connections") || !tester.HasText("Demo DB") {
		t.Fatalf("saved connection was not rendered: %v", tester.Texts())
	}
	if !tester.HasText("/tmp/named.db") {
		t.Fatalf("saved connection path subtitle is missing: %v", tester.Texts())
	}
	if err := tester.Click("Delete Demo DB"); err != nil {
		t.Fatalf("delete saved connection: %v", err)
	}
	if len(u.savedConnections) != 0 {
		t.Fatalf("connections after delete = %+v", u.savedConnections)
	}
}
