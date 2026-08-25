// Command fastview is a fast, native database viewer.
package main

import (
	"fmt"
	"os"

	"fastview/internal/app"

	gioapp "gioui.org/app"
)

const version = "0.1.0"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("fastview", version)
		return
	}
	go func() {
		w := new(gioapp.Window)
		if err := app.New(w).Run(); err != nil {
			fmt.Fprintln(os.Stderr, "fastview:", err)
			os.Exit(1)
		}
	}()
	gioapp.Main()
}
