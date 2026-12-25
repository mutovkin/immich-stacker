package immich

import (
	"fmt"
	"iter"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/immichtest"
)

func idsOf(photos iter.Seq2[domain.Source, error]) (string, error) {
	var ids []string
	for photo, err := range photos {
		if err != nil {
			return strings.Join(ids, " "), err
		}
		ids = append(ids, photo.ID)
	}
	return strings.Join(ids, " "), nil
}

func photo(id string, exif map[string]any) map[string]any {
	return map[string]any{"id": id, "libraryId": "lib", "exifInfo": exif}
}

func TestChanged(t *testing.T) {
	t.Parallel()
	read := map[string]any{"dateTimeOriginal": "2021-09-06T12:00:00Z"}
	server := immichtest.New([]map[string]any{photo("a", read), photo("b", read)}, nil)
	other := photo("d", read)
	other["libraryId"] = "other"
	server.Import(photo("b", read), photo("c", read), other)
	client := start(t, server)

	second := time.Date(2026, 1, 1, 2, 0, 2, 0, time.FixedZone("", 2*60*60)) // of the import, in another zone
	for _, tt := range []struct {
		library string
		since   time.Time
		want    string
	}{
		{"", second.Add(-time.Second), "a b c d"},
		{"", second, "b c d"},
		{"lib", second, "b c"},
		{"", second.Add(time.Millisecond), ""},
	} {
		if got, err := idsOf(client.Changed(t.Context(), tt.library, tt.since)); got != tt.want || err != nil {
			t.Errorf("changes in %q since %v = %q, %v; want %q", tt.library, tt.since, got, err, tt.want)
		}
	}
}

func TestUnread(t *testing.T) {
	t.Parallel()
	var library []map[string]any
	var want []string
	for i := range 120 { // several pages
		id := fmt.Sprint("a", i)
		switch i % 4 {
		case 0: // from a library folder
			library, want = append(library, photo(id, nil)), append(want, id)
		case 1: // uploaded
			library, want = append(library, photo(id, map[string]any{"fileSizeInByte": 5})), append(want, id)
		case 2: // read, without a camera
			library = append(library, photo(id, map[string]any{"dateTimeOriginal": "2021-09-06T12:00:00Z"}))
		case 3:
			library = append(library, photo(id, map[string]any{"dateTimeOriginal": "2021-09-06T12:00:00Z", "make": "Canon"}))
		}
	}
	for _, state := range []string{"isTrashed", "isOffline"} {
		gone := photo(state, nil)
		gone[state] = true
		library = append(library, gone)
	}
	other := photo("other", nil)
	other["libraryId"] = "other"
	client := start(t, immichtest.New(append(library, other), nil))

	if got, err := idsOf(client.Unread(t.Context(), "lib")); got != strings.Join(want, " ") || err != nil {
		t.Errorf("unread = %q, %v; want %q", got, err, want)
	}
	if got, err := idsOf(client.Unread(t.Context(), "")); got != strings.Join(want, " ")+" other" || err != nil {
		t.Errorf("unread in all libraries = %q, %v", got, err)
	}
	for photo, err := range client.Unread(t.Context(), "") {
		if photo.ID != "a0" || err != nil {
			t.Errorf("first = %q, %v", photo.ID, err)
		}
		break
	}
}

func TestUnreadWithAnOldServer(t *testing.T) {
	t.Parallel()
	for name, reply := range map[string]http.HandlerFunc{
		"refused": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) },
		"other":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) },
	} {
		if _, err := idsOf(start(t, reply).Unread(t.Context(), "")); err == nil || !strings.Contains(err.Error(), "needs Immich 4") {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}
