// Package immichtest simulates the part of the Immich API that the tool uses.
package immichtest

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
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
	mu       sync.Mutex
	assets   []map[string]any
	stacks   []Stack
	albums   []PhotoAlbum
	created  int // number of stacks and albums created
	changes  []string
	fail     map[int]bool
	ticks    int // seconds since the start
	searches map[string]int
}

// New returns a server for the given assets, in the JSON form of the API, and stacks.
func New(assets []map[string]any, stacks []Stack) *Server {
	s := &Server{stacks: slices.Clone(stacks), fail: map[int]bool{}}
	s.Import(assets...)
	return s
}

// started is the time of the server at its start. Every import and every change of a stack takes a second.
var started = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Import adds assets, or replaces those with the same ID.
func (s *Server) Import(assets ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ticks++
	for _, asset := range assets {
		asset = maps.Clone(asset)
		asset["updatedAt"] = s.now()
		i := slices.IndexFunc(s.assets, func(old map[string]any) bool { return old["id"] == asset["id"] })
		if i < 0 || s.ticks == 1 { // a repeated asset at the start is on purpose
			s.assets = append(s.assets, asset)
			continue
		}
		s.assets[i] = asset
	}
}

func (s *Server) now() string {
	return started.Add(time.Duration(s.ticks) * time.Second).Format("2006-01-02T15:04:05.000Z")
}

// touch notes a change of assets.
func (s *Server) touch(ids []string) {
	s.ticks++
	for _, asset := range s.assets {
		if id, _ := asset["id"].(string); slices.Contains(ids, id) {
			asset["updatedAt"] = s.now()
		}
	}
}

// Dissolve removes a stack, as the owner can.
func (s *Server) Dissolve(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dissolve(id)
}

func (s *Server) dissolve(id string) (found bool) {
	i := slices.IndexFunc(s.stacks, func(stack Stack) bool { return stack.ID == id })
	if i < 0 {
		return false
	}
	s.touch(s.stacks[i].Assets)
	s.stacks = slices.Delete(s.stacks, i, i+1)
	return true
}

// Searches returns how many times each kind of search was asked for: all, changed, unread or album.
func (s *Server) Searches() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.searches)
}

func (s *Server) searched(kind string) {
	if s.searches == nil {
		s.searches = map[string]int{}
	}
	s.searches[kind]++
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
		Since     string   `json:"updatedAfter"`
		Filter    any      `json:"filter"`
	}
	if json.Unmarshal(body, &query) == nil && query.Filter != nil {
		s.unread(w, body)
		return
	}
	if err := json.Unmarshal(body, &query); err != nil || query.Page < 1 || query.WithExif == (query.AlbumIDs != nil) || query.Type != "IMAGE" {
		reject(w, http.StatusBadRequest, "bad search")
		return
	}
	switch {
	case query.Page > 1:
	case query.AlbumIDs != nil:
		s.searched("album")
	case query.Since != "":
		s.searched("changed")
	default:
		s.searched("all")
	}
	var found []map[string]any
	for _, a := range s.assets {
		if updated, _ := a["updatedAt"].(string); updated < query.Since || query.WithExif && a["unread"] != nil {
			continue
		}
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

// unread answers the search for assets without metadata, which has another form than the others.
func (s *Server) unread(w http.ResponseWriter, body []byte) {
	type is struct {
		EQ any `json:"eq"`
	}
	var query struct {
		Size     int    `json:"size"`
		WithExif bool   `json:"withExif"`
		Cursor   string `json:"cursor"`
		Filter   struct {
			Type      is  `json:"type"`
			Make      *is `json:"make"`
			LibraryID is  `json:"libraryId"`
		} `json:"filter"`
	}
	err := json.Unmarshal(body, &query, json.RejectUnknownMembers(true))
	if err != nil || !query.WithExif || query.Filter.Type.EQ != "IMAGE" || query.Filter.Make == nil || query.Filter.Make.EQ != nil {
		reject(w, http.StatusBadRequest, "bad filter")
		return
	}
	if query.Cursor == "" {
		s.searched("unread")
	}
	var found []map[string]any
	for _, a := range s.assets {
		exif, _ := a["exifInfo"].(map[string]any)
		if exif["make"] == nil && (query.Filter.LibraryID.EQ == nil || a["libraryId"] == query.Filter.LibraryID.EQ) {
			found = append(found, a)
		}
	}
	from, _ := strconv.Atoi(query.Cursor)
	to := min(from+min(query.Size, maxPage), len(found))
	var next any
	if to < len(found) {
		next = strconv.Itoa(to)
	}
	reply(w, http.StatusOK, map[string]any{
		"assets": map[string]any{"items": found[from:to], "nextCursor": next},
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
	s.touch(stack.Assets)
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
	if !s.dissolve(id) {
		reject(w, http.StatusBadRequest, "no such stack")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
