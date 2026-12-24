package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/immichtest"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// server is a library that really changes its stacks. Like Immich, it joins a new stack with those that
// hold its files. It can end the program or lose an answer at a numbered change.
type server struct {
	*library

	listed  func() // called after the stacks were listed, to change them behind the back of the program
	changes int
	made    int             // number of stacks ever created, so that no ID is used twice
	dieAt   int             // the program ends at this change, counted from 1
	after   bool            // it ends, or the answer is lost, after the change instead of before it
	lose    bool            // only the answer is lost
	refuse  bool            // the change is refused
	hidden  map[string]bool // archived files
	missing map[string]bool // files that do not exist, or belong to somebody else
}

func (s *server) Stacks(ctx context.Context) ([]domain.Stack, error) {
	list, err := s.library.Stacks(ctx)
	if s.listed != nil {
		s.listed()
	}
	return list, err
}

type crash struct{}

// StackOf hides a stack like Immich: it answers only if a file is visible that is not the cover.
func (s *server) StackOf(ctx context.Context, file string) (string, error) {
	if s.missing[file] {
		return "", ports.ErrNoAsset
	}
	id, err := s.library.StackOf(ctx, file)
	stack, _ := s.Stack(ctx, id)
	if !slices.ContainsFunc(stack.Assets, func(other string) bool { return other != stack.Cover && !s.hidden[other] }) {
		return "", err
	}
	return id, err
}

