package app

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// joinedShots is a library with one bracket of three frames, one second apart.
func joinedShots() *library {
	const one, two = "20210906-120000-P1000001", "20210906-120001-P1000002"
	lib := &library{}
	for i, name := range []string{one + ".rw2", one + "-DxO.dng", two + ".rw2", two + "-DxO.dng", "20210906-120002-P1000003.rw2"} {
		src := source(name)
		src.ExposureTime = []string{"1/100", "1/100", "1/200", "1/200", "1/50"}[i]
		src.DateTimeOriginal = fmt.Sprintf("2021-09-06T12:00:0%d.000Z", i/2)
		lib.sources = append(lib.sources, src)
	}
	return lib
}

const (
	splitTwo = "20210906-120000-P1000001-DxO.dng: 20210906-120000-P1000001-DxO.dng 20210906-120000-P1000001.rw2\n" +
		"20210906-120001-P1000002-DxO.dng: 20210906-120001-P1000002-DxO.dng 20210906-120001-P1000002.rw2"
)

// narrow are rules that no longer join what allChanges joins.
func narrow(restack Restack) Options {
	options := allChanges
	options.Rules.Gap, options.FixCovers, options.Restack = 0.5, false, restack
	return options
}

// joinedLibrary returns a library after a run that joined all files, with the journal of the run.
func joinedLibrary(t *testing.T) (*server, *shelf) {
	t.Helper()
	lib, journals := &server{library: joinedShots()}, &shelf{}
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	if len(lib.stacks) != 1 || len(lib.stacks[0].Assets) != 5 {
		t.Fatalf("stacks = %v, want one with five files", lib.stacks)
	}
	return lib, journals
}

func TestRestackOwn(t *testing.T) {
	t.Parallel()
	lib, journals := joinedLibrary(t)
	first := lib.state()
	var out strings.Builder
	service := serviceOf(lib, journals)
	service.Report = NewTextReporter(&out, io.Discard)
	if err := service.Run(t.Context(), narrow(RestackNone)); err != nil || lib.state() != first {
		t.Errorf("without the flag: %v, stacks:\n%s", err, lib.state())
	}
	if want := "--restack would replace 1 stack(s)"; !strings.Contains(out.String(), want) {
		t.Errorf("report = %s, want %q", &out, want)
	}
	dry := narrow(RestackOwn)
	dry.Apply = false
	if err := service.Run(t.Context(), dry); err != nil || lib.state() != first {
		t.Errorf("dry run: %v, stacks:\n%s", err, lib.state())
	}
	if err := service.Run(t.Context(), narrow(RestackOwn)); err != nil || lib.state() != splitTwo {
		t.Errorf("%v, stacks:\n%s\nwant:\n%s", err, lib.state(), splitTwo)
	}
	if !strings.Contains(out.String(), "applied: stack replaced: 1, restack: 2; 0 failed") {
		t.Errorf("report = %s", &out)
	}
	undoAll := journals.last()
	if err := service.Undo(t.Context(), undoAll); err != nil || lib.state() != first {
		t.Errorf("undo: %v, stacks:\n%s\nwant:\n%s", err, lib.state(), first)
	}
	// The stack has a new ID, and is still the tool's own.
	if err := service.Run(t.Context(), narrow(RestackOwn)); err != nil || lib.state() != splitTwo {
		t.Errorf("after an undo: %v, stacks:\n%s\nwant:\n%s", err, lib.state(), splitTwo)
	}
}

// Stacks that the tool did not make, or that somebody changed, need the choice "all".
func TestRestackByHand(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*server, *shelf){
		"made by hand": func(_ *server, journals *shelf) { journals.journals = nil },
		"older journal": func(_ *server, journals *shelf) {
			for i := range journals.last() {
				journals.last()[i].Assets = nil
			}
		},
		"file removed": func(lib *server, _ *shelf) { lib.stacks[0].Assets = slices.Clone(lib.stacks[0].Assets[:4]) },
		"undone, and made by hand": func(lib *server, journals *shelf) {
			_ = serviceOf(lib, journals).Undo(t.Context(), journals.last())
			lib.stacks = []domain.Stack{{ID: "hand", Cover: lib.sources[1].ID, Assets: []string{
				lib.sources[0].ID, lib.sources[1].ID, lib.sources[2].ID, lib.sources[3].ID, lib.sources[4].ID,
			}}}
		},
		"damaged journal": func(_ *server, journals *shelf) { journals.journals, journals.damaged = nil, true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lib, journals := joinedLibrary(t)
			change(lib, journals)
			before := lib.state()
			var out strings.Builder
			service := serviceOf(lib, journals)
			service.Report = NewTextReporter(&out, io.Discard)
			if err := service.Run(t.Context(), narrow(RestackOwn)); err != nil || lib.state() != before {
				t.Errorf("own: %v, stacks:\n%s\nwant:\n%s", err, lib.state(), before)
			}
			if !strings.Contains(out.String(), "--restack=all would replace 1 stack(s)") || strings.Contains(out.String(), "--restack would") {
				t.Errorf("report = %s", &out)
			}
			if err := service.Run(t.Context(), narrow(RestackAll)); err != nil || lib.state() != splitTwo {
				t.Errorf("all: %v, stacks:\n%s\nwant:\n%s", err, lib.state(), splitTwo)
			}
			if !strings.Contains(out.String(), "(not from this tool, or changed since)") {
				t.Errorf("report = %s, want the mark for a stack by hand", &out)
			}
		})
	}
}

