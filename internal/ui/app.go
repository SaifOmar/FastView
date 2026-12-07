package ui

import (
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type Service interface {
	SetWindow(*mygo.Window)
	SetOnEvent(func(string, any))
	ThemePreference() string
	SetThemePreference(string)
}

type UI struct {
	svc Service
	mu  sync.RWMutex
	win *mygo.Window
}

func New(svc Service) *UI {
	u := &UI{svc: svc}
	svc.SetOnEvent(func(string, any) {
		u.update()
	})
	return u
}

func (u *UI) ConfigureTheme() {
	mygo.Theme.SetSource(themeSource(u.svc.ThemePreference()))
	mygo.Theme.OnUpdated(func() {
		u.update()
	})
}

func (u *UI) SetWindow(win *mygo.Window) {
	u.mu.Lock()
	u.win = win
	u.mu.Unlock()
	u.svc.SetWindow(win)
}

func (u *UI) update() {
	u.mu.RLock()
	win := u.win
	u.mu.RUnlock()
	if win != nil {
		win.Update(func() {})
	}
}

func (u *UI) View(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().Gap(12).Padding(16).Children(func() {
			ui.Text(c, "FastView").FontSize(20).Bold()
			ui.Spacer(c)
			for _, theme := range []string{"system", "light", "dark"} {
				if ui.Button(c, theme).Clicked() {
					u.svc.SetThemePreference(theme)
					mygo.Theme.SetSource(themeSource(theme))
				}
			}
		})
		ui.Box(c).Fill().Children(func() {
			ui.Column(c).Fill().Center().Gap(8).Children(func() {
				ui.Text(c, "Your databases will appear here").FontSize(18)
				ui.Text(c, "Connect to SQLite or Postgres to get started")
			})
		})
		ui.Row(c).FillWidth().Padding(10, 16).Children(func() {
			ui.Text(c, "Ready")
			ui.Spacer(c)
			ui.Text(c, "No database connected")
		})
	})
}

func themeSource(theme string) mygo.ThemeSource {
	switch theme {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}