func (s *server) step(change func()) error {
	s.changes++
	if s.changes != s.dieAt {
		change()
		return nil
	}
	if s.refuse {
		return ports.ErrRefused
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
		var stacks []immichtest.Stack
		for _, stack := range s.stacks {
			stacks = append(stacks, immichtest.Stack(stack))
		}
		s.stacks = nil
		for _, stack := range immichtest.Join(stacks, immichtest.Stack{ID: id, Cover: ids[0], Assets: ids}) {
			s.stacks = append(s.stacks, domain.Stack(stack))
		}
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

// shelf keeps the journals of several runs and undos.
type shelf struct {
	door
	journals []*memory
	damaged  bool
	failAt   int // number of the line that cannot be written, counted from 1 over all journals
	lines    int
}

func (s *shelf) Journals() iter.Seq2[[]ports.Entry, error] {
	return func(yield func([]ports.Entry, error) bool) {
		if s.damaged && !yield(nil, errBoom) {
			return
		}
		for _, journal := range s.journals {
			if !yield(journal.entries, nil) {
				return
			}
		}
	}
}

func (s *shelf) Create(bool) (ports.Journal, error) {
	s.journals = append(s.journals, &memory{})
	return book{s, s.journals[len(s.journals)-1]}, nil
}

type book struct {
	shelf *shelf
	*memory
}

func (b book) Write(entry ports.Entry) error {
	b.shelf.lines++
	if b.shelf.lines == b.shelf.failAt {
		return errBoom
	}
	return b.memory.Write(entry)
}

func (s *shelf) last() []ports.Entry {
	if len(s.journals) == 0 {
		return nil
	}
	return s.journals[len(s.journals)-1].entries
}

func serviceOf(s *server, journals ports.JournalStore) Service {
	return Service{Assets: s, Stacks: s, Journals: journals, Report: NewTextReporter(io.Discard, io.Discard)}
}

// end says how a run or an undo ends at one of its changes.
type end struct {
	at                  int
	after, lose, refuse bool
}

// ends returns every way to end work with some changes, and the proper end.
func ends(changes int) []end {
	list := []end{{}}
	for at := 1; at <= changes; at++ {
		list = append(list, end{at: at}, end{at: at, after: true}, end{at: at, lose: true},
			end{at: at, lose: true, after: true}, end{at: at, refuse: true})
	}
	return list
}

// with lets the work end that way.
func (s *server) with(e end, work func()) {
	s.changes, s.dieAt, s.after, s.lose, s.refuse = 0, e.at, e.after, e.lose, e.refuse
	attempt(work)
	s.changes, s.dieAt = 0, 0
}

// However a run ends, its undo brings back the first state. So does an undo that ended itself and is
// repeated, and a second undo changes nothing.
func TestUndoAfterEveryKindOfEnd(t *testing.T) {
	t.Parallel()
	const changes = 5 // a create, two deletes and a create for the regroup, and a cover
	for _, runEnd := range ends(changes) {
		for _, undoEnd := range ends(changes + 1) {
			name := fmt.Sprintf("run %+v, undo %+v", runEnd, undoEnd)
			lib, journals := &server{library: split()}, &shelf{}
			first := lib.state()
			lib.with(runEnd, func() {
				_ = serviceOf(lib, journals).Run(t.Context(), allChanges)
				if runEnd.at == 0 && lib.changes != changes {
					t.Fatalf("the run makes %d changes, want %d", lib.changes, changes)
				}
			})
			entries := journals.last()
			lib.with(undoEnd, func() { _ = serviceOf(lib, journals).Undo(t.Context(), entries) })
			if err := serviceOf(lib, journals).Undo(t.Context(), entries); err != nil || lib.state() != first {
				t.Errorf("%s: %v, stacks:\n%s\nwant:\n%s", name, err, lib.state(), first)
			}
			lib.changes = 0
			if err := serviceOf(lib, journals).Undo(t.Context(), entries); err != nil || lib.changes != 0 {
				t.Errorf("%s: repeated undo: %v, %d changes", name, err, lib.changes)
			}
		}
	}
}

// Two runs are undone, the later one first. Each undo brings back the state before its run, however the
// runs and the later undo ended.
func TestUndoOfTwoRuns(t *testing.T) {
	t.Parallel()
	const firstChanges, secondChanges = 5, 6
	for _, firstEnd := range ends(firstChanges) {
		t.Run(fmt.Sprintf("%+v", firstEnd), func(t *testing.T) {
			t.Parallel()
			for _, secondEnd := range ends(secondChanges) {
				for _, undoEnd := range ends(secondChanges + 1) {
					name := fmt.Sprintf("runs %+v and %+v, undo %+v", firstEnd, secondEnd, undoEnd)
					lib, journals := &server{library: split()}, &shelf{}
					first := lib.state()
					lib.with(firstEnd, func() { _ = serviceOf(lib, journals).Run(t.Context(), allChanges) })
					firstRun, second := journals.last(), lib.state()
					before := len(journals.journals)
					lib.sources = append(slices.Clone(lib.sources), // every shot gets one more file
						source(shotA+"-DxO.dng"), source(shotB+"-a.jpg"), source(shotC+"-DxO.dng"))
					lib.with(secondEnd, func() { _ = serviceOf(lib, journals).Run(t.Context(), allChanges) })
					if len(journals.journals) != before+1 {
						t.Fatalf("%s: the second run has no journal", name)
					}
					secondRun := journals.last()
					lib.with(undoEnd, func() { _ = serviceOf(lib, journals).Undo(t.Context(), secondRun) })
					if err := serviceOf(lib, journals).Undo(t.Context(), secondRun); err != nil || lib.state() != second {
						t.Fatalf("%s: undo of the second run: %v, stacks:\n%s\nwant:\n%s", name, err, lib.state(), second)
					}
					if err := serviceOf(lib, journals).Undo(t.Context(), firstRun); err != nil || lib.state() != first {
						t.Fatalf("%s: undo of the first run: %v, stacks:\n%s\nwant:\n%s", name, err, lib.state(), first)
					}
				}
			}
		})
	}
}

// An undo writes a journal, so the run can be brought back, and be undone again.
func TestUndoOfAnUndo(t *testing.T) {
	t.Parallel()
	lib, journals := &server{library: split()}, &shelf{}
	first := lib.state()
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	run, done := journals.last(), lib.state()
	for i := range 3 {
		if err := serviceOf(lib, journals).Undo(t.Context(), run); err != nil || lib.state() != first {
			t.Fatalf("undo %d: %v, stacks:\n%s\nwant:\n%s", i, err, lib.state(), first)
		}
		if err := serviceOf(lib, journals).Undo(t.Context(), journals.last()); err != nil || lib.state() != done {
			t.Fatalf("undo of undo %d: %v, stacks:\n%s\nwant:\n%s", i, err, lib.state(), done)
		}
	}
}

func TestUndoOfTheEarlierRunOnly(t *testing.T) {
	t.Parallel()
	lib, journals := &server{library: split()}, &shelf{}
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	run := journals.last()
	lib.sources = append(slices.Clone(lib.sources), source(shotA+"-DxO.dng"), source(shotB+"-a.jpg"), source(shotC+"-DxO.dng"))
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	state := lib.state()
	wantRefused(t, lib, run, "undo later runs first")
	if lib.state() != state {
		t.Errorf("stacks:\n%s\nwant:\n%s", lib.state(), state)
	}
}

// wantRefused undoes a run and wants a failure that says why.
func wantRefused(t *testing.T, lib *server, entries []ports.Entry, reason string) {
	t.Helper()
	var errOut strings.Builder
	service := serviceOf(lib, &shelf{})
	service.Report = NewTextReporter(io.Discard, &errOut)
	if err := service.Undo(t.Context(), entries); !errors.Is(err, ErrFailedActions) {
		t.Errorf("err = %v, want %v", err, ErrFailedActions)
	}
	if !strings.Contains(errOut.String(), reason) {
		t.Errorf("error output = %q, want it to contain %q", &errOut, reason)
	}
}

// The owner changes stacks after a run. The undo leaves these alone, says so, and undoes the rest.
func TestUndoLeavesChangesOfTheOwnerAlone(t *testing.T) {
	t.Parallel()
	const rawA, exportA, rawB, rawC = shotA + ".rw2", shotA + ".jpg", shotB + ".rw2", shotC + ".rw2"
	replace := func(lib *server, file string, stack domain.Stack) { // the stack that holds the file
		lib.stacks = slices.DeleteFunc(slices.Clone(lib.stacks), func(old domain.Stack) bool { return slices.Contains(old.Assets, file) })
		if len(stack.Assets) > 0 {
			lib.stacks = append(lib.stacks, stack)
		}
	}
	newID := func(lib *server, file string) string { id, _ := lib.StackOf(t.Context(), file); return id }
	tests := []struct {
		name   string
		runEnd end
		owner  func(lib *server)
		reason string
		want   string // a stack that must still be there
	}{
		{"other file added", end{}, func(lib *server) {
			replace(lib, rawA, domain.Stack{ID: newID(lib, rawA), Cover: exportA, Assets: []string{exportA, rawA, "x"}})
		}, "changed since", exportA + ": " + exportA + " " + rawA + " x"},
		{"new stack with one of the files", end{}, func(lib *server) {
			replace(lib, rawB, domain.Stack{ID: "own", Cover: "x", Assets: []string{"x", rawB}})
		}, "cannot be restored", "x: " + rawB + " x"},
		{"another cover of a new stack", end{}, func(lib *server) {
			replace(lib, rawA, domain.Stack{ID: newID(lib, rawA), Cover: rawA, Assets: []string{exportA, rawA}})
		}, "changed since", rawA + ": " + exportA + " " + rawA},
		{"stack of archived files", end{}, func(lib *server) {
			replace(lib, rawB, domain.Stack{ID: "own", Cover: rawB, Assets: []string{rawB, "x"}})
		}, "cannot be restored", rawB + ": " + rawB + " x"},
		{"another cover", end{}, func(lib *server) {
			replace(lib, rawC, domain.Stack{ID: "c", Cover: "x", Assets: []string{shotC + ".jpg", rawC, "x"}})
		}, "cover was changed again", "x: " + shotC + ".jpg " + rawC + " x"},
		{"lost answer, then a file removed", end{at: 1, lose: true, after: true}, func(lib *server) {
			replace(lib, rawA, domain.Stack{ID: newID(lib, rawA), Cover: exportA, Assets: []string{exportA, "x"}})
		}, "outcome of the change is unknown", exportA + ": " + exportA + " x"},
		{"lost request, then a stack with another cover", end{at: 1, lose: true}, func(lib *server) {
			replace(lib, rawA, domain.Stack{ID: "own", Cover: rawA, Assets: []string{exportA, rawA}})
		}, "outcome of the change is unknown", rawA + ": " + exportA + " " + rawA},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lib, journals := &server{library: split(), hidden: map[string]bool{"x": true}}, &shelf{}
			first := strings.Split(lib.state(), "\n")
			lib.with(tt.runEnd, func() { _ = serviceOf(lib, journals).Run(t.Context(), allChanges) })
			tt.owner(lib)
			wantRefused(t, lib, journals.last(), tt.reason)
			state := strings.Split(lib.state(), "\n")
			if !slices.Contains(state, tt.want) {
				t.Errorf("stacks = %q, want %q to be left", state, tt.want)
			}
			restored := 0
			for _, stack := range first {
				if slices.Contains(state, stack) {
					restored++
				}
			}
			if restored < len(first)-1 {
				t.Errorf("stacks = %q, want all but one of %q", state, first)
			}
		})
	}
	t.Run("refused, then the same stack by hand", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		lib.with(end{at: 1, refuse: true}, func() { _ = serviceOf(lib, journals).Run(t.Context(), allChanges) })
		lib.stacks = append(slices.Clone(lib.stacks), domain.Stack{ID: "own", Cover: exportA, Assets: []string{exportA, rawA}})
		if err := serviceOf(lib, journals).Undo(t.Context(), journals.last()); err != nil || newID(lib, rawA) != "own" {
			t.Errorf("err = %v, stacks:\n%s", err, lib.state())
		}
	})
}

