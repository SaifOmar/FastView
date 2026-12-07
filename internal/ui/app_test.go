package ui

import (
	"testing"

	"github.com/egoist/mygo"
	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

type testService struct {
	theme       string
	startupArg  string
	recents     []core.RecentEntry
	openDialog  func() (string, error)
	openSQLite  func(string) (core.OpenResult, error)
	testPG      func(core.PostgresParams) error
	openPG      func(core.PostgresParams) (core.OpenResult, error)
	closeSess   func(string) error
	onEvent     func(string, any)
}

func (s *testService) SetWindow(*mygo.Window)               {}
func (s *testService) SetOnEvent(fn func(string, any))      { s.onEvent = fn }
func (s *testService) ThemePreference() string              { return s.theme }
func (s *testService) SetThemePreference(theme string)      { s.theme = theme }
func (s *testService) StartupArg() string                   { return s.startupArg }
func (s *testService) Recents() []core.RecentEntry          { return s.recents }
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
func (s *testService) CloseSession(id string) error {
	if s.closeSess != nil {
		return s.closeSess(id)
	}
	return nil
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
