// Command immich-stacker groups the files that belong to one photo shot into Immich
// stacks. It changes stacks only and never deletes, moves or edits a photo.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/mutovkin/immich-stacker/internal/adapters/config"
	"github.com/mutovkin/immich-stacker/internal/adapters/exif"
	"github.com/mutovkin/immich-stacker/internal/adapters/immich"
	"github.com/mutovkin/immich-stacker/internal/adapters/journal"
	"github.com/mutovkin/immich-stacker/internal/adapters/photos"
	"github.com/mutovkin/immich-stacker/internal/adapters/picture"
	"github.com/mutovkin/immich-stacker/internal/adapters/postgres"
	"github.com/mutovkin/immich-stacker/internal/app"
	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// scanFolder is the working folder during a scan. Perl looks there for modules that it does not
// have, so it must not be a photo folder. Tests keep their own.
var scanFolder = "."

func main() {
	scanFolder = "/"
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
	root.AddCommand(p.runCommand(), p.serveCommand(), p.healthCommand(), p.undoCommand(), p.scanCommand(), p.outdatedCommand(), childCommand())
	// A command keeps its own errors in p.code, so this one comes from the options, the
	// arguments or the settings.
	if err := root.ExecuteContext(context.Background()); err != nil {
		p.explain(err)
		return exitUsage
	}
	return p.code
}

// runCommand plans the stacks and creates them with --apply. The flags --apply, --fix-covers and
// --restack are not settings: a config file must not turn a dry run into a change.
func (p *program) runCommand() *cobra.Command {
	var apply, fixCovers bool
	var restack string
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Plan the stacks, and create them with --apply",
		Args:  cobra.NoArgs,
	}
	config.AddCommonFlags(cmd.Flags())
	config.AddImmichFlags(cmd.Flags())
	config.AddScopeFlags(cmd.Flags())
	config.AddDatabaseFlags(cmd.Flags())
	config.AddFolderFlags(cmd.Flags())
	config.AddRunFlags(cmd.Flags())
	cmd.Flags().BoolVar(&apply, "apply", false, "make the changes (default: dry run)")
	cmd.Flags().BoolVar(&fixCovers, "fix-covers", false,
		"also reset the cover of stacks whose files match but whose cover differs")
	cmd.Flags().StringVar(&restack, "restack", "",
		"replace stacks that no longer match the rules: own (made by this tool and unchanged) or all")
	cmd.Flags().Lookup("restack").NoOptDefVal = string(app.RestackOwn)
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("restack") && !app.Restack(restack).Valid() {
			return fmt.Errorf("--restack is own or all, not %q", restack)
		}
		return p.start(cmd, func(ctx context.Context, s config.Settings, report app.Reporter) error {
			options, err := runOptions(s)
			if err != nil {
				return err
			}
			options.Apply, options.FixCovers, options.Restack = apply, fixCovers, app.Restack(restack)
			// The scan changes the working folder.
			if s.JournalDir, err = filepath.Abs(s.JournalDir); err != nil {
				return err
			}
			service, err := connect(s, report)
			if err != nil {
				return err
			}
			if s.Database.URL == "" {
				return service.Run(ctx, options)
			}
			return withScanner(ctx, s, report, func(scanner app.Scanner, scan app.ScanOptions) error {
				service.Scanner, options.Scan = &scanner, scan
				return service.Run(ctx, options)
			})
		})
	}
	return cmd
}

