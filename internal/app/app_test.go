package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

var errBoom = errors.New("boom")

// library is an in-memory photo library.
type library struct {
	sources []domain.Source
	stacks  []domain.Stack
	failOn  int // number of the changing call that fails
	calls   []string
	readErr error
}

func (l *library) Assets(context.Context, string) iter.Seq2[domain.Source, error] {
	return func(yield func(domain.Source, error) bool) {
		for _, src := range l.sources {
			if !yield(src, nil) {
				return
			}
		}
		if l.readErr != nil {
			yield(domain.Source{}, l.readErr)
		}
	}
}

func (l *library) Stacks(context.Context) ([]domain.Stack, error) { return l.stacks, nil }

func (l *library) change(format string, args ...any) error {
	l.calls = append(l.calls, fmt.Sprintf(format, args...))
	if len(l.calls) == l.failOn {
		return errBoom
	}
	return nil
}

func (l *library) CreateStack(_ context.Context, ids []string) (string, error) {
	err := l.change("create %s", strings.Join(ids, " "))
	return fmt.Sprint("new", len(l.calls)), err
}

func (l *library) SetCover(_ context.Context, stack, asset string) error {
	return l.change("cover %s %s", stack, asset)
}

func (l *library) DeleteStack(_ context.Context, stack string) error {
	return l.change("delete %s", stack)
}

// memory is a journal store that keeps its entries.
type memory struct {
	entries []ports.Entry
	created int
	fail    bool
}

func (m *memory) Create() (ports.Journal, error) {
	if m.fail {
		return nil, errBoom
	}
	m.created++
	return m, nil
}
func (m *memory) Name() string              { return "journal.jsonl" }
func (m *memory) Write(e ports.Entry) error { m.entries = append(m.entries, e); return nil }
func (m *memory) Close() error              { return nil }

// outcomes leaves out the lines that announce a change.
func (m *memory) outcomes() []ports.Entry {
	return slices.DeleteFunc(slices.Clone(m.entries), func(e ports.Entry) bool { return e.Begun })
}

func source(name string) domain.Source {
	return domain.Source{ID: name, FileName: name, Path: "/mnt/photos/2021/A/" + name}
}

const (
	shotA = "20210906-120000-P1000001"
	shotB = "20210906-120500-P1000050"
	shotC = "20210906-121000-P1000090"
)

// sample holds one shot to create, one to regroup and one with another cover.
func sample() *library {
	return &library{
		sources: []domain.Source{
			source(shotA + ".rw2"), source(shotA + ".jxl"),
			source(shotB + ".rw2"), source(shotB + ".jxl"), source(shotB + "-DxO.dng"),
			source(shotC + ".rw2"), source(shotC + ".jxl"),
		},
		stacks: []domain.Stack{
			{ID: "b", Cover: shotB + ".rw2", Assets: []string{shotB + ".rw2", shotB + ".jxl"}},
			{ID: "c", Cover: shotC + ".rw2", Assets: []string{shotC + ".rw2", shotC + ".jxl"}},
		},
	}
}

type outcome struct {
	out, errOut string
	journal     *memory
	err         error
}

func run(t *testing.T, lib *library, options Options) outcome {
	t.Helper()
	var out, errOut strings.Builder
	journal := &memory{}
	service := Service{Assets: lib, Stacks: lib, Journals: journal, Report: NewTextReporter(&out, &errOut)}
	options.Root, options.Rules.Gap = "/mnt/photos", 2
	err := service.Run(t.Context(), options)
	return outcome{out.String(), errOut.String(), journal, err}
}

func TestDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	lib := sample()
	got := run(t, lib, Options{Show: 8})
	if got.err != nil || len(lib.calls) != 0 || got.journal.created != 0 {
		t.Errorf("err = %v, calls = %q, journals = %d", got.err, lib.calls, got.journal.created)
	}
	if !strings.Contains(got.out, "dry run: nothing changed") {
		t.Errorf("output = %s", got.out)
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	lib := sample()
	lib.sources = append(lib.sources, source("DSCF1799.jpg"), source("20210906-130000-P1000200.rw2"))
	other := source("20210906-130000-P1000200.rw2")
	other.ID, other.Path = "copy", "/mnt/photos/2021/B/20210906-130000-P1000200.rw2"
	lib.sources = append(lib.sources, other)
	lib.sources[0].ExposureTime, lib.sources[0].FNumber, lib.sources[0].ISO = "1/100", 1, 100
	lib.stacks = append(lib.stacks, domain.Stack{ID: "a", Cover: "x", Assets: []string{shotA + ".rw2", "x"}})

	const want = `assets in scope      10
intended stacks      3  covering 7 assets; 2 singles
stack sizes          2: 2, 3: 1
cover by kind        camera JPEG: 2, DxO DNG: 1
plan                 conflict: 1, regroup: 1, cover-differs: 1
unmatched file names 1 (left alone)
shots in >1 album    1 (reported, not merged)
    20210906-130000-P1000200: 2021/A, 2021/B
  [regroup] 3 files, cover: 20210906-120500-P1000050-DxO.dng
      * EV   ?    DxO DNG       20210906-120500-P1000050-DxO.dng
        EV   ?    camera JPEG   20210906-120500-P1000050.jxl
        EV   ?    camera RAW    20210906-120500-P1000050.rw2
  [conflict] 2 files, cover: 20210906-120000-P1000001.jxl
      * EV   ?    camera JPEG   20210906-120000-P1000001.jxl
        EV  6.64  camera RAW    20210906-120000-P1000001.rw2
  [conflict] existing stack(s) a mix in other files; left alone: 20210906-120000-P1000001.jxl
  [cover-differs] stack c keeps its cover; this tool would pick 20210906-121000-P1000090.jxl

dry run: nothing changed. Re-run with --apply to make these changes.
`
	got := run(t, lib, Options{Show: 2})
	if got.out != want {
		t.Errorf("report:\n%s\nwant:\n%s", got.out, want)
	}
}

