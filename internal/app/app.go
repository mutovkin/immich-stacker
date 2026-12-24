// Package app carries out a run: it reads the library, reports the plan, applies it and
// can undo it again.
package app

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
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

// actionUndo names a failed undo in reports.
const actionUndo = "undo"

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
}

// Service runs the tool against a photo library.
type Service struct {
	Assets   ports.AssetSource
	Stacks   ports.StackStore
	Journals ports.JournalStore
	Report   Reporter
	Scanner  *Scanner // reads the tags of the files, nil without a database
}

// tagsByPath are the tags of the files by their path inside the photo folder.
type tagsByPath map[string]map[string]jsontext.Value

// sidecar returns the tags of the XMP file that belongs to a photo, or nil. Lightroom replaces the
// extension of the photo, and other programs add one.
func (t tagsByPath) sidecar(photo string) map[string]jsontext.Value {
	for _, name := range []string{strings.TrimSuffix(photo, path.Ext(photo)), photo} {
		for _, extension := range []string{".xmp", ".XMP"} {
			if tags, ok := t[name+extension]; ok {
				return tags
			}
		}
	}
	return nil
}

// Run plans the stacks and reports the plan. It changes the library only with Apply. With a
// Scanner it reads new and changed files first. It returns ErrFailedFiles after its work if some
// could not be read.
func (s Service) Run(ctx context.Context, options Options) error {
	start := time.Now()
	s.Report.started(options)
	if s.Scanner == nil {
		return s.run(ctx, options, nil, start)
	}
	unread, err := s.Scanner.scan(ctx, options.Scan)
	if err != nil {
		return err
	}
	tags, err := s.Scanner.Store.Tags(ctx, options.Scan.Prefix, domain.CaptureTags())
	if err != nil {
		return err
	}
	for _, file := range unread {
		delete(tags, file) // from before the file changed
	}
	if err := s.run(ctx, options, tags, start); err != nil {
		return err
	}
	if len(unread) > 0 {
		return ErrFailedFiles
	}
	return nil
}

func (s Service) run(ctx context.Context, options Options, tags tagsByPath, start time.Time) error {
	assets, err := s.load(ctx, options, tags)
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
	grouping := domain.BuildGroups(assets, options.Rules)
	actions := domain.Plan(grouping.Groups, stacks, options.Covers, options.FixCovers)
	s.Report.planned(plan{
		assets: len(assets), grouping: grouping, actions: actions, show: options.Show, tagged: options.Rules.CameraTags,
	})

	if !options.Apply {
		s.Report.finished(result{ending: endDryRun, duration: time.Since(start)})
		return nil
	}
	changes := slices.DeleteFunc(actions, func(a domain.Action) bool { return !a.Verb.Changes() })
	if len(changes) == 0 {
		s.Report.finished(result{ending: endNothingToDo, duration: time.Since(start)})
		return nil
	}
	end, err := s.apply(ctx, changes, stacks)
	if err != nil {
		return err
	}
	end.duration = time.Since(start)
	return s.finish(ctx, end)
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
		if seen[src.ID] || !strings.HasPrefix(src.Path, options.PathPrefix) {
			continue
		}
		seen[src.ID] = true
		asset := domain.NewAsset(src, options.Root, options.Names)
		if file, inside := strings.CutPrefix(src.Path, root); inside {
			if found, ok := tags[file]; ok {
				asset.SetCapture(domain.NewCapture(found, tags.sidecar(file)))
			}
		}
		assets = append(assets, asset)
	}
	return assets, nil
}

