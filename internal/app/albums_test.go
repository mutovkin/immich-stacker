package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/immichtest"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// gallery is a server that really changes its albums too.
type gallery struct {
	*server

	albums []immichtest.PhotoAlbum
	named  int    // number of albums ever created, so that no ID is used twice
	reads  int    // number of requests for the list of albums
	denied string // photo that cannot be added
}

func (g *gallery) Albums(context.Context) ([]ports.Album, error) {
	g.reads++
	var list []ports.Album
	for _, album := range g.albums {
		list = append(list, ports.Album{ID: album.ID, Name: album.Name})
	}
	return list, nil
}

func (g *gallery) find(id string) *immichtest.PhotoAlbum {
	for i := range g.albums {
		if g.albums[i].ID == id {
			return &g.albums[i]
		}
	}
	return &immichtest.PhotoAlbum{}
}

func (g *gallery) AlbumPhotos(_ context.Context, id string) ([]string, error) {
	return slices.Clone(g.find(id).Assets), nil
}

func (g *gallery) CreateAlbum(_ context.Context, name string) (string, error) {
	g.named++
	id := fmt.Sprint("album", g.named)
	if err := g.step(func() { g.albums = append(g.albums, immichtest.PhotoAlbum{ID: id, Name: name}) }); err != nil {
		return "", err
	}
	return id, nil
}

func (g *gallery) AddToAlbum(_ context.Context, id string, photos []string) (added []string, err error) {
	var refused error
	err = g.step(func() {
		for _, photo := range photos {
			switch album := g.find(id); {
			case photo == g.denied:
				refused = ports.ErrRefused
			case !slices.Contains(album.Assets, photo):
				album.Assets = append(album.Assets, photo)
				added = append(added, photo)
			}
		}
	})
	return added, errors.Join(err, refused)
}

func (g *gallery) RemoveFromAlbum(_ context.Context, id string, photos []string) (removed []string, err error) {
	err = g.step(func() {
		album := g.find(id)
		for _, photo := range photos {
			if i := slices.Index(album.Assets, photo); i >= 0 {
				album.Assets = slices.Delete(slices.Clone(album.Assets), i, i+1)
				removed = append(removed, photo)
			}
		}
	})
	return removed, err
}

// shown describes the photos in the albums. An empty album looks like none.
func (g *gallery) shown() string {
	var b strings.Builder
	for _, album := range g.albums {
		if len(album.Assets) > 0 {
			fmt.Fprintf(&b, "%s: %s\n", album.Name, strings.Join(slices.Sorted(slices.Values(album.Assets)), " "))
		}
	}
	return b.String()
}

const (
	exportA = shotA + "-x.jxl"
	exportB = shotB + "-x.jxl"
	newerA  = shotA + "-y.jxl"
	mergedC = shotC + "-HDR.dng"
)

// edits holds two edited photos, a merged HDR photo and a RAW file.
func edits() *gallery {
	return &gallery{server: &server{library: &library{sources: []domain.Source{
		source(shotA + ".rw2"), source(exportA), source(shotB + ".rw2"), source(exportB),
		source(shotC + ".rw2"), source(mergedC), source("20210906-130000-P1000200.rw2"),
	}}}}
}

// export adds a newer export of the first photo.
func (g *gallery) export() {
	newer := source(newerA)
	newer.ModifiedAt = "2026-01-01T00:00:00Z"
	g.sources = append(slices.Clone(g.sources), newer)
}

func filling() Options {
	options := allChanges
	options.Albums = map[domain.Topic]string{domain.TopicEdited: "Edited", domain.TopicHDR: "HDR"}
	return options
}

func (g *gallery) service(journals ports.JournalStore) Service {
	service := serviceOf(g.server, journals)
	service.Albums = g
	return service
}

func (g *gallery) run(t *testing.T, journals ports.JournalStore, options Options) string {
	t.Helper()
	var out strings.Builder
	service := g.service(journals)
	service.Report = NewTextReporter(&out, &out)
	if err := service.Run(t.Context(), options); err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	return out.String()
}

func (g *gallery) want(t *testing.T, want string) {
	t.Helper()
	if got := g.shown(); got != want {
		t.Errorf("albums:\n%s\nwant:\n%s", got, want)
	}
}

const filled = "Edited: " + exportA + " " + exportB + "\nHDR: " + mergedC + "\n"

