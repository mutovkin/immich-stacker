package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// town is a photo library that notes when its assets change, and answers like Immich what is new.
type town struct {
	*server
	unread map[string]bool // photos whose metadata was not read yet
	down   error           // answer to every question
	slow   time.Duration   // time for the list of assets
	whole  []time.Time     // when the list of assets was asked for
	short  []time.Time     // when only the changes were asked for
	status ports.Status
	turn   sync.Mutex
	create func() // called before a stack is made
	listed func() // called after the list of assets was read
}

// meet tells the race detector that the test and the service take turns: one sleeps while the other works.
func (l *town) meet() {
	l.turn.Lock()
	defer l.turn.Unlock()
}

func (l *town) touch(ids ...string) {
	l.sources = slices.Clone(l.sources)
	for i := range l.sources {
		if slices.Contains(ids, l.sources[i].ID) {
			l.sources[i].UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		}
	}
}

// arrive adds photos that were taken in one place.
func (l *town) arrive(names ...string) {
	for _, name := range names {
		src := source(name)
		src.AddedAt = time.Now().UTC().Format(time.RFC3339)
		l.sources = append(slices.Clone(l.sources), src)
	}
	l.touch(names...)
}

func (l *town) photos(ctx context.Context, wanted func(domain.Source) bool) iter.Seq2[domain.Source, error] {
	return func(yield func(domain.Source, error) bool) {
		if l.down != nil {
			yield(domain.Source{}, l.down)
			return
		}
		for _, src := range l.sources {
			if wanted(src) && !yield(src, ctx.Err()) {
				return
			}
		}
	}
}

func (l *town) Assets(ctx context.Context, _ string) iter.Seq2[domain.Source, error] {
	l.whole = append(l.whole, time.Now())
	select {
	case <-time.After(l.slow):
	case <-ctx.Done():
	}
	l.meet()
	list := l.photos(ctx, func(src domain.Source) bool { return !l.unread[src.ID] })
	return func(yield func(domain.Source, error) bool) {
		list(yield)
		if l.listed != nil {
			l.listed()
			l.listed = nil
		}
	}
}

func (l *town) Changed(ctx context.Context, _ string, since time.Time) iter.Seq2[domain.Source, error] {
	l.short = append(l.short, time.Now())
	return l.photos(ctx, func(src domain.Source) bool { return !l.unread[src.ID] && !parseTime(src.UpdatedAt).Before(since) })
}

func (l *town) Unread(ctx context.Context, _ string) iter.Seq2[domain.Source, error] {
	return l.photos(ctx, func(src domain.Source) bool { return l.unread[src.ID] })
}

func (l *town) CreateStack(ctx context.Context, ids []string) (string, error) {
	if l.create != nil {
		l.create()
	}
	l.touch(ids...)
	return l.server.CreateStack(ctx, ids)
}

func (l *town) WriteStatus(status ports.Status) error { l.meet(); l.status = status; return nil }
func (l *town) Status() (ports.Status, error)         { return l.status, nil }

// day is a service in a bubble with its own time, which begins at midnight.
type day struct {
	*testing.T
	*town
	journals *shelf
	keeper   Keeper
	folder   *fakeFolder
	store    *fakeStore
	log      strings.Builder
	stop     context.CancelFunc
	ended    chan error
}

// inADay runs the test with a service for some photos that were not started yet.
func inADay(t *testing.T, test func(*day), names ...string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		d := &day{T: t, town: &town{server: &server{library: &library{}}, unread: map[string]bool{}}, journals: &shelf{}}
		d.arrive(names...)
		time.Sleep(time.Minute)
		service := serviceOf(d.server, d.journals)
		service.Assets, service.Stacks, service.Watcher = d.town, d.town, d.town
		d.keeper = Keeper{
			Service: service, Options: allChanges, Times: Times{Interval: time.Hour, Complete: 24 * time.Hour, Timeout: 6 * time.Hour},
			Status: d.town, Report: NewServiceReporter(slog.New(slog.NewJSONHandler(&d.log, nil)), 8),
		}
		d.keeper.Options.FixCovers = false
		test(d)
		if d.stop != nil {
			d.end()
		}
	})
}

