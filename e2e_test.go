package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	_ "modernc.org/sqlite"

	appui "fastview/internal/ui"
)

func TestHeadlessSQLiteFlow(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "integration.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE records (
		id INTEGER PRIMARY KEY, name TEXT NOT NULL, count INTEGER,
		optional TEXT, metadata JSON, payload BLOB
	);
	INSERT INTO records VALUES (1, 'Ada', 7, NULL, '{"role":"admin"}', X'010203');
	INSERT INTO records VALUES (2, 'Bob', 3, 'present', '{"role":"user"}', X'040506');`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	exportPath := filepath.Join(t.TempDir(), "records.csv")
	a.saveDialog = func(string) (string, error) { return exportPath, nil }
	u := appui.New(a)
	tester := ui.NewTester(u.View, 1200, 800)
	t.Cleanup(func() {
		a.mu.Lock()
		ids := make([]string, 0, len(a.sessions))
		for id := range a.sessions {
			ids = append(ids, id)
		}
		a.mu.Unlock()
		for _, id := range ids {
			_ = a.CloseSession(id)
		}
	})
	if !tester.HasText("FastView") {
		t.Fatal("application UI did not render")
	}
	if err := tester.Click("SQLite Path"); err != nil {
		t.Fatal(err)
	}
	tester.Type(dbPath)
	if err := tester.Click("Open"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tester, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.sessions) == 1 && tester.HasText("records")
	})
	if err := tester.Click("records"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tester, func() bool { return tester.HasText("Ada") && tester.HasText("Bob") })
	if !tester.HasText("<BLOB 3 bytes>") || !tester.HasText("NULL") {
		t.Fatalf("grid did not render all SQLite value types: %v", tester.Texts())
	}

	apply, ok := tester.Find("Apply")
	if !ok {
		t.Fatal("filter controls did not render")
	}
	tester.ClickAt(apply.X-220, apply.Y)
	tester.Type("count > 5")
	if err := tester.Click("Apply"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tester, func() bool { return tester.HasText("Ada") && !tester.HasText("Bob") })

	cell, ok := tester.Find("Ada")
	if !ok {
		t.Fatal("filtered row was not rendered in the virtualized grid")
	}
	tester.ClickAt(cell.X+2, cell.Y+2)
	tester.ClickAt(cell.X+2, cell.Y+2)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("Grace")
	tester.Key(0, ui.KeyEnter)
	waitUI(t, tester, func() bool {
		var name string
		return dbScalar(t, dbPath, "SELECT name FROM records WHERE id = 1", &name) && name == "Grace"
	})

	if err := tester.Click("Query"); err != nil {
		t.Fatal(err)
	}
	queryInfo, ok := tester.Find("One read statement: SELECT, WITH, VALUES or EXPLAIN.")
	if !ok {
		t.Fatal("query console did not render")
	}
	tester.ClickAt(queryInfo.X+20, queryInfo.Y+80)
	tester.Type("SELECT name, count FROM records WHERE id = 1")
	if err := tester.Click("Run"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tester, func() bool { return tester.HasText("Grace") && tester.HasText("7") })

	if err := tester.Click("Data"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Export CSV"); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tester, func() bool {
		data, err := os.ReadFile(exportPath)
		return err == nil && strings.Contains(string(data), "Grace") && strings.Contains(string(data), "role") && strings.Contains(string(data), "payload")
	})
}

func waitUI(t *testing.T, tester *ui.Tester, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("UI flow timed out; rendered text: %v", tester.Texts())
}

func dbScalar(t *testing.T, path, query string, dest *string) bool {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	return db.QueryRow(query).Scan(dest) == nil
}
