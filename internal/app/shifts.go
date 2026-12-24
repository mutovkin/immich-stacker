package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// pairsAtOnce is the number of pairs to compare before the results are saved. The pictures are in the
// memory until then.
const pairsAtOnce = 200

// comparison compares the pictures of neighbouring photos to find panoramas.
type comparison struct {
	Scanner
	files   map[string]ports.File // by the path inside the photo folder
	root    string                // library folder with a slash, as the photo library sees it
	workers int
	results map[[2]string]domain.Shift // by the IDs of the assets
	bad     map[string]bool            // IDs of the assets whose picture could not be read
}

// neighbours is a pair of photos to compare.
type neighbours struct {
	assets   [2]*domain.Asset
	contents ports.Contents
}

// compare returns how the view moved between the photos of each pair. Only pairs that were never compared
// are read. A picture that cannot be read is left out and tried again in the next run.
func (s Scanner) compare(ctx context.Context, options Options, pairs [][2]*domain.Asset) (*comparison, error) {
	c := &comparison{
		Scanner: s, files: map[string]ports.File{}, root: strings.TrimRight(options.Root, "/") + "/",
		workers: max(options.Scan.Workers, 1), results: map[[2]string]domain.Shift{}, bad: map[string]bool{},
	}
	if len(pairs) == 0 {
		return c, nil
	}
	files, err := s.Store.Files(ctx, options.Scan.Prefix)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		c.files[file.Path] = file
	}
	var all []neighbours
	var contents []ports.Contents
	for _, pair := range pairs {
		from, to := c.files[c.path(pair[0])], c.files[c.path(pair[1])]
		next := neighbours{pair, ports.Contents{From: from.SHA256, To: to.SHA256}}
		all, contents = append(all, next), append(contents, next.contents)
	}
	known, err := s.Store.Shifts(ctx, s.Pictures.Method(), contents)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(next neighbours) bool {
		shift, ok := known[next.contents]
		if ok {
			c.results[next.ids()] = shift
		}
		return ok
	})
	done := 0
	for some := range slices.Chunk(all, pairsAtOnce) {
		if err := c.compareSome(ctx, some); err != nil {
			return nil, err
		}
		if done += len(some); done%(progressStep*2) == 0 {
			s.Report.comparing(done, len(all))
		}
	}
	return c, nil
}

func (n neighbours) ids() [2]string { return [2]string{n.assets[0].ID, n.assets[1].ID} }

func (c *comparison) path(a *domain.Asset) string { return strings.TrimPrefix(a.Path, c.root) }

// compareSome compares some pairs and saves the results.
func (c *comparison) compareSome(ctx context.Context, pairs []neighbours) error {
	assets := map[string]*domain.Asset{}
	for _, pair := range pairs {
		for _, a := range pair.assets {
			assets[a.ID] = a
		}
	}
	var mutex sync.Mutex
	pictures := map[string]ports.Picture{}
	inParallel(ctx, c.workers, slices.Collect(maps.Values(assets)), func(a *domain.Asset) {
		picture, err := c.picture(a)
		mutex.Lock()
		defer mutex.Unlock()
		if err != nil {
			c.bad[a.ID] = true
			return
		}
		pictures[a.ID] = picture
	})
	shifts := map[ports.Contents]domain.Shift{}
	inParallel(ctx, c.workers, pairs, func(pair neighbours) {
		from, to := pictures[pair.assets[0].ID], pictures[pair.assets[1].ID]
		if from == nil || to == nil {
			return
		}
		shift := from.ShiftTo(to)
		mutex.Lock()
		defer mutex.Unlock()
		shifts[pair.contents], c.results[pair.ids()] = shift, shift
	})
	if err := ctx.Err(); err != nil {
		return context.Cause(ctx)
	}
	return c.Store.SaveShifts(ctx, c.Pictures.Method(), shifts)
}

// picture reads the small picture of a photo. The file must still be the one that was scanned, because the
// result is kept for its content.
func (c *comparison) picture(a *domain.Asset) (ports.Picture, error) {
	path := c.path(a)
	part, err := c.Folder.Part(path, a.Capture.View.Small)
	if err != nil {
		return nil, err
	}
	now, err := c.Folder.Stat(path)
	if err != nil {
		return nil, err
	}
	if !sameState(c.files[path], now) {
		return nil, fmt.Errorf("%s changed since it was scanned", path)
	}
	return c.Pictures.Read(part, a.Capture.View.Ratio)
}

// inParallel does the work for each item with several workers. When the context ends, the rest is left out.
func inParallel[T any](ctx context.Context, workers int, items []T, work func(T)) {
	jobs := make(chan T)
	var group sync.WaitGroup
	for range min(workers, len(items)) {
		group.Go(func() {
			for item := range jobs {
				work(item)
			}
		})
	}
	for _, item := range items {
		if ctx.Err() != nil {
			break
		}
		jobs <- item
	}
	close(jobs)
	group.Wait()
}
