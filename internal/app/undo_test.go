package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// server is a library that really changes its stacks. Like Immich, it joins a new stack with those that
// hold its files. It can end the program or lose an answer at a numbered change.
type server struct {
	*library
	changes int
	made    int  // number of stacks ever created, so that no ID is used twice
	dieAt   int  // the program ends at this change, counted from 1
	after   bool // it ends, or the answer is lost, after the change instead of before it
	lose    bool // only the answer is lost
}

type crash struct{}

func (s *server) step(change func()) error {
	s.changes++
	if s.changes != s.dieAt {
		change()
		return nil
	}
	if s.after {
		change()
	}
	if s.lose {
		return errBoom
	}
	panic(crash{})
}

func (s *server) CreateStack(_ context.Context, ids []string) (string, error) {
	s.made++
	id := fmt.Sprint("made", s.made)
	err := s.step(func() {
		files := slices.Clone(ids)
		s.stacks = slices.DeleteFunc(slices.Clone(s.stacks), func(old domain.Stack) bool {
			if !slices.ContainsFunc(old.Assets, func(file string) bool { return slices.Contains(ids, file) }) {
				return false
			}
			for _, file := range old.Assets {
				if !slices.Contains(files, file) {
					files = append(files, file)
				}
			}
			return true
		})
		s.stacks = append(s.stacks, domain.Stack{ID: id, Cover: ids[0], Assets: files})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *server) DeleteStack(_ context.Context, id string) error {
	return s.step(func() {
		s.stacks = slices.DeleteFunc(slices.Clone(s.stacks), func(old domain.Stack) bool { return old.ID == id })
	})
}

func (s *server) SetCover(_ context.Context, id, cover string) error {
	return s.step(func() {
		s.stacks = slices.Clone(s.stacks)
		for i := range s.stacks {
			if s.stacks[i].ID == id {
				s.stacks[i].Cover = cover
			}
		}
	})
}

// state describes the stacks without their IDs.
func (s *server) state() string {
	list := map[string]bool{}
	for _, stack := range s.stacks {
		list[stack.Cover+": "+strings.Join(slices.Sorted(slices.Values(stack.Assets)), " ")] = true
	}
	return strings.Join(slices.Sorted(maps.Keys(list)), "\n")
}

// split is the sample, with a regroup that replaces two stacks.
func split() *library {
	lib := sample()
	lib.sources = append(lib.sources, source(shotB+"-HDR.dng"))
	lib.stacks = append(lib.stacks, domain.Stack{
		ID: "b2", Cover: shotB + "-DxO.dng", Assets: []string{shotB + "-DxO.dng", shotB + "-HDR.dng"},
	})
	return lib
}

// attempt does the work and reports whether the program came to its end.
func attempt(work func()) (finished bool) {
	defer func() {
		if problem := recover(); problem != nil && problem != any(crash{}) {
			panic(problem)
		}
	}()
	work()
	return true
}

var allChanges = Options{Root: "/mnt/photos", Rules: domain.Rules{Gap: 2}, Apply: true, FixCovers: true}

func serviceOf(s *server, journal *memory) Service {
	return Service{Assets: s, Stacks: s, Journals: journal, Report: NewTextReporter(io.Discard, io.Discard)}
}

// However a run ends, its undo brings back the first state. So does an undo that ended itself and is
// repeated, and a second undo changes nothing.
func TestUndoAfterEveryKindOfEnd(t *testing.T) {
	t.Parallel()
	const changes = 5 // a create, two deletes and a create for the regroup, and a cover
	for dieAt := range changes + 1 {
		for _, how := range []struct{ after, lose bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
			for undoDiesAt := range changes + 2 {
				name := fmt.Sprintf("run %d %+v, undo %d", dieAt, how, undoDiesAt)
				lib := &server{library: split(), dieAt: dieAt, after: how.after, lose: how.lose}
				first, journal := lib.state(), &memory{}
				finished := attempt(func() { _ = serviceOf(lib, journal).Run(t.Context(), allChanges) })
				if wantEnd := dieAt == 0 || how.lose; finished != wantEnd {
					t.Fatalf("%s: finished = %t after %d changes", name, finished, lib.changes)
				}
				if dieAt == 0 && lib.changes != changes {
					t.Fatalf("the run makes %d changes, want %d", lib.changes, changes)
				}
				lib.changes, lib.dieAt, lib.lose = 0, undoDiesAt, false
				attempt(func() { _ = serviceOf(lib, &memory{}).Undo(t.Context(), journal.entries) })
				lib.changes, lib.dieAt = 0, 0
				if err := serviceOf(lib, &memory{}).Undo(t.Context(), journal.entries); err != nil || lib.state() != first {
					t.Errorf("%s: %v, stacks:\n%s\nwant:\n%s", name, err, lib.state(), first)
				}
				lib.changes = 0
				if err := serviceOf(lib, &memory{}).Undo(t.Context(), journal.entries); err != nil || lib.changes != 0 {
					t.Errorf("%s: repeated undo: %v, %d changes", name, err, lib.changes)
				}
			}
		}
	}
}

// The owner used files of a removed stack before the undo.
func TestUndoLeavesStacksOfTheOwnerAlone(t *testing.T) {
	t.Parallel()
	lib := &server{library: split(), dieAt: 3} // the first old stack is gone
	journal := &memory{}
	attempt(func() { _ = serviceOf(lib, journal).Run(t.Context(), allChanges) })
	own := domain.Stack{ID: "own", Cover: "x", Assets: []string{"x", shotB + ".rw2"}}
	lib.stacks = append(slices.Clone(lib.stacks), own)
	lib.dieAt = 0
	var errOut strings.Builder
	service := serviceOf(lib, journal)
	service.Report = NewTextReporter(io.Discard, &errOut)
	if err := service.Undo(t.Context(), journal.entries); !errors.Is(err, ErrFailedActions) {
		t.Errorf("err = %v, want %v", err, ErrFailedActions)
	}
	if !strings.Contains(errOut.String(), "files are in another one") {
		t.Errorf("error output = %s", &errOut)
	}
	state := lib.state()
	for _, want := range []string{
		"x: 20210906-120500-P1000050.rw2 x", // the stack of the owner
		shotB + "-DxO.dng: ",                // the other old stack
	} {
		if !strings.Contains(state, want) {
			t.Errorf("stacks:\n%s\nlack %q", state, want)
		}
	}
	if strings.Contains(state, shotA) {
		t.Errorf("the change before was not undone:\n%s", state)
	}
}

// Journals of earlier versions have no IDs and files of the stacks, and no lines before a change.
func TestUndoOfAnOlderJournal(t *testing.T) {
	t.Parallel()
	entries := []ports.Entry{
		{Action: "create", Created: "new1"},
		{Action: "create", Created: "gone"},
		{Action: "create", Error: "boom"},
		{Action: "recover", Stack: "c", OldCover: "old"},
		{Action: "regroup", Removed: []ports.RemovedStack{{Cover: "b", Assets: []string{"a", "b"}}}, Error: "boom"},
	}
	lib := &library{stacks: []domain.Stack{{ID: "new1"}, {ID: "c", Cover: "new"}}}
	var out strings.Builder
	service := Service{Stacks: lib, Report: NewTextReporter(&out, io.Discard)}
	if err := service.Undo(t.Context(), entries); err != nil {
		t.Fatal(err)
	}
	if want := []string{"create b a", "cover c old", "delete new1"}; !slices.Equal(lib.calls, want) {
		t.Errorf("calls = %q, want %q", lib.calls, want)
	}
	if want := "undo: stack restored: 1, cover restored: 1, stack removed: 1; 0 failed\n"; out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}

	lib = &library{stacks: []domain.Stack{{ID: "new1"}}, failOn: 1}
	service.Stacks = lib
	if err := service.Undo(t.Context(), entries); !errors.Is(err, ErrFailedActions) || len(lib.calls) != 2 {
		t.Errorf("err = %v, calls = %q; want the undo to continue after a failure", err, lib.calls)
	}
}
