package app

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// Reasons why a change is not undone.
var (
	errReplaced = errors.New("the stack was replaced, and its files are in another one now; undo later runs first")
	errAltered  = errors.New("the files or the cover of the stack were changed since, so it is left alone")
	errMaybeOld = errors.New("the stack is gone, and an older journal does not say whether a later run replaced it")
	errNoPhotos = errors.New("none of the photos in the journal exists for this API key")
	errUnsure   = errors.New("the outcome of the change is unknown, and the files are in a stack that may not be from this run")
	errInUse    = errors.New("a stack cannot be restored, because some of its files are in another one now")
	errOwnCover = errors.New("the cover was changed again, so it is left alone")
)

// history is what the journals know about stacks. An undo creates a stack again under a new ID, so
// older journals need it to find their stacks.
type history struct {
	successor   map[string]string // new ID of a stack that an undo created again
	undone      map[string]string // stacks that an undo removed if they are gone, with their files
	predecessor map[string]string // the other way round
	created     map[string]bool   // stacks that a run or an undo created
	replaced    map[string]bool   // stacks that a run removed
	nameless    bool              // a run removed stacks, but its older journal has no IDs
	damaged     bool              // a journal cannot be read
	unsure      map[string]bool   // removed stacks that may have been created again, but nobody noted the new ID
}

// outcomes yields the entries that count, newest first. A line that announces a change does only if no
// other one follows, because the program ended.
func outcomes(entries []ports.Entry) iter.Seq[ports.Entry] {
	return func(yield func(ports.Entry) bool) {
		for i, entry := range slices.Backward(entries) {
			if (!entry.Begun || i == len(entries)-1) && !yield(entry) {
				return
			}
		}
	}
}

func (h *history) add(entry ports.Entry) {
	if entry.Created != "" {
		h.created[entry.Created] = true
		if entry.Replaces != "" {
			h.successor[entry.Replaces] = entry.Created
			h.predecessor[entry.Created] = entry.Replaces
		}
	}
	if entry.Replaces != "" {
		h.unsure[entry.Replaces] = entry.Begun || entry.Unknown
	}
	for _, old := range entry.Removed {
		if entry.Action == ports.ActionUndo { // also if it did not end properly
			h.undone[old.ID] = fileKey(old.Assets)
			continue
		}
		h.replaced[old.ID] = true
		h.nameless = h.nameless || old.ID == ""
	}
}

// current returns the ID that a stack has now.
func (h *history) current(id string) string { return follow(h.successor, id) }

// origin returns the ID that a stack had before undos created it again.
func (h *history) origin(id string) string { return follow(h.predecessor, id) }

func follow(links map[string]string, id string) string {
	for range len(links) { // a damaged journal must not lead into a circle
		next, ok := links[id]
		if !ok {
			break
		}
		id = next
	}
	return id
}

// undo is the state of one undo.
type undo struct {
	checkedStacks

	history *history
	photos  *photoCount
	done    *tally
	record  func(entry ports.Entry, work func(*ports.Entry) error) error
}

// photoCount tells whether the journal belongs to this library.
type photoCount struct{ found, missing int }

// Stack counts a stack as a photo that was found.
func (u undo) Stack(ctx context.Context, id string) (domain.Stack, error) {
	stack, err := u.checkedStacks.Stack(ctx, id)
	if err == nil {
		u.photos.found++
	}
	return stack, err
}

// StackOf counts the photos. One that no longer exists is in no stack.
func (u undo) StackOf(ctx context.Context, file string) (string, error) {
	id, err := u.checkedStacks.StackOf(ctx, file)
	if errors.Is(err, ports.ErrNoAsset) {
		u.photos.missing++
		return "", nil
	}
	if err == nil {
		u.photos.found++
	}
	return id, err
}