func TestAlbumsAreFilled(t *testing.T) {
	t.Parallel()
	lib, journals := edits(), &shelf{}

	dry := filling()
	dry.Apply, dry.Show = false, 1
	out := lib.run(t, journals, dry)
	if lib.changes != 0 || len(lib.albums) != 0 || len(journals.journals) != 0 {
		t.Errorf("a dry run made %d changes", lib.changes)
	}
	const planned = "album Edited         new, 2 to add, 0 to take out\n    + /mnt/photos/2021/A/" + exportA +
		"\nalbum HDR            new, 1 to add, 0 to take out\n"
	if !strings.Contains(out, planned) {
		t.Errorf("report = %s, want it to contain:\n%s", out, planned)
	}

	out = lib.run(t, journals, filling())
	lib.want(t, filled)
	if want := "applied: create: 3, album created: 2, added to albums: 3; 0 failed"; !strings.Contains(out, want) {
		t.Errorf("report = %s, want %q", out, want)
	}
	if out := lib.run(t, journals, filling()); !strings.Contains(out, "nothing to do") || len(journals.journals) != 1 {
		t.Errorf("second run: %s", out)
	}
}

func TestAlbumsAreNotReadUnlessWanted(t *testing.T) {
	t.Parallel()
	lib := edits()
	lib.run(t, &shelf{}, allChanges)
	if lib.reads != 0 || len(lib.albums) != 0 {
		t.Errorf("%d requests, albums = %v", lib.reads, lib.albums)
	}
}

func TestAlbumFollowsTheCover(t *testing.T) {
	t.Parallel()
	lib, journals := edits(), &shelf{}
	lib.run(t, journals, filling())
	edited := lib.find("album1")
	edited.Assets = append(edited.Assets, "20210906-130000-P1000200.rw2") // by the owner
	lib.export()
	out := lib.run(t, journals, filling())
	lib.want(t, "Edited: "+newerA+" "+exportB+" 20210906-130000-P1000200.rw2\nHDR: "+mergedC+"\n")
	if want := "added to albums: 1, taken out of albums: 1; 0 failed"; !strings.Contains(out, want) {
		t.Errorf("report = %s, want %q", out, want)
	}
}

func TestAlbumWithoutJournals(t *testing.T) {
	t.Parallel()
	lib := edits()
	lib.run(t, &shelf{}, filling())
	lib.export()
	lib.run(t, &shelf{}, filling()) // the old export may be a choice of the owner
	lib.want(t, "Edited: "+exportA+" "+newerA+" "+exportB+"\nHDR: "+mergedC+"\n")
}

func TestOwnerHasTheLastWord(t *testing.T) {
	t.Parallel()
	lib, journals := edits(), &shelf{}
	lib.run(t, journals, filling())
	edited := lib.find("album1")
	edited.Name, edited.Assets = "Best photos", []string{exportB}
	lib.export() // the photo that was taken out is not the cover any more, so the new one counts
	lib.run(t, journals, filling())
	lib.want(t, "Best photos: "+newerA+" "+exportB+"\nHDR: "+mergedC+"\n")

	lib.find("album1").Assets = []string{newerA}
	out := lib.run(t, journals, filling())
	lib.want(t, "Best photos: "+newerA+"\nHDR: "+mergedC+"\n")
	if want := "0 to add, 0 to take out (1 not added again, because somebody took them out)"; !strings.Contains(out, want) {
		t.Errorf("report = %s, want %q", out, want)
	}

	// Another name in the settings means another album.
	other := filling()
	other.Albums = map[domain.Topic]string{domain.TopicEdited: "Exports"}
	lib.run(t, journals, other)
	lib.want(t, "Best photos: "+newerA+"\nHDR: "+mergedC+"\nExports: "+newerA+" "+exportB+"\n")

	lib.albums = lib.albums[1:2] // a deleted album is made again as long as its name is in the settings
	lib.run(t, journals, filling())
	lib.want(t, "HDR: "+mergedC+"\nEdited: "+newerA+" "+exportB+"\n")
}

