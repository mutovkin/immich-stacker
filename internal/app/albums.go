package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// albumBatch is the largest number of photos in one request.
const albumBatch = 500

// errSameName means that the name in the settings does not tell which album to fill.
var errSameName = errors.New("several albums have this name; rename all but one, or use another name")

// albumPlan is what a run does with one album.
type albumPlan struct {
	topic     domain.Topic
	name      string // in the settings
	id        string // empty if the album has to be created
	add, take []*domain.Asset
	kept      int // photos that are not added again, because somebody took them out
}

func (p albumPlan) isDone() bool { return len(p.add)+len(p.take) == 0 }

// isNew reports whether the run creates the album.
func (p albumPlan) isNew() bool { return p.id == "" && !p.isDone() }

// membership is what the journals say about a photo in an album.
type membership int

const (
	unmentioned membership = iota
	added
	takenOut
	unclear // a request failed, but may have been carried out
)

func (h *history) addAlbum(entry ports.Entry) {
	if entry.Album == "" {
		return
	}
	h.albums[[2]string{entry.Topic, entry.Cover}] = entry.Album
	photos := h.photos[entry.Album]
	if photos == nil {
		photos = map[string]membership{}
		h.photos[entry.Album] = photos
	}
	for state, ids := range map[membership][]string{added: entry.Added, takenOut: entry.Taken} {
		if entry.Begun || entry.Unknown {
			state = unclear
		}
		for _, id := range ids {
			photos[id] = state
		}
	}
}

// planAlbums compares the albums with what belongs in them. It reads nothing if no album is wanted.
func (s Service) planAlbums(
	ctx context.Context, names map[domain.Topic]string, journals func() *history, gallery domain.Gallery,
) ([]albumPlan, error) {
	if len(names) == 0 {
		return nil, nil
	}
	existing, err := s.Albums.Albums(ctx)
	if err != nil {
		return nil, fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
	}
	var plans []albumPlan
	for _, topic := range domain.Topics {
		name := names[topic]
		if name == "" {
			continue
		}
		id, err := journals().album(existing, topic, name)
		if err != nil {
			return nil, fmt.Errorf("album %q: %w", name, err)
		}
		var inside []string
		if id != "" {
			if inside, err = s.Albums.AlbumPhotos(ctx, id); err != nil {
				return nil, fmt.Errorf("Immich API: %w", err) //nolint:staticcheck // Immich is a name
			}
		}
		plans = append(plans, journals().planAlbum(albumPlan{topic: topic, name: name, id: id}, inside, gallery))
	}
	return plans, nil
}

// album finds the album that a run filled last, also if somebody renamed it since, or else the one with the
// name. The ID is empty if there is none.
func (h *history) album(existing []ports.Album, topic domain.Topic, name string) (id string, err error) {
	last := h.albums[[2]string{string(topic), name}]
	for _, album := range existing {
		switch {
		case album.ID == last:
			return last, nil
		case album.Name == name && id != "":
			err = errSameName
		case album.Name == name:
			id = album.ID
		}
	}
	return id, err
}

// planAlbum adds the photos to a plan. It takes out only those that the tool added itself.
func (h *history) planAlbum(plan albumPlan, inside []string, gallery domain.Gallery) albumPlan {
	known, isInside := h.photos[plan.id], setOf(inside)
	for _, photo := range gallery.Photos[plan.topic] {
		switch {
		case isInside[photo.ID]:
		case known[photo.ID] == added:
			plan.kept++
		default:
			plan.add = append(plan.add, photo)
		}
	}
	own := slices.DeleteFunc(inside, func(id string) bool { return known[id] != added && known[id] != unclear })
	plan.take = gallery.Outdated(plan.topic, own)
	return plan
}

