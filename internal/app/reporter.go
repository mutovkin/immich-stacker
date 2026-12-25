package app

import (
	"fmt"
	"io"
	"log/slog"
	"slices"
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
	unreadableJournal(err error)
	finished(result result)

	scanStarted(options ScanOptions)
	scanProgress(counts scanCounts)
	unreadable(path string, err error)
	altered(path string)
	comparing(done, total int)
	scanned(counts scanCounts, duration time.Duration)

	outdated(found []domain.Conversion, version int)
}

// plan is what a run intends to do.
type plan struct {
	assets   int
	grouping domain.Grouping
	actions  []domain.Action  // without the groups of the restacks
	restacks []domain.Restack // stacks to be replaced because they no longer match
	left     []domain.Restack // stacks that do not match and are left alone
	albums   []albumPlan
	allowed  Restack
	show     int  // number of stacks to name
	tagged   bool // whether sequences need the tags of the files
	sweeps   bool // whether panoramas are found by their pictures
	// These are for runs that nobody watches.
	dissolved int // stacks left out because somebody took them apart
	delayed   int // stacks left out because of photos whose metadata was not read yet
	unread    int // these photos
}

// panoramas returns the number of stacks found by their pictures.
func (p plan) panoramas() int {
	count := 0
	for _, action := range p.all() {
		if action.Group.Sweep() {
			count++
		}
	}
	return count
}

// all returns the intended stacks.
func (p plan) all() []domain.Action {
	all := slices.Clone(p.actions)
	for _, unit := range p.restacks {
		all = append(all, unit.Actions...)
	}
	return all
}

// replacedStacks returns the number of stacks that the restacks replace.
func (p plan) replacedStacks() int {
	count := 0
	for _, unit := range p.restacks {
		count += len(unit.Stacks)
	}
	return count
}

// changes returns the number of changes to stacks.
func (p plan) changes() int {
	count := len(p.restacks)
	for _, action := range p.actions {
		if action.Verb.Changes() {
			count++
		}
	}
	return count
}

// albumChanges returns the albums that need a change.
func (p plan) albumChanges() []albumPlan {
	return slices.DeleteFunc(slices.Clone(p.albums), albumPlan.isDone)
}

// blocked returns the units that no choice can replace. They matter only if a restack was asked for.
func (p plan) blocked() []domain.Restack {
	if p.allowed == RestackNone {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(p.left), func(unit domain.Restack) bool { return unit.Obstacle == "" })
}

// replaceable returns the number of stacks that a restack would replace in addition.
func (p plan) replaceable(allowed Restack) int {
	count := 0
	for _, unit := range p.left {
		if allowed.allows(unit) {
			count += len(unit.Stacks)
		}
	}
	return count
}

// counts returns the assets in groups, the single files and the number of actions by verb.
func (p plan) counts() (stacked, singles int, verbs tally) {
	for _, action := range p.all() {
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

func (r textReporter) unreadableJournal(err error) {
	_, _ = fmt.Fprintf(r.err, "  FAILED to read the journal of another run, so some stacks may be left alone: %v\n", err)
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

func (r textReporter) comparing(done, total int) {
	r.printf("  ... %d/%d pictures compared\n", done, total)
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

// planFields returns the numbers of a plan for the log.
func planFields(p plan) []any {
	stacked, singles, verbs := p.counts()
	fields := []any{
		"assets", p.assets, "stacks", len(p.all()), "stacked_assets", stacked, "singles", singles,
		"unmatched", len(p.grouping.Unmatched), "shots_in_several_albums", len(p.grouping.CrossAlbum),
		verbs.group("plan"),
	}
	if p.tagged {
		fields = append(fields, "untagged", len(p.grouping.Untagged))
	}
	if p.sweeps {
		fields = append(fields, "panoramas_found", p.panoramas(), "shots_without_picture", p.grouping.Blind)
	}
	if len(p.restacks) > 0 {
		fields = append(fields, "to_be_replaced", p.replacedStacks())
	}
	if own, all := p.replaceable(RestackOwn), p.replaceable(RestackAll); all > 0 {
		fields = append(fields, "replaceable_own", own, "replaceable_all", all)
	}
	return fields
}

func (r logReporter) planned(p plan) {
	r.log.Info("plan ready", planFields(p)...)
	for _, album := range p.albums {
		r.log.Info("album planned", "album", album.name, "new", album.isNew(), "to_add", len(album.add),
			"to_take_out", len(album.take), "not_added_again", album.kept)
	}
	for _, unit := range p.restacks[:min(p.show, len(p.restacks))] {
		ids := make([]string, 0, len(unit.Stacks))
		for _, stack := range unit.Stacks {
			ids = append(ids, stack.ID)
		}
		r.log.Info("stacks to be replaced", "stacks", ids, "by_hand", len(unit.ByHand),
			"new_stacks", len(unit.Actions), "files_without_stack", len(unit.Loose), "cover", nameOf(unit))
	}
	blocked := p.blocked()
	for _, unit := range blocked[:min(p.show, len(blocked))] {
		r.log.Warn("stacks cannot be replaced", "cover", nameOf(unit), "reason", string(unit.Obstacle))
	}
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

func (r logReporter) unreadableJournal(err error) {
	r.log.Error("journal of another run not readable", "error", err)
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

func (r logReporter) comparing(done, total int) {
	r.log.Info("comparing pictures", "done", done, "total", total)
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