// scan gives the service a photo folder and a database.
func (d *day) scan(folder *fakeFolder, store *fakeStore) {
	d.folder, d.store = folder, store
	d.keeper.Connect = func(_ context.Context, work func(Scanner, ScanOptions) error) error {
		return work(Scanner{Folder: folder, Store: store, NewReader: func() ports.TagReader { return folder }}, ScanOptions{Workers: 2})
	}
}

func (d *day) serve() {
	ctx, stop := context.WithCancel(d.Context())
	d.stop, d.ended = stop, make(chan error, 1)
	go func() { d.ended <- d.keeper.Serve(ctx) }()
	synctest.Wait()
}

func (d *day) end() {
	d.Helper()
	d.stop()
	if err := <-d.ended; err != nil {
		d.Errorf("the service ended with %v", err)
	}
	d.stop = nil
}

func (d *day) pass(duration time.Duration) {
	d.meet()
	time.Sleep(duration)
	synctest.Wait()
}

// events returns the messages since the last call, each with some of its fields.
func (d *day) events(fields ...string) string {
	d.Helper()
	var list []string
	for line := range strings.Lines(d.log.String()) {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			d.Fatal(err)
		}
		text := fmt.Sprint(event["msg"])
		for _, field := range fields {
			if value, ok := event[field]; ok {
				text += fmt.Sprintf(" %s=%v", field, value)
			}
		}
		list = append(list, text)
	}
	d.log.Reset()
	return strings.Join(list, "\n")
}

func (d *day) wantEvents(want string, fields ...string) {
	d.Helper()
	if got := d.events(fields...); got != want {
		d.Errorf("log:\n%s\nwant:\n%s", got, want)
	}
}

// wantAsked checks how often all assets were read, and how often only the changes.
func (d *day) wantAsked(whole, short int) {
	d.Helper()
	if len(d.whole) != whole || len(d.short) != short {
		d.Errorf("%d lists of assets and %d questions for changes, want %d and %d", len(d.whole), len(d.short), whole, short)
	}
	d.whole, d.short = nil, nil
}

func (d *day) wantStacks(sizes ...int) {
	d.Helper()
	var got []int
	for _, stack := range d.stacks {
		got = append(got, len(stack.Assets))
	}
	if !slices.Equal(got, sizes) {
		d.Errorf("stacks with %v files, want %v", got, sizes)
	}
}

var pairA, pairB = []string{shotA + ".rw2", shotA + ".jpg"}, []string{shotB + ".rw2", shotB + ".jpg"}

func TestServiceStacksNewPhotos(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.serve()
		d.wantStacks(2)
		d.wantAsked(1, 0)
		d.wantEvents("service started\nplan ready\nchanges applied")

		d.pass(time.Hour) // the new stack is a change of the library
		d.wantAsked(1, 1)
		d.wantEvents("nothing to do")

		d.pass(3 * time.Hour)
		d.wantAsked(0, 3)
		d.wantEvents("nothing new\nnothing new\nnothing new")

		d.pass(time.Minute)
		d.arrive(pairB...)
		d.wantStacks(2)
		d.pass(time.Hour)
		d.wantStacks(2, 2)
		d.end()
		d.wantEvents("plan ready\nchanges applied\nservice stopped")
	}, pairA...)
}

func TestServiceLooksAtEverythingOnceADay(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.serve()
		d.pass(time.Hour)
		d.wantAsked(2, 1)
		d.pass(23 * time.Hour)
		d.wantAsked(0, 23)
		d.pass(time.Hour) // a day after the complete run of the first hour
		d.wantAsked(1, 0)
		d.pass(23 * time.Hour)
		d.wantAsked(0, 23)
	}, pairA...)
}

func TestServiceIgnoresNewsOutsideTheScope(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.keeper.Options.PathPrefix = "/mnt/photos/2021/"
		d.serve()
		d.pass(time.Hour)
		d.wantAsked(2, 1)
		d.arrive("other.jpg")
		d.sources[len(d.sources)-1].Path = "/mnt/photos/2022/other.jpg"
		d.pass(time.Hour)
		d.wantAsked(0, 1)
	}, pairA...)
}

