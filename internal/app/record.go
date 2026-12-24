package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// errJournal means that a journal cannot be written. No change may follow it.
var errJournal = errors.New("the journal cannot be written")

// errChanged means that somebody changed the stacks of the library while the program worked.
var errChanged = errors.New("its stacks were changed in the meantime")

// errGone means that a photo of the plan was deleted.
var errGone = errors.New("one of its photos no longer exists")

// record makes one change between two lines of the journal. The first one is on the disk before the
// change. The work adds to the entry what it did.
func record(journal ports.Journal, entry ports.Entry, work func(*ports.Entry) error) error {
	begun := entry
	begun.Begun = true
	if err := journal.Write(begun); err != nil {
		return fmt.Errorf("%w: %w", errJournal, err)
	}
	failure := work(&entry)
	if failure != nil {
		entry.Error = failure.Error()
	}
	if err := journal.Write(entry); err != nil {
		return errors.Join(failure, fmt.Errorf("%w: %w", errJournal, err))
	}
	return failure
}

// checkedStacks makes changes and checks the state before each of them, because it may have changed since
// the plan was made. Immich takes a file out of its old stack without a word if a new one gets it.
type checkedStacks struct {
	ports.StackStore

	listed map[string]string // stack of each file at the start, and of the files stacked since
}

func newCheckedStacks(store ports.StackStore, stacks []domain.Stack) checkedStacks {
	s := checkedStacks{StackStore: store, listed: map[string]string{}}
	for _, stack := range stacks {
		s.note(stack.ID, stack.Assets)
	}
	return s
}

func (s checkedStacks) note(id string, files []string) {
	for _, file := range files {
		s.listed[file] = id
	}
}

// StackOf implements ports.StackStore. If Immich knows no stack, because the files are archived, the
// list may.
func (s checkedStacks) StackOf(ctx context.Context, file string) (string, error) {
	id, err := s.StackStore.StackOf(ctx, file)
	if id != "" || err != nil || s.listed[file] == "" {
		return id, err
	}
	stack, err := s.Stack(ctx, s.listed[file])
	switch {
	case errors.Is(err, ports.ErrNoStack):
		return "", nil
	case err != nil:
		return "", err
	case !slices.Contains(stack.Assets, file):
		return "", nil
	}
	return stack.ID, nil
}

// apply makes a change of the plan.
func (s checkedStacks) apply(ctx context.Context, entry *ports.Entry) error {
	if entry.Stack != "" {
		stack, err := s.Stack(ctx, entry.Stack)
		if err != nil {
			return err
		}
		if stack.Cover != entry.OldCover {
			return errChanged
		}
		return s.setCover(ctx, entry)
	}
	planned := entry.Removed
	entry.Removed = nil // until they are
	if err := s.unchanged(ctx, planned, entry.Assets); err != nil {
		return err
	}
	for _, old := range planned {
		if err := s.remove(ctx, old, entry); err != nil {
			return err
		}
	}
	return s.create(ctx, entry)
}

// unchanged checks that the old stacks are as planned and that no other stack holds the files.
func (s checkedStacks) unchanged(ctx context.Context, planned []ports.RemovedStack, files []string) error {
	for _, old := range planned {
		stack, err := s.Stack(ctx, old.ID)
		if err != nil {
			return err
		}
		if !isSame(stack, old) {
			return errChanged
		}
	}
	for _, file := range files {
		id, err := s.StackOf(ctx, file)
		if errors.Is(err, ports.ErrNoAsset) {
			return errGone
		}
		if err != nil {
			return err
		}
		if id != "" && !slices.ContainsFunc(planned, func(old ports.RemovedStack) bool { return old.ID == id }) {
			return errChanged
		}
	}
	return nil
}

func isSame(stack domain.Stack, old ports.RemovedStack) bool {
	return stack.Cover == old.Cover && sameFiles(stack.Assets, old.Assets)
}

func sameFiles(a, b []string) bool { return fileKey(a) == fileKey(b) }

// fileKey is equal for the same files in any order.
func fileKey(files []string) string { return strings.Join(slices.Sorted(slices.Values(files)), " ") }

// These add a change to the entry if it was made, or may have been: an answer can be lost.

func (s checkedStacks) remove(ctx context.Context, old ports.RemovedStack, entry *ports.Entry) error {
	err := s.DeleteStack(ctx, old.ID)
	if !errors.Is(err, ports.ErrRefused) {
		entry.Removed = append(entry.Removed, old)
	}
	return err
}

func (s checkedStacks) create(ctx context.Context, entry *ports.Entry) (err error) {
	entry.Created, err = s.CreateStack(ctx, entry.Assets)
	entry.Unknown = err != nil && !errors.Is(err, ports.ErrRefused)
	if err == nil {
		s.note(entry.Created, entry.Assets)
	}
	return err
}

func (s checkedStacks) setCover(ctx context.Context, entry *ports.Entry) error {
	err := s.SetCover(ctx, entry.Stack, entry.NewCover)
	entry.Unknown = err != nil && !errors.Is(err, ports.ErrRefused)
	return err
}
