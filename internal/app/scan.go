package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

var (
	// ErrFailedFiles means that a scan ended but could not read some files. The details have
	// already been reported.
	ErrFailedFiles = errors.New("some files could not be read")
	// ErrNothingToScan means that no image was found in the scope.
	ErrNothingToScan = errors.New("no images found: check --mount and --path-prefix")
)

// progressPause is the time between two progress messages of a scan.
const progressPause = 30 * time.Second

// ScanOptions are the choices for one scan.
type ScanOptions struct {
	Prefix  string // only files whose path inside the photo folder starts with this
	Verify  bool   // also hash files that look unchanged
	Workers int    // files to read at the same time
	Show    int    // number of unreadable files to name
}

// Scanner stores the tags of the files in the photo folder.
type Scanner struct {
	Folder    ports.PhotoFolder
	Store     ports.MetadataStore
	NewReader func() ports.TagReader
	Pictures  ports.Pictures // needed only to find panoramas
	Report    Reporter
	pause     time.Duration
}

// scanCounts are the files of a scan by what happened to them.
type scanCounts struct {
	found     int
	unchanged int
	added     int
	changed   int
	altered   int // changed, but with the old size and modification time
	touched   int // the same content with a new modification time, or a missing file that is back
	missing   int
	failed    int
}

func (c scanCounts) done() int {
	return c.unchanged + c.added + c.changed + c.altered + c.touched + c.failed
}

// unread is what a scan could not read.
type unread struct {
	files map[string]ports.File // as they were listed, by path
	gaps  map[string]bool       // the paths of what could not be listed
}

// scan is the state of one scan.
type scan struct {
	Scanner
	options ScanOptions
	known   map[string]ports.File
	start   time.Time

	mutex        sync.Mutex
	counts       scanCounts
	named        int
	unread       unread
	lastProgress time.Time
}

// Run reads every new or changed file in the scope. Each file is stored at once, so a scan
// that was interrupted continues with the rest.
func (s Scanner) Run(ctx context.Context, options ScanOptions) error {
	unread, err := s.scan(ctx, options)
	if err == nil && len(unread.files)+len(unread.gaps) > 0 {
		return ErrFailedFiles
	}
	return err
}

// scan returns what could not be read. The tags of those files in the database are not theirs any more.
func (s Scanner) scan(ctx context.Context, options ScanOptions) (unread, error) {
	if s.pause == 0 {
		s.pause = progressPause
	}
	now := time.Now()
	r := &scan{
		Scanner: s, options: options, start: now, lastProgress: now,
		unread: unread{files: map[string]ports.File{}, gaps: map[string]bool{}},
	}
	s.Report.scanStarted(options)
	stored, err := s.Store.Files(ctx, options.Prefix)
	if err != nil {
		return unread{}, err
	}
	files, gaps, err := s.Folder.List(ctx, options.Prefix)
	if err != nil {
		return unread{}, err
	}
	if len(files) == 0 {
		return unread{}, emptyScope(stored, gaps)
	}
	r.counts.found = len(files)
	r.known = make(map[string]ports.File, len(stored))
	for _, file := range stored {
		r.known[file.Path] = file
	}
	for _, gap := range gaps {
		r.unread.gaps[gap.Path] = true
		r.fail(gap.Path, gap.Err)
	}
	if len(gaps) == 0 { // files in an unreadable folder are not gone
		if err := r.markMissing(ctx, files); err != nil {
			return unread{}, err
		}
	}
	if err := r.readAll(ctx, r.todo(files)); err != nil {
		return unread{}, err
	}
	s.Report.scanned(r.counts, time.Since(r.start))
	return r.unread, nil
}

// emptyScope explains why nothing was found. A network drive that is not mounted looks like
// an empty folder, and must not mark all files as missing.
func emptyScope(stored []ports.File, gaps []ports.Gap) error {
	present := 0
	for _, file := range stored {
		if !file.Missing {
			present++
		}
	}
	problems := []error{ErrNothingToScan}
	if present > 0 {
		problems[0] = fmt.Errorf("no images found, but the last scan had %d: is the photo folder mounted?", present)
	}
	for _, gap := range gaps {
		problems = append(problems, fmt.Errorf("%s: %w", gap.Path, gap.Err))
	}
	return errors.Join(problems...)
}

func (r *scan) markMissing(ctx context.Context, files []ports.File) error {
	found := make(map[string]bool, len(files))
	for _, file := range files {
		found[file.Path] = true
	}
	var gone []string
	for path, file := range r.known {
		if !found[path] && !file.Missing {
			gone = append(gone, path)
		}
	}
	r.counts.missing = len(gone)
	if len(gone) == 0 {
		return nil
	}
	return r.Store.MarkMissing(ctx, gone)
}

