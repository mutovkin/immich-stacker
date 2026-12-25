package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// patience is the time that a photo gets for its metadata to be read. After it, something is wrong with the
// photo, and its neighbours should not wait any longer.
const patience = 24 * time.Hour

// waiting are the photos whose metadata the library has not read yet. No stack is made in their albums,
// because nobody knows yet what else belongs to it.
type waiting struct {
	photos map[string]bool // by ID
	albums map[string]bool
}

// loadAll loads the assets. If nobody watches the run, it also looks for photos without metadata. It does
// so before and after, because a photo can arrive or be read in between.
func (s Service) loadAll(ctx context.Context, options Options, tags tagsByPath) ([]*domain.Asset, waiting, error) {
	w := waiting{photos: map[string]bool{}, albums: map[string]bool{}}
	if !options.Unattended {
		assets, err := s.load(ctx, options, tags)
		return assets, w, err
	}
	if err := w.look(ctx, s.Watcher, options); err != nil {
		return nil, w, err
	}
	s.sight.begin()
	assets, err := s.load(ctx, options, tags)
	if err != nil {
		return nil, w, err
	}
	s.sight.end()
	return assets, w, w.look(ctx, s.Watcher, options)
}

func (w waiting) look(ctx context.Context, library ports.AssetWatcher, options Options) error {
	for src, err := range library.Unread(ctx, options.LibraryID) {
		if err != nil {
			return fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
		}
		if added := parseTime(src.AddedAt); time.Since(added) > patience || !strings.HasPrefix(src.Path, options.PathPrefix) {
			continue
		}
		w.photos[src.ID] = true
		w.albums[domain.NewAsset(src, options.Root, options.Names).Album] = true
	}
	return nil
}

// parseTime returns the zero time for a text that is none.
func parseTime(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}
	}
	return t
}

// hold leaves out the changes that somebody should look at first. If a stack with exactly these files was
// made before and is not there now, somebody took it apart, and does not want it again.
func hold(actions []domain.Action, journals func() *history, wait waiting) (rest []domain.Action, dissolved, delayed int) {
	var made map[string]bool // read only if something is to be made
	rest = slices.DeleteFunc(slices.Clone(actions), func(action domain.Action) bool {
		if action.Verb != domain.VerbCreate && action.Verb != domain.VerbRegroup {
			return false
		}
		if wait.albums[action.Group[0].Album] {
			delayed++
			return true
		}
		if made == nil {
			made = journals().madeFiles()
		}
		if made[fileKey(action.OrderedIDs())] {
			dissolved++
			return true
		}
		return false
	})
	return rest, dissolved, delayed
}

// madeFiles returns the files of every stack that a run created.
func (h *history) madeFiles() map[string]bool {
	files := make(map[string]bool, len(h.made))
	for _, m := range h.made {
		files[m.files] = true
	}
	return files
}
