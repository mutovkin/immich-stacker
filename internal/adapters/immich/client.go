// Package immich talks to the Immich API.
package immich

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

const (
	requestTimeout = 2 * time.Minute
	pageSize       = 1000
	maxErrorText   = 300 // characters of a server error that are shown
)

var (
	_ ports.AssetSource = (*Client)(nil)
	_ ports.StackStore  = (*Client)(nil)
	_ ports.AlbumStore  = (*Client)(nil)

	_ ports.AssetWatcher = (*Client)(nil)
)

// Client sends requests to one Immich server.
type Client struct {
	base string
	key  string
	http *http.Client
}

// New returns a client for the server at the given address, without /api.
func New(address, key string) (*Client, error) {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q is not an http or https address", address)
	}
	return &Client{
		base: strings.TrimRight(address, "/") + "/api",
		key:  key,
		http: &http.Client{
			Timeout: requestTimeout,
			// Following a redirect would send the API key to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// call sends a request and decodes the reply into result, unless result is nil.
func (c *Client) call(ctx context.Context, route string, body, result any) error {
	reply, err := c.send(ctx, route, body)
	if err != nil {
		return fmt.Errorf("%s: %w", route, err)
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(reply, result, jsontext.AllowInvalidUTF8(true)); err != nil {
		return fmt.Errorf("%s: unexpected reply: %w", route, err)
	}
	return nil
}

// send returns the reply body. The route is a method and a path.
func (c *Client) send(ctx context.Context, route string, body any) ([]byte, error) {
	var content io.Reader = http.NoBody
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(text)
	}
	method, path, _ := strings.Cut(route, " ")
	request, err := http.NewRequestWithContext(ctx, method, c.base+path, content)
	if err != nil {
		return nil, err
	}
	request.Header.Set("X-Api-Key", c.key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")

	response, err := c.http.Do(request)
	if err != nil {
		if failed, ok := errors.AsType[*url.Error](err); ok {
			return nil, failed.Err // the route already says which request it was
		}
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	reply, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	switch {
	case response.StatusCode >= http.StatusBadRequest:
		return nil, statusError{response.StatusCode, c.shorten(reply)}
	case response.StatusCode >= http.StatusMultipleChoices:
		return nil, fmt.Errorf("HTTP %d: the server redirects, which is not followed; use its final address",
			response.StatusCode)
	}
	return reply, nil
}

// statusError is an answer that reports a failure.
type statusError struct {
	code int
	text string
}

func (e statusError) Error() string { return fmt.Sprintf("HTTP %d %s", e.code, e.text) }

// Is reports whether the server refused the request. After an error of its own, or of a proxy before
// it, the request may have been carried out.
func (e statusError) Is(target error) bool {
	return target == ports.ErrRefused && e.code < http.StatusInternalServerError
}

// shorten makes a server error fit for display. A server or proxy may echo the key.
func (c *Client) shorten(reply []byte) string {
	text := strings.ReplaceAll(strings.ToValidUTF8(string(reply), "\uFFFD"), c.key, "[API key]")
	text = strings.Join(strings.Fields(text), " ") // on one line
	if runes := []rune(text); len(runes) > maxErrorText {
		return string(runes[:maxErrorText])
	}
	return text
}

type assetReply struct {
	ID        string `json:"id"`
	FileName  string `json:"originalFileName"`
	Path      string `json:"originalPath"`
	Modified  string `json:"fileModifiedAt"`
	LocalDate string `json:"localDateTime"`
	Added     string `json:"createdAt"`
	Updated   string `json:"updatedAt"`
	Trashed   bool   `json:"isTrashed"`
	Offline   bool   `json:"isOffline"`
	Stack     struct {
		ID string `json:"id"`
	} `json:"stack"`
	EXIF struct {
		ExposureTime     jsontext.Value `json:"exposureTime"` // text or number
		FNumber          float64        `json:"fNumber"`
		ISO              float64        `json:"iso"`
		Make             string         `json:"make"`
		Model            string         `json:"model"`
		DateTimeOriginal string         `json:"dateTimeOriginal"`
	} `json:"exifInfo"`
}

func (a assetReply) source() domain.Source {
	return domain.Source{
		ID:               a.ID,
		FileName:         a.FileName,
		Path:             a.Path,
		DateTimeOriginal: a.EXIF.DateTimeOriginal,
		LocalDateTime:    a.LocalDate,
		ModifiedAt:       a.Modified,
		ExposureTime:     plainText(a.EXIF.ExposureTime),
		FNumber:          a.EXIF.FNumber,
		ISO:              a.EXIF.ISO,
		Make:             a.EXIF.Make,
		Model:            a.EXIF.Model,
		StackID:          a.Stack.ID,
		AddedAt:          a.Added,
		UpdatedAt:        a.Updated,
	}
}

// plainText returns a JSON text or number without quotes, and an empty text for null.
func plainText(value jsontext.Value) string {
	switch value.Kind() {
	case jsontext.KindString:
		var text string
		_ = json.Unmarshal(value, &text) // the reply has been checked already
		return text
	case jsontext.KindNumber:
		return string(value)
	default:
		return ""
	}
}

// Assets implements ports.AssetSource. It skips trashed and offline assets.
func (c *Client) Assets(ctx context.Context, libraryID string) iter.Seq2[domain.Source, error] {
	query := map[string]any{"withExif": true}
	if libraryID != "" {
		query["libraryId"] = libraryID
	}
	return c.search(ctx, query)
}

// search yields the active images that match the query.
func (c *Client) search(ctx context.Context, query map[string]any) iter.Seq2[domain.Source, error] {
	const route = "POST /search/metadata"
	return func(yield func(domain.Source, error) bool) {
		query["size"], query["withStacked"], query["type"] = pageSize, true, "IMAGE"
		for page := 1; page > 0; {
			query["page"] = page
			var reply struct {
				Assets *struct {
					Items []assetReply   `json:"items"`
					Next  jsontext.Value `json:"nextPage"`
				} `json:"assets"`
			}
			err := c.call(ctx, route, query, &reply)
			if err == nil && reply.Assets == nil {
				err = fmt.Errorf("%s: unexpected reply: no assets", route)
			}
			if err != nil {
				yield(domain.Source{}, err)
				return
			}
			for _, item := range reply.Assets.Items {
				if !item.Trashed && !item.Offline && !yield(item.source(), nil) {
					return
				}
			}
			next := plainText(reply.Assets.Next)
			if next == "" {
				return
			}
			if page, err = strconv.Atoi(next); err != nil {
				yield(domain.Source{}, fmt.Errorf("%s: unexpected reply: next page %q", route, next))
				return
			}
		}
	}
}

type stackReply struct {
	ID     string `json:"id"`
	Cover  string `json:"primaryAssetId"`
	Assets []struct {
		ID string `json:"id"`
	} `json:"assets"`
}

func (r stackReply) stack() domain.Stack {
	stack := domain.Stack{ID: r.ID, Cover: r.Cover}
	for _, asset := range r.Assets {
		stack.Assets = append(stack.Assets, asset.ID)
	}
	return stack
}

// Stacks implements ports.StackStore.
func (c *Client) Stacks(ctx context.Context) ([]domain.Stack, error) {
	var reply []stackReply
	if err := c.call(ctx, "GET /stacks", nil, &reply); err != nil {
		return nil, err
	}
	stacks := make([]domain.Stack, 0, len(reply))
	for _, item := range reply {
		stacks = append(stacks, item.stack())
	}
	return stacks, nil
}

// isMissing reports whether an object does not exist, or belongs to somebody else. Immich calls that a
// bad request. "Not found" would mean that the address is wrong.
func isMissing(err error) bool {
	status, ok := errors.AsType[statusError](err)
	return ok && status.code == http.StatusBadRequest
}

// Stack implements ports.StackStore.
func (c *Client) Stack(ctx context.Context, stackID string) (domain.Stack, error) {
	var reply stackReply
	route := "GET /stacks/" + url.PathEscape(stackID)
	err := c.call(ctx, route, nil, &reply)
	if isMissing(err) {
		return domain.Stack{}, ports.ErrNoStack
	}
	if err == nil && reply.ID != stackID {
		err = fmt.Errorf("%s: unexpected reply: another stack", route)
	}
	return reply.stack(), err
}

// StackOf implements ports.StackStore.
func (c *Client) StackOf(ctx context.Context, assetID string) (string, error) {
	var reply struct {
		ID    string `json:"id"`
		Stack struct {
			ID string `json:"id"`
		} `json:"stack"`
	}
	route := "GET /assets/" + url.PathEscape(assetID)
	if err := c.call(ctx, route, nil, &reply); err != nil {
		if isMissing(err) {
			err = ports.ErrNoAsset
		}
		return "", err
	}
	if reply.ID != assetID {
		return "", fmt.Errorf("%s: unexpected reply: another asset", route)
	}
	return reply.Stack.ID, nil
}

// CreateStack implements ports.StackStore.
func (c *Client) CreateStack(ctx context.Context, assetIDs []string) (string, error) {
	const route = "POST /stacks"
	var reply struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, route, map[string]any{"assetIds": assetIDs}, &reply); err != nil {
		return "", err
	}
	if reply.ID == "" {
		return "", fmt.Errorf("%s: unexpected reply: no stack ID", route)
	}
	return reply.ID, nil
}

// SetCover implements ports.StackStore.
func (c *Client) SetCover(ctx context.Context, stackID, assetID string) error {
	route := "PUT /stacks/" + url.PathEscape(stackID)
	return c.call(ctx, route, map[string]any{"primaryAssetId": assetID}, nil)
}

// DeleteStack implements ports.StackStore. The photos in the stack are not touched.
func (c *Client) DeleteStack(ctx context.Context, stackID string) error {
	return c.call(ctx, "DELETE /stacks/"+url.PathEscape(stackID), nil, nil)
}
