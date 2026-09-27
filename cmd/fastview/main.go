// Command fastview is a fast, native database viewer.
package main

import (
	"fmt"
	"os"

	"fastview/internal/app"

	gioapp "gioui.org/app"
)

// version is stamped at build time via -ldflags "-X main.version=…". It must
// be a var, not a const: the linker silently ignores -X for constants, leaving
// a build that reports a stale version with no error.
var version = "0.1.0"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("fastview", version)
		return
	}
	openArg := ""
	if len(os.Args) > 1 {
		openArg = os.Args[1]
	}
	go func() {
		w := new(gioapp.Window)
		if err := app.New(w, openArg).Run(); err != nil {
			fmt.Fprintln(os.Stderr, "fastview:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	gioapp.Main()
}