// The owner changes stacks while a run works. The run must not change these, and its undo brings back
// what the owner had.
func TestStacksChangedDuringARun(t *testing.T) {
	t.Parallel()
	own := func(files ...string) domain.Stack { return domain.Stack{ID: "own", Cover: files[0], Assets: files} }
	for name, change := range map[string]func(lib *server){
		"file of a new stack":  func(lib *server) { lib.stacks = append(lib.stacks, own("x", shotA+".jpg")) },
		"cover of a new stack": func(lib *server) { lib.stacks = append(lib.stacks, own(shotA+".rw2", "x")) },
		"old stack is larger":  func(lib *server) { lib.stacks[0].Assets = append(slices.Clone(lib.stacks[0].Assets), "x") },
		"file is gone":         func(lib *server) { lib.missing = map[string]bool{shotB + "-DxO.dng": true} },
		"old stack is gone":    func(lib *server) { lib.stacks = lib.stacks[1:] },
		"other cover":          func(lib *server) { lib.stacks[1].Cover = shotC + "-x.jpg" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lib, journals := &server{library: split()}, &shelf{}
			lib.listed = func() {
				lib.stacks = slices.Clone(lib.stacks)
				change(lib)
			}
			service := serviceOf(lib, journals)
			if err := service.Run(t.Context(), allChanges); !errors.Is(err, ErrFailedActions) {
				t.Errorf("err = %v, want %v", err, ErrFailedActions)
			}
			lib.listed = nil
			run := lib.state()
			want := &server{library: split()}
			change(want)
			for _, stack := range want.stacks { // stacks of the owner that differ from the first state
				line := stack.Cover + ": " + strings.Join(slices.Sorted(slices.Values(stack.Assets)), " ")
				if !strings.Contains(firstState(), line) && !strings.Contains(run, line) {
					t.Errorf("stacks:\n%s\nlack %q", run, line)
				}
			}
			if err := service.Undo(t.Context(), journals.last()); err != nil || lib.state() != want.state() {
				t.Errorf("undo: %v, stacks:\n%s\nwant:\n%s", err, lib.state(), want.state())
			}
		})
	}
}

