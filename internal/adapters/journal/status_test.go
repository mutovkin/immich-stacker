package journal

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

func TestStatus(t *testing.T) {
	t.Parallel()
	dir := Dir(filepath.Join(t.TempDir(), "new", "folder"))
	if _, err := dir.Status(); !errors.Is(err, ports.ErrNoStatus) {
		t.Errorf("before the first one: %v, want ErrNoStatus", err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, want := range []ports.Status{
		{Alive: now, Deadline: now.Add(time.Hour)},
		{Alive: now, Ended: now, Failures: 2, Error: "boom"},
	} {
		if err := dir.WriteStatus(want); err != nil {
			t.Fatal(err)
		}
		if got, err := dir.Status(); err != nil || got != want {
			t.Errorf("status = %+v, %v; want %+v", got, err, want)
		}
	}
	if files, err := os.ReadDir(string(dir)); err != nil || len(files) != 1 {
		t.Errorf("files = %v, %v; want only the status", files, err)
	}
	for entries, err := range dir.Journals() {
		t.Errorf("the status counts as a journal: %v, %v", entries, err)
	}
}

func TestStatusThatCannotBeUsed(t *testing.T) {
	t.Parallel()
	dir := Dir(t.TempDir())
	if err := os.WriteFile(filepath.Join(string(dir), statusName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dir.Status(); err == nil || errors.Is(err, ports.ErrNoStatus) {
		t.Errorf("damaged status: %v", err)
	}
	if err := Dir("/dev/null/folder").WriteStatus(ports.Status{}); err == nil {
		t.Error("a status was written without a folder")
	}
	blocked := Dir(t.TempDir())
	if err := os.MkdirAll(filepath.Join(string(blocked), statusName, "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := blocked.WriteStatus(ports.Status{}); err == nil {
		t.Error("a status replaced a folder")
	}
	if files, _ := os.ReadDir(string(blocked)); len(files) != 1 {
		t.Errorf("files left: %v", files)
	}
}