// apply carries out the changes. A failed action does not stop the rest, but a journal
// that cannot be written does. When the context ends, the change that has begun is completed,
// because a stack may have been deleted and not yet replaced.
func (s Service) apply(ctx context.Context, changes []domain.Action, stacks []domain.Stack) (end result, err error) {
	journal, err := s.Journals.Create()
	if err != nil {
		return result{}, err
	}
	defer func() { err = errors.Join(err, journal.Close()) }()

	existing := make(map[string]domain.Stack, len(stacks))
	for _, stack := range stacks {
		existing[stack.ID] = stack
	}
	end = result{ending: endApplied, journal: journal.Name()}
	for i, action := range changes {
		if ctx.Err() != nil {
			break
		}
		entry := newEntry(action, existing)
		if len(entry.Removed) > 0 {
			begun := entry
			begun.Begun = true
			if err := journal.Write(begun); err != nil {
				return end, err
			}
		}
		if failure := s.carryOut(context.WithoutCancel(ctx), action, &entry); failure != nil {
			end.failed++
			entry.Error = failure.Error()
			s.Report.failed(string(action.Verb), action.Cover.Name, failure)
		} else {
			end.done.add(string(action.Verb))
		}
		if err := journal.Write(entry); err != nil {
			return end, err
		}
		if (i+1)%progressStep == 0 {
			s.Report.progress(i+1, len(changes))
		}
	}
	return end, nil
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
	entry := ports.Entry{Action: string(action.Verb), Cover: action.Cover.Name}
	if action.Verb == domain.VerbRecover {
		entry.Stack = action.StackIDs[0]
		entry.OldCover = existing[entry.Stack].Cover
		return entry
	}
	for _, id := range action.StackIDs { // only a regroup has existing stacks
		old := existing[id]
		entry.Removed = append(entry.Removed, ports.RemovedStack{
			ID: id, Cover: old.Cover, Assets: slices.Sorted(slices.Values(old.Assets)),
		})
	}
	return entry
}

// carryOut makes one change and adds the new stack to the entry.
func (s Service) carryOut(ctx context.Context, action domain.Action, entry *ports.Entry) error {
	if action.Verb == domain.VerbRecover {
		return s.Stacks.SetCover(ctx, entry.Stack, action.Cover.ID)
	}
	for _, old := range entry.Removed {
		if err := s.Stacks.DeleteStack(ctx, old.ID); err != nil {
			return err
		}
	}
	id, err := s.Stacks.CreateStack(ctx, action.OrderedIDs())
	if err != nil {
		return err
	}
	entry.Created = id
	return nil
}

// Undo reverses a journalled run, newest change first.
func (s Service) Undo(ctx context.Context, entries []ports.Entry) error {
	start := time.Now()
	stacks, err := s.Stacks.Stacks(ctx)
	if err != nil {
		return fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
	}
	present := make(map[string]domain.Stack, len(stacks))
	for _, stack := range stacks {
		present[stack.ID] = stack
	}
	end := result{ending: endUndone}
	for i, entry := range slices.Backward(entries) {
		if ctx.Err() != nil {
			break
		}
		if entry.Begun {
			if i < len(entries)-1 {
				continue
			}
			entry.Created = replacement(entry.Removed, stacks)
		}
		if err := s.reverse(context.WithoutCancel(ctx), entry, present, &end.done); err != nil {
			end.failed++
			s.Report.failed(actionUndo, entry.Cover, err)
		}
	}
	end.duration = time.Since(start)
	return s.finish(ctx, end)
}

// replacement returns the stack that a change made in place of others, if the program was ended
// before it wrote down the ID.
func replacement(removed []ports.RemovedStack, stacks []domain.Stack) string {
	for _, stack := range stacks {
		if !slices.ContainsFunc(removed, func(old ports.RemovedStack) bool { return old.ID == stack.ID }) &&
			slices.ContainsFunc(removed, func(old ports.RemovedStack) bool { return slices.Contains(stack.Assets, old.Cover) }) {
			return stack.ID
		}
	}
	return ""
}

func (s Service) reverse(ctx context.Context, entry ports.Entry, present map[string]domain.Stack, done *tally) error {
	if _, exists := present[entry.Created]; exists {
		if err := s.Stacks.DeleteStack(ctx, entry.Created); err != nil {
			return err
		}
		done.add("stack removed")
	}
	for _, old := range entry.Removed {
		if _, exists := present[old.ID]; exists {
			continue // the change failed before it was deleted
		}
		ids := []string{old.Cover}
		for _, id := range old.Assets {
			if id != old.Cover {
				ids = append(ids, id)
			}
		}
		if _, err := s.Stacks.CreateStack(ctx, ids); err != nil {
			return err
		}
		done.add("stack restored")
	}
	if _, exists := present[entry.Stack]; exists && entry.Action == string(domain.VerbRecover) && entry.Error == "" {
		if err := s.Stacks.SetCover(ctx, entry.Stack, entry.OldCover); err != nil {
			return err
		}
		done.add("cover restored")
	}
	return nil
}
