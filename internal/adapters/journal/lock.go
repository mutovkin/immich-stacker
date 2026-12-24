package journal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

// lockName is the file that carries the lock. It stays there, because removing it could let two
// programs lock two files of the same name.
const lockName = "lock"

// Lock implements ports.JournalStore. The system releases the lock when the program ends, however that
// happens.
func (d Dir) Lock() (release func(), err error) {
	if err := os.MkdirAll(string(d), folderMode); err != nil {
		return nil, fmt.Errorf("create journal folder: %w", err)
	}
	name := filepath.Join(string(d), lockName)
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, fileMode) //nolint:gosec // the owner chooses the folder
	if err != nil {
		return nil, fmt.Errorf("lock journal folder: %w", err)
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // a file number is small
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w; it uses the same journal folder", ports.ErrLocked)
		}
		return nil, fmt.Errorf("lock journal folder, which must be on a drive that supports locks: %w", err)
	}
	return func() { _ = f.Close() }, nil
}
