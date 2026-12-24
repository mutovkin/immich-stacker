package app

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// Reporter tells the owner what a run does. NewTextReporter and NewLogReporter create one.
type Reporter interface {
	started(options Options)
	planned(plan plan)
	progress(done, total int)
	failed(action, cover string, err error)
	finished(result result)

	scanStarted(options ScanOptions)
	scanProgress(counts scanCounts)
	unreadable(path string, err error)
	altered(path string)
	scanned(counts scanCounts, duration time.Duration)

	outdated(found []domain.Conversion, version int)
}

// plan is what a run intends to do.
type plan struct {
	assets   int
	grouping domain.Grouping
	actions  []domain.Action
	show     int  // number of stacks to name
	tagged   bool // whether sequences need the tags of the files
}

// counts returns the assets in groups, the single files and the number of actions by verb.
func (p plan) counts() (stacked, singles int, verbs tally) {
	for _, action := range p.actions {
		stacked += len(action.Group)
		verbs.add(string(action.Verb))
	}
	return stacked, p.assets - stacked - len(p.grouping.Unmatched), verbs
}

type ending int

const (
	endDryRun ending = iota
	endNothingToDo
	endApplied
	endUndone
)

// result is the outcome of a run that came to its end.
type result struct {
	ending   ending
	done     tally
	failed   int
	journal  string // set after changes were applied
	duration time.Duration
}

type textReporter struct{ out, err io.Writer }

// NewTextReporter returns a reporter for people. Failed changes go to the second writer.
func NewTextReporter(out, err io.Writer) Reporter { return textReporter{out, err} }

func (textReporter) started(Options) {}

func (r textReporter) planned(p plan) { r.printf("%s", report(p)) }

func (r textReporter) progress(done, total int) { r.printf("  ... %d/%d\n", done, total) }

func (r textReporter) failed(action, cover string, err error) {
	if action == ports.ActionUndo {
		_, _ = fmt.Fprintf(r.err, "  FAILED undo of %s: %v\n", cover, err)
		return
	}
	_, _ = fmt.Fprintf(r.err, "  FAILED [%s] %s: %v\n", action, cover, err)
}

func (r textReporter) finished(end result) {
	switch end.ending {
	case endDryRun:
		r.printf("\ndry run: nothing changed. Re-run with --apply to make these changes.\n")
	case endNothingToDo:
		r.printf("\napplied: nothing to do\n")
	case endApplied:
		r.printf("\napplied: %s; %d failed\n", end.done.or("nothing"), end.failed)
		r.printf("journal: %s   (undo with: immich-stacker undo %s)\n", end.journal, end.journal)
	case endUndone:
		r.printf("undo: %s; %d failed\n", end.done.or("nothing to do"), end.failed)
		if end.journal != "" {
			r.printf("journal: %s\n", end.journal)
		}
	}
}

func (textReporter) scanStarted(ScanOptions) {}

func (r textReporter) scanProgress(counts scanCounts) {
	r.printf("  ... %d/%d files\n", counts.done(), counts.found)
}

func (r textReporter) unreadable(path string, err error) {
	_, _ = fmt.Fprintf(r.err, "  FAILED %s: %v\n", path, err)
}

func (r textReporter) altered(path string) {
	_, _ = fmt.Fprintf(r.err, "  CONTENT CHANGED without a new date, check the file: %s\n", path)
}

func (r textReporter) scanned(counts scanCounts, duration time.Duration) {
	r.printf("files found          %d\n", counts.found)
	r.printf("unchanged            %d\n", counts.unchanged)
	r.printf("new                  %d\n", counts.added)
	r.printf("changed              %d\n", counts.changed)
	r.printf("only a new date      %d\n", counts.touched)
	r.printf("missing since now    %d\n", counts.missing)
	r.printf("changed, same date   %d\n", counts.altered)
	r.printf("not readable         %d\n", counts.failed)
	r.printf("duration             %v\n", duration.Round(time.Millisecond))
}

