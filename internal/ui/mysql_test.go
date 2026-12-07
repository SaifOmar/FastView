package ui

import (
	"fastview/internal/core"
	uitest "github.com/egoist/mygo/ui"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseMySQLURL(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		want     core.MySQLParams
		password string
	}{{"mysql://alice:s%40cret@db.example:3307/music?tls=skip-verify", core.MySQLParams{Host: "db.example", Port: 3307, Database: "music", User: "alice", TLS: "skip-verify"}, "s@cret"}, {"mariadb://bob@localhost/app?ssl-mode=disabled", core.MySQLParams{Host: "localhost", Port: 3306, Database: "app", User: "bob", TLS: "false"}, ""}} {
		got, pw, ok := parseMySQLURL(tc.raw)
		if !ok || got != tc.want || pw != tc.password {
			t.Fatalf("parseMySQLURL(%q) = %+v %q %v", tc.raw, got, pw, ok)
		}
	}
	if _, _, ok := parseMySQLURL("postgres://db/app"); ok {
		t.Fatal("accepted postgres URL")
	}
}
func TestMySQLConnectFormURLPasteAndSerialization(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	svc := &testService{theme: "system", testMySQL: func(p core.MySQLParams) error { calls.Add(1); close(started); <-release; return nil }, openMySQL: func(p core.MySQLParams) (core.OpenResult, error) {
		return core.OpenResult{ID: "mysql1", Kind: "mysql", Label: p.Host + "/" + p.Database}, nil
	}}
	u := New(svc)
	tester := uitest.NewTester(u.View, 1400, 1000)
	if !tester.HasText("MySQL / MariaDB") {
		t.Fatalf("MySQL form missing: %v", tester.Texts())
	}
	tester.SetClipboard("mysql://alice:pw@db.example/shop?tls=true")
	if err := tester.Click("MySQL Connection URL"); err != nil {
		t.Fatal(err)
	}
	tester.Key(uitest.Cmd, uitest.KeyV)
	f := &u.activeTab().connect
	waitForUI(t, tester, func() bool { return f.myHost == "db.example" })
	if f.myHost != "db.example" || f.myPort != "3306" || f.myDatabase != "shop" || f.myUser != "alice" || f.myPassword != "pw" || f.myTLS != "true" {
		t.Fatalf("URL paste form = %+v", *f)
	}
	tester.SetClipboard("mariadb://bob:pw2@other.example/store?ssl-mode=required")
	if err := tester.Click("MySQL Host"); err != nil {
		t.Fatal(err)
	}
	tester.Key(uitest.Cmd, uitest.KeyV)
	waitForUI(t, tester, func() bool { return f.myHost == "other.example" })
	if f.myPort != "3306" || f.myDatabase != "store" || f.myUser != "bob" || f.myPassword != "pw2" || f.myTLS != "true" {
		t.Fatalf("Host paste form = %+v", *f)
	}
	if err := tester.Click("MySQL Test"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("MySQL Test did not start")
	}
	if !f.busy {
		t.Fatal("busy not set during MySQL Test")
	}
	if err := tester.Click("MySQL Connect"); err == nil && calls.Load() != 1 {
		t.Fatalf("Connect ran while Test busy: calls=%d", calls.Load())
	}
	close(release)
	waitForUI(t, tester, func() bool { return !f.busy })
	if err := tester.Click("MySQL Connect"); err != nil {
		t.Fatal(err)
	}
	waitForUI(t, tester, func() bool { return len(u.tabs) > 0 && u.activeTab().connected() })
}

func TestMySQLSavedConnectionRendersAndPrefills(t *testing.T) {
	svc := &testService{theme: "system", savedConnections: []core.SavedConnection{{ID: "mysql-saved", Name: "Warehouse", Driver: "mysql", MySQL: &core.MySQLParams{Host: "db.example", Port: 3307, Database: "warehouse", User: "reporter", TLS: "true"}}}}
	u := New(svc)
	tester := uitest.NewTester(u.View, 1400, 1100)
	if !tester.HasText("MYSQL") || !tester.HasText("reporter@db.example:3307/warehouse") {
		t.Fatalf("saved MySQL connection details missing: %v", tester.Texts())
	}
	if err := tester.Click("Open saved connection Warehouse"); err != nil {
		t.Fatal(err)
	}
	f := u.activeTab().connect
	if f.myHost != "db.example" || f.myPort != "3307" || f.myDatabase != "warehouse" || f.myUser != "reporter" || f.myPassword != "" || f.myTLS != "true" {
		t.Fatalf("saved connection prefill = %+v", f)
	}
}