// An asset can change while the list is read, after its page. The next search has to find it.
func TestServiceSeesChangesDuringTheList(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.arrive(pairB[0], "20210906-150000-P1000300.rw2")
		d.serve()
		d.pass(2 * time.Hour)
		d.wantAsked(2, 2)
		d.slow = 20 * time.Minute
		d.arrive("20210906-160000-P1000400.rw2")
		d.pass(time.Hour + 10*time.Minute) // in the middle of the list
		d.arrive("late.jpg")
		d.sources = d.sources[:len(d.sources)-1] // too late for its page
		late := source("late.jpg")
		late.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		d.pass(9 * time.Minute)
		d.touch("20210906-160000-P1000400.rw2") // newer, and in the list
		d.pass(2 * time.Minute)
		d.slow = 0
		d.wantAsked(1, 1)
		d.sources = append(slices.Clone(d.sources), late)
		d.pass(time.Hour)
		d.wantAsked(1, 1)
	}, pairA...)
}

func TestServiceReadsOnlyNewFiles(t *testing.T) {
	t.Parallel()
	lib, folder, store := bracketed()
	var names []string
	for _, src := range lib.sources {
		names = append(names, src.FileName)
	}
	inADay(t, func(d *day) {
		d.scan(folder, store)
		d.keeper.Options.Rules.CameraTags = true
		var hidden fakeFile
		steps := []struct {
			name         string
			change       func()
			whole, reads int
		}{
			{"nothing", func() {}, 0, 0},
			{"new sidecar", func() { folder.files["2021/A/x.xmp"] = fakeFile{content: "stars"} }, 1, 1},
			{"rating changed", func() { folder.files["2021/A/x.xmp"] = fakeFile{content: "more stars"} }, 1, 1},
			{"damaged file", func() { folder.files["2021/A/y.jpg"] = fakeFile{content: "damaged"} }, 1, 1},
			{"it is still damaged", func() {}, 0, 0},
			{"it was repaired", func() { folder.files["2021/A/y.jpg"] = fakeFile{content: "good"} }, 1, 1},
			{"file removed", func() { delete(folder.files, "2021/A/y.jpg") }, 1, 0},
			{"a folder cannot be read", func() { folder.locked = []string{"2022"} }, 1, 0},
			{"it still cannot", func() {}, 0, 0},
			{"another folder cannot be read", func() { folder.locked = []string{"2022", "2023"} }, 1, 0},
			{"another one instead", func() { folder.locked = []string{"2022", "2024"} }, 1, 0},
			{"a file is gone, perhaps", func() { hidden = folder.files["2021/A/x.xmp"]; delete(folder.files, "2021/A/x.xmp") }, 0, 0},
			{"it is back", func() { folder.files["2021/A/x.xmp"] = hidden }, 0, 0},
			{"one can again", func() { folder.locked = []string{"2024"} }, 1, 0},
			{"all can again", func() { folder.locked = nil }, 1, 0},
			{"nothing again", func() {}, 0, 0},
		}
		d.serve()
		d.wantStacks(3)
		d.pass(time.Hour)
		d.wantAsked(2, 1)
		folder.read = nil
		for _, step := range steps {
			step.change()
			d.pass(time.Hour)
			if len(d.whole) != step.whole || len(folder.read) != step.reads {
				d.Errorf("%s: %d lists of assets, files read %q; want %d and %d files", step.name, len(d.whole), folder.read, step.whole, step.reads)
			}
			d.whole, folder.read = nil, nil
		}
		if len(d.short) != len(steps) {
			d.Errorf("%d questions for changes in %d hours", len(d.short), len(steps))
		}
		files := folder.files
		folder.files = nil // the drive is gone
		d.events()
		d.pass(time.Hour)
		d.wantEvents("run failed error=no images found, but the last scan had 4: is the photo folder mounted?", "error")
		folder.files = files
		d.pass(time.Minute)
		d.wantEvents("nothing to do")
	}, names...)
}

func TestLongRun(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.slow = 90 * time.Minute
		start := time.Now()
		d.serve()
		d.pass(4 * time.Hour)
		var got []time.Duration
		for _, at := range d.whole {
			got = append(got, at.Sub(start))
		}
		// The first run makes a stack, so the second one is complete. The third has no news.
		if !slices.Equal(got, []time.Duration{0, 90 * time.Minute}) || len(d.short) == 0 || d.short[0].Sub(start) != 90*time.Minute || d.short[1].Sub(start) != 180*time.Minute {
			d.Errorf("lists of assets after %v, questions at %v", got, d.short)
		}
	}, pairA...)
}

