package immich

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

func TestAlbums(t *testing.T) {
	t.Parallel()
	var library []map[string]any
	var all []string
	for i := range 120 { // more than one page
		all = append(all, fmt.Sprint("a", i))
		library = append(library, map[string]any{"id": all[i]})
	}
	server := immichtest.New(library, nil)
	server.SetAlbums(immichtest.PhotoAlbum{ID: "x", Name: "Holiday", Assets: []string{"a5"}})
	client := start(t, server)
	ctx := t.Context()

	id, err := client.CreateAlbum(ctx, "Edited")
	if err != nil || id == "" {
		t.Fatalf("CreateAlbum = %q, %v", id, err)
	}
	if got, err := client.Albums(ctx); err != nil || !reflect.DeepEqual(got, []ports.Album{{ID: "x", Name: "Holiday"}, {ID: id, Name: "Edited"}}) {
		t.Errorf("Albums = %v, %v", got, err)
	}
	if added, err := client.AddToAlbum(ctx, id, all); err != nil || !slices.Equal(added, all) {
		t.Errorf("AddToAlbum = %v, %v", added, err)
	}
	if got, err := client.AlbumPhotos(ctx, id); err != nil || !slices.Equal(got, all) {
		t.Errorf("AlbumPhotos = %v, %v", got, err)
	}
	if removed, err := client.RemoveFromAlbum(ctx, id, []string{"a1", "elsewhere"}); err != nil || !slices.Equal(removed, []string{"a1"}) {
		t.Errorf("RemoveFromAlbum = %v, %v", removed, err)
	}
	// One is in the album, one can be added and one does not exist.
	added, err := client.AddToAlbum(ctx, id, []string{"a0", "a1", "deleted"})
	if !errors.Is(err, ports.ErrRefused) || !slices.Equal(added, []string{"a1"}) {
		t.Errorf("AddToAlbum = %v, %v", added, err)
	}
	if got, err := client.AlbumPhotos(ctx, "x"); err != nil || !slices.Equal(got, []string{"a5"}) {
		t.Errorf("other album = %v, %v", got, err)
	}
	if _, err := client.AddToAlbum(ctx, "missing", all); !errors.Is(err, ports.ErrRefused) {
		t.Errorf("error for a missing album = %v", err)
	}
}

func TestUnexpectedAnswersForAlbums(t *testing.T) {
	t.Parallel()
	client := start(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/albums" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"a","success":true}]`))
	}))
	if _, err := client.CreateAlbum(t.Context(), "Edited"); err == nil {
		t.Error("no error for an album without an ID")
	}
	// The outcome is unknown, so it must not look like a refusal.
	if _, err := client.AddToAlbum(t.Context(), "x", []string{"a", "b"}); err == nil || errors.Is(err, ports.ErrRefused) {
		t.Errorf("error for a missing answer = %v", err)
	}
	if _, err := client.Albums(t.Context()); err == nil {
		t.Error("no error for something else than a list")
	}
}
