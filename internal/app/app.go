// Package app carries out a run: it reads the library, reports the plan, applies it and
// can undo it again.
package app

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

var (
	// ErrFailedActions means that the run ended but some actions failed. The details have
	// already been printed.
	ErrFailedActions = errors.New("some actions failed")
	// ErrEmptyScope means that no asset matched the scope options.
	ErrEmptyScope = errors.New(
		"no assets in scope: check --path-prefix, --library-id and the permissions of the API key")
)

// progressStep is the number of actions between two progress messages.
const progressStep = 500

// Options are the choices for one run.
type Options struct {
	Root       string // library folder, as the photo library sees it
	PathPrefix string // only assets whose path starts with this
	LibraryID  string // only assets of this library
	Names      domain.Names
	Rules      domain.Rules
	Covers     domain.CoverRules
	Scan       ScanOptions // only with a Scanner
	Show       int         // number of stacks to list
	Apply      bool
	FixCovers  bool
	Restack    Restack                 // stacks that may be replaced if they no longer match
	Albums     map[domain.Topic]string // names of the albums to fill
	// Unattended says that nobody reads the plan. The run then leaves out stacks that somebody took apart
	// and photos whose metadata the library has not read yet. It needs a Watcher.
	Unattended bool
}

// Service runs the tool against a photo library.
type Service struct {
	Assets   ports.AssetSource
	Stacks   ports.StackStore
	Albums   ports.AlbumStore // only for runs and undos with albums
	Journals ports.JournalStore
	Report   Reporter
	Scanner  *Scanner           // reads the tags of the files, nil without a database
	Watcher  ports.AssetWatcher // only for runs that nobody watches
	sight    *sight             // what a run of a service sees, for the next one
}

// tagsByPath are the tags of the files by their path inside the photo folder.
type tagsByPath map[string]map[string]jsontext.Value

// sidecar returns the tags of the XMP files that belong to a photo. Lightroom replaces the extension
// of a RAW file, and writes into files of other formats. Other programs add an extension, which says
// more exactly what the file belongs to.
func (t tagsByPath) sidecar(photo string) map[string]jsontext.Value {
	all := map[string]jsontext.Value{}
	for _, name := range sidecarNames(photo) {
		maps.Copy(all, t[sidecarKey(name)])
	}
	return all
}

// sidecarNames are the names of the sidecars of a photo, without the extension.
func sidecarNames(photo string) []string {
	if domain.IsRaw(photo) {
		return []string{strings.TrimSuffix(photo, path.Ext(photo)), photo}
	}
	return []string{photo}
}

// sidecarKey is the same for all ways to write the name of a sidecar, as in A.RW2.xmp and a.rw2.XMP. A
// real path has no such prefix.
func sidecarKey(photo string) string { return "sidecar/" + strings.ToLower(photo) }

// unreadKey marks a photo whose sidecar could not be read.
func unreadKey(photo string) string { return "unread/" + sidecarKey(photo) }

func (t tagsByPath) sidecarUnread(photo string) bool {
	return slices.ContainsFunc(sidecarNames(photo), func(name string) bool { _, marked := t[unreadKey(name)]; return marked })
}

// indexSidecars adds the sidecars under their key. If two differ only by letter case, the first one in
// the order of the paths counts. The tags of the unread files are from before they changed, so they are
// removed.
func (t tagsByPath) indexSidecars(unread []string) {
	for _, file := range unread {
		delete(t, file)
		if photo, isSidecar := strings.CutSuffix(strings.ToLower(file), ".xmp"); isSidecar {
			t[unreadKey(photo)] = nil
		}
	}
	for _, file := range slices.Sorted(maps.Keys(t)) {
		photo, isSidecar := strings.CutSuffix(strings.ToLower(file), ".xmp")
		if _, exists := t[sidecarKey(photo)]; isSidecar && !exists {
			t[sidecarKey(photo)] = t[file]
		}
	}
}

// Run plans the stacks and reports the plan. It changes the library only with Apply. With a
// Scanner it reads new and changed files first. It returns ErrFailedFiles after its work if some
// could not be read.
func (s Service) Run(ctx context.Context, options Options) error {
	start := time.Now()
	if options.Apply { // before the scan, so that nobody waits for it in vain
		release, err := s.Journals.Lock()
		if err != nil {
			return err
		}
		defer release()
	}
	s.Report.started(options)
	if s.Scanner == nil {
		return s.run(ctx, options, nil, start)
	}
	unread, err := s.Scanner.scan(ctx, options.Scan)
	if err != nil {
		return err
	}
	if s.sight != nil {
		s.sight.unread = unread
	}
	tags, err := s.Scanner.Store.Tags(ctx, options.Scan.Prefix, domain.CaptureTags())
	if err != nil {
		return err
	}
	tagsByPath(tags).indexSidecars(slices.Collect(maps.Keys(unread.files)))
	if err := s.run(ctx, options, tags, start); err != nil {
		return err
	}
	if len(unread.files)+len(unread.gaps) > 0 {
		return ErrFailedFiles
	}
	return nil
}

