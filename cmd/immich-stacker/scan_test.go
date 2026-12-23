package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mutovkin/immich-stacker/internal/postgrestest"
)

// TestScan reads real files into a real database.
func TestScan(t *testing.T) {
	t.Parallel()
	url := postgrestest.Database(t)
	mount := t.TempDir()
	const source = "../../internal/adapters/exif/testdata"
	album := filepath.Join(mount, "2021", "2021-06-06 - Lake")
	if err := os.CopyFS(album, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(album, "broken.rw2"), []byte("no photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"scan", "--database-url", url, "--mount", mount, "--path-prefix", "/mnt/photos/2021/"}
	duration := regexp.MustCompile(`(?m)^duration .*\n`)
	check := func(want string, args ...string) {
		t.Helper()
		if got := duration.ReplaceAllString(output(t, args...), ""); got != want {
			t.Errorf("output of %q:\n%s\nwant:\n%s", args[len(args)-1], got, want)
		}
	}
	report := func(unchanged, added, changed, code string) string {
		return "files found          4\nunchanged            " + unchanged + "\nnew                  " + added +
			"\nchanged              " + changed + "\nonly a new date      0\nmissing since now    0\nchanged, same date   0\n" +
			"not readable         1\n--- errors\n  FAILED 2021/2021-06-06 - Lake/broken.rw2: not an image or sidecar, but \"text/plain\"\n" +
			"--- exit code " + code + "\n"
	}
	check(report("0", "3", "0", "1"), args...)
	check(report("3", "0", "0", "1"), args...)
	if err := os.WriteFile(filepath.Join(album, "sidecar.xmp"), sidecarWithRating(t, source), 0o600); err != nil {
		t.Fatal(err)
	}
	check(report("2", "0", "1", "1"), args...)

	// A photo that changes while its size and date stay the same.
	changed := filepath.Join(album, "tagged.jpg")
	info, err := os.Stat(changed)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(changed) //nolint:gosec // named by this test
	if err != nil {
		t.Fatal(err)
	}
	content[len(content)-3] ^= 1
	if err := errors.Join(os.WriteFile(changed, content, 0o600), os.Chtimes(changed, info.ModTime(), info.ModTime())); err != nil { //nolint:gosec // named by this test
		t.Fatal(err)
	}
	check(report("3", "0", "0", "1"), args...)
	got := output(t, append(args, "--verify", "--show", "0")...)
	if !strings.Contains(got, "changed, same date   1\n") || !strings.Contains(got, "tagged.jpg") || strings.Contains(got, "broken.rw2") {
		t.Errorf("output with --verify --show 0:\n%s", got)
	}

	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	var ratings string
	if err := conn.QueryRow(t.Context(), `
		SELECT string_agg(tags->>'XMP-xmp:Rating', ',' ORDER BY first_seen_at)
		FROM file_tags JOIN file ON id = file_id WHERE path LIKE '%sidecar.xmp'`).Scan(&ratings); err != nil || ratings != "4,1" {
		t.Errorf("ratings = %q, %v, want the old and the new one", ratings, err)
	}
}

func sidecarWithRating(t *testing.T, folder string) []byte {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(folder, "sidecar.xmp")) //nolint:gosec // named by this test
	if err != nil {
		t.Fatal(err)
	}
	return []byte(strings.Replace(string(text), `Rating="4"`, `Rating="1"`, 1))
}
