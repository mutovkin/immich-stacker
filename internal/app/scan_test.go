package app

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// fakeFolder is a photo folder and a tag reader. The tags of a file are its content.
type fakeFolder struct {
	mutex    sync.Mutex
	files    map[string]fakeFile
	locked   []string // folders that cannot be listed
	hashed   []string
	read     []string
	whenRead func(path string)
	closed   int
	parts    int // pictures read
}

type fakeFile struct {
	content  string
	modified time.Time
}

func (f *fakeFolder) state(path string) (ports.File, error) {
	file, ok := f.files[path]
	if !ok {
		return ports.File{}, fmt.Errorf("%s does not exist", path)
	}
	return ports.File{Path: path, Size: int64(len(file.content)), Modified: file.modified}, nil
}

func (f *fakeFolder) List(ctx context.Context, prefix string) (list []ports.File, gaps []ports.Gap, err error) {
	for _, path := range slices.Sorted(maps.Keys(f.files)) {
		isLocked := slices.ContainsFunc(f.locked, func(folder string) bool { return strings.HasPrefix(path, folder+"/") })
		if strings.HasPrefix(path, prefix) && !isLocked {
			file, _ := f.state(path)
			list = append(list, file)
		}
	}
	for _, folder := range f.locked {
		gaps = append(gaps, ports.Gap{Path: folder, Err: errors.New("permission denied")})
	}
	return list, gaps, context.Cause(ctx)
}

func (f *fakeFolder) Stat(path string) (ports.File, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return f.state(path)
}

func (f *fakeFolder) Hash(_ context.Context, path string) (ports.File, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.hashed = append(f.hashed, path)
	file, err := f.state(path)
	file.SHA256 = sha256.Sum256([]byte(f.files[path].content))
	return file, err
}

func (f *fakeFolder) Part(path string, place domain.Place) ([]byte, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.parts++
	content := f.files[path].content
	if int64(len(content)) < place.Offset+place.Length {
		return nil, errors.New("the file is too short")
	}
	return []byte(content[place.Offset : place.Offset+place.Length]), nil
}

func (f *fakeFolder) Path(path string) string { return "/photos/" + path }

func (f *fakeFolder) Read(_ context.Context, path string) (ports.Tags, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	path = strings.TrimPrefix(path, "/photos/")
	f.read = append(f.read, path)
	content := f.files[path].content
	if f.whenRead != nil {
		f.whenRead(path)
	}
	if strings.HasPrefix(content, "damaged") {
		return ports.Tags{}, errors.New("not an image")
	}
	return ports.Tags{Reader: "fake", JSON: jsontext.Value(`{"Content": "` + content + `"}`)}, nil
}

func (f *fakeFolder) Close() error {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.closed++
	return nil
}

// fakeStore keeps the files in memory.
type fakeStore struct {
	mutex   sync.Mutex
	files   map[string]ports.File
	saved   []string
	saveErr error
	tags    map[string]map[string]jsontext.Value // answers of Tags
	tagsErr error
	shifts  map[ports.Contents]domain.Shift
	// whenListed is called at the second list of files, which is for the pictures.
	whenListed func()
	lists      int
}

func (s *fakeStore) Files(_ context.Context, prefix string) (list []ports.File, err error) {
	if s.lists++; s.lists == 2 && s.whenListed != nil {
		s.whenListed()
	}
	for path, file := range s.files {
		if strings.HasPrefix(path, prefix) {
			list = append(list, file)
		}
	}
	return list, nil
}

func (s *fakeStore) Save(_ context.Context, file ports.File, tags ports.Tags) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.saveErr != nil {
		return s.saveErr
	}
	if strings.Contains(string(tags.JSON), "refused") {
		return ports.ErrRejected
	}
	s.files[file.Path] = file
	s.saved = append(s.saved, file.Path)
	return nil
}

func (s *fakeStore) Touch(_ context.Context, file ports.File) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.files[file.Path] = file
	return nil
}

func (s *fakeStore) MarkMissing(_ context.Context, paths []string) error {
	for _, path := range paths {
		file := s.files[path]
		file.Missing = true
		s.files[path] = file
	}
	return nil
}

func (s *fakeStore) Tags(
	_ context.Context, prefix string, _ []string,
) (map[string]map[string]jsontext.Value, error) {
	found := map[string]map[string]jsontext.Value{}
	for path, file := range s.files {
		if strings.HasPrefix(path, prefix) && !file.Missing {
			found[path] = s.tags[path]
		}
	}
	return found, s.tagsErr
}

