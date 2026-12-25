package immich

import (
	"context"
	"fmt"
	"iter"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

// timeFormat is that of the times in the API, which end with milliseconds.
const timeFormat = "2006-01-02T15:04:05.000Z"

// Changed implements ports.AssetWatcher.
func (c *Client) Changed(ctx context.Context, libraryID string, since time.Time) iter.Seq2[domain.Source, error] {
	query := map[string]any{"withExif": true, "updatedAfter": since.UTC().Format(timeFormat)}
	if libraryID != "" {
		query["libraryId"] = libraryID
	}
	return c.search(ctx, query)
}

// Unread implements ports.AssetWatcher. While Immich has not read the metadata of an asset, it has no
// camera and no date. The other searches leave out an asset without any metadata, so this one has the form
// that came with Immich 4, which does not. Each page names the place where the next one begins.
func (c *Client) Unread(ctx context.Context, libraryID string) iter.Seq2[domain.Source, error] {
	const route = "POST /search/metadata"
	filter := map[string]any{"type": map[string]any{"eq": "IMAGE"}, "make": map[string]any{"eq": nil}}
	if libraryID != "" {
		filter["libraryId"] = map[string]any{"eq": libraryID}
	}
	query := map[string]any{"size": pageSize, "withExif": true, "filter": filter}
	return func(yield func(domain.Source, error) bool) {
		for {
			var reply struct {
				Assets *struct {
					Items []assetReply `json:"items"`
					Next  string       `json:"nextCursor"`
				} `json:"assets"`
			}
			err := c.call(ctx, route, query, &reply)
			if err == nil && reply.Assets == nil {
				err = fmt.Errorf("%s: unexpected reply: no assets", route)
			}
			if err != nil {
				yield(domain.Source{}, fmt.Errorf("look for photos without metadata, which needs Immich 4: %w", err))
				return
			}
			for _, item := range reply.Assets.Items {
				isRead := item.EXIF.DateTimeOriginal != "" // Immich falls back to the date of the file
				if !isRead && !item.Trashed && !item.Offline && !yield(item.source(), nil) {
					return
				}
			}
			if reply.Assets.Next == "" {
				return
			}
			query["cursor"] = reply.Assets.Next
		}
	}
}
