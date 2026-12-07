package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"fastview/internal/core"
)

const sampleDB = "testdata/chinook_demo.db"

// StartupArg is how a database named on the command line becomes a tab.
func TestStartupArg(t *testing.T) {
	old := os.Args
	t.Cleanup(func() { os.Args = old })

	os.Args = []string{"fastview", "path/to/db.sqlite"}
	if got := NewApp().StartupArg(); got != "path/to/db.sqlite" {
		t.Errorf("StartupArg() = %q, want the argument", got)
	}

	os.Args = []string{"fastview"}
	if got := NewApp().StartupArg(); got != "" {
		t.Errorf("StartupArg() with no argument = %q, want empty", got)
	}

	os.Args = []string{"fastview", "--version"}
	if got := NewApp().StartupArg(); got != "" {
		t.Errorf("StartupArg() with a flag = %q, want empty: a flag is not a database", got)
	}
}

// A file that does not exist has to fail loudly. The DSN opens read-write, so
// a mistyped path would otherwise create an empty database in its place.
func TestOpenSQLiteRefusesBadPaths(t *testing.T) {
	a := NewApp()
	if _, err := a.OpenSQLite(filepath.Join(t.TempDir(), "nope.db")); err == nil {
		t.Error("opening a path that does not exist should fail")
	}
	if _, err := a.OpenSQLite(""); err == nil {
		t.Error("an empty path should fail")
	}
	if _, err := a.OpenSQLite(t.TempDir()); err == nil {
		t.Error("a directory is not a database and should be refused")
	}
}

// The read path end to end through the bindings: open, pick a table, sort,
// filter, and check the pages that come out the other side.
func TestBrowseThroughTheBindings(t *testing.T) {
	if _, err := os.Stat(sampleDB); err != nil {
		t.Skipf("no sample database at %s", sampleDB)
	}
	a := NewApp()
	var catalog core.WireCatalog
	var pages []core.WirePage
	var streams []core.WireStream
	a.onEvent = func(name string, data any) {
		switch name {
		case core.EventCatalog:
			catalog = data.(core.WireCatalog)
		case core.EventPage:
			pages = append(pages, data.(core.WirePage))
		case core.EventStream:
			streams = append(streams, data.(core.WireStream))
		}
	}

	opened, err := a.OpenSQLite(sampleDB)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = a.CloseSession(opened.ID) })

	if opened.Label != "chinook_demo.db" {
		t.Errorf("label = %q, want the file's name", opened.Label)
	}
	if catalog.Session != opened.ID {
		t.Errorf("the catalog named session %q, want %q", catalog.Session, opened.ID)
	}
	if len(catalog.Nodes) == 0 {
		t.Fatal("the sample database has no tables?")
	}

	// Every node carries the rules the frontend used to have to know.
	for _, n := range catalog.Nodes {
		if n.Writable && n.PKCol == "" {
			t.Errorf("%s is writable but has no primary key column", n.Key)
		}
		for _, c := range n.Columns {
			if c.Encoding == "" {
				t.Errorf("%s.%s has no encoding, so the grid cannot render it", n.Key, c.Name)
			}
		}
	}

	tracks := findNode(t, catalog.Nodes, "tracks")
	if err := a.SelectNode(opened.ID, tracks); err != nil {
		t.Fatalf("SelectNode: %v", err)
	}
	waitForPages(t, &pages, 1)
	if len(pages[0].Rows) == 0 {
		t.Fatal("the first page of tracks is empty")
	}
	// NULL has to survive as null, not as the string "NULL".
	if rows := pages[0].Rows; len(rows) > 0 && rows[0][0] == nil {
		t.Error("the first id came back as NULL, which a primary key never is")
	}

	pages = pages[:0]
	if err := a.SetSort(opened.ID, "id", false); err != nil {
		t.Errorf("sorting by a real column was refused: %v", err)
	}
	if err := a.SetSort(opened.ID, "NoSuchColumn", false); err == nil {
		t.Error("sorting by a column the catalog does not have should fail")
	}

	pages = pages[:0]
	streams = streams[:0]
	if err := a.SetFilter(opened.ID, "id > 3 AND id < 8"); err != nil {
		t.Errorf("a valid filter was refused: %v", err)
	}
	for i := 0; i < 2000 && len(streams) == 0; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if len(streams) == 0 {
		t.Fatal("applying a filter should have re-issued the stream")
	}
	gen := streams[len(streams)-1].Gen
	var page core.WirePage
	for i := 0; i < 2000; i++ {
		for _, p := range pages {
			if p.Gen == gen && p.Offset == 0 {
				page = p
				break
			}
		}
		if page.Rows != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if page.Rows == nil {
		t.Fatal("no page arrived for the filtered stream")
	}
	for _, row := range page.Rows {
		if len(row) == 0 || row[0] == nil {
			t.Errorf("a filtered row has no id: %v", row)
			continue
		}
		id, err := strconv.Atoi(*row[0])
		if err != nil {
			t.Errorf("row id %q is not numeric: %v", *row[0], err)
			continue
		}
		if id <= 3 || id >= 8 {
			t.Errorf("row %d does not match the filter", id)
		}
	}

	if err := a.SetFilter(opened.ID, "id = 3; DROP TABLE tracks"); err == nil {
		t.Error("a statement separator should not survive filter validation")
	}
}