func (s *fakeStore) Shifts(_ context.Context, _ int, pairs []ports.Contents) (map[ports.Contents]domain.Shift, error) {
	found := map[ports.Contents]domain.Shift{}
	for _, pair := range pairs {
		if shift, ok := s.shifts[pair]; ok {
			found[pair] = shift
		}
	}
	return found, nil
}

func (s *fakeStore) SaveShifts(_ context.Context, _ int, shifts map[ports.Contents]domain.Shift) error {
	if s.shifts == nil {
		s.shifts = map[ports.Contents]domain.Shift{}
	}
	maps.Copy(s.shifts, shifts)
	return nil
}

func (s *fakeStore) History(context.Context, string) ([]ports.Version, error) { return nil, nil }

// scanCheck runs scans of one folder and compares their counts.
type scanCheck struct {
	*testing.T
	folder  *fakeFolder
	store   *fakeStore
	options ScanOptions
	errText strings.Builder
}

func newScanCheck(t *testing.T, contents map[string]string) *scanCheck {
	t.Helper()
	c := &scanCheck{
		T: t, folder: &fakeFolder{files: map[string]fakeFile{}}, store: &fakeStore{files: map[string]ports.File{}},
		options: ScanOptions{Workers: 3, Show: 2},
	}
	for path, content := range contents {
		c.folder.files[path] = fakeFile{content, scanDay}
	}
	return c
}

var scanDay = time.Date(2021, 6, 6, 8, 0, 0, 123456789, time.UTC)

func (c *scanCheck) scan(want scanCounts) error {
	c.Helper()
	c.folder.hashed, c.folder.read, c.store.saved = nil, nil, nil
	c.errText.Reset()
	report := &countingReporter{Reporter: NewTextReporter(&strings.Builder{}, &c.errText)}
	err := Scanner{
		Folder: c.folder, Store: c.store, NewReader: func() ports.TagReader { return c.folder }, Report: report,
	}.Run(c.Context(), c.options)
	if report.counts != want {
		c.Errorf("counts = %+v, want %+v (%v)", report.counts, want, err)
	}
	return err
}

type countingReporter struct {
	Reporter
	counts scanCounts
	steps  int
}

func (r *countingReporter) scanned(counts scanCounts, _ time.Duration) { r.counts = counts }
func (r *countingReporter) scanProgress(scanCounts)                    { r.steps++ }

func three() map[string]string {
	return map[string]string{"a/1.rw2": "one", "a/1.xmp": "side", "b/2.rw2": "two"}
}

func (c *scanCheck) noError(err error) {
	c.Helper()
	if err != nil {
		c.Fatal(err)
	}
}

func TestFirstAndSecondScan(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, three())
	c.noError(c.scan(scanCounts{found: 3, added: 3}))
	if len(c.store.files) != 3 || c.folder.closed == 0 {
		t.Errorf("%d files stored, %d readers closed", len(c.store.files), c.folder.closed)
	}
	c.noError(c.scan(scanCounts{found: 3, unchanged: 3}))
	if len(c.folder.hashed)+len(c.folder.read) > 0 {
		t.Errorf("read again: %q, %q", c.folder.hashed, c.folder.read)
	}
}

func TestScanOfAPart(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, three())
	c.noError(c.scan(scanCounts{found: 3, added: 3}))
	delete(c.folder.files, "b/2.rw2")
	c.options.Prefix = "a/"
	c.noError(c.scan(scanCounts{found: 2, unchanged: 2})) // the other folder is out of scope
	if c.store.files["b/2.rw2"].Missing {
		t.Error("a file outside the scope was marked as missing")
	}
}

func TestChangedAndTouchedFiles(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, three())
	c.noError(c.scan(scanCounts{found: 3, added: 3}))
	c.folder.files["a/1.xmp"] = fakeFile{"new rating", scanDay.Add(time.Hour)}
	c.folder.files["b/2.rw2"] = fakeFile{"two", scanDay.Add(time.Hour)}
	c.noError(c.scan(scanCounts{found: 3, unchanged: 1, changed: 1, touched: 1}))
	if !slices.Equal(c.folder.read, []string{"a/1.xmp"}) {
		t.Errorf("tags read of %q, want only the changed file", c.folder.read)
	}
	c.noError(c.scan(scanCounts{found: 3, unchanged: 3}))
}

