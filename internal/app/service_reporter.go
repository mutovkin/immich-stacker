package app

import (
	"log/slog"
	"sync"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

// progressOfService is the time between two progress messages of a service.
const progressOfService = time.Minute

// ServiceReporter logs little, because a service runs for years. A run without changes and problems is one
// line. The names of problems are limited, and the last line of a run has their number.
type ServiceReporter struct {
	logReporter
	show int // number of problems to name in a run

	mutex sync.Mutex
	run   observed
}

// observed is what a run has told so far.
type observed struct {
	apply        bool
	lastProgress time.Time
	plan         plan
	scan         scanCounts
	problems     int
}

// NewServiceReporter returns a reporter for a service that names some problems of each run.
func NewServiceReporter(log *slog.Logger, show int) *ServiceReporter {
	return &ServiceReporter{logReporter: logReporter{log}, show: show}
}

func (r *ServiceReporter) serving(options Options, times Times, known *history) {
	r.log.Info("service started", "apply", options.Apply, "path_prefix", options.PathPrefix, "library_id", options.LibraryID,
		"interval", times.Interval.String(), "complete_interval", times.Complete.String(), "timeout", times.Timeout.String(),
		"journals", known.journals, "stacks_in_journals", len(known.made))
}

func (r *ServiceReporter) stopped() { r.log.Info("service stopped") }

func (r *ServiceReporter) idle(duration time.Duration) {
	r.log.Info("nothing new", "duration_ms", duration.Milliseconds())
}

func (r *ServiceReporter) postponed(wait time.Duration) {
	r.log.Warn("another run is in progress", "next_run_in", wait.Round(time.Second).String())
}

func (r *ServiceReporter) failing(err error, failures int, wait time.Duration) {
	r.log.Error("run failed", "error", err, "failures_in_a_row", failures, "next_run_in", wait.Round(time.Second).String())
}

func (r *ServiceReporter) noStatus(err error) {
	r.log.Error("the health status cannot be written", "error", err)
}

func (r *ServiceReporter) started(options Options) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.run = observed{apply: options.Apply, lastProgress: time.Now()}
}

// planned logs only a plan with changes. The last line has the numbers of the others.
func (r *ServiceReporter) planned(p plan) {
	r.run.plan = p
	if len(p.albumChanges())+p.changes() == 0 {
		return
	}
	fields := planFields(p)
	for _, album := range p.albumChanges() {
		fields = append(fields, slog.Group("album_"+string(album.topic), "name", album.name, "new", album.isNew(),
			"to_add", len(album.add), "to_take_out", len(album.take)))
	}
	r.log.Info("plan ready", fields...)
}

func (r *ServiceReporter) finished(end result) {
	verbs := map[string]int{}
	for _, action := range r.run.plan.actions {
		verbs[string(action.Verb)]++
	}
	scan := r.run.scan
	fields := []any{
		"assets", r.run.plan.assets, "stacks", len(r.run.plan.actions), "conflicts", verbs[string(domain.VerbConflict)],
		"other_covers", verbs[string(domain.VerbCoverDiffers)], "dissolved", r.run.plan.dissolved,
		"waiting", r.run.plan.delayed, "photos_without_metadata", r.run.plan.unread,
		"new_files", scan.added, "changed_files", scan.changed, "altered_files", scan.altered, "missing_files", scan.missing,
		"unreadable_files", scan.failed, "problems", r.run.problems,
	}
	message, log := "nothing to do", r.log.Info
	switch {
	case end.ending == endApplied:
		message = "changes applied"
		fields = append(fields, end.done.group("changes"), "failed", end.failed, "journal", end.journal)
	case !r.run.apply:
		message = "dry run finished"
	}
	switch {
	case end.failed > 0:
		log = r.log.Error
	case r.run.problems > 0:
		log = r.log.Warn
	}
	log(message, append(fields, "duration_ms", end.duration.Milliseconds())...)
}

// problem counts a problem and says whether it is to be named.
func (r *ServiceReporter) problem() bool {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.run.problems++
	return r.run.problems <= r.show
}

func (r *ServiceReporter) failed(action, cover string, err error) {
	if r.problem() {
		r.logReporter.failed(action, cover, err)
	}
}

func (r *ServiceReporter) unreadableJournal(err error) {
	if r.problem() {
		r.logReporter.unreadableJournal(err)
	}
}

func (r *ServiceReporter) unreadable(path string, err error) {
	if r.problem() {
		r.logReporter.unreadable(path, err)
	}
}

func (r *ServiceReporter) altered(path string) {
	if r.problem() {
		r.logReporter.altered(path)
	}
}

// isDue says whether it is time for a line about the progress.
func (r *ServiceReporter) isDue() bool {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if time.Since(r.run.lastProgress) < progressOfService {
		return false
	}
	r.run.lastProgress = time.Now()
	return true
}

func (r *ServiceReporter) progress(done, total int) {
	if r.isDue() {
		r.logReporter.progress(done, total)
	}
}

func (r *ServiceReporter) scanProgress(counts scanCounts) {
	if r.isDue() {
		r.logReporter.scanProgress(counts)
	}
}

func (r *ServiceReporter) comparing(done, total int) {
	if r.isDue() {
		r.logReporter.comparing(done, total)
	}
}

func (r *ServiceReporter) scanStarted(ScanOptions) {}

func (r *ServiceReporter) scanned(counts scanCounts, _ time.Duration) { r.run.scan = counts }
