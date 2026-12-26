// Command notes is an example program over an invented service. Try: go run ./examples/notes/cmd/notes --demo check
package main

import (
	"context"
	"os"

	"github.com/klka/candor/cli"
	"github.com/klka/candor/examples/notes"
)

func main() {
	os.Exit(notes.Program.Run(context.Background(), os.Args[1:], cli.OSEnv()))
}
