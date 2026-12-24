package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

var errFilesInUse = errors.New("a stack cannot be restored, because some of its files are in another one now")

// undo is the state of one undo.
type undo struct {
	stacks  ports.StackStore
	present map[string]domain.Stack // the stacks in the library, kept up to date
	done    *tally
}

// Undo reverses a journalled run, newest change first. It can be repeated: what has been reversed
// already is skipped.
func (s Service) Undo(ctx context.Context, entries []ports.Entry) error {
	start := time.Now()
	stacks, err := s.Stacks.Stacks(ctx)
	if err != nil {
		return fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
	}
	end := result{ending: endUndone}
	u := undo{stacks: s.Stacks, present: make(map[string]domain.Stack, len(stacks)), done: &end.done}
	for _, stack := range stacks {
		u.present[stack.ID] = stack
	}
	for i, entry := range slices.Backward(entries) {
		if ctx.Err() != nil {
			break
		}
		if entry.Begun && i < len(entries)-1 {
			continue // the next line has the outcome
		}
		if err := u.reverse(context.WithoutCancel(ctx), entry); err != nil {
			end.failed++
			s.Report.failed(actionUndo, entry.Cover, err)
		}
	}
	end.duration = time.Since(start)
	return s.finish(ctx, end)
}

func (u undo) reverse(ctx context.Context, entry ports.Entry) error {
	if entry.Action == string(domain.VerbRecover) {
		return u.restoreCover(ctx, entry)
	}
	created := entry.Created
	if created == "" { // the program ended, or the answer was lost, so the stack may exist
		created = u.find(entry.Assets, entry.Removed)
	}
	if _, exists := u.present[created]; exists {
		if err := u.stacks.DeleteStack(ctx, created); err != nil {
			return err
		}
		delete(u.present, created)
		u.done.add("stack removed")
	}
	var failures []error
	for _, old := range entry.Removed {
		failures = append(failures, u.restore(ctx, old))
	}
	return errors.Join(failures...)
}

// restore creates a removed stack again. The library would join it with other stacks that hold its
// files, so it is not created if there are any.
func (u undo) restore(ctx context.Context, old ports.RemovedStack) error {
	if _, exists := u.present[old.ID]; exists || u.find(old.Assets, nil) != "" {
		return nil
	}
	for _, stack := range u.present {
		if slices.ContainsFunc(old.Assets, func(id string) bool { return slices.Contains(stack.Assets, id) }) {
			return errFilesInUse
		}
	}
	files := append([]string{old.Cover}, slices.DeleteFunc(slices.Clone(old.Assets), func(id string) bool { return id == old.Cover })...)
	id, err := u.stacks.CreateStack(ctx, files)
	if err != nil {
		return err
	}
	u.present[id] = domain.Stack{ID: id, Cover: old.Cover, Assets: files}
	u.done.add("stack restored")
	return nil
}

// restoreCover also looks at a change that failed, because it may only be the answer that was lost.
func (u undo) restoreCover(ctx context.Context, entry ports.Entry) error {
	stack, exists := u.present[entry.Stack]
	if !exists || stack.Cover == entry.OldCover {
		return nil
	}
	if err := u.stacks.SetCover(ctx, entry.Stack, entry.OldCover); err != nil {
		return err
	}
	stack.Cover = entry.OldCover
	u.present[entry.Stack] = stack
	u.done.add("cover restored")
	return nil
}

// find returns the ID of the stack with exactly these files that is not one of the others, or an
// empty text.
func (u undo) find(files []string, others []ports.RemovedStack) string {
	if len(files) == 0 {
		return ""
	}
	wanted := slices.Sorted(slices.Values(files))
	for id, stack := range u.present {
		if slices.Equal(slices.Sorted(slices.Values(stack.Assets)), wanted) &&
			!slices.ContainsFunc(others, func(old ports.RemovedStack) bool { return old.ID == id }) {
			return id
		}
	}
	return ""
}