func TestMissingFileThatComesBack(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, three())
	c.noError(c.scan(scanCounts{found: 3, added: 3}))
	file := c.folder.files["b/2.rw2"]
	delete(c.folder.files, "b/2.rw2")
	c.noError(c.scan(scanCounts{found: 2, unchanged: 2, missing: 1}))
	c.noError(c.scan(scanCounts{found: 2, unchanged: 2})) // reported once
	c.folder.files["b/2.rw2"] = file
	c.noError(c.scan(scanCounts{found: 3, unchanged: 2, touched: 1}))
	if c.store.files["b/2.rw2"].Missing || len(c.folder.read) > 0 {
		t.Error("the file is still missing, or its tags were read again")
	}
}

func TestVerify(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, three())
	c.noError(c.scan(scanCounts{found: 3, added: 3}))
	c.folder.files["b/2.rw2"] = fakeFile{"tw0", scanDay} // the same size and date
	c.noError(c.scan(scanCounts{found: 3, unchanged: 3}))
	c.options.Verify = true
	c.noError(c.scan(scanCounts{found: 3, unchanged: 2, altered: 1}))
	if got := c.errText.String(); !strings.Contains(got, "b/2.rw2") || !strings.Contains(got, "CONTENT CHANGED") {
		t.Errorf("errors = %q", got)
	}
	c.noError(c.scan(scanCounts{found: 3, unchanged: 3}))
}

func TestUnreadableFilesDoNotStopTheScan(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, map[string]string{
		"1": "damaged", "2": "damaged", "3": "refused", "4": "damaged", "5": "good", "6": "good",
	})
	if err := c.scan(scanCounts{found: 6, added: 2, failed: 4}); !errors.Is(err, ErrFailedFiles) {
		t.Errorf("error = %v", err)
	}
	if n := strings.Count(c.errText.String(), "FAILED"); n != c.options.Show {
		t.Errorf("%d files named, want %d", n, c.options.Show)
	}
	if err := c.scan(scanCounts{found: 6, unchanged: 2, failed: 4}); !errors.Is(err, ErrFailedFiles) {
		t.Errorf("second scan: error = %v", err) // tried again
	}
}

func TestFileThatChangesAfterItsHash(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, map[string]string{"1": "one"})
	c.folder.whenRead = func(path string) {
		c.folder.files[path] = fakeFile{"other", scanDay.Add(time.Second)}
	}
	if err := c.scan(scanCounts{found: 1, failed: 1}); !errors.Is(err, ErrFailedFiles) || len(c.store.files) > 0 {
		t.Errorf("error = %v, stored %v", err, c.store.files)
	}
	c.folder.whenRead = nil
	c.noError(c.scan(scanCounts{found: 1, added: 1}))
}

func TestFileThatChangesBehindTheSameDate(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("x", smallFile)
	for name, file := range map[string]struct {
		content  string
		modified time.Time
	}{
		"small file":       {"one", scanDay},
		"fresh large file": {large + "one", time.Now()},
	} {
		c := newScanCheck(t, nil)
		c.folder.files["1"] = fakeFile(file)
		c.folder.whenRead = func(path string) {
			c.folder.files[path] = fakeFile{strings.Replace(file.content, "one", "two", 1), file.modified}
		}
		if err := c.scan(scanCounts{found: 1, failed: 1}); !errors.Is(err, ErrFailedFiles) || len(c.store.files) > 0 {
			t.Errorf("%s: error = %v, %d stored", name, err, len(c.store.files))
		}
	}
}

func TestLargeFilesAreHashedOnce(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, map[string]string{"1": strings.Repeat("x", smallFile+1)})
	c.noError(c.scan(scanCounts{found: 1, added: 1}))
	if len(c.folder.hashed) != 1 {
		t.Errorf("hashed %d times", len(c.folder.hashed))
	}
}

func TestAlteredFilesAreAlwaysNamed(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, map[string]string{"1": "damaged", "2": "damaged", "3": "good", "4": "good", "5": "good"})
	c.options.Verify = true
	_ = c.scan(scanCounts{found: 5, added: 3, failed: 2})
	for _, path := range []string{"3", "4", "5"} {
		c.folder.files[path] = fakeFile{"evil", scanDay}
	}
	_ = c.scan(scanCounts{found: 5, altered: 3, failed: 2})
	if n := strings.Count(c.errText.String(), "CONTENT CHANGED"); n != 3 {
		t.Errorf("%d altered files named, want 3:\n%s", n, c.errText.String())
	}
}

