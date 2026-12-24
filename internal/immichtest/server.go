// Package immichtest simulates the part of the Immich API that the tool uses.
package immichtest

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Key is the API key the server accepts.
const Key = "not-a-real-key"

// maxPage is smaller than the page size clients ask for, so that paging is always used.
const maxPage = 50

// Stack is a stack held by the server.
type Stack struct {
	ID     string
	Cover  string
	Assets []string
}

// PhotoAlbum is an album held by the server.
type PhotoAlbum struct {
	ID     string
	Name   string
	Assets []string
}

// Server is an Immich server with an invented library. Create it with New.
type Server struct {
	mu      sync.Mutex
	assets  []map[string]any
	stacks  []Stack
	albums  []PhotoAlbum
	created int // number of stacks and albums created
	changes []string
	fail    map[int]bool
}

// New returns a server for the given assets, in the JSON form of the API, and stacks.
func New(assets []map[string]any, stacks []Stack) *Server {
	return &Server{assets: assets, stacks: slices.Clone(stacks), fail: map[int]bool{}}
}

// FailChange makes the n-th changing request fail, counted from 1.
func (s *Server) FailChange(n int) { s.fail[n] = true }

// Changes lists the changing requests received so far, with their bodies.
func (s *Server) Changes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.changes)
}

// Stacks lists the current stacks.
func (s *Server) Stacks() []Stack {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.stacks)
}

// Albums lists the current albums.
func (s *Server) Albums() []PhotoAlbum {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.albums)
}

// SetAlbums replaces the albums, as their owner can.
func (s *Server) SetAlbums(albums ...PhotoAlbum) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.albums = albums
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("x-api-key") != Key {
		reject(w, http.StatusUnauthorized, "invalid API key")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		reject(w, http.StatusBadRequest, err.Error())
		return
	}
	route := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api")
	switch route {
	case "POST /search/metadata":
		s.search(w, body)
		return
	case "GET /stacks":
		s.list(w)
		return
	case "GET /albums":
		s.listAlbums(w, r.URL.Query().Get("isOwned"))
		return
	}
	if r.Method == http.MethodGet {
		s.get(w, strings.TrimPrefix(route, "GET "))
		return
	}
	s.changes = append(s.changes, strings.TrimSpace(route+" "+compact(body)))
	if s.fail[len(s.changes)] {
		reject(w, http.StatusInternalServerError, "simulated failure")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/albums") {
		s.changeAlbum(w, route, body)
		return
	}
	id, _ := strings.CutPrefix(r.URL.Path, "/api/stacks/")
	switch {
	case route == "POST /stacks":
		s.create(w, body)
	case r.Method == http.MethodPut && id != r.URL.Path:
		s.setCover(w, id, body)
	case r.Method == http.MethodDelete && id != r.URL.Path:
		s.remove(w, id)
	default:
		reject(w, http.StatusNotFound, "unknown route")
	}
}

// compact gives equal JSON values an equal text.
func compact(body []byte) string {
	var value any
	if len(body) == 0 || json.Unmarshal(body, &value) != nil {
		return ""
	}
	text, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return ""
	}
	return string(text)
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, value) // the client notices a broken connection
}

func reject(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]any{"message": message})
}

func (s *Server) search(w http.ResponseWriter, body []byte) {
	var query struct {
		Size      int      `json:"size"`
		Page      int      `json:"page"`
		LibraryID string   `json:"libraryId"`
		Type      string   `json:"type"`
		WithExif  bool     `json:"withExif"`
		AlbumIDs  []string `json:"albumIds"`
	}
	if err := json.Unmarshal(body, &query); err != nil || query.Page < 1 || query.WithExif == (query.AlbumIDs != nil) || query.Type != "IMAGE" {
		reject(w, http.StatusBadRequest, "bad search")
		return
	}
	var found []map[string]any
	for _, a := range s.assets {
		if (query.LibraryID == "" || a["libraryId"] == query.LibraryID) && (query.AlbumIDs == nil || s.inAlbum(query.AlbumIDs, a["id"])) {
			found = append(found, a)
		}
	}
	size := min(query.Size, maxPage)
	from := min((query.Page-1)*size, len(found))
	to := min(from+size, len(found))
	var next any
	if to < len(found) {
		next = strconv.Itoa(query.Page + 1)
	}
	reply(w, http.StatusOK, map[string]any{
		"assets": map[string]any{"items": found[from:to], "nextPage": next},
	})
}