// Acting on a tab that is not there has to report itself rather than quietly
// write to whatever tab took its place.
func TestClosedTabsAreRefused(t *testing.T) {
	a := NewApp()
	if err := a.CloseSession("nope"); err == nil {
		t.Error("closing a tab that does not exist should report it")
	}
	if _, err := a.DeleteRows("nope", nil); err == nil {
		t.Error("deleting through a closed tab should report it")
	}
	if err := a.SetFilter("nope", "1 = 1"); err == nil {
		t.Error("filtering through a closed tab should report it")
	}
	if err := a.RunQuery("nope", "SELECT 1"); err == nil {
		t.Error("running a statement through a closed tab should report it")
	}
}

func TestAppStructuredPostgresRecents(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := NewApp()
	a.recents.Add(core.RecentEntry{
		Kind:     "postgres",
		Label:    "host|a/db|b",
		Host:     "host|a",
		Port:     5432,
		Database: "db|b",
		User:     "user|c",
		SSLMode:  "require",
	})
	if err := a.recents.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	reloaded := NewApp()
	got := reloaded.Recents()
	if len(got) != 1 {
		t.Fatalf("got %d recents, want 1", len(got))
	}
	if got[0].Host != "host|a" || got[0].Database != "db|b" || got[0].User != "user|c" || got[0].SSLMode != "require" || got[0].Port != 5432 {
		t.Fatalf("unexpected recent entry: %+v", got[0])
	}
}

func TestPersistenceErrorsEmitWarning(t *testing.T) {
	badDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(badDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", badDir)
	a := NewApp()
	var warnings []core.WireStatus
	a.SetOnEvent(func(name string, payload any) {
		if name == core.EventStatus {
			if ws, ok := payload.(core.WireStatus); ok {
				warnings = append(warnings, ws)
			}
		}
	})
	a.SetThemePreference("dark")
	if len(warnings) == 0 || !warnings[0].IsError {
		t.Fatalf("expected persistence warning on EventStatus, got %+v", warnings)
	}
}

func findNode(t *testing.T, nodes []core.WireNode, name string) string {
	t.Helper()
	for _, n := range nodes {
		if n.Name == name {
			return n.Key
		}
	}
	t.Fatalf("no table named %q in the sample database", name)
	return ""
}

// waitForPages blocks until at least n pages have arrived. Paging is
// asynchronous by design, so a test has to wait rather than assume.
func waitForPages(t *testing.T, pages *[]core.WirePage, n int) {
	t.Helper()
	for i := 0; i < 2000; i++ {
		if len(*pages) >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no page arrived within the deadline")
}