// Undo reverses a journalled run, newest change first. It changes a stack only if it is as the run left
// it, and reports every other one. It writes a journal too, so it can be repeated and undone.
func (s Service) Undo(ctx context.Context, entries []ports.Entry) (err error) {
	start := time.Now()
	end := result{ending: endUndone}
	stacks, err := s.Stacks.Stacks(ctx)
	if err != nil {
		return fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
	}
	u := undo{
		checkedStacks: newCheckedStacks(s.Stacks, stacks),
		photos:        &photoCount{},
		history: &history{
			successor: map[string]string{}, predecessor: map[string]string{}, undone: map[string]string{},
			created: map[string]bool{}, unsure: map[string]bool{}, replaced: map[string]bool{},
		},
		done: &end.done,
	}
	for earlier, err := range s.Journals.Journals() {
		if err != nil {
			s.Report.failed(ports.ActionUndo, "another run", err)
			u.history.damaged = true // some stacks may be left alone
		}
		for entry := range outcomes(earlier) {
			u.history.add(entry)
		}
	}
	var journal ports.Journal
	defer func() {
		if journal != nil {
			err = errors.Join(err, journal.Close())
		}
	}()
	u.record = func(entry ports.Entry, work func(*ports.Entry) error) error {
		if journal == nil { // only if there is something to undo
			var err error
			if journal, err = s.Journals.Create(true); err != nil {
				return errors.Join(errJournal, err)
			}
			end.journal = journal.Name()
		}
		entry.Action = ports.ActionUndo
		return record(journal, entry, func(entry *ports.Entry) error {
			err := work(entry)
			if err == nil {
				u.history.add(*entry)
			}
			return err
		})
	}
	for entry := range outcomes(entries) {
		if ctx.Err() != nil {
			break
		}
		if err := u.reverse(context.WithoutCancel(ctx), entry); err != nil {
			end.failed++
			s.Report.failed(ports.ActionUndo, entry.Cover, err)
			if errors.Is(err, errJournal) {
				break
			}
		}
	}
	if u.photos.found == 0 && u.photos.missing > 0 {
		end.failed++
		s.Report.failed(ports.ActionUndo, "the run", errNoPhotos)
	}
	end.duration = time.Since(start)
	return s.finish(ctx, end)
}