func TestApply(t *testing.T) {
	t.Parallel()
	lib := sample()
	got := run(t, lib, Options{Apply: true, FixCovers: true})
	if got.err != nil {
		t.Fatal(got.err)
	}
	want := []string{
		"create " + shotA + ".jxl " + shotA + ".rw2",
		"delete b",
		"create " + shotB + "-DxO.dng " + shotB + ".jxl " + shotB + ".rw2",
		"cover c " + shotC + ".jxl",
	}
	if !slices.Equal(lib.calls, want) {
		t.Errorf("calls = %q, want %q", lib.calls, want)
	}
	removed := []ports.RemovedStack{{ID: "b", Cover: shotB + ".rw2", Assets: []string{shotB + ".jxl", shotB + ".rw2"}}}
	wantJournal := []ports.Entry{
		{Action: "create", Cover: shotA + ".jxl", Created: "new1"},
		{Action: "regroup", Cover: shotB + "-DxO.dng", Removed: removed, Begun: true}, // before the delete
		{Action: "regroup", Cover: shotB + "-DxO.dng", Removed: removed, Created: "new3"},
		{Action: "recover", Cover: shotC + ".jxl", Stack: "c", OldCover: shotC + ".rw2"},
	}
	if !reflect.DeepEqual(got.journal.entries, wantJournal) {
		t.Errorf("journal = %+v, want %+v", got.journal.entries, wantJournal)
	}
	if !strings.Contains(got.out, "applied: create: 1, regroup: 1, recover: 1; 0 failed") ||
		!strings.Contains(got.out, "undo with: immich-stacker undo journal.jsonl") {
		t.Errorf("output = %s", got.out)
	}
}

func TestApplyContinuesAfterAFailure(t *testing.T) {
	t.Parallel()
	lib := sample()
	lib.failOn = 3 // the regroup deletes the old stack and then fails to create the new one
	got := run(t, lib, Options{Apply: true, FixCovers: true})
	if !errors.Is(got.err, ErrFailedActions) {
		t.Errorf("err = %v, want ErrFailedActions", got.err)
	}
	if len(lib.calls) != 4 {
		t.Errorf("calls = %q, want the last action to be carried out", lib.calls)
	}
	entry := got.journal.outcomes()[1]
	if entry.Error != "boom" || entry.Created != "" || len(entry.Removed) != 1 || entry.Removed[0].Cover != shotB+".rw2" {
		t.Errorf("journal entry = %+v", entry)
	}
	if !strings.Contains(got.errOut, "FAILED [regroup] "+shotB+"-DxO.dng: boom") {
		t.Errorf("error output = %s", got.errOut)
	}
}

func TestApplyWithNothingToDo(t *testing.T) {
	t.Parallel()
	lib := sample()
	lib.sources = lib.sources[5:] // only the shot whose cover differs
	got := run(t, lib, Options{Apply: true})
	if got.err != nil || got.journal.created != 0 || len(lib.calls) != 0 || !strings.Contains(got.out, "nothing to do") {
		t.Errorf("outcome = %+v, calls = %q", got, lib.calls)
	}
}

func TestApplyNeedsAJournal(t *testing.T) {
	t.Parallel()
	lib := sample()
	service := Service{Assets: lib, Stacks: lib, Journals: &memory{fail: true}, Report: NewTextReporter(io.Discard, io.Discard)}
	err := service.Run(t.Context(), Options{Root: "/mnt/photos", Rules: domain.Rules{Gap: 2}, Apply: true})
	if !errors.Is(err, errBoom) || len(lib.calls) != 0 {
		t.Errorf("err = %v, calls = %q; want no change without a journal", err, lib.calls)
	}
}

