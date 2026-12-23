// Command immich-stacker groups the files that belong to one photo shot into Immich
// stacks. It changes stacks only and never deletes, moves or edits a photo.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mutovkin/immich-stacker/internal/adapters/config"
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
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// errUsage marks a mistake in the way the command was called or configured.
var errUsage = errors.New("wrong usage")

// program is one call of the command.
type program struct {
	stdout, stderr io.Writer
	code           int // exit code of a command that was started
}

// run executes the command and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	p := &program{stdout: stdout, stderr: stderr}
	root := &cobra.Command{
		Use:           "immich-stacker",
		Short:         "Group the files that belong to one photo shot into Immich stacks",
		Version:       version,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetVersionTemplate("{{.Version}}\n")
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.AddCommand(p.runCommand(), p.undoCommand())
	// A command keeps its own errors in p.code, so this one comes from the options, the
	// arguments or the settings.
	if err := root.ExecuteContext(context.Background()); err != nil {
		p.explain(err)
		return exitUsage
	}
	return p.code
}

// runCommand plans the stacks and creates them with --apply. The flags --apply and
// --fix-covers are not settings: a config file must not turn a dry run into a change.
func (p *program) runCommand() *cobra.Command {
	var apply, fixCovers bool
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Plan the stacks, and create them with --apply",
		Args:  cobra.NoArgs,
	}
	config.AddCommonFlags(cmd.Flags())
	config.AddRunFlags(cmd.Flags())
	cmd.Flags().BoolVar(&apply, "apply", false, "make the changes (default: dry run)")
	cmd.Flags().BoolVar(&fixCovers, "fix-covers", false,
		"also reset the cover of stacks whose files match but whose cover differs")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return p.start(cmd, func(ctx context.Context, s config.Settings, service app.Service) error {
			return service.Run(ctx, app.Options{
				Root:       s.Library.Root,
				PathPrefix: s.Library.PathPrefix,
				LibraryID:  s.Library.ID,
				Gap:        s.Grouping.Gap.Seconds(),
				Show:       s.Output.Show,
				Apply:      apply,
				FixCovers:  fixCovers,
			})
		})
	}
	return cmd
}

func (p *program) undoCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "undo <journal>",
		Short: "Reverse the run recorded in a journal",
		Args:  cobra.ExactArgs(1),
	}
	config.AddCommonFlags(cmd.Flags())
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return p.start(cmd, func(ctx context.Context, _ config.Settings, service app.Service) error {
			name, err := config.ExpandHome(args[0])
			if err != nil {
				return err
			}
			entries, err := journal.Read(name)
			if err != nil {
				return err
			}
			return service.Undo(ctx, entries)
		})
	}
	return cmd
}

// start loads the settings, connects the parts and does the work. It returns only wrong
// usage. Other errors are reported in the chosen format and set the exit code.
func (p *program) start(
	cmd *cobra.Command, work func(context.Context, config.Settings, app.Service) error,
) error {
	settings, err := config.Load(cmd.Flags())
	if err != nil {
		return err
	}
	report := app.NewTextReporter(p.stdout, p.stderr)
	log := slog.New(slog.NewJSONHandler(p.stdout, nil)).With("version", version)
	if settings.Output.LogFormat == config.FormatJSON {
		report = app.NewLogReporter(log)
	}
	service, err := connect(settings, report)
	if err == nil {
		err = work(cmd.Context(), settings, service)
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errUsage):
		return err
	case errors.Is(err, app.ErrFailedActions): // they have been reported
	case settings.Output.LogFormat == config.FormatJSON:
		log.Error("run failed", "error", err)
	default:
		p.explain(err)
	}
	p.code = exitError
	return nil
}

// explain prints an error for a person.
func (p *program) explain(err error) {
	_, _ = fmt.Fprintln(p.stderr, "immich-stacker:", err)
}

// connect builds the service from the settings.
func connect(s config.Settings, report app.Reporter) (app.Service, error) {
	text, err := os.ReadFile(s.Immich.KeyFile)
	if err != nil {
		// Without the path, because somebody may have given the key itself.
		if cause := errors.Unwrap(err); cause != nil {
			err = cause
		}
		return app.Service{}, fmt.Errorf("immich.key-file cannot be read: %w", err)
	}
	key := strings.TrimSpace(string(text))
	if key == "" {
		return app.Service{}, errors.New("immich.key-file is an empty file")
	}
	client, err := immich.New(s.Immich.URL, key)
	if err != nil {
		return app.Service{}, fmt.Errorf("%w: immich.url: %w", errUsage, err)
	}
	return app.Service{
		Assets:   client,
		Stacks:   client,
		Journals: journal.Dir(s.JournalDir),
		Report:   report,
	}, nil
}