// todo returns the files to read and counts the others.
func (r *scan) todo(files []ports.File) []ports.File {
	var todo []ports.File
	for _, file := range files {
		known, ok := r.known[file.Path]
		if ok && !known.Missing && !r.options.Verify && sameState(known, file) {
			r.counts.unchanged++
			continue
		}
		todo = append(todo, file)
	}
	return todo
}

// sameState compares size and modification time as the store keeps them.
func sameState(a, b ports.File) bool {
	return a.Size == b.Size && a.Modified.Truncate(time.Microsecond).Equal(b.Modified.Truncate(time.Microsecond))
}

// readAll reads the files with several workers. It stops at the first error that is not the
// fault of a single file.
func (r *scan) readAll(ctx context.Context, files []ports.File) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	jobs := make(chan ports.File)
	var workers sync.WaitGroup
	for range min(max(r.options.Workers, 1), len(files)) {
		workers.Go(func() {
			reader := r.NewReader()
			defer func() { _ = reader.Close() }() // every answer has been read
			for file := range jobs {
				if err := r.read(ctx, reader, file); err != nil {
					cancel(err)
				}
			}
		})
	}
	for _, file := range files {
		if ctx.Err() != nil {
			break
		}
		select {
		case jobs <- file:
		case <-ctx.Done():
		}
	}
	close(jobs)
	workers.Wait()
	return context.Cause(ctx)
}

// read stores one file. It returns only errors that end the scan.
func (r *scan) read(ctx context.Context, reader ports.TagReader, listed ports.File) error {
	if ctx.Err() != nil {
		return nil
	}
	known, isKnown := r.known[listed.Path]
	file, err := r.Folder.Hash(ctx, listed.Path)
	if err == nil && isKnown && file.SHA256 == known.SHA256 {
		if !known.Missing && sameState(known, file) {
			r.count(&r.counts.unchanged)
			return nil
		}
		if err := r.Store.Touch(ctx, file); err != nil {
			return err
		}
		r.count(&r.counts.touched)
		return nil
	}
	var tags ports.Tags
	if err == nil {
		tags, err = r.tagsOf(ctx, reader, file)
	}
	if err == nil {
		if isKnown && sameState(known, file) {
			r.altered(file.Path) // before it is stored, because the next scan will not notice it again
		}
		err = r.Store.Save(ctx, file, tags)
		if err != nil && !errors.Is(err, ports.ErrRejected) {
			return err
		}
	}
	switch {
	case ctx.Err() != nil:
	case err != nil:
		r.fail(listed.Path, err)
		r.mutex.Lock()
		defer r.mutex.Unlock()
		r.unread.files[listed.Path] = listed
	case !isKnown:
		r.count(&r.counts.added)
	case sameState(known, file):
		r.count(&r.counts.altered)
	default:
		r.count(&r.counts.changed)
	}
	return nil
}

const (
	// smallFile is the size up to which a file is hashed again after its tags have been read.
	// Sidecars, which programs change most often, are smaller.
	smallFile = 8 << 20
	// freshFile is the age up to which another change may not show in the modification time,
	// because some file systems keep it in steps of seconds.
	freshFile = time.Minute
)

// tagsOf reads the tags and makes sure that they belong to the content that was hashed.
func (r *scan) tagsOf(ctx context.Context, reader ports.TagReader, file ports.File) (ports.Tags, error) {
	tags, err := reader.Read(ctx, r.Folder.Path(file.Path))
	if err != nil {
		return ports.Tags{}, err
	}
	var after ports.File
	if file.Size <= smallFile || time.Since(file.Modified) < freshFile {
		after, err = r.Folder.Hash(ctx, file.Path)
	} else {
		after, err = r.Folder.Stat(file.Path)
		after.SHA256 = file.SHA256
	}
	if err != nil {
		return ports.Tags{}, err
	}
	if !sameState(file, after) || file.SHA256 != after.SHA256 {
		return ports.Tags{}, errors.New("the file changed while it was read")
	}
	return tags, nil
}

func (r *scan) count(counter *int) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	*counter++
	if time.Since(r.lastProgress) >= r.pause {
		r.lastProgress = time.Now()
		r.Report.scanProgress(r.counts)
	}
}

func (r *scan) fail(path string, err error) {
	r.count(&r.counts.failed)
	r.name(func() { r.Report.unreadable(path, err) })
}

// altered always names the file. It may be damaged, and no later scan reports it again.
func (r *scan) altered(path string) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.Report.altered(path)
}

// name reports a problem unless enough have been named.
func (r *scan) name(report func()) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.named < r.options.Show {
		r.named++
		report()
	}
}
