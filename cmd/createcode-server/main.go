// Command createcode-server serves the loopback HTTP API that the desktop app
// and other HTTP clients talk to. It shares the implementation with the CLI
// through internal/server but does not depend on the CLI command set.
package main

import (
	"fmt"
	"os"

	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/server"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "-version", "--version", "-v", "--v":
			fmt.Println(buildinfo.Version)
			return
		}
	}
	if err := server.Serve(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
