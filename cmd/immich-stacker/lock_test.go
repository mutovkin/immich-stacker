package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
)

// TestOneRunAtATime starts commands while another process is in the middle of a run, and kills that one.
func TestOneRunAtATime(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	taken := time.Date(2021, 9, 6, 12, 0, 0, 0, time.UTC)
	var assets []map[string]any
	for _, name := range []string{"20210906-120000-P1000001.rw2", "20210906-120000-P1000001.jpg"} {
		assets = append(assets, immichtest.Photo{Name: name, Taken: taken, Exposure: "1/60", Model: "DC-G9"}.JSON())
	}
	library := immichtest.New(assets, nil)
	var stuck atomic.Bool
	stuck.Store(true)
	reached := make(chan struct{})
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stacks") && stuck.Swap(false) {
			_, _ = io.Copy(io.Discard, r.Body) // else the server does not notice that the client is gone
			close(reached)
			select {
			case <-r.Context().Done():
			case <-time.After(time.Minute):
			}
			return
		}
		library.ServeHTTP(w, r)
	}))
	defer web.Close()
	call := func(args ...string) (string, error) {
		args = append(args, "--url", web.URL, "--key-file", keyFile(t, immichtest.Key))
		output, err := programIn(t, home, args...).CombinedOutput()
		return string(output), err
	}
	run := []string{"run", "--apply", "--journal-dir", "journals"}

	first := programIn(t, home, append(run, "--url", web.URL, "--key-file", keyFile(t, immichtest.Key))...)
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-reached:
	case <-time.After(20 * time.Second):
		_ = first.Process.Kill()
		t.Fatal("the first run did not get to its change")
	}
	journals, err := filepath.Glob(filepath.Join(home, "journals", "*.jsonl"))
	if err != nil || len(journals) != 1 {
		t.Fatalf("journals = %q, %v", journals, err)
	}
	const refusal = "another run is in progress"
	if output, err := call(run...); err == nil || !strings.Contains(output, refusal) {
		t.Errorf("second run: %v\n%s", err, output)
	}
	if output, err := call("undo", journals[0]); err == nil || !strings.Contains(output, refusal) {
		t.Errorf("undo: %v\n%s", err, output)
	}
	if output, err := call("run", "--journal-dir", "journals"); err != nil {
		t.Errorf("dry run: %v\n%s", err, output)
	}
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = first.Wait()
	time.Sleep(time.Second) // journals are named after the second
	if output, err := call(run...); err != nil || !strings.Contains(output, "applied: create: 1") {
		t.Errorf("run after the crash: %v\n%s", err, output)
	}
}
