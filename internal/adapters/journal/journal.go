// Package journal keeps the record of a run in a file with one JSON object per line.
package journal

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

const (
	folderMode = 0o750
	fileMode   = 0o600
)

// Dir is the folder that holds the journals. It implements ports.JournalStore.
type Dir string

var _ ports.JournalStore = Dir("")

// Create implements ports.JournalStore. The file is named after the current time.
func (d Dir) Create() (ports.Journal, error) {
	if err := os.MkdirAll(string(d), folderMode); err != nil {
		return nil, fmt.Errorf("create journal folder: %w", err)
	}
	name := filepath.Join(string(d), time.Now().Format("20060102-150405")+".jsonl")
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode) //nolint:gosec // the owner chooses the folder
	if err != nil {
		return nil, fmt.Errorf("create journal: %w", err)
	}
	return file{f}, nil
}

type file struct{ *os.File }

// Write implements ports.Journal. An entry is one write, so a line is never split.
func (f file) Write(entry ports.Entry) error {
	line, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("write journal: %w", err)
	}
	if _, err := f.File.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write journal: %w", err)
	}
	if err := f.Sync(); err != nil { // the line must outlast a power failure
		return fmt.Errorf("write journal: %w", err)
	}
	return nil
}

// Read returns the entries of a journal, oldest first. It ignores an incomplete last line, which is
// left when the program or the computer stops while it writes. The line before says what had begun.
func Read(name string) ([]ports.Entry, error) {
	text, err := os.ReadFile(name) //nolint:gosec // the owner chooses the file
	if err != nil {
		return nil, fmt.Errorf("read journal: %w", err)
	}
	var entries []ports.Entry
	number := 0
	for line := range bytes.Lines(text) {
		number++
		complete := bytes.HasSuffix(line, []byte("\n"))
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var entry ports.Entry
		if err := json.Unmarshal(line, &entry); err != nil {
			if !complete {
				break
			}
			return nil, fmt.Errorf("read journal %s: line %d: %w", name, number, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
