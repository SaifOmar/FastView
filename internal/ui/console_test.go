package ui

import (
	"errors"
	"testing"
	"time"

	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func TestQueryModeRunsAndRendersResults(t *testing.T) {
	svc := &testService{}
	svc.runQuery = func(id, sql string) error {
		if sql != "SELECT answer" {
			t.Errorf("query = %q", sql)
		}
		svc.onEvent(core.EventColumns, core.WireColumns{Session: id, Columns: []core.WireColumn{{Name: "answer", Encoding: core.EncText}}})
		svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: 1, Reason: core.ReasonQuery, Replace: true})
		svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: 1, Rows: [][]*string{{strptr("42")}}, Final: true})
		return nil
	}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("Query"); err != nil {
		t.Fatal(err)
	}
	if u.activeTab().mode != 1 {
		t.Fatal("Query mode did not activate")
	}
	u.activeTab().QueryEditor.Buffer.Set("SELECT answer")
	if err := tester.Click("Run"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("42") || !tester.HasText("1 row") {
		t.Fatalf("query result missing: %v", tester.Texts())
	}
	u.activeTab().activeKey = "users"
	u.activeTab().activeNode = u.activeTab().catalog[0]
	if err := tester.Click("Data"); err != nil {
		t.Fatal(err)
	}
	if u.activeTab().mode != 0 || !tester.HasText("Export CSV") {
		t.Fatalf("Data mode did not reactivate: mode=%d texts=%v", u.activeTab().mode, tester.Texts())
	}
}

func TestQueryShortcutAndError(t *testing.T) {
	svc := &testService{}
	svc.runQuery = func(id, _ string) error {
		svc.onEvent(core.EventError, core.WireError{Session: id, Gen: 1, Text: "syntax error"})
		return nil
	}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("Query"); err != nil {
		t.Fatal(err)
	}
	u.activeTab().QueryEditor.Buffer.Set("SELECT broken")
	tester.Key(uitest.Cmd, uitest.KeyEnter)
	tester.Frame()
	if !tester.HasText("syntax error") {
		t.Fatalf("query error not rendered: %v", tester.Texts())
	}
}

