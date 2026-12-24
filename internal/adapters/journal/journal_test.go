package journal

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

var entries = []ports.Entry{
	{Action: "create", Cover: "größe.jxl", Created: "new1"},
	{Action: "recover", Cover: "b.jxl", Stack: "s1", OldCover: "a"},
	{
		Action: "regroup", Cover: "c.jxl", Error: "POST /stacks: boom",
		Removed: []ports.RemovedStack{{Cover: "a", Assets: []string{"a", "b"}}},
	},
}

func TestWriteAndRead(t *testing.T) {
	t.Parallel()
	log, err := Dir(filepath.Join(t.TempDir(), "new", "folder")).Create()
	if err != nil {
		t.Fatal(err)
	}
	for i, entry := range entries {
		if err := log.Write(entry); err != nil {
			t.Fatal(err)
		}
		// Every entry is on disk before the next action starts.
		if got, err := Read(log.Name()); err != nil || !reflect.DeepEqual(got, entries[:i+1]) {
			t.Fatalf("after %d entries: %+v, %v", i+1, got, err)
		}
	}
	if err := log.Close(); err != nil {
		t.Error(err)
	}
}

func TestCreateNeverReplacesAJournal(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { // the clock stands still, so both names are equal
		dir := Dir(t.TempDir())
		first, err := dir.Create()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = first.Close() }()
		if _, err := dir.Create(); err == nil {
			t.Error("a second journal with the same name was created")
		}
	})
}

func TestReadOlderJournal(t *testing.T) {
	t.Parallel()
	const text = `{"action": "create", "cover": "gr\u00f6\u00dfe.jxl", "created": "new1"}
{"action": "recover", "cover": "b.jxl", "stack": "s1", "old_primary": "a"}

{"action": "regroup", "cover": "c.jxl", "removed": [{"primary": "a", "assets": ["a", "b"]}], "error": "POST /stacks: boom"}
`
	file := filepath.Join(t.TempDir(), "old.jsonl")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(file)
	if err != nil || !reflect.DeepEqual(got, entries) {
		t.Errorf("Read = %+v, %v", got, err)
	}
}

func TestReadErrors(t *testing.T) {
	t.Parallel()
	if _, err := Read(filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Error("no error for a missing file")
	}
	file := filepath.Join(t.TempDir(), "bad.jsonl")
	if err := os.WriteFile(file, []byte("{\"action\":\"create\"}\n{\"act\n{\"action\":\"create\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(file); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("error = %v, want it to name line 2", err)
	}
}

// A power failure or a full disk can cut off the last line.
func TestReadIncompleteLastLine(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "cut.jsonl")
	const line = `{"action":"create","created":"new1"}`
	for length := range len(line) {
		if err := os.WriteFile(file, []byte(line+"\n"+line[:length]), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := Read(file); err != nil || len(got) != 1 {
			t.Errorf("%d characters of the last line: %+v, %v", length, got, err)
		}
	}
	// Only the end of the line is missing.
	if err := os.WriteFile(file, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(file); err != nil || len(got) != 1 {
		t.Errorf("complete line without an end: %+v, %v", got, err)
	}
}
