// Command immich-stacker groups the files that belong to one photo shot into Immich
// stacks. It changes stacks only and never deletes, moves or edits a photo.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/mutovkin/immich-stacker/internal/adapters/immich"
	"github.com/mutovkin/immich-stacker/internal/adapters/journal"
	"github.com/mutovkin/immich-stacker/internal/app"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
	proceed   = -1 // parse found nothing that ends the program
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// settings are the command-line options.
type settings struct {
	url        string
	keyFile    string
	journalDir string
	undo       string
	logFormat  string
	version    bool
	run        app.Options
}

// run executes the command and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	options, code := parse(args, stderr)
	if code != proceed {
		return code
	}
	if options.version {
		_, _ = fmt.Fprintln(stdout, version)
		return exitOK
	}
	report := app.NewTextReporter(stdout, stderr)
	log := slog.New(slog.NewJSONHandler(stdout, nil)).With("version", version)
	if options.logFormat == formatJSON {
		report = app.NewLogReporter(log)
	}
	err := execute(context.Background(), options, report)
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, errUsage):
		_, _ = fmt.Fprintln(stderr, "immich-stacker:", err)
		return exitUsage
	case errors.Is(err, app.ErrFailedActions): // they have been reported
	case options.logFormat == formatJSON:
		log.Error("run failed", "error", err)
	default:
		_, _ = fmt.Fprintln(stderr, "immich-stacker:", err)
	}
	return exitError
}

var errUsage = errors.New("wrong usage")

const (
	formatText  = "text"
	formatJSON  = "json"
	defaultGap  = 2
	defaultShow = 8
)

// parse reads the options. The code is proceed, or an exit code if the program should end.
func parse(args []string, stderr io.Writer) (settings, int) {
	var s settings
	flags := flag.NewFlagSet("immich-stacker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&s.url, "url", "", "Immich base `address`, without /api (required)")
	flags.StringVar(&s.keyFile, "key-file", "", "`file` that holds the API key (required)")
	flags.StringVar(&s.run.Root, "root", "/mnt/photos", "library `folder` as Immich sees it")
	flags.StringVar(&s.run.PathPrefix, "path-prefix", "", "only consider assets whose `path` starts with this")
	flags.StringVar(&s.run.LibraryID, "library-id", "", "only consider assets of the library with this `ID`")
	flags.Float64Var(&s.run.Gap, "gap", defaultGap, "longest pause between sequence frames in `seconds`")
	flags.BoolVar(&s.run.Apply, "apply", false, "make the changes (default: dry run)")
	flags.BoolVar(&s.run.FixCovers, "fix-covers", false,
		"also reset the cover of stacks whose files match but whose cover differs")
	flags.StringVar(&s.journalDir, "journal-dir", "~/.local/state/immich-stack",
		"`folder` for the journals of --apply runs")
	flags.StringVar(&s.undo, "undo", "", "reverse the --apply run recorded in this `journal`, then exit")
	flags.IntVar(&s.run.Show, "show", defaultShow, "`number` of planned stacks to print")
	flags.StringVar(&s.logFormat, "log-format", formatText,
		"`format` of the output: text for a report, json for one log event per line")
	flags.BoolVar(&s.version, "version", false, "print the version and exit")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return s, exitOK
		}
		return s, exitUsage
	}
	problem := ""
	switch {
	case s.version:
		return s, proceed
	case flags.NArg() > 0:
		problem = fmt.Sprintf("unexpected argument %q", flags.Arg(0))
	case s.url == "" || s.keyFile == "":
		problem = "--url and --key-file are required"
	case s.run.Show < 0:
		problem = "--show must not be negative"
	case s.logFormat != formatText && s.logFormat != formatJSON:
		problem = "--log-format must be text or json"
	default:
		return s, proceed
	}
	_, _ = fmt.Fprintln(stderr, "immich-stacker:", problem)
	return s, exitUsage
}

// execute connects the parts and runs or undoes a plan.
func execute(ctx context.Context, s settings, report app.Reporter) error {
	text, err := os.ReadFile(expandHome(s.keyFile))
	if err != nil {
		return fmt.Errorf("read API key: %w", err)
	}
	key := strings.TrimSpace(string(text))
	if key == "" {
		return fmt.Errorf("%s is empty", s.keyFile)
	}
	client, err := immich.New(s.url, key)
	if err != nil {
		return fmt.Errorf("%w: --url: %w", errUsage, err)
	}
	service := app.Service{
		Assets:   client,
		Stacks:   client,
		Journals: journal.Dir(expandHome(s.journalDir)),
		Report:   report,
	}
	if s.undo == "" {
		return service.Run(ctx, s.run)
	}
	entries, err := journal.Read(expandHome(s.undo))
	if err != nil {
		return err
	}
	return service.Undo(ctx, entries)
}

// expandHome replaces a leading ~ with the home folder. A shell does not do this for
// default values or quoted text.
func expandHome(name string) string {
	if name != "~" && !strings.HasPrefix(name, "~/") {
		return name
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return name
	}
	return filepath.Join(home, name[1:])
}
