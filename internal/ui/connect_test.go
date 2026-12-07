package ui

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func TestParsePostgresURL(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		params   core.PostgresParams
		password string
		ok       bool
	}{
		{
			name:     "full URL",
			raw:      "postgres://alice:s3cret@db.example:5544/music?sslmode=require",
			params:   core.PostgresParams{Host: "db.example", Port: 5544, Database: "music", User: "alice", SSLMode: "require"},
			password: "s3cret",
			ok:       true,
		},
		{
			name:   "without port and password",
			raw:    "postgres://alice@localhost/music",
			params: core.PostgresParams{Host: "localhost", Port: 5432, Database: "music", User: "alice", SSLMode: "prefer"},
			ok:     true,
		},
		{
			name:   "postgresql scheme",
			raw:    "postgresql://localhost/db?sslmode=disable",
			params: core.PostgresParams{Host: "localhost", Port: 5432, Database: "db", SSLMode: "disable"},
			ok:     true,
		},
		{name: "invalid URL", raw: "not-a-database-url", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, password, ok := parsePostgresURL(tt.raw)
			if ok != tt.ok || password != tt.password || params != tt.params {
				t.Fatalf("parsePostgresURL() = (%+v, %q, %v), want (%+v, %q, %v)", params, password, ok, tt.params, tt.password, tt.ok)
			}
		})
	}
}

func waitForUI(t *testing.T, tester *uitest.Tester, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		tester.Frame()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for UI condition")
}

func TestConnectViewRecentsAndBrowse(t *testing.T) {
	svc := &testService{
		theme: "system",
		recents: []core.RecentEntry{
			{Kind: "sqlite", Path: "/tmp/demo.db", Label: "demo.db"},
			{Kind: "postgres", Label: "prod/app", Host: "db|prod", Port: 5433, Database: "app|db", User: "alice", SSLMode: "require"},
		},
		openDialog: func() (string, error) {
			return "/tmp/picked.db", nil
		},
	}

	u := New(svc)
	tester := uitest.NewTester(u.View, 1000, 800)

	if !tester.HasText("/tmp/demo.db") {
		t.Fatal("missing recent SQLite entry")
	}
	if !tester.HasText("prod/app") {
		t.Fatal("missing recent Postgres entry")
	}

	// Clicking Browse... populates the SQLite path asynchronously.
	if err := tester.Click("Browse…"); err != nil {
		t.Fatalf("Click Browse…: %v", err)
	}
	waitForUI(t, tester, func() bool {
		return u.activeTab().connect.sqlitePath == "/tmp/picked.db"
	})

	// Set a password first, then click a Postgres recent to verify password clears and all other fields prefill.
	u.activeTab().connect.pgPassword = "secret"
	if err := tester.Click("prod/app"); err != nil {
		t.Fatalf("Click Postgres recent: %v", err)
	}
	f := u.activeTab().connect
	if f.pgHost != "db|prod" || f.pgPort != "5433" || f.pgDatabase != "app|db" || f.pgUser != "alice" || f.pgSSLMode != "require" {
		t.Fatalf("unexpected prefilled postgres form: %+v", f)
	}
	if f.pgPassword != "" {
		t.Fatalf("password must be cleared when prefilling recent, got %q", f.pgPassword)
	}
}

