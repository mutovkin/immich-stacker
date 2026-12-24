// Package journal keeps the record of a run in a file with one JSON object per line.
package journal

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

const (
	folderMode = 0o750
	fileMode   = 0o600
	extension  = ".jsonl"
)

// Dir is the folder that holds the journals. It implements ports.JournalStore.
type Dir string

var _ ports.JournalStore = Dir("")

// Create implements ports.JournalStore. The file is named after the current time.
func (d Dir) Create(undo bool) (ports.Journal, error) {
	if err := os.MkdirAll(string(d), folderMode); err != nil {
		return nil, fmt.Errorf("create journal folder: %w", err)
	}
	name := time.Now().Format("20060102-150405")
	if undo {
		name += "-undo"
	}
	name = filepath.Join(string(d), name+extension)
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode) //nolint:gosec // the owner chooses the folder
	if err != nil {
		return nil, fmt.Errorf("create journal: %w", err)
	}
	if folder, err := os.Open(string(d)); err == nil { // the name must outlast a power failure too
		_ = folder.Sync() // some network folders cannot do this
		_ = folder.Close()
	}
	return file{f}, nil
}

// Journals implements ports.JournalStore. The names sort by time.
func (d Dir) Journals() iter.Seq2[[]ports.Entry, error] {
	return func(yield func([]ports.Entry, error) bool) {
		files, err := os.ReadDir(string(d))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			yield(nil, fmt.Errorf("read journal folder: %w", err))
			return
		}
		for _, f := range files {
			if f.IsDir() || filepath.Ext(f.Name()) != extension {
				continue
			}
			if !yield(Read(filepath.Join(string(d), f.Name()))) {
				return
			}
		}
	}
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
// Older versions wrote no such line, so there an incomplete one is an error.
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
			if !complete && (len(entries) == 0 || slices.ContainsFunc(entries, func(e ports.Entry) bool { return e.Begun })) {
				break
			}
			return nil, fmt.Errorf("read journal %s: line %d: %w", name, number, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