func TestAlbumsOfOneName(t *testing.T) {
	t.Parallel()
	lib, journals := edits(), &shelf{}
	lib.albums = []immichtest.PhotoAlbum{{ID: "a", Name: "Edited"}, {ID: "b", Name: "Edited", Assets: []string{"x"}}}
	err := lib.service(journals).Run(t.Context(), filling())
	if !errors.Is(err, errSameName) || !strings.Contains(err.Error(), `"Edited"`) || lib.changes != 0 {
		t.Errorf("err = %v, %d changes", err, lib.changes)
	}

	lib.albums = lib.albums[:1]
	lib.run(t, journals, filling()) // an album of the owner is used
	lib.albums = slices.Insert(lib.albums, 0, immichtest.PhotoAlbum{ID: "c", Name: "Edited"})
	lib.export()
	lib.run(t, journals, filling()) // the one that was filled before counts
	lib.want(t, "Edited: "+newerA+" "+exportB+"\nHDR: "+mergedC+"\n")
}

func TestAlbumsAfterFailures(t *testing.T) {
	t.Parallel()
	const complete = "Edited: " + newerA + " " + exportB + "\nHDR: " + mergedC + "\n"
	failing := func(t *testing.T, lib *gallery, journals *shelf, at int) {
		t.Helper()
		lib.with(end{at: at, refuse: true}, func() {
			if err := lib.service(journals).Run(t.Context(), filling()); !errors.Is(err, ErrFailedActions) {
				t.Errorf("err = %v", err)
			}
		})
	}
	t.Run("stack", func(t *testing.T) {
		t.Parallel()
		lib, journals := edits(), &shelf{}
		lib.run(t, journals, filling())
		lib.export()
		failing(t, lib, journals, 1) // the old stack cannot be removed
		lib.want(t, filled)
		lib.run(t, journals, filling())
		lib.want(t, complete)
	})
	t.Run("album", func(t *testing.T) {
		t.Parallel()
		lib, journals := edits(), &shelf{}
		lib.export()
		failing(t, lib, journals, 4) // after three stacks
		lib.want(t, "HDR: "+mergedC+"\n")
		lib.run(t, journals, filling())
		lib.want(t, "HDR: "+mergedC+"\nEdited: "+newerA+" "+exportB+"\n")
	})
	t.Run("one photo", func(t *testing.T) {
		t.Parallel()
		lib, journals := edits(), &shelf{}
		lib.export()
		lib.denied = exportB
		if err := lib.service(journals).Run(t.Context(), filling()); !errors.Is(err, ErrFailedActions) {
			t.Errorf("err = %v", err)
		}
		lib.want(t, "Edited: "+newerA+"\nHDR: "+mergedC+"\n")
		lib.denied = ""
		lib.run(t, journals, filling())
		lib.want(t, complete)
	})
	t.Run("signal", func(t *testing.T) {
		t.Parallel()
		lib, journals := edits(), &shelf{}
		ctx, cancel := context.WithCancel(t.Context())
		lib.listed = cancel
		if err := lib.service(journals).Run(ctx, filling()); !errors.Is(err, context.Canceled) || lib.changes != 0 {
			t.Errorf("err = %v, %d changes", err, lib.changes)
		}
	})
}

func TestManyPhotosForAnAlbum(t *testing.T) {
	t.Parallel()
	lib := &gallery{server: &server{library: &library{}}}
	for i := range albumBatch + 1 {
		stem := fmt.Sprintf("20210906-%02d%02d00-P%07d", i/60, i%60, 1000000+10*i)
		lib.sources = append(lib.sources, source(stem+".rw2"), source(stem+"-x.jxl"))
	}
	journals := &shelf{}
	lib.run(t, journals, filling())
	if n := len(lib.find("album1").Assets); n != albumBatch+1 {
		t.Errorf("%d photos in the album", n)
	}
	entries := journals.last()
	if n := len(entries[len(entries)-3].Added); n != albumBatch {
		t.Errorf("%d photos in the first request", n)
	}
}