func TestTabsOpenSwitchAndClose(t *testing.T) {
	var closed []string
	svc := &testService{
		theme:      "system",
		startupArg: "/tmp/chinook.db",
		openSQLite: func(path string) (core.OpenResult, error) {
			return core.OpenResult{
				ID:    "s1",
				Kind:  "sqlite",
				Label: "chinook.db",
				Catalog: []core.WireNode{
					{Kind: "table", Name: "tracks", Key: "tracks"},
					{Kind: "table", Name: "albums", Key: "albums"},
					{Kind: "view", Name: "v_tracks", Key: "v_tracks"},
				},
			}, nil
		},
		closeSess: func(id string) error {
			closed = append(closed, id)
			return nil
		},
	}

	u := New(svc)
	tester := uitest.NewTester(u.View, 1000, 800)

	if !tester.HasText("chinook.db") || !tester.HasText("TABLES") || !tester.HasText("tracks") {
		t.Fatalf("expected connected schema sidebar for chinook.db, got texts: %v", tester.Texts())
	}

	// Open a new Connect tab via + button.
	if err := tester.Click("+"); err != nil {
		t.Fatalf("Click +: %v", err)
	}
	if len(u.tabs) != 2 {
		t.Fatalf("got %d tabs, want 2", len(u.tabs))
	}
	if !tester.HasText("SQLite") || !tester.HasText("Postgres") {
		t.Fatal("new tab did not show connect view")
	}

	// Open another Connect tab via shortcut Cmd+O.
	tester.Key(uitest.Cmd, uitest.KeyO)
	if len(u.tabs) != 3 {
		t.Fatalf("Cmd+O should open a third tab, got %d", len(u.tabs))
	}

	// Switch back to connected tab.
	if err := tester.Click("chinook.db"); err != nil {
		t.Fatalf("Click chinook.db tab: %v", err)
	}
	if !tester.HasText("TABLES") || !tester.HasText("tracks") {
		t.Fatal("switching back to chinook.db did not show connected body")
	}

	// Close connected tab and verify CloseSession is called.
	if err := tester.Click("Close chinook.db"); err != nil {
		t.Fatalf("Click Close chinook.db: %v", err)
	}
	if len(closed) != 1 || closed[0] != "s1" {
		t.Fatalf("CloseSession calls = %v, want [s1]", closed)
	}
	if len(u.tabs) != 2 {
		t.Fatalf("got %d tabs after close, want 2", len(u.tabs))
	}
}

func TestStartupArgErrorHandledGracefully(t *testing.T) {
	svc := &testService{
		theme:      "system",
		startupArg: "/tmp/missing.db",
		openSQLite: func(path string) (core.OpenResult, error) {
			return core.OpenResult{}, errors.New("/tmp/missing.db cannot be opened")
		},
	}

	u := New(svc)
	tester := uitest.NewTester(u.View, 1000, 800)

	if !tester.HasText("/tmp/missing.db cannot be opened") {
		t.Fatalf("expected startup error in UI, got texts: %v", tester.Texts())
	}
}

func TestPostgresTestAndConnectSerialized(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var testCalls atomic.Int32
	var connectCalls atomic.Int32

	svc := &testService{
		theme: "system",
		testPG: func(p core.PostgresParams) error {
			testCalls.Add(1)
			close(started)
			<-release
			return nil
		},
		openPG: func(p core.PostgresParams) (core.OpenResult, error) {
			connectCalls.Add(1)
			return core.OpenResult{ID: "pg1", Kind: "postgres", Label: p.Host + "/" + p.Database}, nil
		},
	}

	u := New(svc)
	u.activeTab().connect.pgHost = "localhost"
	u.activeTab().connect.pgDatabase = "app"
	tester := uitest.NewTester(u.View, 1000, 800)

	if err := tester.Click("Test"); err != nil {
		t.Fatalf("Click Test: %v", err)
	}
	<-started
	tester.Frame()

	if !u.activeTab().connect.busy {
		t.Fatal("expected busy=true while TestPostgres is in flight")
	}

	// Clicking Test or Connect while busy must not overlap.
	_ = tester.Click("Test")
	_ = tester.Click("Connect")
	if testCalls.Load() != 1 {
		t.Fatalf("testCalls = %d, want 1", testCalls.Load())
	}
	if connectCalls.Load() != 0 {
		t.Fatalf("connectCalls = %d, want 0 while Test is in flight", connectCalls.Load())
	}

	close(release)
	waitForUI(t, tester, func() bool {
		return !u.activeTab().connect.busy && tester.HasText("Connected")
	})

	// Now Connect is enabled and succeeds.
	if err := tester.Click("Connect"); err != nil {
		t.Fatalf("Click Connect: %v", err)
	}
	waitForUI(t, tester, func() bool {
		return u.activeTab().connected() && tester.HasText("localhost/app")
	})
	if connectCalls.Load() != 1 {
		t.Fatalf("connectCalls = %d, want 1", connectCalls.Load())
	}
}