func TestServiceAfterFailures(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.down = errBoom
		d.serve()
		d.pass(4*time.Hour + 30*time.Second)
		var waits []string
		total := 0
		for line := range strings.Lines(d.events("next_run_in", "failures_in_a_row")) {
			if wait, ok := strings.CutPrefix(strings.TrimSpace(line), "run failed next_run_in="); ok {
				waits = append(waits, wait)
				total++
			}
		}
		want := []string{
			"1m0s failures_in_a_row=1", "2m0s failures_in_a_row=2", "4m0s failures_in_a_row=3", "8m0s failures_in_a_row=4",
			"16m0s failures_in_a_row=5", "32m0s failures_in_a_row=6", "1h0m0s failures_in_a_row=7", "1h0m0s failures_in_a_row=8", "1h0m0s failures_in_a_row=9",
		}
		if !slices.Equal(waits, want) {
			d.Errorf("pauses = %q", waits)
		}
		if err := Health(d.status, time.Now()); err == nil || err.Error() != fmt.Sprintf("the last %d runs failed: Immich API: boom", total) {
			d.Errorf("health = %v", err)
		}
		d.down = nil
		d.pass(time.Hour)
		d.wantStacks(2)
		if err := Health(d.status, time.Now()); err != nil {
			d.Errorf("health after the failures = %v", err)
		}
	}, pairA...)
}

// A run after a failed one is complete, even if nothing seems to be new.
func TestCompleteRunAfterAFailure(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.serve()
		d.pass(2 * time.Hour)
		d.wantAsked(2, 2)
		d.down = errBoom
		d.pass(time.Hour)
		d.down = nil
		d.wantAsked(0, 1)
		d.pass(time.Minute)
		d.wantAsked(1, 0)
	}, pairA...)
}

func TestFailedChangesAreTriedAgain(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.dieAt, d.refuse = 1, true
		d.serve()
		d.wantStacks()
		d.wantEvents("service started\nplan ready\nchange failed error=refused\nchanges applied failed=1\nrun failed error=some actions failed", "failed", "error")
		d.pass(time.Minute)
		d.wantStacks(2)
	}, pairA...)
}

func TestRunThatHangs(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.slow = 1000 * time.Hour
		d.serve()
		d.pass(6*time.Hour - time.Second)
		if err := Health(d.status, time.Now()); err != nil {
			d.Errorf("health of a long run = %v", err)
		}
		d.events()
		d.slow = 0
		d.pass(2 * time.Second)
		d.wantEvents("run failed error=the run was stopped after 6h0m0s", "error")
		d.pass(time.Minute)
		d.wantStacks(2)
	}, pairA...)
}

func TestServiceBesideAnotherRun(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.journals.taken = true
		d.serve()
		d.wantEvents("service started\nanother run is in progress next_run_in=1h0m0s", "next_run_in")
		d.pass(3 * time.Hour)
		if d.status.Failures != 0 || d.status.Error != "" {
			d.Errorf("status = %+v", d.status)
		}
		d.journals.taken = false
		d.pass(time.Hour)
		d.wantStacks(2)
	}, pairA...)
}

func TestServiceWithoutApply(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.keeper.Options.Apply = false
		d.serve()
		d.pass(time.Hour)
		d.wantEvents("service started apply=false\nplan ready\ndry run finished\nnothing new", "apply")
		if d.changes > 0 || len(d.journals.journals) > 0 || d.journals.locks > 0 {
			d.Error("a dry run changed something")
		}
	}, pairA...)
}

func TestDissolvedStacks(t *testing.T) {
	t.Parallel()
	attended := func(d *day) {
		service := d.keeper.Service
		if err := service.Run(d.Context(), d.keeper.Options); err != nil {
			d.Fatal(err)
		}
	}
	for name, tt := range map[string]struct {
		change func(d *day)
		want   []int // files of the stacks after the next run of the service
	}{
		"dissolved in Immich": {func(d *day) { d.stacks = nil }, nil},
		"undone": {func(d *day) {
			if err := d.keeper.Service.Undo(d.Context(), d.journals.journals[0].entries); err != nil {
				d.Fatal(err)
			}
		}, nil},
		"a file was taken out": {func(d *day) {
			d.stacks = []domain.Stack{{ID: d.stacks[0].ID, Cover: d.stacks[0].Cover, Assets: d.stacks[0].Assets[:2]}}
		}, []int{2}},
		"another version arrives": {func(d *day) {
			d.stacks = nil
			d.arrive(shotA + "-DxO.dng")
		}, []int{4}},
		"a person wants it back": {func(d *day) {
			d.stacks = nil
			attended(d)
		}, []int{3}},
		"nothing happened": {func(*day) {}, []int{3}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inADay(t, func(d *day) {
				d.serve()
				d.wantStacks(3)
				d.pass(30 * time.Minute)
				tt.change(d)
				d.touch(pairA[0])
				d.events()
				d.pass(time.Hour)
				d.wantStacks(tt.want...)
				left := 0
				if len(tt.want) == 0 || tt.want[0] == 2 {
					left = 1
				}
				if got := d.events("dissolved"); !strings.HasSuffix(got, fmt.Sprintf("dissolved=%d", left)) {
					d.Errorf("log = %s", got)
				}
			}, append(slices.Clone(pairA), shotA+".jxl")...)
		})
	}
}