// serveCommand repeats a run. Like for that one, --apply is not a setting.
func (p *program) serveCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Repeat the run whenever something is new, until the program is stopped",
		Args:  cobra.NoArgs,
	}
	config.AddCommonFlags(cmd.Flags())
	config.AddImmichFlags(cmd.Flags())
	config.AddScopeFlags(cmd.Flags())
	config.AddDatabaseFlags(cmd.Flags())
	config.AddFolderFlags(cmd.Flags())
	config.AddRunFlags(cmd.Flags())
	config.AddServiceFlags(cmd.Flags())
	cmd.Flags().BoolVar(&apply, "apply", false, "make the changes (default: only report them)")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return p.start(cmd, func(ctx context.Context, s config.Settings, report app.Reporter) error {
			options, err := runOptions(s)
			if err != nil {
				return err
			}
			options.Apply = apply
			if err := absolute(&s.JournalDir, &s.Library.Mount, &s.Database.PasswordFile); err != nil {
				return err
			}
			service, err := connect(s, report)
			if err != nil {
				return err
			}
			keeper := app.Keeper{
				Service: service,
				Options: options,
				Times:   app.Times{Interval: s.Service.Interval, Complete: s.Service.CompleteInterval, Timeout: s.Service.Timeout},
				Status:  journal.Dir(s.JournalDir),
				Report:  app.NewServiceReporter(p.logger(s.Output.LogFormat), s.Output.Show),
			}
			if s.Database.URL != "" {
				keeper.Connect = func(ctx context.Context, work func(app.Scanner, app.ScanOptions) error) error {
					return withScanner(ctx, s, report, work)
				}
			}
			return keeper.Serve(ctx)
		})
	}
	return cmd
}

// absolute completes the names of files, because a scan changes the working folder.
func absolute(names ...*string) error {
	for _, name := range names {
		if *name == "" {
			continue
		}
		full, err := filepath.Abs(*name)
		if err != nil {
			return err
		}
		*name = full
	}
	return nil
}

// healthCommand tells a container host whether the service works. The image has no shell to find out.
func (p *program) healthCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "healthcheck",
		Short: "Check that the service with this journal folder works",
		Args:  cobra.NoArgs,
	}
	config.AddCommonFlags(cmd.Flags())
	config.AddJournalFlag(cmd.Flags())
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		settings, err := config.Load(cmd.Flags())
		if err != nil {
			return err
		}
		status, err := journal.Dir(settings.JournalDir).Status()
		if err == nil {
			err = app.Health(status, time.Now())
		}
		if err != nil {
			p.explain(err)
			p.code = exitError
			return nil
		}
		_, _ = fmt.Fprintln(p.stdout, "the service works")
		return nil
	}
	return cmd
}

// runOptions turns the settings into the choices for a run without changes. Every error is wrong usage.
func runOptions(s config.Settings) (app.Options, error) {
	names, err := namesOf(s)
	if err != nil {
		return app.Options{}, err
	}
	options := app.Options{
		Root:       s.Library.Root,
		PathPrefix: s.Library.PathPrefix,
		LibraryID:  s.Library.ID,
		Rules:      domain.Rules{Gap: s.Grouping.Gap.Seconds()},
		Covers:     coverRules(s.Cover),
		Names:      names,
		Show:       s.Output.Show,
		Albums:     albumNames(s.Albums),
	}
	switch g := s.Grouping; {
	case s.Albums.HDR+s.Albums.Panoramas != "" && s.Database.URL == "": // names alone would miss many
		return options, fmt.Errorf("%w: albums.hdr and albums.panoramas: %w", errUsage, s.NeedDatabase())
	case g.FindPanoramas && s.Database.URL == "":
		return options, fmt.Errorf("%w: grouping.find-panoramas: %w", errUsage, s.NeedDatabase())
	case g.FindPanoramas && !g.CameraTags:
		return options, fmt.Errorf("%w: grouping.find-panoramas needs grouping.camera-tags", errUsage)
	case s.Database.URL == "":
		return options, nil
	}
	if _, err := s.Library.Scope(); err != nil {
		return options, fmt.Errorf("%w: %w", errUsage, err)
	}
	options.Rules.CameraTags = s.Grouping.CameraTags
	options.Rules.QuickShotPause = s.Grouping.QuickShotPause
	options.Rules.Panoramas = s.Grouping.Panoramas
	options.Rules.PanoramaGap = s.Grouping.PanoramaGap
	options.Rules.Sweeps = sweeps(s.Grouping)
	return options, nil
}

func (p *program) undoCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "undo <journal>",
		Short: "Reverse the run recorded in a journal",
		Args:  cobra.ExactArgs(1),
	}
	config.AddCommonFlags(cmd.Flags())
	config.AddImmichFlags(cmd.Flags())
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return p.start(cmd, func(ctx context.Context, s config.Settings, report app.Reporter) error {
			service, err := connect(s, report)
			if err != nil {
				return err
			}
			name, err := config.ExpandHome(args[0])
			if err != nil {
				return err
			}
			entries, err := journal.Read(name)
			if err != nil {
				return err
			}
			// Its own journal belongs beside this one, so that an undo of an earlier run finds it.
			service.Journals = journal.Dir(filepath.Dir(name))
			return service.Undo(ctx, entries)
		})
	}
	return cmd
}