func TestQueryRunReturnsImmediateError(t *testing.T) {
	svc := &testService{runQuery: func(string, string) error { return errors.New("not read-only") }}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("Query"); err != nil {
		t.Fatal(err)
	}
	u.activeTab().QueryEditor.Buffer.Set("DELETE FROM users")
	if err := tester.Click("Run"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("not read-only") {
		t.Fatalf("query error not rendered: %v", tester.Texts())
	}
}

func TestQuerySelectionAndReadWriteToggle(t *testing.T) {
	var got string
	var allowWrite bool
	svc := &testService{runSQL: func(_ string, sql string, write bool) error {
		got, allowWrite = sql, write
		return nil
	}}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("Query"); err != nil {
		t.Fatal(err)
	}
	tab := u.activeTab()
	tab.QueryEditor.Buffer.Set("SELECT 1;\nUPDATE users SET active = 1")
	tab.QueryEditor.Select(len("SELECT 1;\n"), len("SELECT 1;\nUPDATE users SET active = 1"))
	tester.Frame()
	if err := tester.Click("Run Selection"); err != nil {
		t.Fatal(err)
	}
	if got != "UPDATE users SET active = 1" || allowWrite {
		t.Fatalf("default RunSQL(%q, %v), expected read-only", got, allowWrite)
	}
	tab.queryRunning = false
	if err := tester.Click("Read-write"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Run Selection"); err != nil {
		t.Fatal(err)
	}
	if got != "UPDATE users SET active = 1" || !allowWrite {
		t.Fatalf("RunSQL(%q, %v), expected selected write", got, allowWrite)
	}
	tab.QueryEditor.Select(0, 0)
	tab.queryRunning = false
	tester.Frame()
	if err := tester.Click("Run"); err != nil {
		t.Fatal(err)
	}
	if got != "SELECT 1;\nUPDATE users SET active = 1" || !allowWrite {
		t.Fatalf("RunSQL(%q, %v), expected full buffer", got, allowWrite)
	}
}

func TestSQLCompletionsIncludeCatalogAndColumns(t *testing.T) {
	tab := &TabState{
		catalog:   []core.WireNode{{Name: "customers"}, {Name: "orders"}},
		structure: core.TableStructure{Columns: []core.ColumnInfo{{Name: "customer_id"}}},
	}
	got := SQLCompletions(tab, "cu")
	if len(got) != 2 || got[0].Label != "customers" || got[1].Label != "customer_id" {
		t.Fatalf("completions = %#v", got)
	}
}

func TestQueryHistoryAndResultExports(t *testing.T) {
	exports := make([]string, 0, 2)
	svc := &testService{}
	svc.runQuery = func(id, sql string) error {
		svc.onEvent(core.EventColumns, core.WireColumns{Session: id, Columns: []core.WireColumn{{Name: "answer"}}})
		svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: 1, Reason: core.ReasonQuery, Replace: true})
		svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: 1, Rows: [][]*string{{strptr(sql)}}, Final: true})
		return nil
	}
	svc.exportQuery = func(_ string, format string, cols []core.WireColumn, rows [][]*string) (string, error) {
		exports = append(exports, format)
		if len(cols) != 1 || len(rows) != 1 {
			t.Fatalf("export content: %v %v", cols, rows)
		}
		return "/tmp/query." + format, nil
	}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("Query"); err != nil {
		t.Fatal(err)
	}
	tab := u.activeTab()
	tab.QueryEditor.Buffer.Set("SELECT first")
	if err := tester.Click("Run"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	tab.QueryEditor.Buffer.Set("SELECT second")
	if err := tester.Click("Run"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("History"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("SELECT first · 1 rows") {
		t.Fatalf("history missing: %v", tester.Texts())
	}
	if err := tester.Click("SELECT first · 1 rows"); err != nil {
		t.Fatal(err)
	}
	if tab.QueryEditor.Buffer.String() != "SELECT first" {
		t.Fatalf("loaded query = %q", tab.QueryEditor.Buffer.String())
	}
	tab.QueryEditor.Buffer.Set("SELECT second")
	if err := tester.Click("Run"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("Export CSV"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Export JSON"); err != nil {
		t.Fatal(err)
	}
	if len(exports) != 2 || exports[0] != "csv" || exports[1] != "json" {
		t.Fatalf("exports = %v", exports)
	}
	if err := tester.Click("History"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Clear"); err != nil {
		t.Fatal(err)
	}
	if len(tab.queryHistory) != 0 {
		t.Fatalf("history not cleared: %v", tab.queryHistory)
	}
}

func TestCSVExportShortcutAndButton(t *testing.T) {
	for _, tc := range []struct {
		name     string
		button   bool
		selected bool
	}{
		{name: "shortcut full view"},
		{name: "button full view", button: true},
		{name: "shortcut selected rows", selected: true},
		{name: "button selected rows", button: true, selected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := make(chan [][]*string, 1)
			svc := &testService{exportCSV: func(_, _ string, rows [][]*string) (string, error) {
				called <- rows
				return "/tmp/users.csv", nil
			}}
			u, tester := connectedTester(t, svc)
			tab := u.activeTab()
			tab.activeKey = "users"
			tab.activeNode = tab.catalog[0]
			tab.rows[0] = []*string{strptr("1"), strptr("Ada")}
			tab.totalRows = 1
			if tc.selected {
				tab.selected = 0
			}
			if tc.button {
				tester.Frame()
				if err := tester.Click("Export CSV"); err != nil {
					t.Fatal(err)
				}
			} else {
				tester.Key(uitest.Cmd, uitest.KeyE)
			}
			select {
			case rows := <-called:
				if tc.selected && (len(rows) != 1 || *rows[0][1] != "Ada") {
					t.Fatalf("selected rows = %v", rows)
				}
				if !tc.selected && len(rows) != 0 {
					t.Fatalf("full view export rows = %v", rows)
				}
			case <-time.After(time.Second):
				t.Fatal("CSV export was not triggered")
			}
		})
	}
}
