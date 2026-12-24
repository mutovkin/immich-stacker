package app

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// bracketed is a library with a bracket of three frames that are ten seconds apart, so only
// their tags tell that they belong together.
func bracketed() (*library, *fakeFolder, *fakeStore) {
	lib := &library{}
	folder := &fakeFolder{files: map[string]fakeFile{}}
	store := &fakeStore{files: map[string]ports.File{}, tags: map[string]map[string]jsontext.Value{}}
	for i := range 3 {
		name := fmt.Sprintf("20210906-1200%d0-P100000%d.rw2", i, i+1)
		src := source(name)
		src.DateTimeOriginal = fmt.Sprintf("2021-09-06T12:00:%d0Z", i)
		lib.sources = append(lib.sources, src)
		path := strings.TrimPrefix(src.Path, "/mnt/photos/")
		folder.files[path] = fakeFile{content: name}
		store.tags[path] = map[string]jsontext.Value{
			"Panasonic:BurstMode":      jsontext.Value("2"),
			"Panasonic:SequenceNumber": jsontext.Value(fmt.Sprint(i + 1)),
		}
	}
	return lib, folder, store
}

func runTagged(t *testing.T, lib *library, folder *fakeFolder, store *fakeStore) outcome {
	t.Helper()
	var out, errOut strings.Builder
	report := NewTextReporter(&out, &errOut)
	journal := &memory{}
	err := Service{
		Assets: lib, Stacks: lib, Journals: journal, Report: report,
		Scanner: &Scanner{Folder: folder, Store: store, NewReader: func() ports.TagReader { return folder }, Report: report},
	}.Run(t.Context(), Options{
		Root: "/mnt/photos", Rules: domain.Rules{Gap: 2, CameraTags: true, QuickShotPause: time.Second / 2, Panoramas: true, PanoramaGap: time.Minute},
		Apply: true, Scan: ScanOptions{Workers: 2, Show: 8},
	})
	return outcome{out.String(), errOut.String(), journal, err}
}

func TestRunReadsNewFilesFirst(t *testing.T) {
	t.Parallel()
	lib, folder, store := bracketed()
	got := runTagged(t, lib, folder, store)
	if got.err != nil || len(store.saved) != 3 || len(lib.calls) != 1 {
		t.Fatalf("err = %v, saved = %q, calls = %q", got.err, store.saved, lib.calls)
	}
	if !strings.Contains(got.out, "stack sizes          3: 1\n") || !strings.Contains(got.out, "files without tags   0 ") {
		t.Errorf("output = %s", got.out)
	}
}

func TestRunReadsSidecars(t *testing.T) {
	t.Parallel()
	const first, last = "20210906-120000-P1000001", "20210906-120020-P1000003"
	for _, sidecar := range []string{first + ".xmp", first + ".XMP", first + ".rw2.xmp"} {
		t.Run(sidecar, func(t *testing.T) {
			t.Parallel()
			lib, folder, store := bracketed()
			for path := range store.tags {
				store.tags[path] = map[string]jsontext.Value{}
			}
			album := strings.TrimSuffix(strings.TrimPrefix(lib.sources[0].Path, "/mnt/photos/"), first+".rw2")
			document := jsontext.Value(`"DOC1"`)
			lib.sources = append(lib.sources, source(last+"-Pano.dng"))
			for name, tags := range map[string]map[string]jsontext.Value{
				sidecar:            {"XMP-xmpMM:OriginalDocumentID": document},
				last + "-Pano.dng": {"XMP-xmpMM:OriginalDocumentID": document, "XMP-aux:IsMergedPanorama": jsontext.Value("true")},
			} {
				folder.files[album+name] = fakeFile{content: name}
				store.tags[album+name] = tags
			}
			got := runTagged(t, lib, folder, store)
			if got.err != nil || !strings.Contains(got.out, "stack sizes          4: 1\n") {
				t.Errorf("err = %v, output = %s", got.err, got.out)
			}
		})
	}
}

func TestRunWithAnUnreadableFile(t *testing.T) {
	t.Parallel()
	lib, folder, store := bracketed()
	for path := range folder.files {
		if strings.Contains(path, "P1000003") {
			folder.files[path] = fakeFile{content: "damaged"}
		}
	}
	got := runTagged(t, lib, folder, store)
	if !errors.Is(got.err, ErrFailedFiles) || len(lib.calls) != 1 {
		t.Fatalf("err = %v, calls = %q; want a stack of the others and the error", got.err, lib.calls)
	}
	if !strings.Contains(got.out, "stack sizes          2: 1\n") || !strings.Contains(got.out, "files without tags   1 ") ||
		!strings.Contains(got.errOut, "P1000003.rw2: not an image") {
		t.Errorf("output = %s\n%s", got.out, got.errOut)
	}
}