// The new stack that holds a cover chosen by the owner keeps it. One that the tool gave is no choice.
func TestRestackKeepsChosenCovers(t *testing.T) {
	t.Parallel()
	lib, journals := joinedLibrary(t)
	raw := lib.sources[2].ID
	lib.stacks[0].Cover = raw
	if err := serviceOf(lib, journals).Run(t.Context(), narrow(RestackOwn)); err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(splitTwo, "20210906-120001-P1000002-DxO.dng: ", raw+": ", 1); lib.state() != want {
		t.Errorf("stacks:\n%s\nwant:\n%s", lib.state(), want)
	}
}

// Only the covers that a run has set are the tool's own choice, not those that an undo brought back.
func TestOwnStacks(t *testing.T) {
	t.Parallel()
	create := ports.Entry{Action: "create", Created: "one", Assets: []string{"b", "a"}}
	recovered := ports.Entry{Action: "recover", Stack: "one", OldCover: "owner", NewCover: "a"}
	refused := ports.Entry{Action: "recover", Stack: "one", OldCover: "owner", NewCover: "a", Error: "refused"}
	undone := ports.Entry{Action: ports.ActionUndo, Stack: "one", OldCover: "a", NewCover: "owner"}
	removed := ports.Entry{Action: "restack", Removed: []ports.RemovedStack{{ID: "one", Cover: "b", Assets: []string{"a", "b"}}}}
	restored := ports.Entry{Action: ports.ActionUndo, Created: "two", Replaces: "one", Assets: []string{"b", "a"}}
	later := ports.Entry{Action: "recover", Stack: "two", OldCover: "b", NewCover: "a"}
	files := []string{"a", "b"}
	for name, tt := range map[string]struct {
		runs  [][]ports.Entry
		stack domain.Stack
		own   bool
		want  []string
	}{
		"created":                         {[][]ports.Entry{{create}}, domain.Stack{ID: "one", Assets: files}, true, []string{"b"}},
		"other files":                     {[][]ports.Entry{{create}}, domain.Stack{ID: "one", Assets: []string{"a"}}, false, nil},
		"another stack":                   {[][]ports.Entry{{create}}, domain.Stack{ID: "two", Assets: files}, false, nil},
		"cover set by a later run":        {[][]ports.Entry{{create}, {recovered}}, domain.Stack{ID: "one", Assets: files}, true, []string{"b", "a"}},
		"cover refused":                   {[][]ports.Entry{{create}, {refused}}, domain.Stack{ID: "one", Assets: files}, true, []string{"b"}},
		"cover of the owner is back":      {[][]ports.Entry{{create}, {recovered}, {undone}}, domain.Stack{ID: "one", Assets: files}, true, []string{"b", "a"}},
		"restored":                        {[][]ports.Entry{{create}, {removed}, {restored}}, domain.Stack{ID: "two", Assets: files}, true, []string{"b"}},
		"restored, then another cover":    {[][]ports.Entry{{create}, {removed}, {restored}, {later}}, domain.Stack{ID: "two", Assets: files}, true, []string{"b", "a"}},
		"restored stack made by hand":     {[][]ports.Entry{{removed}, {restored}}, domain.Stack{ID: "two", Assets: files}, false, nil},
		"older journal without the files": {[][]ports.Entry{{{Action: "create", Created: "one"}}}, domain.Stack{ID: "one"}, false, nil},
	} {
		journals := &shelf{}
		for _, entries := range tt.runs {
			journals.journals = append(journals.journals, &memory{entries: entries})
		}
		got, own := serviceOf(&server{library: &library{}}, journals).readHistory().own(tt.stack)
		if own != tt.own || !slices.Equal(got.Covers, tt.want) {
			t.Errorf("%s: own = %v, covers %v; want %v, %v", name, own, got.Covers, tt.own, tt.want)
		}
	}
}

