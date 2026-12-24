package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mutovkin/immich-stacker/internal/adapters/exif"
	"github.com/mutovkin/immich-stacker/internal/postgrestest"
)

const (
	asProgram  = "TEST_AS_PROGRAM"  // makes the test binary behave as the program
	stuckChild = "TEST_STUCK_CHILD" // file to which a child that never ends writes its process number
)

func TestMain(m *testing.M) {
	if os.Getenv(asProgram) == "" {
		os.Exit(m.Run())
	}
	if note := os.Getenv(stuckChild); note != "" && os.Args[1] == exif.ChildCommand {
		_ = os.WriteFile(note, []byte(strconv.Itoa(os.Getpid())), 0o600) //nolint:gosec // named by a test
		time.Sleep(time.Minute)
	}
	main()
}

// programIn returns a call of the program in a process of its own.
func programIn(t *testing.T, folder string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], args...) //nolint:gosec // this test itself
	cmd.Dir = folder
	cmd.Env = append(os.Environ(), asProgram+"=yes")
	return cmd
}

// events returns the messages of a JSON log with their level.
func events(t *testing.T, log []byte) map[string]string {
	t.Helper()
	found := map[string]string{}
	for line := range bytes.Lines(log) {
		var event struct{ Msg, Level, Path string }
		if err := json.Unmarshal(line, &event, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatalf("%v in %q", err, line)
		}
		found[strings.TrimSpace(event.Msg+" "+event.Path)] = event.Level
	}
	return found
}

func writeFile(t *testing.T, content string, name ...string) {
	t.Helper()
	path := filepath.Join(name...)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { //nolint:gosec // named by a test
		t.Fatal(err)
	}
}

// largeSidecar has so much edit data that a child process reads it.
func largeSidecar(t *testing.T) string {
	t.Helper()
	text := string(sidecarWithRating(t, "../../internal/adapters/exif/testdata"))
	return strings.Replace(text, `"Red"`, `"`+strings.Repeat("x", 3<<20)+`"`, 1)
}

// TestScanInsideThePhotoFolder starts the program in a photo folder with Perl code, which must
// not run, and with relative names in the settings.
func TestScanInsideThePhotoFolder(t *testing.T) {
	t.Parallel()
	folder, proof := t.TempDir(), filepath.Join(t.TempDir(), "proof")
	code := `open(my $f, ">", "` + proof + `"); print $f "x"; close($f); 1;`
	writeFile(t, code, folder, ".ExifTool_config")
	writeFile(t, code, folder, "Archive", "Zip.pm")
	archive := "PK\x03\x04\x14" + strings.Repeat("\x00", 21) + "\x01\x00\x00\x00a" // makes ExifTool look for Archive::Zip
	writeFile(t, archive, folder, "album", "small.jpg")
	writeFile(t, archive+strings.Repeat("\x00", 3<<20), folder, "album", "large.xmp")
	writeFile(t, largeSidecar(t), folder, "album", "good.xmp")

	cmd := programIn(t, folder, "scan", "--database-url", postgrestest.Database(t), "--mount", ".", "--log-format", "json")
	log, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != exitError {
		t.Errorf("error = %v, want exit code %d", err, exitError)
	}
	want := map[string]string{
		"scan started":                      "INFO",
		"file not readable album/small.jpg": "ERROR",
		"file not readable album/large.xmp": "ERROR",
		"scan finished":                     "ERROR",
	}
	got := events(t, log)
	delete(got, "scanning") // the progress of a scan on a slow computer
	for event, level := range want {
		if got[event] != level {
			t.Errorf("%q has level %q, want %q", event, got[event], level)
		}
	}
	if len(got) != len(want) {
		t.Errorf("events = %v", got)
	}
	if _, err := os.Stat(proof); err == nil {
		t.Error("code from the photo folder was run")
	}
}

func TestSignalEndsTheScan(t *testing.T) {
	t.Parallel()
	folder, note := t.TempDir(), filepath.Join(t.TempDir(), "child")
	writeFile(t, largeSidecar(t), folder, "x.xmp")
	cmd := programIn(t, folder, "scan", "--database-url", postgrestest.Database(t), "--mount", folder)
	cmd.Env = append(cmd.Env, stuckChild+"="+note)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	child := 0
	for range 200 {
		if text, err := os.ReadFile(note); err == nil && len(text) > 0 { //nolint:gosec // named by this test
			child, _ = strconv.Atoi(string(text))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if child == 0 {
		_ = cmd.Process.Kill()
		t.Fatalf("no child was started: %s", output.String())
	}
	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != exitError || time.Since(start) > 10*time.Second {
		t.Errorf("error = %v after %v, want exit code %d", err, time.Since(start), exitError)
	}
	if !strings.Contains(output.String(), "terminated") {
		t.Errorf("output = %q", output.String())
	}
	if err := syscall.Kill(child, 0); err == nil {
		t.Error("the child still runs")
	}
}