func (s *Server) list(w http.ResponseWriter) {
	stacks := make([]map[string]any, 0, len(s.stacks))
	for _, stack := range s.stacks {
		stacks = append(stacks, stack.json())
	}
	reply(w, http.StatusOK, stacks)
}

func (s Stack) json() map[string]any {
	members := make([]map[string]any, 0, len(s.Assets))
	for _, id := range s.Assets {
		members = append(members, map[string]any{"id": id})
	}
	return map[string]any{"id": s.ID, "primaryAssetId": s.Cover, "assets": members}
}

// get answers with one stack or one asset.
func (s *Server) get(w http.ResponseWriter, route string) {
	if id, ok := strings.CutPrefix(route, "/stacks/"); ok {
		for _, stack := range s.stacks {
			if stack.ID == id {
				reply(w, http.StatusOK, stack.json())
				return
			}
		}
	}
	if id, ok := strings.CutPrefix(route, "/assets/"); ok {
		asset := map[string]any{"id": id, "stack": nil}
		for _, stack := range s.stacks {
			if slices.Contains(stack.Assets, id) {
				asset["stack"] = map[string]any{"id": stack.ID, "primaryAssetId": stack.Cover}
			}
		}
		reply(w, http.StatusOK, asset)
		return
	}
	reject(w, http.StatusBadRequest, "not found")
}

func (s *Server) create(w http.ResponseWriter, body []byte) {
	var request struct {
		AssetIDs []string `json:"assetIds"`
	}
	if err := json.Unmarshal(body, &request); err != nil || len(request.AssetIDs) < 2 {
		reject(w, http.StatusBadRequest, "a stack needs two assets")
		return
	}
	s.created++
	stack := Stack{ID: fmt.Sprintf("created-%d", s.created), Cover: request.AssetIDs[0], Assets: request.AssetIDs}
	s.stacks = Join(s.stacks, stack)
	reply(w, http.StatusCreated, map[string]any{"id": stack.ID, "primaryAssetId": stack.Cover})
}

// Join adds a stack to others like Immich. The new stack takes its files out of the others. It also gets
// the rest of a stack whose cover it takes.
func Join(stacks []Stack, added Stack) []Stack {
	added.Assets = slices.Clone(added.Assets)
	var list []Stack
	for _, old := range stacks {
		rest := slices.DeleteFunc(slices.Clone(old.Assets), func(id string) bool { return slices.Contains(added.Assets, id) })
		if slices.Contains(added.Assets, old.Cover) {
			added.Assets = append(added.Assets, rest...)
			continue
		}
		list = append(list, Stack{ID: old.ID, Cover: old.Cover, Assets: rest})
	}
	return append(list, added)
}

func (s *Server) setCover(w http.ResponseWriter, id string, body []byte) {
	var request struct {
		Cover string `json:"primaryAssetId"`
	}
	i := slices.IndexFunc(s.stacks, func(stack Stack) bool { return stack.ID == id })
	if err := json.Unmarshal(body, &request); err != nil || i < 0 || !slices.Contains(s.stacks[i].Assets, request.Cover) {
		reject(w, http.StatusBadRequest, "no such stack or asset")
		return
	}
	s.stacks[i].Cover = request.Cover
	reply(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) remove(w http.ResponseWriter, id string) {
	before := len(s.stacks)
	s.stacks = slices.DeleteFunc(s.stacks, func(stack Stack) bool { return stack.ID == id })
	if len(s.stacks) == before {
		reject(w, http.StatusBadRequest, "no such stack")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
