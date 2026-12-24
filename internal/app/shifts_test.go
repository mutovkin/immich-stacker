package app

import (
	"encoding/json/jsontext"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// views are pictures that hold only the direction of the camera, as a number in percent of a width.
type views struct{}

type view float64

func (views) Method() int { return 1 }

func (views) Read(data []byte, _ float64) (ports.Picture, error) {
	direction, err := strconv.Atoi(string(data))
	return view(direction) / 100, err
}

func (v view) ShiftTo(next ports.Picture) domain.Shift {
	return domain.Shift{Right: float64(next.(view) - v), Match: 12} //nolint:forcetypeassert // made above
}

// panorama is a library with a photo for each direction, five seconds apart.
type panorama struct {
	*testing.T
	*server
	folder   *fakeFolder
	store    *fakeStore
	journals *shelf
}

func newPanorama(t *testing.T, directions ...string) *panorama {
	t.Helper()
	p := &panorama{
		T: t, server: &server{library: &library{}}, folder: &fakeFolder{files: map[string]fakeFile{}},
		store: &fakeStore{files: map[string]ports.File{}, tags: map[string]map[string]jsontext.Value{}}, journals: &shelf{},
	}
	for _, direction := range directions {
		p.add(direction)
	}
	return p
}

func (p *panorama) add(direction string) {
	number := len(p.sources)
	taken := time.Date(2021, 9, 6, 12, 0, 5*number, 0, time.UTC)
	name := fmt.Sprintf("%s-P%d.rw2", taken.Format("20060102-150405"), 1000001+number)
	src := source(name)
	src.DateTimeOriginal = taken.Format(time.RFC3339)
	p.sources = append(p.sources, src)
	path := strings.TrimPrefix(src.Path, "/mnt/photos/")
	p.folder.files[path] = fakeFile{content: name + direction}
	p.store.tags[path] = map[string]jsontext.Value{
		"Panasonic:BurstMode": jsontext.Value("0"), "IFD1:ThumbnailOffset": jsontext.Value(strconv.Itoa(len(name))),
		"IFD1:ThumbnailLength": jsontext.Value(strconv.Itoa(len(direction))),
	}
}

// run applies the plan and returns the sizes of the stacks and the report.
func (p *panorama) run() (stacks []int, report string) {
	p.Helper()
	var out strings.Builder
	service := serviceOf(p.server, p.journals)
	service.Report = NewTextReporter(&out, io.Discard)
	service.Scanner = &Scanner{
		Folder: p.folder, Store: p.store, NewReader: func() ports.TagReader { return p.folder }, Pictures: views{}, Report: service.Report,
	}
	err := service.Run(p.Context(), Options{
		Root: "/mnt/photos", Apply: true, Scan: ScanOptions{Workers: 2},
		Rules: domain.Rules{Gap: 2, CameraTags: true, QuickShotPause: time.Second / 2, Sweeps: domain.Sweeps{
			Positions: 4, Movement: 0.5, Drift: 0.06, Step: 3, Pause: 30 * time.Second,
		}},
	})
	if err != nil {
		p.Fatal(err)
	}
	for _, stack := range p.stacks {
		stacks = append(stacks, len(stack.Assets))
	}
	return stacks, out.String()
}

func TestRunFindsAPanorama(t *testing.T) {
	t.Parallel()
	p := newPanorama(t, "10", "35", "60", "85", "11")
	stacks, report := p.run()
	if !slices.Equal(stacks, []int{4}) || !strings.Contains(report, "panoramas found      1 by their pictures (0 shots without a picture)\n") {
		t.Errorf("stacks = %v, report = %s", stacks, report)
	}
	if want := p.sources[1].ID; p.stacks[0].Cover != want {
		t.Errorf("cover = %s, want %s", p.stacks[0].Cover, want)
	}
	if last := p.journals.last(); !last[len(last)-1].Panorama {
		t.Error("the journal does not say that the stack is a panorama")
	}
	read := p.folder.parts
	if again, _ := p.run(); !slices.Equal(again, stacks) || p.folder.parts != read {
		t.Errorf("second run: stacks = %v, %d pictures read", again, p.folder.parts-read)
	}
}

func TestRunWithPicturesThatCannotBeRead(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(p *panorama, path string){
		"damaged": func(p *panorama, path string) {
			content := p.folder.files[path].content
			p.folder.files[path] = fakeFile{content: content[:len(content)-2] + "xx"}
		},
		"cut off": func(p *panorama, path string) {
			p.store.tags[path]["IFD1:ThumbnailLength"] = jsontext.Value("500")
		},
		"none": func(p *panorama, path string) { delete(p.store.tags[path], "IFD1:ThumbnailLength") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPanorama(t, "10", "35", "60", "85", "99", "99")
			change(p, strings.TrimPrefix(p.sources[2].Path, "/mnt/photos/"))
			for range 2 { // the second run tries again
				if stacks, report := p.run(); len(stacks) != 0 || !strings.Contains(report, "(1 shots without a picture)") {
					t.Errorf("stacks = %v, report = %s", stacks, report)
				}
			}
		})
	}
}

// A picture of a file that changed after the scan must not be kept for the content before.
func TestRunWithAFileThatChangesMeanwhile(t *testing.T) {
	t.Parallel()
	p := newPanorama(t, "10", "35", "60", "85")
	path := strings.TrimPrefix(p.sources[3].Path, "/mnt/photos/")
	p.store.whenListed = func() {
		p.folder.files[path] = fakeFile{content: p.folder.files[path].content + " and more"}
	}
	if stacks, _ := p.run(); len(stacks) != 0 || len(p.store.shifts) != 2 {
		t.Errorf("stacks = %v, %d comparisons kept, want 2", stacks, len(p.store.shifts))
	}
}

func TestDissolvedPanoramas(t *testing.T) {
	t.Parallel()
	dissolve := func(p *panorama) { p.stacks = nil }
	undo := func(p *panorama) {
		if err := serviceOf(p.server, p.journals).Undo(p.Context(), p.journals.last()); err != nil {
			p.Fatal(err)
		}
	}
	extend := func(p *panorama) {
		p.add("110")
		if stacks, _ := p.run(); !slices.Equal(stacks, []int{5}) {
			p.Fatalf("extended: %v", stacks)
		}
	}
	for name, tt := range map[string]struct {
		steps []func(*panorama)
		want  []int
	}{
		"kept":                       {nil, []int{4}},
		"dissolved in Immich":        {[]func(*panorama){dissolve}, nil},
		"undone":                     {[]func(*panorama){undo}, nil},
		"extended":                   {[]func(*panorama){extend}, []int{5}},
		"extended and dissolved":     {[]func(*panorama){extend, dissolve}, nil},
		"extension undone":           {[]func(*panorama){extend, undo}, []int{4}},
		"extension undone, then all": {[]func(*panorama){extend, undo, dissolve}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPanorama(t, "10", "35", "60", "85")
			if stacks, _ := p.run(); !slices.Equal(stacks, []int{4}) {
				t.Fatalf("first run: %v", stacks)
			}
			for _, step := range tt.steps {
				step(p)
			}
			for range 2 {
				if stacks, _ := p.run(); !slices.Equal(stacks, tt.want) {
					t.Errorf("stacks = %v, want %v", stacks, tt.want)
				}
			}
		})
	}
}