func (s Service) run(ctx context.Context, options Options, tags tagsByPath, start time.Time) error {
	assets, waiting, err := s.loadAll(ctx, options, tags)
	if err != nil {
		return err
	}
	stacks, err := s.Stacks.Stacks(ctx)
	if err != nil {
		return fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
	}
	if len(assets) == 0 {
		return ErrEmptyScope
	}
	domain.AssignStacks(assets, stacks)
	journals := sync.OnceValue(s.readHistory) // only if something needs them
	unreadable, err := s.look(ctx, &options, journals, assets, stacks)
	if err != nil {
		return err
	}
	grouping := domain.BuildGroups(assets, options.Rules)
	grouping.Blind += unreadable
	actions := domain.Plan(grouping.Groups, stacks, options.Covers, options.FixCovers)
	restacks := restacks(options, journals, assets, stacks, grouping, actions)
	units, left, actions := options.Restack.allowed(restacks, actions)
	dissolved, delayed := 0, 0
	if options.Unattended {
		actions, dissolved, delayed = hold(actions, journals, waiting)
	}
	albums, err := s.planAlbums(ctx, options.Albums, journals, domain.NewGallery(assets, stacks, actions, units))
	if err != nil {
		return err
	}
	s.Report.planned(plan{
		assets: len(assets), grouping: grouping, actions: actions, restacks: units, left: left, albums: albums, allowed: options.Restack,
		show: options.Show, tagged: options.Rules.CameraTags, sweeps: options.Rules.FindsSweeps(),
		dissolved: dissolved, delayed: delayed, unread: len(waiting.photos),
	})

	if !options.Apply {
		s.Report.finished(result{ending: endDryRun, duration: time.Since(start)})
		return nil
	}
	job := job{restacks: units, albums: slices.DeleteFunc(albums, albumPlan.isDone), stacks: stacks}
	job.actions = slices.DeleteFunc(actions, func(a domain.Action) bool { return !a.Verb.Changes() })
	if len(job.actions)+len(job.restacks)+len(job.albums) == 0 {
		s.Report.finished(result{ending: endNothingToDo, duration: time.Since(start)})
		return nil
	}
	end, err := s.apply(ctx, job)
	if err != nil {
		return err
	}
	end.duration = time.Since(start)
	return s.finish(ctx, end)
}

// look compares pictures if panoramas are wanted, and tells the rules what it saw. It returns the number of
// pictures that cannot be read.
func (s Service) look(
	ctx context.Context, options *Options, journals func() *history, assets []*domain.Asset, stacks []domain.Stack,
) (unreadable int, err error) {
	if !options.Rules.FindsSweeps() || s.Scanner == nil {
		return 0, nil
	}
	compared, err := s.Scanner.compare(ctx, *options, domain.Neighbours(assets, options.Rules))
	if err != nil {
		return 0, err
	}
	earlier := journals().sweeps(stacks)
	options.Rules.Shift = func(from, to *domain.Asset) (domain.Shift, bool) {
		shift, ok := compared.results[[2]string{from.ID, to.ID}]
		return shift, ok && !earlier.dissolved(from.ID, to.ID)
	}
	return len(compared.bad), nil
}

// load reads the assets in scope and adds their tags. An asset can appear twice when the library
// changes between two result pages.
func (s Service) load(ctx context.Context, options Options, tags tagsByPath) ([]*domain.Asset, error) {
	root := strings.TrimRight(options.Root, "/") + "/"
	var assets []*domain.Asset
	seen := map[string]bool{}
	for src, err := range s.Assets.Assets(ctx, options.LibraryID) {
		if err != nil {
			return nil, fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
		}
		s.sight.add(src)
		if seen[src.ID] || !strings.HasPrefix(src.Path, options.PathPrefix) {
			continue
		}
		seen[src.ID] = true
		asset := domain.NewAsset(src, options.Root, options.Names)
		if file, inside := strings.CutPrefix(src.Path, root); inside {
			asset.SidecarUnread = tags.sidecarUnread(file)
			if found, ok := tags[file]; ok {
				asset.SetCapture(domain.NewCapture(found, tags.sidecar(file)))
			}
		}
		assets = append(assets, asset)
	}
	return assets, nil
}

