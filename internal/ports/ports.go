// Package ports defines what the application needs from the outside world.
package ports

import (
	"context"
	"errors"
	"iter"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

// AssetSource reads the images of a photo library.
type AssetSource interface {
	// Assets yields every active image, or those of one library if the ID is not empty.
	// It ends after the first error.
	Assets(ctx context.Context, libraryID string) iter.Seq2[domain.Source, error]
}

// AssetWatcher answers short questions about the images of a photo library, so that a service need not read
// all of them. Like AssetSource, it can be limited to one library, and ends after the first error.
type AssetWatcher interface {
	// Changed yields the images that changed at this time of the server or later. Those whose metadata has
	// not been read yet are left out.
	Changed(ctx context.Context, libraryID string, since time.Time) iter.Seq2[domain.Source, error]
	// Unread yields the images whose metadata has not been read yet. Assets does not yield most of them.
	Unread(ctx context.Context, libraryID string) iter.Seq2[domain.Source, error]
}

var (
	// ErrNoStack means that a stack does not exist.
	ErrNoStack = errors.New("no such stack")
	// ErrNoAsset means that an asset does not exist, or belongs to another user.
	ErrNoAsset = errors.New("no such photo")
	// ErrRefused means that the library refused a request and changed nothing. After any other error,
	// the change may have been made.
	ErrRefused = errors.New("refused")
	// ErrLocked means that another program is changing stacks.
	ErrLocked = errors.New("another run is in progress")
)

// StackStore reads and changes stacks. Only this and AlbumStore change a library.
type StackStore interface {
	Stacks(ctx context.Context) ([]domain.Stack, error)
	// Stack returns the present state of a stack, or ErrNoStack.
	Stack(ctx context.Context, stackID string) (domain.Stack, error)
	// StackOf returns the ID of the stack that holds an asset, an empty text, or ErrNoAsset. Immich says
	// nothing about a stack if all its assets but the cover are archived.
	StackOf(ctx context.Context, assetID string) (string, error)
	// CreateStack returns the ID of the new stack. The first asset is its cover. The library takes the
	// assets out of other stacks. It also dissolves a stack whose cover is one of them, and adds the
	// rest of its assets to the new one.
	CreateStack(ctx context.Context, assetIDs []string) (string, error)
	SetCover(ctx context.Context, stackID, assetID string) error
	DeleteStack(ctx context.Context, stackID string) error
}

// Album is an album of the owner.
type Album struct{ ID, Name string }

// AlbumStore reads and changes albums. The two methods that change one return the assets for which that was
// done. If this was not possible for some, they also return ErrRefused. After any other error, nobody knows.
type AlbumStore interface {
	// Albums returns those that belong to the owner of the API key.
	Albums(ctx context.Context) ([]Album, error)
	// AlbumPhotos returns the IDs of the active images in an album.
	AlbumPhotos(ctx context.Context, albumID string) ([]string, error)
	// CreateAlbum returns the ID of a new and empty album.
	CreateAlbum(ctx context.Context, name string) (string, error)
	// AddToAlbum leaves out the assets that the album has already.
	AddToAlbum(ctx context.Context, albumID string, assetIDs []string) (added []string, err error)
	// RemoveFromAlbum leaves out the assets that are not in the album.
	RemoveFromAlbum(ctx context.Context, albumID string, assetIDs []string) (removed []string, err error)
}

// Entry records one attempted action with everything needed to reverse it.
type Entry struct {
	Action   string         `json:"action"`
	Cover    string         `json:"cover"`                 // file name, for the reader
	Stack    string         `json:"stack,omitempty"`       // stack that got another cover
	OldCover string         `json:"old_primary,omitempty"` // its previous cover
	NewCover string         `json:"new_primary,omitempty"` // its new cover; older journals lack it
	Removed  []RemovedStack `json:"removed,omitempty"`
	Assets   []string       `json:"assets,omitempty"` // files of the new stack, cover first; older journals lack them
	Created  string         `json:"created,omitempty"`
	// ChosenCover means that the owner chose the cover of the new stack, and the rules would take another one.
	ChosenCover bool `json:"chosen_cover,omitzero"`
	// Panorama means that the stack is a panorama that was found by its pictures.
	Panorama bool   `json:"panorama,omitzero"`
	Replaces string `json:"replaces,omitempty"` // removed stack that an undo created again under another ID
	// Album is the ID of the album that was changed. Then Cover is its name in the settings.
	Album string   `json:"album,omitempty"`
	Topic string   `json:"topic,omitempty"`     // what the album is for
	Added []string `json:"added,omitempty"`     // photos that the album got
	Taken []string `json:"taken_out,omitempty"` // photos that it lost
	Error string   `json:"error,omitempty"`
	// Unknown means that the change of a cover or an album, or the new stack, failed but may have been made.
	Unknown bool `json:"unknown,omitzero"`
	// Begun marks a line that was written before the change. The next line holds the outcome, so this
	// one counts only if it is the last. Then the program ended in between.
	Begun bool `json:"begun,omitzero"`
}

// RemovedStack is a stack that was deleted to make room for a larger one.
type RemovedStack struct {
	ID     string   `json:"id,omitempty"` // older journals lack it
	Cover  string   `json:"primary"`
	Assets []string `json:"assets"`
}

// ActionUndo is the action of the entries that an undo writes. They can be undone too.
const ActionUndo = "undo"

// ActionAlbum is the action of the entries for albums.
const ActionAlbum = "album"

// JournalStore keeps journals.
type JournalStore interface {
	// Lock keeps other programs from changing stacks until release is called or this program ends. It
	// returns ErrLocked if another one has the lock.
	Lock() (release func(), err error)
	// Create starts a new journal for a run or an undo. It never replaces an existing one.
	Create(undo bool) (Journal, error)
	// Journals yields the entries of every journal, oldest first. After an error it goes on with the
	// next journal.
	Journals() iter.Seq2[[]Entry, error]
}

// Status is what a service says about itself.
type Status struct {
	Alive    time.Time `json:"alive"`             // last sign of life
	Deadline time.Time `json:"deadline,omitzero"` // when the run in progress has to be over, zero between runs
	Ended    time.Time `json:"ended,omitzero"`    // end of the last run
	Failures int       `json:"failures"`          // failed runs in a row
	Error    string    `json:"error,omitempty"`   // why the last run failed
}

// ErrNoStatus means that no service has written a status.
var ErrNoStatus = errors.New("no service has run with this journal folder")

// StatusStore keeps the status of a service.
type StatusStore interface {
	WriteStatus(status Status) error
	// Status returns ErrNoStatus if there is none.
	Status() (Status, error)
}

// Journal records one run.
type Journal interface {
	// Name tells the owner where to find the journal.
	Name() string
	// Write stores the entry before it returns.
	Write(entry Entry) error
	Close() error
}
