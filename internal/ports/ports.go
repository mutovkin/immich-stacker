// Package ports defines what the application needs from the outside world.
package ports

import (
	"context"
	"iter"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

// AssetSource reads the images of a photo library.
type AssetSource interface {
	// Assets yields every active image, or those of one library if the ID is not empty.
	// It ends after the first error.
	Assets(ctx context.Context, libraryID string) iter.Seq2[domain.Source, error]
}

// StackStore reads and changes stacks. It is the only way the application changes a library.
type StackStore interface {
	Stacks(ctx context.Context) ([]domain.Stack, error)
	// CreateStack returns the ID of the new stack. The first asset is its cover.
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
	Removed  []RemovedStack `json:"removed,omitempty"`
	Assets   []string       `json:"assets,omitempty"` // files of the new stack, cover first; older journals lack them
	Created  string         `json:"created,omitempty"`
	Error    string         `json:"error,omitempty"`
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

// JournalStore starts journals.
type JournalStore interface {
	// Create starts a new journal. It never replaces an existing one.
	Create() (Journal, error)
}

// Journal records one run.
type Journal interface {
	// Name tells the owner where to find the journal.
	Name() string
	// Write stores the entry before it returns.
	Write(entry Entry) error
	Close() error
}