// applying is the state of a run that changes the library.
type applying struct {
	stacks  checkedStacks
	albums  ports.AlbumStore
	journal ports.Journal
	report  Reporter
	end     result
	failed  map[string]bool // files of the stacks whose change failed
}

// job holds the changes of a run, and the stacks before it.
type job struct {
	actions  []domain.Action
	restacks []domain.Restack
	albums   []albumPlan
	stacks   []domain.Stack
}

// step is one change, or a few that belong together.
type step struct {
	groups []domain.Action
	stacks []domain.Stack
	work   func(context.Context) error
}

// files yields all files whose stack the step changes.
func (s step) files(yield func(string) bool) {
	for _, action := range s.groups {
		for _, file := range action.Group {
			if !yield(file.ID) {
				return
			}
		}
	}
	for _, stack := range s.stacks {
		for _, file := range stack.Assets {
			if !yield(file) {
				return
			}
		}
	}
}

// apply carries out the changes. A failed action does not stop the rest, but a journal
// that cannot be written does. When the context ends, the change that has begun is completed,
// because a stack may have been deleted and not yet replaced.
func (s Service) apply(ctx context.Context, job job) (end result, err error) {
	journal, err := s.Journals.Create(false)
	if err != nil {
		return result{}, err
	}
	defer func() { err = errors.Join(err, journal.Close()) }()

	existing := make(map[string]domain.Stack, len(job.stacks))
	for _, stack := range job.stacks {
		existing[stack.ID] = stack
	}
	run := &applying{
		stacks: newCheckedStacks(s.Stacks, job.stacks), albums: s.Albums, journal: journal, report: s.Report,
		end: result{ending: endApplied, journal: journal.Name()}, failed: map[string]bool{},
	}
	var steps []step
	for _, action := range job.actions {
		steps = append(steps, step{groups: []domain.Action{action}, work: func(ctx context.Context) error {
			return run.change(ctx, newEntry(action, existing))
		}})
	}
	for _, unit := range job.restacks {
		steps = append(steps, step{groups: unit.Actions, stacks: unit.Stacks, work: func(ctx context.Context) error {
			return run.restack(ctx, unit)
		}})
	}
	for i, step := range steps {
		if ctx.Err() != nil {
			break
		}
		before := run.end.failed
		if err := step.work(context.WithoutCancel(ctx)); errors.Is(err, errJournal) {
			return run.end, err
		}
		if run.end.failed > before {
			for file := range step.files {
				run.failed[file] = true
			}
		}
		if (i+1)%progressStep == 0 {
			s.Report.progress(i+1, len(steps))
		}
	}
	for _, album := range job.albums { // last, because they show the covers
		if err := run.fill(ctx, album); err != nil {
			return run.end, err
		}
	}
	return run.end, nil
}

// change makes one stack or sets a cover.
func (r *applying) change(ctx context.Context, entry ports.Entry) error {
	err := r.step(entry, func(entry *ports.Entry) error { return r.stacks.apply(ctx, entry) })
	if err == nil {
		r.end.done.add(entry.Action)
	}
	return err
}

// step records a change and reports its failure.
func (r *applying) step(entry ports.Entry, work func(*ports.Entry) error) error {
	err := record(r.journal, entry, work)
	if err != nil {
		r.end.failed++
		r.report.failed(entry.Action, entry.Cover, err)
	}
	return err
}

// finish reports the result and turns an early end and failed actions into an error.
func (s Service) finish(ctx context.Context, end result) error {
	s.Report.finished(end)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if end.failed > 0 {
		return ErrFailedActions
	}
	return nil
}

// newEntry describes a change that has not been made. It is complete enough for an undo even if
// the change fails.
func newEntry(action domain.Action, existing map[string]domain.Stack) ports.Entry {
	entry := ports.Entry{Action: string(action.Verb), Cover: action.Cover.Name, Panorama: action.Group.Sweep()}
	if action.Verb == domain.VerbRecover {
		entry.Stack = action.StackIDs[0]
		entry.OldCover, entry.NewCover = existing[entry.Stack].Cover, action.Cover.ID
		return entry
	}
	entry.Assets = action.OrderedIDs()
	for _, id := range action.StackIDs { // only a regroup has existing stacks
		entry.Removed = append(entry.Removed, removed(existing[id]))
	}
	return entry
}

func removed(stack domain.Stack) ports.RemovedStack {
	return ports.RemovedStack{ID: stack.ID, Cover: stack.Cover, Assets: slices.Sorted(slices.Values(stack.Assets))}
}
