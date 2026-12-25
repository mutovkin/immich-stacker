package app

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// overlap is how far a search for changes goes back behind the newest change that is known. The library
// may note the times of two changes in another order than it makes them visible.
const overlap = 5 * time.Minute

// sight is what the last complete run of a service saw. With it, the next one finds out whether anything
// is new, without reading everything again. The methods do nothing for nil.
type sight struct {
	complete bool                  // the run came to its end
	at       time.Time             // when it began
	listing  time.Time             // when the list of assets was asked for
	newest   time.Time             // last change of an asset, by the clock of the server
	since    time.Time             // the search for changes begins here
	updated  map[string]string     // last change of the assets that changed since then, by their ID
	unread   map[string]ports.File // files that could not be read
}

func (s *sight) begin() {
	if s != nil {
		s.listing, s.newest, s.updated = time.Now(), time.Time{}, map[string]string{}
	}
}

func (s *sight) add(src domain.Source) {
	if s == nil {
		return
	}
	s.updated[src.ID] = src.UpdatedAt
	if changed := parseTime(src.UpdatedAt); changed.After(s.newest) {
		s.newest = changed
	}
}

// end forgets the assets that the search for changes will not find. An asset that changed while the list
// was read may be missing there, so the search goes back by that time too.
func (s *sight) end() {
	if s == nil {
		return
	}
	s.since = s.newest.Add(-overlap - time.Since(s.listing)).Truncate(time.Millisecond)
	maps.DeleteFunc(s.updated, func(_, changed string) bool { return parseTime(changed).Before(s.since) })
}

// covers reports whether a short look for news is enough.
func (s *sight) covers(pause time.Duration) bool { return s.complete && time.Since(s.at) < pause }

// isNews reports whether an asset or a file changed since the last complete run.
func (s Service) isNews(ctx context.Context, options Options) (bool, error) {
	for src, err := range s.Watcher.Changed(ctx, options.LibraryID, s.sight.since) {
		if err != nil {
			return false, fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
		}
		known, ok := s.sight.updated[src.ID]
		if (!ok || known != src.UpdatedAt) && strings.HasPrefix(src.Path, options.PathPrefix) {
			return true, nil
		}
	}
	if s.Scanner == nil {
		return false, nil
	}
	return s.Scanner.isNews(ctx, options.Scan, s.sight.unread)
}

// isNews reports whether a file is new, gone or not in the state that the database knows. Files that could
// not be read are no news until they change.
func (s Scanner) isNews(ctx context.Context, options ScanOptions, unread map[string]ports.File) (bool, error) {
	stored, err := s.Store.Files(ctx, options.Prefix)
	if err != nil {
		return false, err
	}
	files, incomplete := s.Folder.List(ctx, options.Prefix)
	if err := ctx.Err(); err != nil {
		return false, context.Cause(ctx)
	}
	_, wasIncomplete := unread[partOfFolder]
	if (incomplete != nil) != wasIncomplete {
		return true, nil // the complete run explains it
	}
	present := map[string]ports.File{}
	for _, file := range stored {
		if !file.Missing {
			present[file.Path] = file
		}
	}
	for _, file := range files {
		known, ok := present[file.Path]
		delete(present, file.Path)
		failed, isFailed := unread[file.Path]
		if ok && sameState(known, file) || isFailed && sameState(failed, file) {
			continue
		}
		return true, nil
	}
	return len(present) > 0 && incomplete == nil, nil
}
