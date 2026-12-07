package main

import (
	"log"
	"os"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	appui "fastview/internal/ui"
)

var version = "0.1.0"

func main() {
	detachIfNeeded()
	if runtime.GOOS == "linux" && os.Getenv("GTK_USE_PORTAL") == "" {
		_ = os.Setenv("GTK_USE_PORTAL", "1")
	}
	svc := NewApp()
	shell := appui.New(svc)
	mygo.App.WhenReady(func() {
		shell.ConfigureTheme()
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "FastView", Width: 1200, Height: 800,
			MinWidth: 800, MinHeight: 540, StateKey: "main",
			Content: ui.View(shell.View),
		})
		shell.SetWindow(win)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
