package main

import (
	"bytes"
	"encoding/json/v2"
	"maps"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
	"github.com/mutovkin/immich-stacker/internal/postgrestest"
)

// console collects the output of a program that still runs.
type console struct {
	mutex sync.Mutex
	text  bytes.Buffer
}

func (c *console) Write(p []byte) (int, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.text.Write(p)
}

func (c *console) String() string {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.text.String()
}

// TestService runs the program as a container does: with nothing but environment variables, a database and a
// photo folder. The names of folders are relative, although a scan changes the working folder.
func TestService(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	photo, err := os.ReadFile("../../internal/adapters/exif/testdata/plain.jpg")
	if err != nil {
		t.Fatal(err)
	}
	taken := time.Date(2021, 9, 6, 12, 0, 0, 0, time.UTC)
	var assets []map[string]any
	for _, name := range []string{"20210906-120000-P1000001.rw2", "20210906-120000-P1000001.jpg", "20210906-130000-P1000002.rw2"} {
		picture := immichtest.Photo{Name: name, Folder: "2021/A", Taken: taken, Exposure: "1/60", Model: "DC-G9"}
		assets = append(assets, picture.JSON())
		writeFile(t, string(photo), home, "photos", "2021", "A", name)
	}
	library := immichtest.New(assets, nil)
	web := httptest.NewServer(library)
	defer web.Close()
	writeFile(t, immichtest.Key, home, "key")

	address := postgrestest.Database(t)
	call := func(args ...string) *exec.Cmd {
		cmd := programIn(t, home, args...)
		cmd.Env = append(
			cmd.Env, "IMMICH_STACKER_IMMICH_URL="+web.URL, "IMMICH_STACKER_IMMICH_KEY_FILE=key", "IMMICH_STACKER_LIBRARY_MOUNT=photos",
			"IMMICH_STACKER_DATABASE_URL="+address, "IMMICH_STACKER_JOURNAL_DIR=state", "IMMICH_STACKER_OUTPUT_LOG_FORMAT=json",
		)
		return cmd
	}
	var out console
	service := call("serve", "--apply")
	service.Stdout, service.Stderr = &out, &out
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Process.Kill() })
	until(t, &out, "changes applied")
	if text, err := call("healthcheck").CombinedOutput(); err != nil || string(text) != "the service works\n" {
		t.Errorf("health = %q, %v", text, err)
	}
	if err := service.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := service.Wait(); err != nil || len(library.Stacks()) != 1 {
		t.Fatalf("%v, stacks = %v\n%s", err, library.Stacks(), &out)
	}
	var messages []string
	for line := range strings.Lines(out.String()) {
		var event struct {
			Msg string `json:"msg"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("%v in %q", err, line)
		}
		messages = append(messages, event.Msg)
	}
	if want := []string{"service started", "plan ready", "changes applied", "service stopped"}; !slices.Equal(messages, want) {
		t.Errorf("messages = %q, want %q\n%s", messages, want, &out)
	}
	if got, want := library.Searches(), map[string]int{"all": 1, "unread": 2}; !maps.Equal(got, want) {
		t.Errorf("searches = %v, want %v", got, want)
	}
	journals, err := filepath.Glob(filepath.Join(home, "state", "*.jsonl"))
	if err != nil || len(journals) != 1 {
		t.Fatalf("journals = %q, %v", journals, err)
	}
	if text, err := call("undo", journals[0]).CombinedOutput(); err != nil || len(library.Stacks()) != 0 {
		t.Errorf("undo: %v, stacks = %v\n%s", err, library.Stacks(), text)
	}
}

func until(t *testing.T, out *console, text string) {
	t.Helper()
	for range 600 {
		if strings.Contains(out.String(), text) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no %q in %s", text, out)
}
