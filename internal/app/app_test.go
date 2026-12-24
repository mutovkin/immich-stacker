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

func (l *library) Stack(_ context.Context, id string) (domain.Stack, error) {
	for _, stack := range l.stacks {
		if stack.ID == id {
			return stack, nil
		}
	}
	return domain.Stack{}, ports.ErrNoStack
}

func (l *library) StackOf(_ context.Context, file string) (string, error) {
	for _, stack := range l.stacks {
		if slices.Contains(stack.Assets, file) {
			return stack.ID, nil
		}
	}
	return "", nil
}

func (l *library) change(format string, args ...any) error {
	l.calls = append(l.calls, fmt.Sprintf(format, args...))
	if len(l.calls) == l.failOn {
		return errBoom
	}
	return nil
}

func (l *library) CreateStack(_ context.Context, ids []string) (string, error) {
	err := l.change("create %s", strings.Join(ids, " "))
	if err != nil {
		return "", err
	}
	return fmt.Sprint("new", len(l.calls)), nil
}

func (l *library) SetCover(_ context.Context, stack, asset string) error {
	return l.change("cover %s %s", stack, asset)
}

func (l *library) DeleteStack(_ context.Context, stack string) error {
	return l.change("delete %s", stack)
}

// memory is a journal store that keeps its entries.
type memory struct {
	door
	entries []ports.Entry
	created int
	fail    bool
}

func (m *memory) Journals() iter.Seq2[[]ports.Entry, error] {
	return func(func([]ports.Entry, error) bool) {}
}

func (m *memory) Create(bool) (ports.Journal, error) {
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
			source(shotA + ".rw2"), source(shotA + ".jpg"),
			source(shotB + ".rw2"), source(shotB + ".jpg"), source(shotB + "-DxO.dng"),
			source(shotC + ".rw2"), source(shotC + ".jpg"),
		},
		stacks: []domain.Stack{
			{ID: "b", Cover: shotB + ".rw2", Assets: []string{shotB + ".rw2", shotB + ".jpg"}},
			{ID: "c", Cover: shotC + ".rw2", Assets: []string{shotC + ".rw2", shotC + ".jpg"}},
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
        EV   ?    camera JPEG   20210906-120500-P1000050.jpg
        EV   ?    camera RAW    20210906-120500-P1000050.rw2
  [conflict] 2 files, cover: 20210906-120000-P1000001.jpg
      * EV   ?    camera JPEG   20210906-120000-P1000001.jpg
        EV  6.64  camera RAW    20210906-120000-P1000001.rw2
  [conflict] existing stack(s) a mix in other files; left alone: 20210906-120000-P1000001.jpg
  [cover-differs] stack c keeps its cover; this tool would pick 20210906-121000-P1000090.jpg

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
		"create " + shotA + ".jpg " + shotA + ".rw2",
		"delete b",
		"create " + shotB + "-DxO.dng " + shotB + ".jpg " + shotB + ".rw2",
		"cover c " + shotC + ".jpg",
	}
	if !slices.Equal(lib.calls, want) {
		t.Errorf("calls = %q, want %q", lib.calls, want)
	}
	removed := []ports.RemovedStack{{ID: "b", Cover: shotB + ".rw2", Assets: []string{shotB + ".jpg", shotB + ".rw2"}}}
	pair, three := []string{shotA + ".jpg", shotA + ".rw2"}, []string{shotB + "-DxO.dng", shotB + ".jpg", shotB + ".rw2"}
	wantJournal := []ports.Entry{ // each change has a line before and one after it
		{Action: "create", Cover: shotA + ".jpg", Assets: pair, Begun: true},
		{Action: "create", Cover: shotA + ".jpg", Assets: pair, Created: "new1"},
		{Action: "regroup", Cover: shotB + "-DxO.dng", Removed: removed, Assets: three, Begun: true},
		{Action: "regroup", Cover: shotB + "-DxO.dng", Removed: removed, Assets: three, Created: "new3"},
		{Action: "recover", Cover: shotC + ".jpg", Stack: "c", OldCover: shotC + ".rw2", NewCover: shotC + ".jpg", Begun: true},
		{Action: "recover", Cover: shotC + ".jpg", Stack: "c", OldCover: shotC + ".rw2", NewCover: shotC + ".jpg"},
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
		foreign := source(shotA + "-b.jpg")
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
