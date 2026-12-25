package journal

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

// statusName is the file with the status of a service.
const statusName = "service.json"

var _ ports.StatusStore = Dir("")

// WriteStatus implements ports.StatusStore. It replaces the file in one step, so a reader never sees half
// of it.
func (d Dir) WriteStatus(status ports.Status) (err error) {
	text, err := json.Marshal(status)
	if err != nil {
		return fmt.Errorf("write the status: %w", err)
	}
	if err := os.MkdirAll(string(d), folderMode); err != nil {
		return fmt.Errorf("create journal folder: %w", err)
	}
	f, err := os.CreateTemp(string(d), statusName+".*") // readable by the owner only
	if err != nil {
		return fmt.Errorf("write the status: %w", err)
	}
	_, err = f.Write(append(text, '\n'))
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), filepath.Join(string(d), statusName))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("write the status: %w", err)
	}
	return nil
}

// Status implements ports.StatusStore.
func (d Dir) Status() (ports.Status, error) {
	text, err := os.ReadFile(filepath.Join(string(d), statusName))
	if errors.Is(err, fs.ErrNotExist) {
		return ports.Status{}, ports.ErrNoStatus
	}
	var status ports.Status
	if err == nil {
		err = json.Unmarshal(text, &status)
	}
	if err != nil {
		return ports.Status{}, fmt.Errorf("read the status of the service: %w", err)
	}
	return status, nil
}
