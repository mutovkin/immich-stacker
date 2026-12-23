package ports

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"time"
)

// File is the state of a photo file or sidecar at its last scan.
type File struct {
	Path     string // inside the photo folder, with forward slashes
	Size     int64
	Modified time.Time // kept in microseconds
	SHA256   [sha256.Size]byte
}

// Tags are all tags of one content of a file.
type Tags struct {
	Reader string // program and version that read them
	JSON   jsontext.Value
}

// Version is one content that a file has or had.
type Version struct {
	Tags
	SHA256    [sha256.Size]byte
	FirstSeen time.Time
	Current   bool
}

// MetadataStore keeps the files and their tags between scans.
type MetadataStore interface {
	// Files returns the files whose path starts with the prefix, in order of path. It leaves
	// out missing files.
	Files(ctx context.Context, prefix string) ([]File, error)
	// Save stores a new or changed file. The tags of its earlier contents are kept.
	Save(ctx context.Context, file File, tags Tags) error
	// Touch stores a new modification time for a file whose content is the same.
	Touch(ctx context.Context, file File) error
	// MarkMissing notes that files are gone. Their tags are kept.
	MarkMissing(ctx context.Context, paths []string) error
	// History returns the contents of a file, oldest first.
	History(ctx context.Context, path string) ([]Version, error)
}
