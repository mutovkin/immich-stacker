package ports

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"errors"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

// File is the state of a photo file or sidecar at its last scan.
type File struct {
	Path     string // inside the photo folder, with forward slashes
	Size     int64
	Modified time.Time // kept in microseconds
	SHA256   [sha256.Size]byte
	Missing  bool // a scan did not find it any more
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

// ErrRejected means that the store cannot hold the data of one file. Other files may work.
var ErrRejected = errors.New("rejected by the database")

// MetadataStore keeps the files and their tags between scans.
type MetadataStore interface {
	// Files returns the files whose path starts with the prefix, in order of path and with
	// missing ones.
	Files(ctx context.Context, prefix string) ([]File, error)
	// Save stores a new or changed file. The tags of its earlier contents are kept. The error
	// is ErrRejected if only this file is the problem.
	Save(ctx context.Context, file File, tags Tags) error
	// Touch stores a new modification time for a file whose content is the same. The file is
	// not missing any more.
	Touch(ctx context.Context, file File) error
	// MarkMissing notes that files are gone. Their tags are kept.
	MarkMissing(ctx context.Context, paths []string) error
	// Tags returns the chosen tags of every file whose path starts with the prefix, by path.
	// Missing files are left out. A file without any of the tags has an empty map.
	Tags(ctx context.Context, prefix string, names []string) (map[string]map[string]jsontext.Value, error)
	// History returns the contents of a file, oldest first.
	History(ctx context.Context, path string) ([]Version, error)
	// Shifts returns the results of earlier comparisons with this version of the method. Pairs that
	// were not compared are left out.
	Shifts(ctx context.Context, method int, pairs []Contents) (map[Contents]domain.Shift, error)
	// SaveShifts stores results of comparisons.
	SaveShifts(ctx context.Context, method int, shifts map[Contents]domain.Shift) error
}

// Contents are the checksums of two photos whose pictures are compared.
type Contents struct {
	From, To [sha256.Size]byte
}

// Pictures reads the small pictures of photos to compare them.
type Pictures interface {
	// Method returns the version of the method. Results of another version do not count.
	Method() int
	// Read decodes a JPEG. The ratio of width to height is that of the photo, or zero if it is unknown.
	Read(data []byte, ratio float64) (Picture, error)
}

// Picture is one small picture.
type Picture interface {
	// ShiftTo returns how the view moved from this picture to the next one.
	ShiftTo(next Picture) domain.Shift
}

// Gap is a part of the photo folder that could not be listed.
type Gap struct {
	Path string // inside the photo folder, with forward slashes; usually a folder
	Err  error
}

// PhotoFolder reads the photo folder. It never changes it.
type PhotoFolder interface {
	// List returns the images and sidecars whose path starts with the prefix, in order of path
	// and without checksums, and the gaps in that list. It fails only if the context ends.
	List(ctx context.Context, prefix string) ([]File, []Gap, error)
	// Stat returns the state of a file without its checksum.
	Stat(path string) (File, error)
	// Hash reads a file and returns its state with the checksum. It fails if the file changes
	// meanwhile.
	Hash(ctx context.Context, path string) (File, error)
	// Part returns a part of a file. It fails if the file ends before it.
	Part(path string, place domain.Place) ([]byte, error)
	// Path returns the absolute path of a file.
	Path(path string) string
}

// TagReader reads the tags of a photo file or sidecar. It never changes the file.
type TagReader interface {
	// Read returns an error for a file that is damaged or not an image.
	Read(ctx context.Context, path string) (Tags, error)
	Close() error
}
