// Package app carries out a run: it reads the library, reports the plan, applies it and
// can undo it again.
package app

import (
	"context"
	"errors"
	"fmt"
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
	Root       string  // library folder, as the photo library sees it
	PathPrefix string  // only assets whose path starts with this
	LibraryID  string  // only assets of this library
	Gap        float64 // longest pause between sequence frames, in seconds
	Names      domain.Names
	Show       int // number of stacks to list
	Apply      bool
	FixCovers  bool
}

// Service runs the tool against a photo library.
type Service struct {
	Assets   ports.AssetSource
	Stacks   ports.StackStore
	Journals ports.JournalStore
	Report   Reporter
}

// Run plans the stacks and reports the plan. It changes the library only with Apply.
func (s Service) Run(ctx context.Context, options Options) error {
	start := time.Now()
	s.Report.started(options)
	assets, err := s.load(ctx, options)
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
	grouping := domain.BuildGroups(assets, options.Gap)
	actions := domain.Plan(grouping.Groups, stacks, options.FixCovers)
	s.Report.planned(plan{assets: len(assets), grouping: grouping, actions: actions, show: options.Show})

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
	return s.finish(end)
}

// load reads the assets in scope. An asset can appear twice when the library changes
// between two result pages.
func (s Service) load(ctx context.Context, options Options) ([]*domain.Asset, error) {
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
		assets = append(assets, domain.NewAsset(src, options.Root, options.Names))
	}
	return assets, nil
}

// apply carries out the changes. A failed action does not stop the rest, but a journal
// that cannot be written does.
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
		entry, failure := s.carryOut(ctx, action, existing)
		if failure != nil {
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

// finish reports the result and turns failed actions into an error.
func (s Service) finish(end result) error {
	s.Report.finished(end)
	if end.failed > 0 {
		return ErrFailedActions
	}
	return nil
}

// carryOut makes one change. The entry is complete enough for an undo even if it fails.
func (s Service) carryOut(
	ctx context.Context, action domain.Action, existing map[string]domain.Stack,
) (ports.Entry, error) {
	entry := ports.Entry{Action: string(action.Verb), Cover: action.Cover.Name}
	if action.Verb == domain.VerbRecover {
		entry.Stack = action.StackIDs[0]
		entry.OldCover = existing[entry.Stack].Cover
		return entry, s.Stacks.SetCover(ctx, entry.Stack, action.Cover.ID)
	}
	// Only a regroup has existing stacks. They are recorded before the first is deleted.
	for _, id := range action.StackIDs {
		old := existing[id]
		entry.Removed = append(entry.Removed, ports.RemovedStack{
			Cover: old.Cover, Assets: slices.Sorted(slices.Values(old.Assets)),
		})
	}
	for _, id := range action.StackIDs {
		if err := s.Stacks.DeleteStack(ctx, id); err != nil {
			return entry, err
		}
	}
	id, err := s.Stacks.CreateStack(ctx, action.OrderedIDs())
	if err != nil {
		return entry, err
	}
	entry.Created = id
	return entry, nil
}

// Undo reverses a journalled run, newest change first.
func (s Service) Undo(ctx context.Context, entries []ports.Entry) error {
	start := time.Now()
	stacks, err := s.Stacks.Stacks(ctx)
	if err != nil {
		return fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
	}
	present := make(map[string]bool, len(stacks))
	for _, stack := range stacks {
		present[stack.ID] = true
	}
	end := result{ending: endUndone}
	for _, entry := range slices.Backward(entries) {
		if err := s.reverse(ctx, entry, present, &end.done); err != nil {
			end.failed++
			s.Report.failed(actionUndo, entry.Cover, err)
		}
	}
	end.duration = time.Since(start)
	return s.finish(end)
}

func (s Service) reverse(ctx context.Context, entry ports.Entry, present map[string]bool, done *tally) error {
	if present[entry.Created] {
		if err := s.Stacks.DeleteStack(ctx, entry.Created); err != nil {
			return err
		}
		done.add("stack removed")
	}
	for _, old := range entry.Removed {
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
	if entry.Action == string(domain.VerbRecover) && entry.Error == "" && present[entry.Stack] {
		if err := s.Stacks.SetCover(ctx, entry.Stack, entry.OldCover); err != nil {
			return err
		}
		done.add("cover restored")
	}
	return nil
}
