// Package photos reads the photo folder. It opens files for reading only.
package photos

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// Folder is a photo folder. Symbolic links cannot lead out of it.
type Folder struct {
	root         *os.Root
	whileReading func() // lets a test change a file at the worst moment
}

// Open returns the folder with this name.
func Open(name string) (*Folder, error) {
	absolute, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, fmt.Errorf("open the photo folder: %w", err)
	}
	return &Folder{root: root, whileReading: func() {}}, nil
}

// Close releases the folder.
func (f *Folder) Close() error { return f.root.Close() }

// Path returns the absolute path of a file.
func (f *Folder) Path(name string) string {
	return filepath.Join(f.root.Name(), filepath.FromSlash(name))
}

// List returns the images and sidecars whose path starts with the prefix, and what could not be listed.
// It leaves out hidden files, symbolic links and the preview folders of network drives.
func (f *Folder) List(ctx context.Context, prefix string) ([]ports.File, []ports.Gap, error) {
	var files []ports.File
	var gaps []ports.Gap
	// The walk starts at the top even for a deep prefix, so that a hidden folder or a symbolic link
	// on the way is left out as well.
	err := fs.WalkDir(f.root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil {
			gaps = append(gaps, ports.Gap{Path: name, Err: err})
			return nil
		}
		if entry.IsDir() {
			inScope := strings.HasPrefix(name+"/", prefix) || strings.HasPrefix(prefix, name+"/")
			if name != "." && (!inScope || ignored(entry.Name())) {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || ignored(entry.Name()) || !strings.HasPrefix(name, prefix) ||
			!domain.HasTags(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // removed since the folder was read
		}
		if err != nil {
			gaps = append(gaps, ports.Gap{Path: name, Err: err})
			return nil
		}
		files = append(files, ports.File{Path: name, Size: info.Size(), Modified: info.ModTime()})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	slices.SortFunc(files, func(a, b ports.File) int { return cmp.Compare(a.Path, b.Path) })
	return files, gaps, nil
}

func ignored(name string) bool { return strings.HasPrefix(name, ".") || name == "@eaDir" }

// Stat returns the state of a file without its checksum.
func (f *Folder) Stat(name string) (ports.File, error) {
	info, err := f.root.Stat(name)
	if err != nil {
		return ports.File{}, err
	}
	return ports.File{Path: name, Size: info.Size(), Modified: info.ModTime()}, nil
}

// Part returns a part of a file. It fails if the file ends before it.
func (f *Folder) Part(name string, place domain.Place) ([]byte, error) {
	if place.Offset < 0 || place.Length < 0 || place.Length > largestPart {
		return nil, fmt.Errorf("%s: no part of %d bytes can be read", name, place.Length)
	}
	file, err := f.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	part := make([]byte, place.Length)
	if _, err := io.ReadFull(io.NewSectionReader(file, place.Offset, place.Length), part); err != nil {
		return nil, fmt.Errorf("read a part of %s: %w", name, err)
	}
	return part, nil
}

// largestPart keeps a damaged tag from filling the memory. The largest preview seen has 15 MB.
const largestPart = 64 << 20

// Hash reads the file once and returns its state with the checksum.
func (f *Folder) Hash(ctx context.Context, name string) (ports.File, error) {
	file, err := f.root.Open(name)
	if err != nil {
		return ports.File{}, err
	}
	defer func() { _ = file.Close() }()
	before, err := file.Stat()
	if err != nil {
		return ports.File{}, err
	}
	if !before.Mode().IsRegular() {
		return ports.File{}, fmt.Errorf("%s is not a regular file", name)
	}
	hash := sha256.New()
	size, err := io.Copy(hash, reader{ctx, file})
	if err != nil {
		return ports.File{}, err
	}
	f.whileReading()
	after, err := f.root.Stat(name) // by name, because a new file may have replaced this one
	if err != nil {
		return ports.File{}, err
	}
	if !os.SameFile(before, after) || size != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return ports.File{}, fmt.Errorf("%s changed while it was read", name)
	}
	return ports.File{Path: name, Size: size, Modified: before.ModTime(), SHA256: [sha256.Size]byte(hash.Sum(nil))}, nil
}

// reader stops when the context ends.
type reader struct {
	ctx  context.Context
	file io.Reader
}

func (r reader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}
