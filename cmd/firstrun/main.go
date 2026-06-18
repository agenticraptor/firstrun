// Command firstrun explains, previews, and then runs an unfamiliar shell
// command — so you never blindly execute a script you don't understand.
//
// It analyzes the command statically (what it touches, what it changes, what's
// risky), optionally runs it under a syscall tracer that neutralizes
// state-changing operations so you can see exactly what it *would* do without
// letting it touch your machine, and only executes for real once you confirm.
package main

import (
	"os"

	"github.com/agenticraptor/firstrun/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