func TestAlteredFileIsNamedBeforeItIsStored(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, map[string]string{"1": "good"})
	c.options.Verify = true
	c.noError(c.scan(scanCounts{found: 1, added: 1}))
	c.folder.files["1"] = fakeFile{"evil", scanDay}
	c.store.saveErr = errors.New("connection lost")
	_ = c.scan(scanCounts{})
	if !strings.Contains(c.errText.String(), "CONTENT CHANGED") {
		t.Errorf("errors = %q", c.errText.String())
	}
}

func TestFolderThatIsNotMounted(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, nil)
	if err := c.scan(scanCounts{}); !errors.Is(err, ErrNothingToScan) {
		t.Errorf("empty database: error = %v", err)
	}
	c = newScanCheck(t, three())
	c.noError(c.scan(scanCounts{found: 3, added: 3}))
	c.folder.files = nil
	if err := c.scan(scanCounts{}); err == nil || !strings.Contains(err.Error(), "the last scan had 3") {
		t.Errorf("error = %v", err)
	}
	for path, file := range c.store.files {
		if file.Missing {
			t.Errorf("%s was marked as missing", path)
		}
	}
}

func TestFolderThatCannotBeReadInFull(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, three())
	c.noError(c.scan(scanCounts{found: 3, added: 3}))
	c.folder.locked = []string{"b", "c/d"}
	if err := c.scan(scanCounts{found: 2, unchanged: 2, failed: 2}); !errors.Is(err, ErrFailedFiles) {
		t.Errorf("error = %v", err)
	}
	if c.store.files["b/2.rw2"].Missing {
		t.Error("a file in the locked folder was marked as missing")
	}
	if got, want := c.errText.String(), "  FAILED b: permission denied\n  FAILED c/d: permission denied\n"; got != want {
		t.Errorf("errors = %q, want %q", got, want)
	}
	c.folder.locked = []string{"a", "b"}
	if err := c.scan(scanCounts{}); err == nil || !strings.Contains(err.Error(), "b: permission denied") {
		t.Errorf("error = %v, want the reason why nothing was found", err)
	}
}

func TestDatabaseThatFailsEndsTheScan(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for i := range 200 {
		files[fmt.Sprint(i)] = "x"
	}
	c := newScanCheck(t, files)
	c.store.saveErr = errors.New("connection lost")
	if err := c.scan(scanCounts{}); err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Errorf("error = %v", err)
	}
	if n := len(c.folder.read); n > 20 {
		t.Errorf("%d files were read after the database failed", n)
	}
	c.store.saveErr = nil
	c.noError(c.scan(scanCounts{found: 200, added: 200}))
}

func TestInterruptedScanContinues(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, map[string]string{"1": "a", "2": "b", "3": "c", "4": "d"})
	ctx, cancel := context.WithCancel(t.Context())
	c.folder.whenRead = func(string) {
		if len(c.folder.read) == 2 {
			cancel()
		}
	}
	report := &countingReporter{Reporter: NewTextReporter(&strings.Builder{}, &c.errText)}
	scanner := Scanner{Folder: c.folder, Store: c.store, NewReader: func() ports.TagReader { return c.folder }, Report: report}
	if err := scanner.Run(ctx, ScanOptions{Workers: 1, Show: 9}); !errors.Is(err, context.Canceled) || c.errText.Len() > 0 {
		t.Fatalf("error = %v, errors = %q", err, c.errText.String())
	}
	done := len(c.store.files)
	if done == 0 || done == 4 {
		t.Fatalf("%d files stored before the interruption", done)
	}
	c.folder.whenRead = nil
	c.noError(c.scan(scanCounts{found: 4, unchanged: done, added: 4 - done}))
}

func TestScanProgress(t *testing.T) {
	t.Parallel()
	c := newScanCheck(t, three())
	report := &countingReporter{Reporter: NewTextReporter(&strings.Builder{}, &c.errText)}
	scanner := Scanner{
		Folder: c.folder, Store: c.store, NewReader: func() ports.TagReader { return c.folder }, Report: report, pause: 1,
	}
	c.noError(scanner.Run(t.Context(), ScanOptions{Workers: 1}))
	if report.steps != 3 {
		t.Errorf("%d progress messages, want 3", report.steps)
	}
}
