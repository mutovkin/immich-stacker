// Command immich-stacker groups the files that belong to one photo shot into
// Immich stacks. It changes stacks only and never deletes, moves or edits a photo.
//
// The Go port is in progress; immich-stack.py is the working version.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes the command and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("immich-stacker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print the version and exit")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}

	if *showVersion {
		if _, err := fmt.Fprintln(stdout, version); err != nil {
			return exitError
		}
		return exitOK
	}

	_, _ = fmt.Fprintln(stderr, "immich-stacker: the Go port is not finished; use immich-stack.py")
	return exitError
}