func (r textReporter) outdated(found []domain.Conversion, version int) {
	for _, c := range found {
		if c.Raw != nil {
			r.printf("PureRAW %d  %s\n", c.Version, c.Raw.Path)
		} else {
			r.printf("PureRAW %d  no RAW file for %s\n", c.Version, c.File.Path)
		}
	}
	r.printf("older than PureRAW %d  %d\n", version, len(found))
}

func (r textReporter) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(r.out, format, args...)
}

type logReporter struct{ log *slog.Logger }

// NewLogReporter returns a reporter that logs events. It logs a few lines per run and one
// for every failed change. The journal has the successful ones.
func NewLogReporter(log *slog.Logger) Reporter { return logReporter{log} }

func (r logReporter) started(options Options) {
	r.log.Info("run started",
		"apply", options.Apply, "path_prefix", options.PathPrefix, "library_id", options.LibraryID)
}

func (r logReporter) planned(p plan) {
	stacked, singles, verbs := p.counts()
	fields := []any{
		"assets", p.assets, "stacks", len(p.actions), "stacked_assets", stacked, "singles", singles,
		"unmatched", len(p.grouping.Unmatched), "shots_in_several_albums", len(p.grouping.CrossAlbum),
		verbs.group("plan"),
	}
	if p.tagged {
		fields = append(fields, "untagged", len(p.grouping.Untagged))
	}
	r.log.Info("plan ready", fields...)
	named := 0
	for _, action := range p.actions {
		if action.Verb == domain.VerbConflict && named < p.show {
			named++
			r.log.Warn("stack left alone", "cover", action.Cover.Name, "stacks", action.StackIDs,
				"reason", "an existing stack holds other files")
		}
	}
}

func (r logReporter) progress(done, total int) {
	r.log.Info("applying changes", "done", done, "total", total)
}

func (r logReporter) failed(action, cover string, err error) {
	r.log.Error("change failed", "action", action, "cover", cover, "error", err)
}

func (r logReporter) finished(end result) {
	duration := slog.Int64("duration_ms", end.duration.Milliseconds())
	log := r.log.Info
	if end.failed > 0 {
		log = r.log.Error
	}
	switch end.ending {
	case endDryRun:
		log("dry run finished", duration)
	case endNothingToDo:
		log("nothing to do", duration)
	case endApplied:
		log("changes applied", end.done.group("changes"), "failed", end.failed, "journal", end.journal, duration)
	case endUndone:
		log("undo finished", end.done.group("changes"), "failed", end.failed, "journal", end.journal, duration)
	}
}

func (r logReporter) scanStarted(options ScanOptions) {
	r.log.Info("scan started", "prefix", options.Prefix, "verify", options.Verify, "workers", options.Workers)
}

func (r logReporter) scanProgress(counts scanCounts) {
	r.log.Info("scanning", "done", counts.done(), "total", counts.found, "failed", counts.failed)
}

func (r logReporter) unreadable(path string, err error) {
	r.log.Error("file not readable", "path", path, "error", err)
}

func (r logReporter) altered(path string) {
	r.log.Warn("content changed without a new date", "path", path)
}

func (r logReporter) scanned(counts scanCounts, duration time.Duration) {
	log := r.log.Info
	if counts.failed > 0 {
		log = r.log.Error
	}
	log("scan finished", "found", counts.found, "unchanged", counts.unchanged, "new", counts.added,
		"changed", counts.changed, "touched", counts.touched, "missing", counts.missing,
		"altered", counts.altered, "failed", counts.failed, "duration_ms", duration.Milliseconds())
}

func (r logReporter) outdated(found []domain.Conversion, version int) {
	for _, c := range found {
		raw := ""
		if c.Raw != nil {
			raw = c.Raw.Path
		}
		r.log.Info("outdated conversion", "version", c.Version, "raw", raw, "file", c.File.Path)
	}
	r.log.Info("outdated conversions listed", "older_than", version, "count", len(found))
}

// group returns the counts as log fields. Names get underscores, which are easier to query.
func (t *tally) group(name string) slog.Attr {
	fields := make([]any, 0, len(t.names))
	for _, counted := range t.names {
		fields = append(fields, slog.Int(strings.NewReplacer(" ", "_", "-", "_").Replace(counted), t.counts[counted]))
	}
	return slog.Group(name, fields...)
}