func firstState() string {
	return (&server{library: split()}).state()
}

// An undo that is told to stop completes the change that has begun, and can be repeated.
func TestStopOfAnUndo(t *testing.T) {
	t.Parallel()
	lib, journals := &server{library: split()}, &shelf{}
	first := lib.state()
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	run := journals.last()
	ctx, cancel := context.WithCancel(t.Context())
	stopped := &stoppedServer{server: lib, stop: cancel}
	service := serviceOf(lib, journals)
	service.Stacks = stopped
	if err := service.Undo(ctx, run); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if stopped.err != nil || !strings.Contains(lib.state(), shotB+".rw2: ") || !strings.Contains(lib.state(), shotA) {
		t.Errorf("context = %v, stacks:\n%s\nwant the regroup undone and the create left", stopped.err, lib.state())
	}
	if err := serviceOf(lib, journals).Undo(t.Context(), run); err != nil || lib.state() != first {
		t.Errorf("%v, stacks:\n%s\nwant:\n%s", err, lib.state(), first)
	}
}

// stoppedServer ends the context when a stack is deleted.
type stoppedServer struct {
	*server
	stop context.CancelFunc
	err  error // of the context in later changes
}

func (s *stoppedServer) DeleteStack(ctx context.Context, id string) error {
	s.stop()
	return s.server.DeleteStack(ctx, id)
}

