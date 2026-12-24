package immich

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

// description tells the owner in Immich where an album comes from.
const description = "Filled by immich-stacker"

// Albums implements ports.AlbumStore.
func (c *Client) Albums(ctx context.Context) ([]ports.Album, error) {
	var reply []struct {
		ID   string `json:"id"`
		Name string `json:"albumName"`
	}
	if err := c.call(ctx, "GET /albums?isOwned=true", nil, &reply); err != nil {
		return nil, err
	}
	albums := make([]ports.Album, 0, len(reply))
	for _, album := range reply {
		albums = append(albums, ports.Album(album))
	}
	return albums, nil
}

// AlbumPhotos implements ports.AlbumStore.
func (c *Client) AlbumPhotos(ctx context.Context, albumID string) ([]string, error) {
	var ids []string
	for photo, err := range c.search(ctx, map[string]any{"albumIds": []string{albumID}}) {
		if err != nil {
			return nil, err
		}
		ids = append(ids, photo.ID)
	}
	return ids, nil
}

// CreateAlbum implements ports.AlbumStore.
func (c *Client) CreateAlbum(ctx context.Context, name string) (string, error) {
	const route = "POST /albums"
	var reply struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, route, map[string]any{"albumName": name, "description": description}, &reply); err != nil {
		return "", err
	}
	if reply.ID == "" {
		return "", fmt.Errorf("%s: unexpected reply: no album ID", route)
	}
	return reply.ID, nil
}

// AddToAlbum implements ports.AlbumStore.
func (c *Client) AddToAlbum(ctx context.Context, albumID string, assetIDs []string) ([]string, error) {
	return c.changeAlbum(ctx, "PUT", albumID, assetIDs)
}

// RemoveFromAlbum implements ports.AlbumStore. The photos are not touched.
func (c *Client) RemoveFromAlbum(ctx context.Context, albumID string, assetIDs []string) ([]string, error) {
	return c.changeAlbum(ctx, "DELETE", albumID, assetIDs)
}

// changeAlbum returns the assets that were added or removed. The server answers for each of them.
func (c *Client) changeAlbum(ctx context.Context, method, albumID string, assetIDs []string) ([]string, error) {
	route := method + " /albums/" + url.PathEscape(albumID) + "/assets"
	var reply []struct {
		ID      string `json:"id"`
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := c.call(ctx, route, map[string]any{"ids": assetIDs}, &reply); err != nil {
		return nil, err
	}
	if len(reply) != len(assetIDs) {
		return nil, fmt.Errorf("%s: unexpected reply: %d answers for %d photos", route, len(reply), len(assetIDs))
	}
	var changed []string
	var failures []error
	for _, answer := range reply {
		switch {
		case answer.Success:
			changed = append(changed, answer.ID)
		case answer.Error == "duplicate" || answer.Error == "not_found": // it is in the album, or not in it, already
		default:
			failures = append(failures, fmt.Errorf("photo %s: %s", answer.ID, answer.Error))
		}
	}
	if len(failures) > 0 {
		return changed, fmt.Errorf("%s: %d photos %w: %w", route, len(failures), ports.ErrRefused, errors.Join(failures[:min(3, len(failures))]...))
	}
	return changed, nil
}