func setOf(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// fill changes an album as planned, and creates it if there is none. It leaves out the photos of stacks whose
// change failed. The next run looks at them again. It returns an error only if the journal cannot be written.
func (r *applying) fill(ctx context.Context, album albumPlan) error {
	add, take := r.settled(album.add), r.settled(album.take)
	if ctx.Err() != nil || len(add)+len(take) == 0 {
		return nil
	}
	entry := ports.Entry{Action: ports.ActionAlbum, Cover: album.name, Topic: string(album.topic), Album: album.id}
	if entry.Album == "" {
		err := r.step(entry, func(done *ports.Entry) (err error) {
			done.Album, err = r.albums.CreateAlbum(context.WithoutCancel(ctx), album.name)
			entry.Album = done.Album
			return err
		})
		if err != nil {
			return ignoreReported(err)
		}
		r.end.done.add("album created")
	}
	var changes []ports.Entry
	for batch := range slices.Chunk(add, albumBatch) {
		change := entry
		change.Added = batch
		changes = append(changes, change)
	}
	for batch := range slices.Chunk(take, albumBatch) {
		change := entry
		change.Taken = batch
		changes = append(changes, change)
	}
	for _, change := range changes {
		if ctx.Err() != nil {
			return nil
		}
		err := r.step(change, func(done *ports.Entry) error {
			err := changeAlbum(context.WithoutCancel(ctx), r.albums, done)
			if !done.Unknown {
				r.end.done.addN("added to albums", len(done.Added))
				r.end.done.addN("taken out of albums", len(done.Taken))
			}
			return err
		})
		if errors.Is(err, errJournal) {
			return err
		}
	}
	return nil
}

// settled returns the IDs without those whose stack may not be as planned.
func (r *applying) settled(photos []*domain.Asset) (ids []string) {
	for _, photo := range photos {
		if !r.failed[photo.ID] {
			ids = append(ids, photo.ID)
		}
	}
	return ids
}

// changeAlbum adds the photos of the entry, or takes them out. Then the entry has those for which this was
// done, or may have been.
func changeAlbum(ctx context.Context, store ports.AlbumStore, entry *ports.Entry) error {
	change, photos := store.AddToAlbum, &entry.Added
	if len(entry.Taken) > 0 {
		change, photos = store.RemoveFromAlbum, &entry.Taken
	}
	done, err := change(ctx, entry.Album, *photos)
	if err != nil && !errors.Is(err, ports.ErrRefused) {
		entry.Unknown = true
		return err
	}
	*photos = done
	return err
}

// albumUndo returns the photos that were in an album when the undo began. A run changes no photo twice.
type albumUndo func() ([]string, error)

func (s Service) albumsToUndo(ctx context.Context) (map[string]albumUndo, error) {
	existing, err := s.Albums.Albums(ctx)
	if err != nil {
		return nil, err
	}
	albums := map[string]albumUndo{}
	for _, album := range existing {
		albums[album.ID] = sync.OnceValues(func() ([]string, error) { return s.Albums.AlbumPhotos(ctx, album.ID) })
	}
	return albums, nil
}

// restoreAlbum takes out what a run added, and puts back what it took out. The album stays, even if a run
// created it, because its owner may use it by now.
func (u undo) restoreAlbum(ctx context.Context, entry ports.Entry) error {
	if len(entry.Added)+len(entry.Taken) == 0 {
		return nil
	}
	albums, err := u.albums()
	if err != nil {
		return err
	}
	photos, exists := albums[entry.Album]
	if !exists {
		return nil // somebody deleted it
	}
	u.photos.found++
	list, err := photos()
	if err != nil {
		return err
	}
	inside, known := setOf(list), u.history.photos[entry.Album]
	change := ports.Entry{Cover: entry.Cover, Topic: entry.Topic, Album: entry.Album}
	for _, id := range entry.Added {
		if inside[id] && known[id] != takenOut { // otherwise somebody added it since another undo
			change.Taken = append(change.Taken, id)
		}
	}
	for _, id := range entry.Taken {
		if inside[id] || known[id] == added { // somebody took it out since another undo
			continue
		}
		switch _, err := u.checkedStacks.StackOf(ctx, id); {
		case errors.Is(err, ports.ErrNoAsset): // it was deleted
		case err != nil:
			return err
		default:
			change.Added = append(change.Added, id)
		}
	}
	if len(change.Added)+len(change.Taken) == 0 {
		return nil
	}
	return u.record(change, func(done *ports.Entry) error {
		err := changeAlbum(ctx, u.store, done)
		if !done.Unknown {
			u.done.addN("taken out of albums", len(done.Taken))
			u.done.addN("put back into albums", len(done.Added))
		}
		return err
	})
}