// scanCommand fills the database with the tags of the photo files.
func (p *program) scanCommand() *cobra.Command {
	var verify bool
	cmd := &cobra.Command{
		Use:   "scan",
		Short: "Store the tags of new and changed photo files in the database",
		Args:  cobra.NoArgs,
	}
	config.AddCommonFlags(cmd.Flags())
	config.AddScopeFlags(cmd.Flags())
	config.AddDatabaseFlags(cmd.Flags())
	config.AddFolderFlags(cmd.Flags())
	config.AddScanFlags(cmd.Flags())
	cmd.Flags().BoolVar(&verify, "verify", false, "read every file, to find changes that kept the size and date")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		return p.start(cmd, func(ctx context.Context, s config.Settings, report app.Reporter) error {
			return withScanner(ctx, s, report, func(scanner app.Scanner, scan app.ScanOptions) error {
				scan.Verify = verify
				return scanner.Run(ctx, scan)
			})
		})
	}
	return cmd
}

// outdatedCommand lists what a newer version of DxO PureRAW could improve.
func (p *program) outdatedCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "outdated <version>",
		Short:   "List the shots whose newest DxO PureRAW file is older than a version",
		Example: "  immich-stacker outdated 6",
		Args:    cobra.ExactArgs(1),
	}
	config.AddCommonFlags(cmd.Flags())
	config.AddScopeFlags(cmd.Flags())
	config.AddDatabaseFlags(cmd.Flags())
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		version, err := strconv.Atoi(args[0])
		if err != nil || version < 1 {
			return fmt.Errorf("the version must be a whole number such as 6, not %q", args[0])
		}
		return p.start(cmd, func(ctx context.Context, s config.Settings, report app.Reporter) error {
			names, err := namesOf(s)
			if err != nil {
				return err
			}
			scope, err := s.Library.Scope()
			if err != nil {
				return fmt.Errorf("%w: %w", errUsage, err)
			}
			store, err := openStore(ctx, s)
			if err != nil {
				return err
			}
			defer store.Close()
			return app.Lister{Store: store, Names: names, Report: report}.Outdated(ctx, scope, version)
		})
	}
	return cmd
}

func coverRules(c config.Cover) domain.CoverRules {
	return domain.CoverRules{
		Rating:       c.Rating,
		SkipRejected: c.SkipRejected,
		FormatFirst:  c.Prefer == config.PreferFormat,
		Formats:      c.Formats,
	}
}

// albumNames returns the names of the albums that are wanted.
func albumNames(a config.Albums) map[domain.Topic]string {
	names := map[domain.Topic]string{
		domain.TopicEdited: a.Edited, domain.TopicHDR: a.HDR, domain.TopicPanoramas: a.Panoramas,
	}
	maps.DeleteFunc(names, func(_ domain.Topic, name string) bool { return name == "" })
	return names
}

// sweeps returns the limits for panoramas found by their pictures. Without positions, none is searched.
func sweeps(g config.Grouping) domain.Sweeps {
	if !g.FindPanoramas {
		return domain.Sweeps{}
	}
	return domain.Sweeps{
		Positions: g.PanoramaPositions, Movement: g.PanoramaMovement, Drift: g.PanoramaDrift,
		Step: g.PanoramaStep, Pause: g.PanoramaPause,
	}
}

func namesOf(s config.Settings) (domain.Names, error) {
	names, err := domain.NewNames(s.Grouping.NamePatterns)
	if err != nil {
		return names, fmt.Errorf("%w: grouping.name-patterns: %w", errUsage, err)
	}
	return names, nil
}