func (u undo) reverse(ctx context.Context, entry ports.Entry) error {
	if entry.Stack != "" {
		return u.restoreCover(ctx, entry)
	}
	err := u.removeCreated(ctx, entry)
	if err != nil && !errors.Is(err, errReplaced) {
		return err // its files cannot go back into their old stacks
	}
	failures := []error{err}
	for _, old := range entry.Removed {
		err := u.restore(ctx, entry.Cover, old)
		if errors.Is(err, errJournal) {
			return err
		}
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// removeCreated deletes the stack that a change created.
func (u undo) removeCreated(ctx context.Context, entry ports.Entry) error {
	id := u.history.current(entry.Created)
	if id == "" {
		if !entry.Begun && !entry.Unknown {
			return nil // the change was not made
		}
		var err error
		if id, err = u.find(ctx, entry); id == "" || err != nil {
			return err
		}
	}
	stack, err := u.Stack(ctx, id)
	switch {
	case errors.Is(err, ports.ErrNoStack):
		if _, undone := u.history.undone[id]; undone {
			return nil
		}
		if other, err := u.anyStack(ctx, entry.Assets); other != "" || err != nil {
			return errors.Join(err, errReplaced)
		}
		switch {
		case len(entry.Assets) > 0:
			return nil
		case u.history.replaced[id]:
			return errReplaced
		case u.history.nameless:
			return errMaybeOld
		}
		return nil
	case err != nil:
		return err
	case len(entry.Assets) > 0 && !isSame(stack, ports.RemovedStack{Cover: entry.Assets[0], Assets: entry.Assets}):
		return errAltered
	}
	old := ports.RemovedStack{ID: id, Cover: stack.Cover, Assets: stack.Assets}
	err = u.record(ports.Entry{Cover: entry.Cover, Removed: []ports.RemovedStack{old}}, func(done *ports.Entry) error {
		done.Removed = nil // until it is
		return u.remove(ctx, old, done)
	})
	if err == nil {
		u.done.add("stack removed")
	}
	return err
}

// find looks for the stack of a change whose outcome is unknown. Only one with the same files and cover
// can be it, if no other change created it.
func (u undo) find(ctx context.Context, entry ports.Entry) (string, error) {
	for _, file := range entry.Assets {
		id, err := u.StackOf(ctx, file)
		if err != nil {
			return "", err
		}
		if id == "" {
			continue
		}
		stack, err := u.Stack(ctx, id)
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(entry.Removed, func(old ports.RemovedStack) bool {
			return u.history.current(old.ID) == id || isSame(stack, old)
		}) {
			continue // still in the old stack, or in it again
		}
		if u.history.damaged || u.history.created[u.history.origin(id)] || !isSame(stack, ports.RemovedStack{Cover: entry.Assets[0], Assets: entry.Assets}) {
			return "", errUnsure
		}
		for before, files := range u.history.undone {
			if before != u.history.origin(id) && files == fileKey(entry.Assets) && !u.history.created[before] {
				return "", errUnsure // an undo has found and removed it, so somebody else made this one
			}
		}
		return id, nil
	}
	return "", nil
}

func (u undo) anyStack(ctx context.Context, files []string) (string, error) {
	for _, file := range files {
		if id, err := u.StackOf(ctx, file); id != "" || err != nil {
			return id, err
		}
	}
	return "", nil
}

// restore creates a removed stack again. Immich would take its files out of other stacks, so it is
// not created if there are any.
func (u undo) restore(ctx context.Context, cover string, old ports.RemovedStack) error {
	id := u.history.current(old.ID)
	if id != "" {
		_, err := u.Stack(ctx, id)
		if err == nil {
			return nil // it was not removed, or is restored
		}
		if !errors.Is(err, ports.ErrNoStack) {
			return err
		}
		if _, undone := u.history.undone[id]; id != old.ID && !undone {
			return nil // it was restored, and somebody removed it since
		}
	}
	files := append([]string{old.Cover}, slices.DeleteFunc(slices.Clone(old.Assets), func(id string) bool { return id == old.Cover })...)
	other, err := u.anyStack(ctx, files)
	if err != nil {
		return err
	}
	again := ports.Entry{Cover: cover, Assets: files, Replaces: id}
	if other != "" {
		stack, err := u.Stack(ctx, other)
		switch {
		case err != nil:
			return err
		case !isSame(stack, old):
			return errInUse
		case !u.history.unsure[id]:
			return nil
		}
		// An undo that did not end properly made it. Older journals need the new ID.
		return u.record(again, func(done *ports.Entry) error { done.Created = other; return nil })
	}
	err = u.record(again, func(done *ports.Entry) error {
		return u.create(ctx, done)
	})
	if err == nil {
		u.done.add("stack restored")
	}
	return err
}

func (u undo) restoreCover(ctx context.Context, entry ports.Entry) error {
	if entry.Error != "" && !entry.Unknown {
		return nil // the change was not made
	}
	id := u.history.current(entry.Stack)
	stack, err := u.Stack(ctx, id)
	switch {
	case errors.Is(err, ports.ErrNoStack):
		if other, err := u.StackOf(ctx, entry.OldCover); other != "" || err != nil {
			return errors.Join(err, errReplaced)
		}
		return nil
	case err != nil:
		return err
	case stack.Cover == entry.OldCover:
		return nil
	case entry.NewCover != "" && stack.Cover != entry.NewCover:
		return errOwnCover
	}
	change := ports.Entry{Cover: entry.Cover, Stack: id, OldCover: stack.Cover, NewCover: entry.OldCover}
	err = u.record(change, func(done *ports.Entry) error { return u.setCover(ctx, done) })
	if err == nil {
		u.done.add("cover restored")
	}
	return err
}