// If the library changed since the plan was made, the whole unit stays as it is.
func TestRestackOfAChangedLibrary(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*server){
		"cover changed":  func(lib *server) { lib.stacks[0].Cover = lib.sources[0].ID },
		"file is gone":   func(lib *server) { lib.missing = map[string]bool{lib.sources[3].ID: true} },
		"stack is gone":  func(lib *server) { lib.stacks = nil },
		"one more file ": func(lib *server) { lib.stacks[0].Assets = append(slices.Clone(lib.stacks[0].Assets), "x") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lib, journals := joinedLibrary(t)
			state := ""
			lib.listed = func() {
				lib.stacks = slices.Clone(lib.stacks)
				change(lib)
				state = lib.state()
			}
			lib.changes = 0
			if err := serviceOf(lib, journals).Run(t.Context(), narrow(RestackOwn)); !errors.Is(err, ErrFailedActions) || lib.state() != state || lib.changes != 0 {
				t.Errorf("%v, %d changes, stacks:\n%s\nwant:\n%s", err, lib.changes, lib.state(), state)
			}
			// The run removed nothing, so there is nothing to bring back.
			lib.listed = nil
			if err := serviceOf(lib, journals).Undo(t.Context(), journals.last()); err != nil || lib.state() != state {
				t.Errorf("undo: %v, stacks:\n%s\nwant:\n%s", err, lib.state(), state)
			}
		})
	}
}

// A stack that nothing can replace is reported with the reason.
func TestRestackWithAnObstacle(t *testing.T) {
	t.Parallel()
	lib, journals := joinedLibrary(t)
	first := lib.state()
	options := narrow(RestackAll)
	options.PathPrefix = "/mnt/photos/2021/A/20210906-120000"
	var out strings.Builder
	service := serviceOf(lib, journals)
	service.Report = NewTextReporter(&out, io.Discard)
	if err := service.Run(t.Context(), options); err != nil || lib.state() != first {
		t.Errorf("%v, stacks:\n%s\nwant:\n%s", err, lib.state(), first)
	}
	if want := "[no restack] " + string(domain.ObstacleScope); !strings.Contains(out.String(), want) {
		t.Errorf("report = %s, want %q", &out, want)
	}
}

// However a restack and its undo end, the undo brings back the first state. A run after a restack that
// ended early completes it.
func TestUndoOfARestack(t *testing.T) {
	t.Parallel()
	const changes = 3 // one stack removed, two made
	for _, runEnd := range ends(changes) {
		for _, undoEnd := range ends(changes + 1) {
			name := fmt.Sprintf("run %+v, undo %+v", runEnd, undoEnd)
			lib, journals := joinedLibrary(t)
			first := lib.state()
			lib.with(runEnd, func() {
				_ = serviceOf(lib, journals).Run(t.Context(), narrow(RestackOwn))
				if runEnd.at == 0 && lib.changes != changes {
					t.Fatalf("the run makes %d changes, want %d", lib.changes, changes)
				}
			})
			run := journals.last()
			lib.with(undoEnd, func() { _ = serviceOf(lib, journals).Undo(t.Context(), run) })
			if err := serviceOf(lib, journals).Undo(t.Context(), run); err != nil || lib.state() != first {
				t.Fatalf("%s: %v, stacks:\n%s\nwant:\n%s", name, err, lib.state(), first)
			}
			if err := serviceOf(lib, journals).Run(t.Context(), narrow(RestackOwn)); err != nil || lib.state() != splitTwo {
				t.Fatalf("%s: restack after the undo: %v, stacks:\n%s\nwant:\n%s", name, err, lib.state(), splitTwo)
			}
		}
		lib, journals := joinedLibrary(t)
		lib.with(runEnd, func() { _ = serviceOf(lib, journals).Run(t.Context(), narrow(RestackOwn)) })
		if err := serviceOf(lib, journals).Run(t.Context(), narrow(RestackOwn)); err != nil || lib.state() != splitTwo {
			t.Errorf("run %+v, second run: %v, stacks:\n%s\nwant:\n%s", runEnd, err, lib.state(), splitTwo)
		}
	}
}

// Nothing may be removed if the journal cannot say so.
func TestRestackWithoutAJournal(t *testing.T) {
	t.Parallel()
	for line := 1; line <= 6; line++ {
		lib, journals := joinedLibrary(t)
		first := lib.state()
		journals.lines, journals.failAt = 0, line
		if err := serviceOf(lib, journals).Run(t.Context(), narrow(RestackOwn)); !errors.Is(err, errJournal) {
			t.Fatalf("line %d: err = %v, want %v", line, err, errJournal)
		}
		journals.failAt = 0
		if err := serviceOf(lib, journals).Undo(t.Context(), journals.last()); err != nil || lib.state() != first {
			t.Errorf("line %d: %v, stacks:\n%s\nwant:\n%s", line, err, lib.state(), first)
		}
	}
}
