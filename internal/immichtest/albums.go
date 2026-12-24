package immichtest

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

func (s *Server) listAlbums(w http.ResponseWriter, owned string) {
	if owned != "true" {
		reject(w, http.StatusBadRequest, "the tool must not see albums of others")
		return
	}
	albums := make([]map[string]any, 0, len(s.albums))
	for _, album := range s.albums {
		albums = append(albums, map[string]any{"id": album.ID, "albumName": album.Name, "assetCount": len(album.Assets)})
	}
	reply(w, http.StatusOK, albums)
}

func (s *Server) inAlbum(albums []string, asset any) bool {
	id, _ := asset.(string)
	return slices.ContainsFunc(s.albums, func(a PhotoAlbum) bool { return slices.Contains(albums, a.ID) && slices.Contains(a.Assets, id) })
}

// changeAlbum creates an album, adds photos or takes some out. Like Immich, it answers for each photo.
func (s *Server) changeAlbum(w http.ResponseWriter, route string, body []byte) {
	var request struct {
		Name string   `json:"albumName"`
		IDs  []string `json:"ids"`
	}
	if err := json.Unmarshal(body, &request); err != nil {
		reject(w, http.StatusBadRequest, err.Error())
		return
	}
	if route == "POST /albums" {
		s.created++
		s.albums = append(s.albums, PhotoAlbum{ID: fmt.Sprintf("album-%d", s.created), Name: request.Name})
		reply(w, http.StatusCreated, map[string]any{"id": s.albums[len(s.albums)-1].ID})
		return
	}
	method, path, _ := strings.Cut(route, " ")
	i := slices.IndexFunc(s.albums, func(a PhotoAlbum) bool { return path == "/albums/"+a.ID+"/assets" })
	if i < 0 || method != http.MethodPut && method != http.MethodDelete {
		reject(w, http.StatusBadRequest, "no such album")
		return
	}
	var answers []map[string]any
	for _, id := range request.IDs {
		failure := ""
		has := slices.Contains(s.albums[i].Assets, id)
		switch {
		case method == http.MethodDelete && has:
			s.albums[i].Assets = slices.DeleteFunc(slices.Clone(s.albums[i].Assets), func(other string) bool { return other == id })
		case method == http.MethodDelete:
			failure = "not_found"
		case has:
			failure = "duplicate"
		case !slices.ContainsFunc(s.assets, func(a map[string]any) bool { return a["id"] == id }):
			failure = "no_permission"
		default:
			s.albums[i].Assets = append(slices.Clone(s.albums[i].Assets), id)
		}
		answer := map[string]any{"id": id, "success": failure == ""}
		if failure != "" {
			answer["error"] = failure
		}
		answers = append(answers, answer)
	}
	reply(w, http.StatusOK, answers)
}
