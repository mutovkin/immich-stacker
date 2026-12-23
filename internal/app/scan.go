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
	Show    int    // number of problems to name
}

// Scanner stores the tags of the files in the photo folder.
type Scanner struct {
	Folder    ports.PhotoFolder
	Store     ports.MetadataStore
	NewReader func() ports.TagReader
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

// scan is the state of one scan.
type scan struct {
	Scanner
	options ScanOptions
	known   map[string]ports.File
	start   time.Time

	mutex        sync.Mutex
	counts       scanCounts
	named        int
	lastProgress time.Time
}

// Run reads every new or changed file in the scope. Each file is stored at once, so a scan
// that was interrupted continues with the rest.
func (s Scanner) Run(ctx context.Context, options ScanOptions) error {
	if s.pause == 0 {
		s.pause = progressPause
	}
	now := time.Now()
	r := &scan{Scanner: s, options: options, start: now, lastProgress: now}
	s.Report.scanStarted(options)
	stored, err := s.Store.Files(ctx, options.Prefix)
	if err != nil {
		return err
	}
	files, incomplete := s.Folder.List(ctx, options.Prefix)
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.Join(emptyScope(stored), incomplete)
	}
	r.counts.found = len(files)
	r.known = make(map[string]ports.File, len(stored))
	for _, file := range stored {
		r.known[file.Path] = file
	}
	if incomplete != nil {
		// Files in an unreadable folder are not gone.
		r.fail("part of the photo folder", incomplete)
	} else if err := r.markMissing(ctx, files); err != nil {
		return err
	}
	if err := r.readAll(ctx, r.todo(files)); err != nil {
		return err
	}
	s.Report.scanned(r.counts, time.Since(r.start))
	if r.counts.failed > 0 {
		return ErrFailedFiles
	}
	return nil
}

// emptyScope explains why nothing was found. A network drive that is not mounted looks like
// an empty folder, and must not mark all files as missing.
func emptyScope(stored []ports.File) error {
	present := 0
	for _, file := range stored {
		if !file.Missing {
			present++
		}
	}
	if present == 0 {
		return ErrNothingToScan
	}
	return fmt.Errorf("no images found, but the last scan had %d: is the photo folder mounted?", present)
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
		err = r.Store.Save(ctx, file, tags)
		if err != nil && !errors.Is(err, ports.ErrRejected) {
			return err
		}
	}
	switch {
	case ctx.Err() != nil:
	case err != nil:
		r.fail(listed.Path, err)
	case !isKnown:
		r.count(&r.counts.added)
	case sameState(known, file):
		r.altered(file.Path)
	default:
		r.count(&r.counts.changed)
	}
	return nil
}

// tagsOf reads the tags and makes sure that they belong to the content that was hashed.
func (r *scan) tagsOf(ctx context.Context, reader ports.TagReader, file ports.File) (ports.Tags, error) {
	tags, err := reader.Read(ctx, r.Folder.Path(file.Path))
	if err != nil {
		return ports.Tags{}, err
	}
	after, err := r.Folder.Stat(file.Path)
	if err != nil {
		return ports.Tags{}, err
	}
	if !sameState(file, after) {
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

func (r *scan) altered(path string) {
	r.count(&r.counts.altered)
	r.name(func() { r.Report.altered(path) })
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
