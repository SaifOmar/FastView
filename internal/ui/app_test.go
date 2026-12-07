package ui

import (
	"testing"

	"github.com/egoist/mygo"
	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func TestThemeSegmentsApplyLightDarkAndOmarchyThemes(t *testing.T) {
	svc := &testService{theme: "system"}
	u := New(svc)
	omarchy := omarchyTheme(map[string]string{"mode": "dark", "background": "#123456", "accent": "#d1b897"})
	u.omarchyTheme = &omarchy
	var got uitest.Theme
	tester := uitest.NewTester(func(c *uitest.Context) {
		u.View(c)
		got = *c.Theme()
	}, 1000, 700)

	if err := tester.Click("Light"); err != nil {
		t.Fatal(err)
	}
	if svc.theme != "light" || got.Dark {
		t.Fatalf("light selection: preference=%q dark=%v", svc.theme, got.Dark)
	}
	if err := tester.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	if svc.theme != "dark" || !got.Dark {
		t.Fatalf("dark selection: preference=%q dark=%v", svc.theme, got.Dark)
	}
	if err := tester.Click("Omarchy"); err != nil {
		t.Fatal(err)
	}
	if svc.theme != "omarchy" || !got.Dark || got.Background != uitest.Hex("#123456") {
		t.Fatalf("Omarchy selection: preference=%q theme=%+v", svc.theme, got)
	}
}

type testService struct {
	theme            string
	startupArg       string
	recents          []core.RecentEntry
	savedConnections []core.SavedConnection
	saveConnection   func(core.SavedConnection) ([]core.SavedConnection, error)
	deleteConnection func(string) ([]core.SavedConnection, error)
	openDialog       func() (string, error)
	openSQLite       func(string) (core.OpenResult, error)
	testPG           func(core.PostgresParams) error
	openPG           func(core.PostgresParams) (core.OpenResult, error)
	testMySQL        func(core.MySQLParams) error
	openMySQL        func(core.MySQLParams) (core.OpenResult, error)
	closeSess        func(string) error
	selectTable      func(string, string, string) error
	tableStructure   func(string, string, string) (core.TableStructure, error)
	requestPage      func(string, int) error
	setSort          func(string, string, bool) error
	setFilter        func(string, string) error
	refresh          func(string) error
	updateCell       func(string, string, *string, string, *string) (*core.WriteResult, error)
	insertRow        func(string, []string, []*string) error
	deleteRows       func(string, []core.RowRef) (int, error)
	runQuery         func(string, string) error
	runSQL           func(string, string, bool) error
	exportCSV        func(string, string, [][]*string) (string, error)
	exportQuery      func(string, string, []core.WireColumn, [][]*string) (string, error)
	onEvent          func(string, any)
}

func (s *testService) SetWindow(*mygo.Window)                   {}
func (s *testService) SetOnEvent(fn func(string, any))          { s.onEvent = fn }
func (s *testService) ThemePreference() string                  { return s.theme }
func (s *testService) SetThemePreference(theme string)          { s.theme = theme }
func (s *testService) StartupArg() string                       { return s.startupArg }
func (s *testService) Recents() []core.RecentEntry              { return s.recents }
func (s *testService) SavedConnections() []core.SavedConnection { return s.savedConnections }
func (s *testService) SaveConnection(connection core.SavedConnection) ([]core.SavedConnection, error) {
	if s.saveConnection != nil {
		return s.saveConnection(connection)
	}
	s.savedConnections = append(s.savedConnections, connection)
	return s.savedConnections, nil
}
func (s *testService) DeleteConnection(id string) ([]core.SavedConnection, error) {
	if s.deleteConnection != nil {
		return s.deleteConnection(id)
	}
	items := s.savedConnections[:0]
	for _, connection := range s.savedConnections {
		if connection.ID != id {
			items = append(items, connection)
		}
	}
	s.savedConnections = items
	return items, nil
}
func (s *testService) OpenFileDialog() (string, error) {
	if s.openDialog != nil {
		return s.openDialog()
	}
	return "", nil
}
func (s *testService) OpenSQLite(path string) (core.OpenResult, error) {
	if s.openSQLite != nil {
		return s.openSQLite(path)
	}
	return core.OpenResult{}, nil
}
func (s *testService) TestPostgres(p core.PostgresParams) error {
	if s.testPG != nil {
		return s.testPG(p)
	}
	return nil
}
func (s *testService) OpenPostgres(p core.PostgresParams) (core.OpenResult, error) {
	if s.openPG != nil {
		return s.openPG(p)
	}
	return core.OpenResult{}, nil
}
func (s *testService) TestMySQL(p core.MySQLParams) error {
	if s.testMySQL != nil {
		return s.testMySQL(p)
	}
	return nil
}
func (s *testService) OpenMySQL(p core.MySQLParams) (core.OpenResult, error) {
	if s.openMySQL != nil {
		return s.openMySQL(p)
	}
	return core.OpenResult{}, nil
}
func (s *testService) CloseSession(id string) error {
	if s.closeSess != nil {
		return s.closeSess(id)
	}
	return nil
}
func (s *testService) SelectTable(id, schema, name string) error {
	if s.selectTable != nil {
		return s.selectTable(id, schema, name)
	}
	return nil
}
func (s *testService) TableStructure(id, schema, name string) (core.TableStructure, error) {
	if s.tableStructure != nil {
		return s.tableStructure(id, schema, name)
	}
	return core.TableStructure{}, nil
}
func (s *testService) RequestPage(id string, offset int) error {
	if s.requestPage != nil {
		return s.requestPage(id, offset)
	}
	return nil
}
func (s *testService) SetSort(id, column string, desc bool) error {
	if s.setSort != nil {
		return s.setSort(id, column, desc)
	}
	return nil
}
func (s *testService) SetFilter(id, where string) error {
	if s.setFilter != nil {
		return s.setFilter(id, where)
	}
	return nil
}
func (s *testService) Refresh(id string) error {
	if s.refresh != nil {
		return s.refresh(id)
	}
	return nil
}
func (s *testService) UpdateCell(id, pkCol string, pkVal *string, col string, val *string) (*core.WriteResult, error) {
	if s.updateCell != nil {
		return s.updateCell(id, pkCol, pkVal, col, val)
	}
	return &core.WriteResult{}, nil
}
func (s *testService) InsertRow(id string, cols []string, vals []*string) error {
	if s.insertRow != nil {
		return s.insertRow(id, cols, vals)
	}
	return nil
}
func (s *testService) DeleteRows(id string, refs []core.RowRef) (int, error) {
	if s.deleteRows != nil {
		return s.deleteRows(id, refs)
	}
	return len(refs), nil
}
func (s *testService) RunQuery(id, sql string) error {
	if s.runQuery != nil {
		return s.runQuery(id, sql)
	}
	return nil
}
func (s *testService) RunSQL(id, sql string, allowWrite bool) error {
	if s.runSQL != nil {
		return s.runSQL(id, sql, allowWrite)
	}
	return s.RunQuery(id, sql)
}
func (s *testService) ExportCSV(id, table string, rows [][]*string) (string, error) {
	if s.exportCSV != nil {
		return s.exportCSV(id, table, rows)
	}
	return "", nil
}
func (s *testService) ExportQueryResult(name, format string, cols []core.WireColumn, rows [][]*string) (string, error) {
	if s.exportQuery != nil {
		return s.exportQuery(name, format, cols, rows)
	}
	return "", nil
}

func TestRootViewRenders(t *testing.T) {
	u := New(&testService{theme: "system"})
	tester := uitest.NewTester(u.View, 1000, 700)
	if !tester.HasText("FastView") {
		t.Fatal("root view did not render the app title")
	}
	if !tester.HasText("SQLite") || !tester.HasText("Postgres") {
		t.Fatal("root view did not render the connect view")
	}
	if !tester.HasText("Ready") || !tester.HasText("No database connected") {
		t.Fatal("root view did not render the status bar")
	}
}
