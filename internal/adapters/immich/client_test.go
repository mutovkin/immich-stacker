package immich

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/immichtest"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

func start(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := New(server.URL+"/", immichtest.Key)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func collect(client *Client, library string) ([]domain.Source, error) {
	var list []domain.Source
	for src, err := range client.Assets(context.Background(), library) {
		if err != nil {
			return list, err
		}
		list = append(list, src)
	}
	return list, nil
}

func TestAssets(t *testing.T) {
	t.Parallel()
	var library []map[string]any
	for i := range 120 {
		library = append(library, map[string]any{"id": fmt.Sprint("a", i), "libraryId": fmt.Sprint("lib", i%2)})
	}
	library[0] = map[string]any{
		"id": "a0", "libraryId": "lib0", "originalFileName": "x.rw2", "originalPath": "/mnt/photos/x.rw2",
		"fileModifiedAt": "2025-09-01T00:00:00Z", "localDateTime": "2026-01-01T00:00:00Z",
		"createdAt": "2025-12-01T00:00:00.000Z",
		"stack":     map[string]any{"id": "s1"},
		"exifInfo": map[string]any{
			"exposureTime": "1/60", "fNumber": 5.6, "iso": 200, "make": "Panasonic", "model": "DC-G9",
			"dateTimeOriginal": "2021-09-06T12:00:00Z",
		},
	}
	library[1]["exifInfo"] = map[string]any{"exposureTime": 0.5, "fNumber": nil, "iso": nil, "make": nil}
	library[2]["isTrashed"] = true
	library[4]["isOffline"] = true
	client := start(t, immichtest.New(library, nil))

	all, err := collect(client, "")
	if err != nil || len(all) != 118 {
		t.Fatalf("got %d assets and error %v, want 118 active assets", len(all), err)
	}
	want := domain.Source{
		ID: "a0", FileName: "x.rw2", Path: "/mnt/photos/x.rw2",
		DateTimeOriginal: "2021-09-06T12:00:00Z", LocalDateTime: "2026-01-01T00:00:00Z", ModifiedAt: "2025-09-01T00:00:00Z",
		ExposureTime: "1/60", FNumber: 5.6, ISO: 200, Make: "Panasonic", Model: "DC-G9", StackID: "s1",
		AddedAt: "2025-12-01T00:00:00.000Z", UpdatedAt: "2026-01-01T00:00:01.000Z",
	}
	if all[0] != want {
		t.Errorf("asset = %+v, want %+v", all[0], want)
	}
	if all[1].ExposureTime != "0.5" || all[1].FNumber != 0 {
		t.Errorf("numeric exposure = %q, aperture = %v", all[1].ExposureTime, all[1].FNumber)
	}

	some, err := collect(client, "lib1")
	if err != nil || len(some) != 60 {
		t.Errorf("got %d assets and error %v, want 60 assets of one library", len(some), err)
	}
}

func TestStacks(t *testing.T) {
	t.Parallel()
	server := immichtest.New(nil, []immichtest.Stack{{ID: "s1", Cover: "b", Assets: []string{"a", "b"}}})
	client := start(t, server)
	ctx := t.Context()

	stacks, err := client.Stacks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(stacks) != 1 || stacks[0].ID != "s1" || stacks[0].Cover != "b" || !slices.Equal(stacks[0].Assets, []string{"a", "b"}) {
		t.Fatalf("stacks = %+v", stacks)
	}

	if stack, err := client.Stack(ctx, "s1"); err != nil || stack.ID != "s1" || stack.Cover != "b" || !slices.Equal(stack.Assets, []string{"a", "b"}) {
		t.Errorf("Stack = %+v, %v", stack, err)
	}
	if _, err := client.Stack(ctx, "s2"); !errors.Is(err, ports.ErrNoStack) {
		t.Errorf("unknown stack: %v, want %v", err, ports.ErrNoStack)
	}
	for asset, want := range map[string]string{"a": "s1", "c": ""} {
		if id, err := client.StackOf(ctx, asset); err != nil || id != want {
			t.Errorf("StackOf(%s) = %q, %v, want %q", asset, id, err, want)
		}
	}
	if err := client.SetCover(ctx, "s2", "a"); !errors.Is(err, ports.ErrRefused) {
		t.Errorf("change of an unknown stack: %v, want %v", err, ports.ErrRefused)
	}

	if err := client.SetCover(ctx, "s1", "a"); err != nil {
		t.Error(err)
	}
	if err := client.DeleteStack(ctx, "s1"); err != nil {
		t.Error(err)
	}
	id, err := client.CreateStack(ctx, []string{"b", "a"})
	if err != nil || id != "created-1" {
		t.Errorf("CreateStack = %q, %v", id, err)
	}
	want := []string{
		`PUT /stacks/s2 {"primaryAssetId":"a"}`,
		`PUT /stacks/s1 {"primaryAssetId":"a"}`,
		`DELETE /stacks/s1`,
		`POST /stacks {"assetIds":["b","a"]}`,
	}
	if got := server.Changes(); !slices.Equal(got, want) {
		t.Errorf("changes = %q, want %q", got, want)
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()
	answer := func(status int, body string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		})
	}
	tests := []struct {
		name    string
		handler http.Handler
		want    string
	}{
		{"server error", answer(http.StatusInternalServerError, "boom"), "POST /search/metadata: HTTP 500 boom"},
		{"long error text", answer(http.StatusBadGateway, strings.Repeat("ä", 5000)), "HTTP 502 " + strings.Repeat("ä", 300)},
		{"error page", answer(http.StatusBadGateway, "<html>\n  <p>Bad\n</html>\n"), "HTTP 502 <html> <p>Bad </html>"},
		{"echoed key", answer(http.StatusBadRequest, "bad key "+immichtest.Key), "HTTP 400 bad key [API key]"},
		{"malformed reply", answer(http.StatusOK, "<html>"), "POST /search/metadata: unexpected reply"},
		{"reply without assets", answer(http.StatusOK, "{}"), "POST /search/metadata: unexpected reply"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := collect(start(t, tt.handler), "")
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), immichtest.Key) || len(err.Error()) > 800 {
				t.Errorf("error = %q, want it to contain %q", err, tt.want)
			}
		})
	}

	t.Run("no server", func(t *testing.T) {
		t.Parallel()
		client, err := New("http://127.0.0.1:1", immichtest.Key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Stacks(t.Context()); err == nil || !strings.HasPrefix(err.Error(), "GET /stacks: ") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("which answers leave a stack unknown", func(t *testing.T) {
		t.Parallel()
		for status, want := range map[int]struct{ refused, missing bool }{
			http.StatusBadRequest: {true, true}, http.StatusNotFound: {true, false},
			http.StatusUnauthorized: {true, false}, http.StatusForbidden: {true, false},
			http.StatusInternalServerError: {}, http.StatusBadGateway: {}, http.StatusGatewayTimeout: {},
		} {
			client := start(t, answer(status, "no"))
			if err := client.DeleteStack(t.Context(), "s"); err == nil || errors.Is(err, ports.ErrRefused) != want.refused {
				t.Errorf("HTTP %d: %v, want refused = %t", status, err, want.refused)
			}
			if _, err := client.Stack(t.Context(), "s"); err == nil || errors.Is(err, ports.ErrNoStack) != want.missing {
				t.Errorf("HTTP %d: %v, want missing = %t", status, err, want.missing)
			}
			if id, err := client.StackOf(t.Context(), "a"); id != "" || err == nil || errors.Is(err, ports.ErrNoAsset) != want.missing {
				t.Errorf("HTTP %d: StackOf = %q, %v", status, id, err)
			}
		}
		if _, err := start(t, answer(http.StatusOK, "{}")).Stack(t.Context(), "s"); err == nil {
			t.Error("no error for a stack without an ID")
		}
		if _, err := start(t, answer(http.StatusOK, "{}")).StackOf(t.Context(), "a"); err == nil {
			t.Error("no error for an asset without an ID")
		}
	})
	t.Run("created stack without an ID", func(t *testing.T) {
		t.Parallel()
		if _, err := start(t, answer(http.StatusCreated, "{}")).CreateStack(t.Context(), []string{"a", "b"}); err == nil {
			t.Error("no error")
		}
	})
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	t.Parallel()
	var visits int
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { visits++ }))
	defer other.Close()
	client := start(t, http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	_, err := client.Stacks(t.Context())
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Errorf("error = %v, want a redirect error", err)
	}
	if visits != 0 {
		t.Error("the client sent a request to the redirect target")
	}
}

func TestNewRejectsBadAddresses(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"", "immich.example.com", "ftp://immich.example.com", "http://"} {
		if _, err := New(address, "key"); err == nil {
			t.Errorf("New(%q) gave no error", address)
		}
	}
}