// The frames of a bracket get their metadata one after the other.
func TestPhotosWithoutMetadataWait(t *testing.T) {
	t.Parallel()
	const last = "20210906-120001-P1000003.rw2"
	frames := []string{shotA + ".rw2", "20210906-120001-P1000002.rw2", last}
	inADay(t, func(d *day) {
		for i := range d.sources {
			d.sources[i].DateTimeOriginal = fmt.Sprintf("2021-09-06T12:00:00.%dZ", i*3)
			d.sources[i].ExposureTime, d.sources[i].FNumber, d.sources[i].ISO, d.sources[i].Model = []string{"1/60", "1/30", "1/125"}[i], 4, 100, "G9"
		}
		d.arrive(pairB...)
		for i := len(d.sources) - 2; i < len(d.sources); i++ { // in another album
			d.sources[i].Path = strings.Replace(d.sources[i].Path, "/A/", "/B/", 1)
		}
		d.unread[frames[1]], d.unread[last] = true, true
		d.serve()
		d.wantStacks(2)
		d.wantEvents("service started\nplan ready\nchanges applied waiting=0 photos_without_metadata=2", "waiting", "photos_without_metadata")
		delete(d.unread, frames[1])
		d.touch(frames[1])
		d.pass(time.Hour)
		d.wantStacks(2)
		d.wantEvents("nothing to do waiting=1 photos_without_metadata=1", "waiting", "photos_without_metadata")
		delete(d.unread, last)
		d.touch(last)
		d.pass(time.Hour)
		d.wantStacks(2, 3)
	}, frames...)
}

// A third file of a shot is imported, or its metadata is read, while the service reads the list.
func TestPhotosThatArriveDuringTheList(t *testing.T) {
	t.Parallel()
	const third = shotA + ".jxl"
	for name, wasThere := range map[string]bool{"imported": false, "read": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inADay(t, func(d *day) {
				if wasThere {
					d.arrive(third)
				}
				d.unread[third] = true
				d.listed = func() {
					if wasThere {
						delete(d.unread, third)
						d.touch(third)
						return
					}
					d.arrive(third)
				}
				d.serve()
				d.wantStacks()
				delete(d.unread, third)
				d.pass(time.Minute)
				d.touch(third)
				d.pass(time.Hour)
				d.wantStacks(3)
			}, pairA...)
		})
	}
}

// A change can become visible after a newer one.
func TestServiceSeesLateChanges(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.pass(time.Hour)
		d.arrive("20210906-150000-P1000300.rw2")
		d.serve()
		d.pass(time.Hour)
		d.wantAsked(1, 1)
		late := source("late.jpg")
		late.UpdatedAt = time.Now().Add(-time.Hour - 3*time.Minute).UTC().Format(time.RFC3339)
		d.sources = append(slices.Clone(d.sources), late)
		d.pass(time.Hour)
		d.wantAsked(1, 1)
	})
}

// Something is wrong with a photo whose metadata is not read in a day.
func TestPhotosDoNotWaitForever(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.arrive("20210906-170000-P1000500.rw2")
		d.unread["20210906-170000-P1000500.rw2"] = true
		d.pass(time.Minute)
		d.serve()
		d.pass(23 * time.Hour)
		d.wantStacks()
		d.pass(2 * time.Hour)
		d.wantStacks(2)
	}, pairA...)
}

