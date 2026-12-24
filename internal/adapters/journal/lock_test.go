package journal

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

func TestLock(t *testing.T) {
	t.Parallel()
	dir := Dir(filepath.Join(t.TempDir(), "new", "folder"))
	release, err := dir.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dir.Lock(); !errors.Is(err, ports.ErrLocked) {
		t.Errorf("second lock: %v, want ErrLocked", err)
	}
	if other, err := Dir(t.TempDir()).Lock(); err != nil {
		t.Errorf("another folder: %v", err)
	} else {
		other()
	}
	release()
	again, err := dir.Lock()
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	again()
	for entries, err := range dir.Journals() {
		t.Errorf("the lock counts as a journal: %v, %v", entries, err)
	}
}

func TestLockWithoutAFolder(t *testing.T) {
	t.Parallel()
	if _, err := Dir("/dev/null/folder").Lock(); err == nil || errors.Is(err, ports.ErrLocked) {
		t.Errorf("error = %v, want the reason", err)
	}
}