// The database still has the tags of the contents before.
func TestRunWithAFileThatWasDamaged(t *testing.T) {
	t.Parallel()
	lib, folder, store := bracketed()
	if got := runTagged(t, lib, folder, store); got.err != nil {
		t.Fatal(got.err)
	}
	lib.calls = nil
	for path := range folder.files {
		if strings.Contains(path, "P1000003") {
			folder.files[path] = fakeFile{content: "damaged"}
		}
	}
	got := runTagged(t, lib, folder, store)
	if !errors.Is(got.err, ErrFailedFiles) || !strings.Contains(got.out, "stack sizes          2: 1\n") ||
		!strings.Contains(got.out, "files without tags   1 ") {
		t.Errorf("err = %v, output = %s", got.err, got.out)
	}
}

func TestRunStopsWithoutTags(t *testing.T) {
	t.Parallel()
	for name, breakIt := range map[string]func(*fakeFolder, *fakeStore){
		"photo folder not mounted": func(f *fakeFolder, _ *fakeStore) { clear(f.files) },
		"database fails to save":   func(_ *fakeFolder, s *fakeStore) { s.saveErr = errBoom },
		"database fails to answer": func(_ *fakeFolder, s *fakeStore) { s.tagsErr = errBoom },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lib, folder, store := bracketed()
			lib.sources = append(lib.sources, source("20210906-120000-P1000001.jpg")) // could be stacked without tags
			breakIt(folder, store)
			got := runTagged(t, lib, folder, store)
			if got.err == nil || errors.Is(got.err, ErrFailedFiles) || len(lib.calls) != 0 || got.journal.created != 0 {
				t.Errorf("err = %v, calls = %q, journals = %d", got.err, lib.calls, got.journal.created)
			}
		})
	}
}

// stopping ends the context during one of the changes.
type stopping struct {
	*library
	stop func()
	seen []error // state of the context after the stop
}

func (s *stopping) DeleteStack(ctx context.Context, id string) error {
	s.stop()
	s.seen = append(s.seen, ctx.Err())
	return s.library.DeleteStack(ctx, id)
}

func TestStopCompletesTheChangeThatHasBegun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	lib := &stopping{library: sample(), stop: cancel}
	journal := &memory{}
	var out strings.Builder
	service := Service{Assets: lib, Stacks: lib, Journals: journal, Report: NewTextReporter(&out, &out)}
	options := Options{Root: "/mnt/photos", Rules: domain.Rules{Gap: 2}, Apply: true, FixCovers: true}
	if err := service.Run(ctx, options); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	want := []string{
		"create " + shotA + ".jpg " + shotA + ".rw2",
		"delete b",
		"create " + shotB + "-DxO.dng " + shotB + ".jpg " + shotB + ".rw2",
	}
	if !slices.Equal(lib.calls, want) || len(journal.outcomes()) != 2 || lib.seen[0] != nil {
		t.Errorf("calls = %q, journal = %+v, context = %v", lib.calls, journal.entries, lib.seen)
	}
	if !strings.Contains(out.String(), "applied: create: 1, regroup: 1; 0 failed") {
		t.Errorf("output = %s", &out)
	}

	// An undo that is stopped at once changes nothing.
	calls := len(lib.calls)
	if err := service.Undo(ctx, journal.entries); !errors.Is(err, context.Canceled) || len(lib.calls) != calls {
		t.Errorf("undo: err = %v, calls = %q", err, lib.calls[calls:])
	}
}

func TestSidecarOf(t *testing.T) {
	t.Parallel()
	const rating, document = "XMP-xmp:Rating", "XMP-xmpMM:OriginalDocumentID"
	value := func(text string) map[string]jsontext.Value {
		return map[string]jsontext.Value{rating: jsontext.Value(text)}
	}
	tags := tagsByPath{
		"A.xmp":     {rating: jsontext.Value("3"), document: jsontext.Value(`"DOC"`)},
		"A.rw2.xmp": value("5"), "A.jpg.xmp": value("1"), "B.XMP": value("2"), "C.jpg.XMP": value("4"),
		"e.RW2.Xmp": value("3"), "f.xmp": value("1"), "F.xmp": value("2"),
	}
	tags.indexSidecars(nil)
	for photo, want := range map[string]string{
		"A.rw2": "5 \"DOC\"", // both files of the RAW file, and the more exact name wins
		"A.jpg": "1 ",
		"A.dng": " ", // A.xmp belongs to the RAW file, and other formats hold their own tags
		"B.CR2": "2 ",
		"B.tif": " ",
		"C.jpg": "4 ",
		"D.rw2": " ",
		"E.rw2": "3 ",
		"f.fff": "2 ", // the first of two by their paths
	} {
		sidecar := tags.sidecar(photo)
		if got := string(sidecar[rating]) + " " + string(sidecar[document]); got != want {
			t.Errorf("%s: tags = %q, want %q", photo, got, want)
		}
	}
	if len(tags["A.xmp"]) != 2 || string(tags["A.xmp"][rating]) != "3" {
		t.Errorf("the tags of the files were changed: %v", tags["A.xmp"])
	}
}