func (s *stoppedServer) CreateStack(ctx context.Context, ids []string) (string, error) {
	s.err = errors.Join(s.err, ctx.Err())
	return s.server.CreateStack(ctx, ids)
}

// Archived files hide a stack from the question which stack holds a file.
func TestUndoFindsStacksOfArchivedFiles(t *testing.T) {
	t.Parallel()
	lib, journals := &server{library: split()}, &shelf{}
	first := lib.state()
	lib.hidden = map[string]bool{
		shotA + ".rw2": true, shotB + ".rw2": true, shotB + "-HDR.dng": true, shotB + ".jxl": true, shotB + "-DxO.dng": true,
	}
	lib.with(end{at: 1, after: true}, func() { _ = serviceOf(lib, journals).Run(t.Context(), allChanges) })
	if err := serviceOf(lib, journals).Undo(t.Context(), journals.last()); err != nil || lib.state() != first {
		t.Errorf("%v, stacks:\n%s\nwant:\n%s", err, lib.state(), first)
	}
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	run := journals.last()
	lib.sources = append(slices.Clone(lib.sources), source(shotA+"-DxO.dng"))
	lib.hidden[shotA+"-DxO.dng"] = true
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, lib, run, "undo later runs first")
}

// The key of another user, for example, must not look like a success.
func TestUndoInAnotherLibrary(t *testing.T) {
	t.Parallel()
	lib, journals := &server{library: split()}, &shelf{}
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	other := &server{library: &library{}, missing: map[string]bool{}}
	for _, src := range lib.sources {
		other.missing[src.ID] = true
	}
	wantRefused(t, other, journals.last()[:2], "none of the photos")
}

// If the owner deleted all photos of one shot, the journal still belongs to this library.
func TestUndoAfterPhotosWereDeleted(t *testing.T) {
	t.Parallel()
	lib, journals := &server{library: split()}, &shelf{}
	if err := serviceOf(lib, journals).Run(t.Context(), allChanges); err != nil {
		t.Fatal(err)
	}
	lib.missing = map[string]bool{}
	run := []ports.Entry{}
	for _, entry := range journals.last() {
		if entry.Created != "" && len(entry.Removed) == 0 {
			run = append(run, entry)
		}
	}
	if len(run) != 1 {
		t.Fatalf("creates = %v, want one", run)
	}
	gone := ports.Entry{Action: "create", Cover: "gone", Assets: []string{"gone1", "gone2"}, Created: "gone"}
	lib.missing["gone1"], lib.missing["gone2"] = true, true
	if err := serviceOf(lib, journals).Undo(t.Context(), append(run, gone)); err != nil {
		t.Error(err)
	}
}

// The list of the start and the changes since tell about stacks that Immich hides.
func TestStackOfArchivedFiles(t *testing.T) {
	t.Parallel()
	lib := &server{library: &library{stacks: []domain.Stack{
		{ID: "one", Cover: "a", Assets: []string{"a", "b", "c"}}, {ID: "two", Cover: "d", Assets: []string{"d", "e"}},
	}}, hidden: map[string]bool{"b": true, "c": true, "e": true, "y": true}}
	list, err := lib.Stacks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stacks := newCheckedStacks(lib, list)
	entry := ports.Entry{Assets: []string{"x", "y"}}
	if err := stacks.create(t.Context(), &entry); err != nil {
		t.Fatal(err)
	}
	lib.stacks = []domain.Stack{{ID: "one", Cover: "a", Assets: []string{"a", "b"}}, {ID: entry.Created, Cover: "x", Assets: entry.Assets}}
	for file, want := range map[string]string{"a": "one", "b": "one", "c": "", "d": "", "e": "", "x": entry.Created, "y": entry.Created, "z": ""} {
		if got, err := stacks.StackOf(t.Context(), file); got != want || err != nil {
			t.Errorf("stack of %s = %q, %v, want %q", file, got, err, want)
		}
	}
}

