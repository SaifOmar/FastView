package ui

import (
	"strings"
	"testing"

	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func connectedTester(t *testing.T, svc *testService) (*UI, *uitest.Tester) {
	t.Helper()
	svc.theme = "system"
	svc.startupArg = "/tmp/test.db"
	svc.openSQLite = func(string) (core.OpenResult, error) {
		return core.OpenResult{
			ID: "s1", Kind: "sqlite", Label: "test.db",
			Catalog: []core.WireNode{{Kind: "table", Name: "users", Key: "users", EstRows: 1000, Columns: []core.WireColumn{
				{Name: "id", DBType: "INTEGER", IsPK: true, Encoding: core.EncText},
				{Name: "name", DBType: "TEXT", Encoding: core.EncText},
			}}},
		}, nil
	}
	u := New(svc)
	return u, uitest.NewTester(u.View, 1000, 700)
}

func TestSidebarSelectsTableAndRequestsFirstPage(t *testing.T) {
	var selected string
	svc := &testService{}
	svc.selectTable = func(id, schema, name string) error {
		selected = schema + "." + name
		svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: 1, Replace: true})
		svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: 1, Rows: [][]*string{{strptr("1"), strptr("Ada")}}, Final: true})
		return nil
	}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("users"); err != nil {
		t.Fatalf("select sidebar table: %v", err)
	}
	if selected != ".users" || u.activeTab().activeKey != "users" {
		t.Fatalf("selected = %q, active key = %q", selected, u.activeTab().activeKey)
	}
	if !tester.HasText("Ada") {
		t.Fatalf("selecting a table did not load its first page: %v", tester.Texts())
	}
}

func TestVirtualGridRendersPagedRows(t *testing.T) {
	u, tester := connectedTester(t, &testService{})
	if err := tester.Click("users"); err != nil {
		t.Fatal(err)
	}
	tab := u.activeTab()
	u.handleEvent(core.EventPage, core.WirePage{Session: "s1", Gen: tab.generation, Offset: 0, Rows: [][]*string{{strptr("1"), strptr("Ada")}, {strptr("2"), nil}}, Loaded: 2})
	tester.Frame()
	if !tester.HasText("Ada") || !tester.HasText("NULL") {
		t.Fatalf("paged cells were not rendered: %v", tester.Texts())
	}
	first, last := tab.TableState.Visible()
	if first != 0 || last <= first || last >= tab.totalRows {
		t.Fatalf("visible range = %d..%d for %d rows", first, last, tab.totalRows)
	}
}

func TestGridHeaderSortTriggersService(t *testing.T) {
	var sorted string
	svc := &testService{setSort: func(_ string, column string, desc bool) error {
		sorted = column
		if desc {
			sorted += " desc"
		}
		return nil
	}}
	_, tester := connectedTester(t, svc)
	if err := tester.Click("users"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("name · TEXT"); err != nil {
		t.Fatalf("click name header: %v", err)
	}
	if sorted != "name" {
		t.Fatalf("sort request = %q, want name", sorted)
	}
}

func TestGridContextMenuCopiesRowsAsJSONAndSQL(t *testing.T) {
	u, tester := connectedTester(t, &testService{})
	if err := tester.Click("users"); err != nil {
		t.Fatal(err)
	}
	u.activeTab().rows[0] = []*string{strptr("1"), strptr("O'Reilly")}
	tester.Frame()
	if err := tester.RightClick("O'Reilly"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("Copy as JSON"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tester.Clipboard(), `"name": "O'Reilly"`) {
		t.Fatalf("JSON clipboard = %q", tester.Clipboard())
	}
	if err := tester.RightClick("O'Reilly"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("Copy as SQL INSERT"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tester.Clipboard(), `VALUES ('1', 'O''Reilly');`) {
		t.Fatalf("SQL clipboard = %q", tester.Clipboard())
	}
}

func TestFilterApplyAndEscapeRevert(t *testing.T) {
	var applied string
	svc := &testService{setFilter: func(_ string, where string) error { applied = where; return nil }}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("users"); err != nil {
		t.Fatal(err)
	}
	tester.Key(uitest.Cmd, uitest.KeyF)
	tester.Type("id > 10")
	tester.Key(0, uitest.KeyEnter)
	if applied != "id > 10" || u.activeTab().filter != "id > 10" {
		t.Fatalf("applied = %q, state filter = %q", applied, u.activeTab().filter)
	}
	tester.Key(uitest.Cmd, uitest.KeyA)
	tester.Type("draft")
	tester.Key(0, uitest.KeyEscape)
	if got := u.activeTab().filterText; got != "id > 10" {
		t.Fatalf("Escape left draft %q, want last applied filter", got)
	}
}

func strptr(s string) *string { return &s }