func TestScope(t *testing.T) {
	t.Parallel()
	t.Run("duplicates and other paths are dropped", func(t *testing.T) {
		t.Parallel()
		foreign := source(shotA + "-b.jxl")
		foreign.Path = "/mnt/photos/2022/Other/" + foreign.FileName
		lib := &library{sources: []domain.Source{source(shotA + ".rw2"), source(shotA + ".rw2"), foreign}}
		got := run(t, lib, Options{PathPrefix: "/mnt/photos/2021/"})
		if !strings.Contains(got.out, "assets in scope      1\n") || !strings.Contains(got.out, "plan                 none\n") {
			t.Errorf("output = %s", got.out)
		}
	})
	t.Run("nothing in scope", func(t *testing.T) {
		t.Parallel()
		if got := run(t, &library{}, Options{}); !errors.Is(got.err, ErrEmptyScope) {
			t.Errorf("err = %v, want ErrEmptyScope", got.err)
		}
	})
	t.Run("read error", func(t *testing.T) {
		t.Parallel()
		lib := sample()
		lib.readErr = errBoom
		if got := run(t, lib, Options{Apply: true}); !errors.Is(got.err, errBoom) || len(lib.calls) != 0 {
			t.Errorf("err = %v, calls = %q", got.err, lib.calls)
		}
	})
}

func TestUndo(t *testing.T) {
	t.Parallel()
	entries := []ports.Entry{
		{Action: "create", Created: "new1"},
		{Action: "create", Created: "gone"},
		{Action: "recover", Stack: "c", OldCover: "old"},
		{Action: "recover", Stack: "c", OldCover: "old", Error: "boom"},
		{Action: "regroup", Removed: []ports.RemovedStack{{Cover: "b", Assets: []string{"a", "b"}}}, Error: "boom"},
	}
	lib := &library{stacks: []domain.Stack{{ID: "new1"}, {ID: "c"}}}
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

// crashing stops the program, as a crash would, before the change with this number.
type crashing struct {
	*library
	before int
}

type crash struct{}

func (e *crashing) DeleteStack(ctx context.Context, id string) error {
	e.check()
	return e.library.DeleteStack(ctx, id)
}

func (e *crashing) CreateStack(ctx context.Context, ids []string) (string, error) {
	e.check()
	return e.library.CreateStack(ctx, ids)
}

func (e *crashing) check() {
	if len(e.calls)+1 == e.before {
		panic(crash{})
	}
}

// The sample is changed by a create, then by a delete and a create for the regroup.
func TestUndoAfterACrash(t *testing.T) {
	t.Parallel()
	const old, first, second = shotB + ".rw2", "new1", "new2"
	regrouped := domain.Stack{ID: second, Assets: []string{old, shotB + ".jxl", shotB + "-DxO.dng"}}
	kept := domain.Stack{ID: "b", Cover: old, Assets: []string{old, shotB + ".jxl"}}
	restore := "create " + old + " " + shotB + ".jxl"
	for _, tt := range []struct {
		name   string
		before int
		stacks []domain.Stack // what the crash leaves
		want   []string
	}{
		{"before the delete", 2, []domain.Stack{{ID: first}, kept}, []string{"delete " + first}},
		{"after the delete", 3, []domain.Stack{{ID: first}}, []string{restore, "delete " + first}},
		{"before the ID was written", 3, []domain.Stack{{ID: first}, regrouped}, []string{"delete " + second, restore, "delete " + first}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lib := &crashing{library: sample(), before: tt.before}
			journal := &memory{}
			service := Service{Assets: lib, Stacks: lib, Journals: journal, Report: NewTextReporter(io.Discard, io.Discard)}
			func() {
				defer func() {
					if _, ok := recover().(crash); !ok {
						t.Error("the run did not crash")
					}
				}()
				_ = service.Run(t.Context(), Options{Root: "/mnt/photos", Rules: domain.Rules{Gap: 2}, Apply: true})
			}()
			if len(journal.entries) == 0 {
				t.Fatal("empty journal")
			}
			journal.entries[0].Created = first
			after := &library{stacks: tt.stacks}
			service.Stacks = after
			if err := service.Undo(t.Context(), journal.entries); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(after.calls, tt.want) {
				t.Errorf("calls = %q, want %q", after.calls, tt.want)
			}
		})
	}
}

// A finished regroup has two lines, but is undone once.
func TestUndoOfAWholeRun(t *testing.T) {
	t.Parallel()
	entries := run(t, sample(), Options{Apply: true, FixCovers: true}).journal.entries
	regrouped := []string{shotB + "-DxO.dng", shotB + ".jxl", shotB + ".rw2"}
	lib := &library{stacks: []domain.Stack{{ID: "new1"}, {ID: "new3", Assets: regrouped}, {ID: "c"}}}
	service := Service{Stacks: lib, Report: NewTextReporter(io.Discard, io.Discard)}
	if err := service.Undo(t.Context(), entries); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"cover c " + shotC + ".rw2", "delete new3", "create " + shotB + ".rw2 " + shotB + ".jxl", "delete new1",
	}
	if !slices.Equal(lib.calls, want) {
		t.Errorf("calls = %q, want %q", lib.calls, want)
	}
}