// What other runs and undos did helps to tell whose a stack is.
func TestUndoKnowsOtherJournals(t *testing.T) {
	t.Parallel()
	do := func(t *testing.T, lib *server, journals *shelf, e end) []ports.Entry {
		t.Helper()
		lib.with(e, func() { _ = serviceOf(lib, journals).Run(t.Context(), allChanges) })
		return journals.last()
	}
	undo := func(t *testing.T, lib *server, journals *shelf, run []ports.Entry, want string) {
		t.Helper()
		if err := serviceOf(lib, journals).Undo(t.Context(), run); err != nil || lib.state() != want {
			t.Errorf("%v, stacks:\n%s\nwant:\n%s", err, lib.state(), want)
		}
	}
	t.Run("the same run ended early after it was undone", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		first := lib.state()
		undo(t, lib, journals, do(t, lib, journals, end{}), first)
		undo(t, lib, journals, do(t, lib, journals, end{at: 1, after: true}), first)
	})
	t.Run("a later run made the stack", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		run := do(t, lib, journals, end{at: 1})
		do(t, lib, journals, end{})
		state := lib.state()
		var errOut strings.Builder
		service := serviceOf(lib, journals)
		service.Report = NewTextReporter(io.Discard, &errOut)
		if err := service.Undo(t.Context(), run); !errors.Is(err, ErrFailedActions) || lib.state() != state {
			t.Errorf("%v, %s, stacks:\n%s\nwant:\n%s", err, &errOut, lib.state(), state)
		}
	})
	t.Run("undone, brought back and undone again after a run that ended early", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		first := lib.state()
		run := do(t, lib, journals, end{at: 1, after: true})
		done := lib.state()
		undo(t, lib, journals, run, first)
		undo(t, lib, journals, journals.last(), done)
		undo(t, lib, journals, run, first)
	})
	failing := func(t *testing.T, lib *server, journals *shelf, run []ports.Entry, reason string) {
		t.Helper()
		state := lib.state()
		var errOut strings.Builder
		service := serviceOf(lib, journals)
		service.Report = NewTextReporter(io.Discard, &errOut)
		if err := service.Undo(t.Context(), run); !errors.Is(err, ErrFailedActions) || !strings.Contains(errOut.String(), reason) {
			t.Errorf("err = %v, output = %s, want %q", err, &errOut, reason)
		}
		if !strings.Contains(lib.state(), shotA+".rw2") { // the later stack
			t.Errorf("stacks:\n%s\nbefore:\n%s", lib.state(), state)
		}
	}
	t.Run("a later run made the stack, and its journal is damaged", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		run := do(t, lib, journals, end{at: 1})
		do(t, lib, journals, end{})
		journals.journals, journals.damaged = journals.journals[:1], true
		failing(t, lib, journals, run, "journal of another run")
	})
	t.Run("the undo was refused, then a later run replaced the stack", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		run := do(t, lib, journals, end{})
		lib.with(end{at: 5, refuse: true}, func() { _ = serviceOf(lib, journals).Undo(t.Context(), run) })
		lib.sources = append(slices.Clone(lib.sources), source(shotA+"-DxO.dng"))
		do(t, lib, journals, end{})
		failing(t, lib, journals, run, "undo later runs first")
	})
	t.Run("the owner removed a restored stack", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		first := lib.state()
		run := do(t, lib, journals, end{})
		undo(t, lib, journals, run, first)
		lib.stacks = slices.DeleteFunc(slices.Clone(lib.stacks), func(stack domain.Stack) bool { return stack.Cover == shotB+".rw2" })
		undo(t, lib, journals, run, lib.state())
	})
	t.Run("the owner changed a stack that was not removed yet", func(t *testing.T) {
		t.Parallel()
		lib, journals := &server{library: split()}, &shelf{}
		run := do(t, lib, journals, end{at: 2})
		lib.stacks = slices.Clone(lib.stacks)
		lib.stacks[0].Assets = append(slices.Clone(lib.stacks[0].Assets), "x")
		want := &server{library: split()}
		want.stacks[0].Assets = append(want.stacks[0].Assets, "x")
		undo(t, lib, journals, run, want.state())
	})
}

