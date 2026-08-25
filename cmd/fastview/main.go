// Command fastview is a fast, native database viewer.
// P0 placeholder: the Gio window and event loop land in P1-A1
// (see .docs/roadmap.md).
package main

import (
	"fmt"
	"os"
)

const version = "0.0.1+p0"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("fastview", version)
		return
	}
	fmt.Println("fastview", version, "— UI arrives in phase P1 (.docs/roadmap.md)")
}