func TestStopOfTheService(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.arrive(pairB...)
		d.create = func() { d.stop() }
		d.serve()
		if err := <-d.ended; err != nil {
			d.Errorf("the service ended with %v", err)
		}
		d.stop = nil
		d.wantStacks(2)
		d.wantEvents("service started\nplan ready\nchanges applied\nservice stopped")
		if err := d.keeper.Service.Undo(d.Context(), d.journals.last()); err != nil {
			d.Error(err)
		}
		d.wantStacks()
	}, pairA...)
}

func TestLogOfManyProblems(t *testing.T) {
	t.Parallel()
	lib, folder, store := bracketed()
	for i := range 500 {
		folder.files[fmt.Sprintf("2021/A/%d.jpg", i)] = fakeFile{content: "damaged"}
		lib.sources = append(lib.sources, source(fmt.Sprintf("20210907-120000-P1%06d.rw2", i)), source(fmt.Sprintf("20210907-120000-P1%06d.jxl", i)))
	}
	inADay(t, func(d *day) {
		d.sources = lib.sources
		d.scan(folder, store)
		d.keeper.Service.Stacks = refusing{d.town}
		d.serve()
		lines := strings.Split(d.events("failed", "problems", "unreadable_files"), "\n")
		if len(lines) > 20 {
			d.Errorf("%d lines: %q", len(lines), lines)
		}
		if want := "changes applied failed=500 problems=1000 unreadable_files=500"; !slices.Contains(lines, want) {
			d.Errorf("log = %q, want %q", lines, want)
		}
	})
}

// refusing is a library that makes no stacks.
type refusing struct{ *town }

func (refusing) CreateStack(context.Context, []string) (string, error) { return "", ports.ErrRefused }

func TestProgressOfTheService(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var out strings.Builder
		report := NewServiceReporter(slog.New(slog.NewJSONHandler(&out, nil)), 8)
		report.started(Options{})
		for range 600 {
			time.Sleep(time.Second)
			report.progress(1, 2)
			report.scanProgress(scanCounts{})
			report.comparing(1, 2)
		}
		if lines := strings.Count(out.String(), "\n"); lines != 10 {
			t.Errorf("%d lines of progress in ten minutes", lines)
		}
	})
}

func TestHealth(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for name, tt := range map[string]struct {
		status ports.Status
		want   string
	}{
		"waiting":               {ports.Status{Alive: now.Add(-time.Minute)}, ""},
		"in a run":              {ports.Status{Alive: now, Deadline: now.Add(time.Hour)}, ""},
		"one failure":           {ports.Status{Alive: now, Failures: 1, Error: "boom"}, ""},
		"two failures":          {ports.Status{Alive: now, Failures: 2, Error: "boom"}, ""},
		"three failures":        {ports.Status{Alive: now, Failures: 3, Error: "boom"}, "the last 3 runs failed: boom"},
		"no sign of life":       {ports.Status{Alive: now.Add(-121 * time.Second)}, "the service gave no sign of life for 2m1s"},
		"run that never ends":   {ports.Status{Alive: now, Deadline: now.Add(-time.Second)}, "a run hangs and cannot be stopped"},
		"silent during its run": {ports.Status{Alive: now.Add(-time.Hour), Deadline: now.Add(time.Hour)}, "the service gave no sign of life for 1h0m0s"},
	} {
		got := ""
		if err := Health(tt.status, now); err != nil {
			got = err.Error()
		}
		if got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

func TestSignOfLife(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.slow = 2 * time.Hour
		d.serve()
		for range 4 * 60 {
			d.pass(time.Minute)
			if err := Health(d.status, time.Now()); err != nil {
				d.Fatalf("health = %v", err)
			}
		}
		d.end()
		d.pass(3 * time.Minute)
		if Health(d.status, time.Now()) == nil {
			d.Error("the service still gives signs of life after its end")
		}
	}, pairA...)
}

func TestStatusThatCannotBeWritten(t *testing.T) {
	t.Parallel()
	inADay(t, func(d *day) {
		d.keeper.Status = noStatus{d.town}
		d.serve()
		d.pass(time.Hour)
		if got := d.events(); strings.Count(got, "the health status cannot be written") != 1 {
			d.Errorf("log = %s", got)
		}
	}, pairA...)
}

type noStatus struct{ *town }

func (n noStatus) WriteStatus(ports.Status) error { n.meet(); return errors.New("the disk is full") }
func (noStatus) Status() (ports.Status, error)    { return ports.Status{}, ports.ErrNoStatus }