// Nothing may be changed that no journal records.
func TestJournalThatCannotBeWritten(t *testing.T) {
	t.Parallel()
	const lines = 6 // three changes, each with a line before and after it
	for failAt := 1; failAt <= lines; failAt++ {
		lib, journals := &server{library: split()}, &shelf{failAt: failAt}
		first := lib.state()
		if err := serviceOf(lib, journals).Run(t.Context(), allChanges); !errors.Is(err, errJournal) {
			t.Errorf("line %d: err = %v, want %v", failAt, err, errJournal)
		}
		if journals.lines != failAt {
			t.Errorf("line %d: the run went on to line %d", failAt, journals.lines)
		}
		run := journals.last()
		for undoFailAt := 1; undoFailAt <= lines; undoFailAt++ {
			lib, journals := &server{library: &library{stacks: slices.Clone(lib.stacks)}, made: lib.made}, &shelf{journals: slices.Clone(journals.journals), failAt: undoFailAt}
			err := serviceOf(lib, journals).Undo(t.Context(), run)
			if failed := journals.lines >= undoFailAt; failed && (err == nil || journals.lines != undoFailAt) {
				t.Errorf("line %d: undo went on to line %d after line %d failed: %v", failAt, journals.lines, undoFailAt, err)
			}
			journals.failAt = 0
			if err := serviceOf(lib, journals).Undo(t.Context(), run); err != nil || lib.state() != first {
				t.Errorf("line %d, undo line %d: %v, stacks:\n%s\nwant:\n%s", failAt, undoFailAt, err, lib.state(), first)
			}
		}
	}
}

// Journals of earlier versions do not say what is in a stack. If a later run replaced it, the undo says so.
func TestUndoOfTheEarlierOfTwoOlderJournals(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"new1", ""} { // the first versions had no IDs of removed stacks
		later := []ports.Entry{{Action: "regroup", Removed: []ports.RemovedStack{{ID: id, Cover: "a", Assets: []string{"a", "b"}}}, Created: "new2"}}
		service := Service{
			Stacks:   &library{stacks: []domain.Stack{{ID: "new2", Cover: "c", Assets: []string{"a", "b", "c"}}}},
			Journals: &shelf{journals: []*memory{{entries: later}}}, Report: NewTextReporter(io.Discard, io.Discard),
		}
		if err := service.Undo(t.Context(), []ports.Entry{{Action: "create", Created: "new1"}}); !errors.Is(err, ErrFailedActions) {
			t.Errorf("ID %q: err = %v", id, err)
		}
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
		{Action: "recover", Stack: "c", OldCover: "older", Error: "boom"},
		{Action: "regroup", Removed: []ports.RemovedStack{{Cover: "b", Assets: []string{"a", "b"}}}, Error: "boom"},
	}
	lib := &library{stacks: []domain.Stack{{ID: "new1"}, {ID: "c", Cover: "new"}}}
	var out strings.Builder
	service := Service{Stacks: lib, Journals: &memory{}, Report: NewTextReporter(&out, io.Discard)}
	if err := service.Undo(t.Context(), entries); err != nil {
		t.Fatal(err)
	}
	if want := []string{"create b a", "cover c old", "delete new1"}; !slices.Equal(lib.calls, want) {
		t.Errorf("calls = %q, want %q", lib.calls, want)
	}
	if want := "undo: stack restored: 1, cover restored: 1, stack removed: 1; 0 failed\n"; !strings.HasPrefix(out.String(), want) {
		t.Errorf("output = %q, want %q", out.String(), want)
	}

	lib = &library{stacks: []domain.Stack{{ID: "new1"}}, failOn: 1}
	service.Stacks = lib
	if err := service.Undo(t.Context(), entries); !errors.Is(err, ErrFailedActions) || len(lib.calls) != 2 {
		t.Errorf("err = %v, calls = %q; want the undo to continue after a failure", err, lib.calls)
	}
}