// However a run ends, its undo brings back the first albums. A second undo changes nothing, and the next run
// fills the albums again.
func TestUndoOfAlbumsAfterEveryKindOfEnd(t *testing.T) {
	t.Parallel()
	const changes = 5 // two for the stack, one photo added, one taken out, and one that the owner deleted
	for _, runEnd := range ends(changes - 1) {
		for _, undoEnd := range ends(changes) {
			name := fmt.Sprintf("run %+v, undo %+v", runEnd, undoEnd)
			lib, journals := edits(), &shelf{}
			lib.run(t, journals, filling())
			lib.changes = 0
			before := len(journals.journals)
			lib.export()
			lib.with(runEnd, func() {
				_ = lib.service(journals).Run(t.Context(), filling())
				if runEnd.at == 0 && lib.changes != changes-1 {
					t.Fatalf("the run makes %d changes", lib.changes)
				}
			})
			if len(journals.journals) != before+1 {
				t.Fatalf("%s: no journal", name)
			}
			entries := journals.last()
			lib.with(undoEnd, func() { _ = lib.service(journals).Undo(t.Context(), entries) })
			if err := lib.service(journals).Undo(t.Context(), entries); err != nil || lib.shown() != filled {
				t.Errorf("%s: %v, albums:\n%s\nwant:\n%s", name, err, lib.shown(), filled)
			}
			lib.changes = 0
			if err := lib.service(journals).Undo(t.Context(), entries); err != nil || lib.changes != 0 {
				t.Errorf("%s: repeated undo: %v, %d changes", name, err, lib.changes)
			}
			lib.run(t, journals, filling())
			lib.want(t, "Edited: "+newerA+" "+exportB+"\nHDR: "+mergedC+"\n")
		}
	}
}

func TestUndoOfTheFirstAlbums(t *testing.T) {
	t.Parallel()
	const changes = 7 // three stacks, two albums and their photos
	for _, runEnd := range ends(changes) {
		lib, journals := edits(), &shelf{}
		lib.with(runEnd, func() { _ = lib.service(journals).Run(t.Context(), filling()) })
		run := journals.last()
		if err := lib.service(journals).Undo(t.Context(), run); err != nil || lib.shown() != "" || lib.state() != "" {
			t.Errorf("%+v: %v, albums:\n%s\nstacks:\n%s", runEnd, err, lib.shown(), lib.state())
		}
		if runEnd.at > 0 {
			continue
		}
		for range 2 { // the undo of the undo, and the undo of the run again
			if err := lib.service(journals).Undo(t.Context(), journals.last()); err != nil || lib.shown() != filled {
				t.Errorf("undo of an undo: %v, albums:\n%s", err, lib.shown())
			}
			if err := lib.service(journals).Undo(t.Context(), run); err != nil || lib.shown() != "" {
				t.Errorf("repeated undo: %v, albums:\n%s", err, lib.shown())
			}
		}
	}
}

func TestUndoLeavesAlbumsOfTheOwner(t *testing.T) {
	t.Parallel()
	lib, journals := edits(), &shelf{}
	lib.run(t, journals, filling())
	run := journals.last()
	undo := func() {
		t.Helper()
		if err := lib.service(journals).Undo(t.Context(), run); err != nil {
			t.Error(err)
		}
	}
	lib.find("album1").Assets = append(lib.find("album1").Assets, "holiday.jpg")
	lib.albums = lib.albums[:1] // one was deleted
	undo()
	lib.want(t, "Edited: holiday.jpg\n")
	lib.find("album1").Assets = append(lib.find("album1").Assets, exportA) // now by hand
	undo()
	lib.want(t, "Edited: "+exportA+" holiday.jpg\n")
}

func TestUndoDoesNotPutDeletedPhotosBack(t *testing.T) {
	t.Parallel()
	lib, journals := edits(), &shelf{}
	lib.run(t, journals, filling())
	lib.export()
	lib.run(t, journals, filling())
	lib.missing = map[string]bool{exportA: true}
	service := lib.service(journals)
	service.Report = NewTextReporter(io.Discard, io.Discard)
	_ = service.Undo(t.Context(), journals.last()) // the stack cannot be restored either
	lib.want(t, "Edited: "+exportB+"\nHDR: "+mergedC+"\n")
}

func TestLogOfAlbums(t *testing.T) {
	t.Parallel()
	lib := edits()
	options := filling()
	options.Apply = false
	got, err := logged(t, lib.library, func(s Service) error {
		s.Albums = lib
		return s.Run(t.Context(), options)
	})
	if err != nil {
		t.Fatal(err)
	}
	wantEvents(t, got[2:4],
		`{"album":"Edited","level":"INFO","msg":"album planned","new":true,"not_added_again":0,"to_add":2,"to_take_out":0}`,
		`{"album":"HDR","level":"INFO","msg":"album planned","new":true,"not_added_again":0,"to_add":1,"to_take_out":0}`)
}
