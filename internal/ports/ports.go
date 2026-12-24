// Package ports defines what the application needs from the outside world.
package ports

import (
	"context"
	"errors"
	"iter"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

// AssetSource reads the images of a photo library.
type AssetSource interface {
	// Assets yields every active image, or those of one library if the ID is not empty.
	// It ends after the first error.
	Assets(ctx context.Context, libraryID string) iter.Seq2[domain.Source, error]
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

// StackStore reads and changes stacks. It is the only way the application changes a library.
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
	Error    string `json:"error,omitempty"`
	// Unknown means that the change of a cover or the new stack failed, but may have been made.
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

// Journal records one run.
type Journal interface {
	// Name tells the owner where to find the journal.
	Name() string
	// Write stores the entry before it returns.
	Write(entry Entry) error
	Close() error
}
