package ui

import (
	"testing"

	"github.com/egoist/mygo"
	uitest "github.com/egoist/mygo/ui"
)

type testService struct{ theme string }

func (s *testService) SetWindow(*mygo.Window)          {}
func (s *testService) SetOnEvent(func(string, any))    {}
func (s *testService) ThemePreference() string         { return s.theme }
func (s *testService) SetThemePreference(theme string) { s.theme = theme }

func TestRootViewRenders(t *testing.T) {
	u := New(&testService{theme: "system"})
	tester := uitest.NewTester(u.View, 1000, 700)
	if !tester.HasText("FastView") {
		t.Fatal("root view did not render the app title")
	}
	if !tester.HasText("Your databases will appear here") {
		t.Fatal("root view did not render the placeholder")
	}
	if !tester.HasText("Ready") {
		t.Fatal("root view did not render the status bar")
	}
}
