package photos

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

var _ ports.PhotoFolder = (*Folder)(nil)

var modified = time.Date(2021, 6, 6, 8, 0, 0, 123456000, time.UTC)

// library creates files whose content is their path, and returns the folder.
func library(t *testing.T, files ...string) (*Folder, string) {
	t.Helper()
	root := t.TempDir()
	for _, name := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	folder, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = folder.Close() })
	return folder, root
}

func paths(files []ports.File) (names []string) {
	for _, file := range files {
		names = append(names, file.Path)
	}
	return names
}

func TestList(t *testing.T) {
	t.Parallel()
	folder, root := library(
		t, "2021/A/x.RW2", "2021/A/x.xmp", "2021/A/DxO/x.dng", "2021/A B/y.jxl", "2021/AB.jpg", "2022/z.heic",
		"2021/A/notes.txt", "2021/A/clip.mp4", "2021/A/.x.jpg", "2021/A/._x.jpg", ".trash/a.jpg", "2021/@eaDir/x.jpg", "2021/A/noext",
		"2021/.h/sub/x.jpg",
	)
	if err := os.Mkdir(filepath.Join(root, "2021/folder.jpg"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "2022"), filepath.Join(root, "2021/link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "2022/z.heic"), filepath.Join(root, "2021/link.heic")); err != nil {
		t.Fatal(err)
	}
	for prefix, want := range map[string][]string{
		"":         {"2021/A B/y.jxl", "2021/A/DxO/x.dng", "2021/A/x.RW2", "2021/A/x.xmp", "2021/AB.jpg", "2022/z.heic"},
		"2021/A":   {"2021/A B/y.jxl", "2021/A/DxO/x.dng", "2021/A/x.RW2", "2021/A/x.xmp", "2021/AB.jpg"},
		"2021/A/":  {"2021/A/DxO/x.dng", "2021/A/x.RW2", "2021/A/x.xmp"},
		"2021/A/D": {"2021/A/DxO/x.dng"},
		"202":      {"2021/A B/y.jxl", "2021/A/DxO/x.dng", "2021/A/x.RW2", "2021/A/x.xmp", "2021/AB.jpg", "2022/z.heic"},
		"2023/":    nil,
		// A deep prefix must not reach what a scan of everything leaves out.
		".trash/":       nil,
		"2021/@eaDir/":  nil,
		"2021/@eaDir/x": nil,
		"2021/.h/sub/":  nil,
		"2021/link/":    nil,
		"2021/a/":       nil, // another case, which macOS and Windows would accept
	} {
		files, gaps, err := folder.List(t.Context(), prefix)
		if got := paths(files); err != nil || len(gaps) > 0 || !slices.Equal(got, want) {
			t.Errorf("prefix %q: files = %q, %v, want %q", prefix, got, err, want)
		}
	}
	files, _, _ := folder.List(t.Context(), "2022/")
	if f := files[0]; f.Size != int64(len("2022/z.heic")) || !f.Modified.Equal(modified) || f.SHA256 != [32]byte{} {
		t.Errorf("file = %+v", f)
	}
}

func TestListReportsUnreadableFolders(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root can read every folder")
	}
	folder, root := library(t, "a/x.jpg", "b/x.jpg", "c/d/x.jpg", "c/x.jpg")
	for _, name := range []string{"b", "c/d"} {
		locked := filepath.Join(root, name)
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // the test removes the folder
	}
	files, gaps, err := folder.List(t.Context(), "")
	if got := paths(files); err != nil || !slices.Equal(got, []string{"a/x.jpg", "c/x.jpg"}) {
		t.Errorf("files = %q, %v, want the others", got, err)
	}
	if len(gaps) != 2 || gaps[0].Path != "b" || gaps[1].Path != "c/d" || !errors.Is(gaps[1].Err, fs.ErrPermission) {
		t.Errorf("gaps = %+v, want both folders", gaps)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := folder.List(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
}

func TestHash(t *testing.T) {
	t.Parallel()
	folder, root := library(t, "a/x.jpg")
	got, err := folder.Hash(t.Context(), "a/x.jpg")
	if err != nil || got.SHA256 != sha256.Sum256([]byte("a/x.jpg")) || got.Size != 7 || !got.Modified.Equal(modified) || got.Path != "a/x.jpg" {
		t.Errorf("file = %+v, %v", got, err)
	}
	if want := filepath.Join(root, "a/x.jpg"); folder.Path("a/x.jpg") != want {
		t.Errorf("path = %q, want %q", folder.Path("a/x.jpg"), want)
	}
	for _, name := range []string{"a/none.jpg", "a", "../x.jpg"} {
		if _, err := folder.Hash(t.Context(), name); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := folder.Hash(ctx, "a/x.jpg"); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
}

func TestFileThatChangesWhileItIsRead(t *testing.T) {
	t.Parallel()
	folder, root := library(t, "x.jpg")
	name := filepath.Join(root, "x.jpg")
	for what, change := range map[string]func() error{
		"rewritten": func() error { return os.WriteFile(name, []byte("more content than before"), 0o600) },
		"replaced": func() error {
			if err := os.WriteFile(name+"2", []byte("another"), 0o600); err != nil {
				return err
			}
			return os.Rename(name+"2", name)
		},
		"removed": func() error { return os.Remove(name) },
	} {
		if err := os.WriteFile(name, []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
		folder.whileReading = func() {
			if err := change(); err != nil {
				t.Error(err)
			}
		}
		if _, err := folder.Hash(t.Context(), "x.jpg"); err == nil {
			t.Errorf("%s: no error", what)
		}
	}
}

func TestOpenNeedsAFolder(t *testing.T) {
	t.Parallel()
	if _, err := Open(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("no error for a folder that does not exist")
	}
}

func TestPart(t *testing.T) {
	t.Parallel()
	folder, _ := library(t, "2021/photo.rw2") // the content is this name
	got, err := folder.Part("2021/photo.rw2", domain.Place{Offset: 5, Length: 5})
	if err != nil || string(got) != "photo" {
		t.Errorf("part = %q, %v", got, err)
	}
	for name, place := range map[string]domain.Place{
		"after the end": {Offset: 10, Length: 5},
		"too long":      {Offset: 0, Length: 1 << 40},
		"negative":      {Offset: -1, Length: 5},
	} {
		if got, err := folder.Part("2021/photo.rw2", place); err == nil {
			t.Errorf("%s: part = %q without an error", name, got)
		}
	}
	if _, err := folder.Part("../photo.rw2", domain.Place{Length: 1}); err == nil {
		t.Error("read a file outside the folder")
	}
}