// withScanner opens the database and the photo folder for the work, and leaves the working folder.
func withScanner(
	ctx context.Context, s config.Settings, report app.Reporter, work func(app.Scanner, app.ScanOptions) error,
) error {
	scope, err := s.Library.Scope()
	if err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	store, err := openStore(ctx, s)
	if err != nil {
		return err
	}
	defer store.Close()
	folder, err := photos.Open(s.Library.Mount)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	if err := os.Chdir(scanFolder); err != nil {
		return err
	}
	return work(app.Scanner{
		Folder:    folder,
		Store:     store,
		NewReader: func() ports.TagReader { return exif.NewReader() },
		Pictures:  picture.Reader{},
		Report:    report,
	}, app.ScanOptions{Prefix: scope, Workers: s.Scan.Workers, Show: s.Output.Show})
}

// childCommand reads a single file for a scan, in a process of its own.
func childCommand() *cobra.Command {
	return &cobra.Command{
		Use:                exif.ChildCommand + " <file>",
		Hidden:             true,
		DisableFlagParsing: true,
		Args:               cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return exif.Child(cmd.Context(), args[0], cmd.OutOrStdout())
		},
	}
}

// start loads the settings, chooses the format of the output and does the work. It returns only wrong
// usage. Other errors are reported in the chosen format and set the exit code.
func (p *program) start(
	cmd *cobra.Command, work func(context.Context, config.Settings, app.Reporter) error,
) error {
	settings, err := config.Load(cmd.Flags())
	if err != nil {
		return err
	}
	report := app.NewTextReporter(p.stdout, p.stderr)
	log := p.logger(config.FormatJSON)
	if settings.Output.LogFormat == config.FormatJSON {
		report = app.NewLogReporter(log)
	}
	// A signal ends the work in order. A second one ends the program at once.
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)
	err = work(ctx, settings, report)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errUsage):
		return err
	case errors.Is(err, app.ErrFailedActions), errors.Is(err, app.ErrFailedFiles): // they have been reported
	case settings.Output.LogFormat == config.FormatJSON:
		log.Error("run failed", "error", err)
	default:
		p.explain(err)
	}
	p.code = exitError
	return nil
}

// logger returns a log on the standard output with one event per line.
func (p *program) logger(format string) *slog.Logger {
	var handler slog.Handler = slog.NewTextHandler(p.stdout, nil)
	if format == config.FormatJSON {
		handler = slog.NewJSONHandler(p.stdout, nil)
	}
	return slog.New(handler).With("version", version)
}

// explain prints an error for a person.
func (p *program) explain(err error) {
	_, _ = fmt.Fprintln(p.stderr, "immich-stacker:", err)
}

// connect builds the service from the settings.
func connect(s config.Settings, report app.Reporter) (app.Service, error) {
	if err := s.NeedImmich(); err != nil {
		return app.Service{}, fmt.Errorf("%w: %w", errUsage, err)
	}
	key, err := secret("immich.key-file", s.Immich.KeyFile)
	if err != nil {
		return app.Service{}, err
	}
	client, err := immich.New(s.Immich.URL, key)
	if err != nil {
		return app.Service{}, fmt.Errorf("%w: immich.url: %w", errUsage, err)
	}
	return app.Service{
		Assets:   client,
		Stacks:   client,
		Albums:   client,
		Watcher:  client,
		Journals: journal.Dir(s.JournalDir),
		Report:   report,
	}, nil
}

// openStore connects to the database for tags.
func openStore(ctx context.Context, s config.Settings) (*postgres.Store, error) {
	if err := s.NeedDatabase(); err != nil {
		return nil, fmt.Errorf("%w: %w", errUsage, err)
	}
	password := ""
	if s.Database.PasswordFile != "" {
		var err error
		if password, err = secret("database.password-file", s.Database.PasswordFile); err != nil {
			return nil, err
		}
	}
	return postgres.Open(ctx, s.Database.URL, password)
}

// secret reads a file that holds nothing but a secret.
func secret(setting, name string) (string, error) {
	text, err := os.ReadFile(name) //nolint:gosec // the user names the file
	if err != nil {
		// Without the path, because somebody may have given the secret itself.
		if cause := errors.Unwrap(err); cause != nil {
			err = cause
		}
		return "", fmt.Errorf("%s cannot be read: %w", setting, err)
	}
	value := strings.TrimSpace(string(text))
	if value == "" {
		return "", fmt.Errorf("%s is an empty file", setting)
	}
	return value, nil
}
