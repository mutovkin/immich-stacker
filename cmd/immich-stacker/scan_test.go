package main

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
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

// TestRunWithADatabase finds the files of the simulated library in the photo folder.
func TestRunWithADatabase(t *testing.T) {
	t.Parallel()
	mount, home := t.TempDir(), t.TempDir()
	plain, err := os.ReadFile("../../internal/adapters/exif/testdata/plain.jpg")
	if err != nil {
		t.Fatal(err)
	}
	var assets []map[string]any
	for i, exposure := range []string{"1/60", "1/30", "1/125", "1/15"} { // a bracket
		taken := time.Date(2021, 9, 6, 12, 0, i, 0, time.UTC)
		photo := immichtest.Photo{
			Name:  fmt.Sprintf("%s-P100000%d.jpg", taken.Format("20060102-150405"), i),
			Taken: taken, Exposure: exposure, Model: "DC-G9",
		}
		assets = append(assets, photo.JSON())
		if i < 3 { // the photo folder lacks the last one
			writeFile(t, string(plain), mount, immichtest.Album, photo.Name)
		}
	}
	// The third frame has a sidecar with four stars.
	stars, err := os.ReadFile("../../internal/adapters/exif/testdata/sidecar.xmp")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, string(stars), mount, immichtest.Album, "20210906-120002-P1000002.jpg.xmp")
	web := httptest.NewServer(immichtest.New(assets, nil))
	defer web.Close()
	config := filepath.Join(home, "config.yaml")
	writeFile(t, "journal-dir: journals\ndatabase: {url: '"+postgrestest.Database(t)+"'}\nlibrary: {mount: '"+mount+"'}\n"+
		"immich: {url: '"+web.URL+"', key-file: '"+keyFile(t, immichtest.Key)+"'}\n", config)

	command := programIn(t, home, "run", "--config", config, "--apply")
	got, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	for _, want := range []string{
		"new                  4\n", "cover: 20210906-120002-P1000002.jpg", "stack sizes          3: 1\n", "files without tags   1 ", "applied: create: 1; 0 failed\n",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	// The scan leaves the working folder, but the journal belongs into the one of the call.
	if journals, err := filepath.Glob(filepath.Join(home, "journals", "*.jsonl")); err != nil || len(journals) != 1 {
		t.Errorf("journals = %q, %v", journals, err)
	}
}

func TestOutdated(t *testing.T) {
	t.Parallel()
	url, mount := postgrestest.Database(t), t.TempDir()
	photo, err := os.ReadFile("../../internal/adapters/exif/testdata/plain.jpg")
	if err != nil {
		t.Fatal(err)
	}
	const album = "2021/2021-06-06 - Lake"
	for _, name := range []string{"20210906-120000-P1000001-DxO.dng", "20210906-120100-P1000002-DxO.dng"} {
		writeFile(t, string(photo), mount, album, name)
	}
	access := []string{"--database-url", url, "--path-prefix", "/mnt/photos/2021/"}
	outdated := append([]string{"outdated", "6"}, access...)
	if got := output(t, outdated...); !strings.Contains(got, "run scan first") || !strings.Contains(got, "exit code 1") {
		t.Errorf("output before the scan:\n%s", got)
	}
	if got := output(t, append([]string{"scan", "--mount", mount}, access...)...); !strings.Contains(got, "exit code 0") {
		t.Fatalf("scan:\n%s", got)
	}
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	if _, err := conn.Exec(t.Context(), `
		UPDATE file_tags SET tags = tags || jsonb_build_object('IFD0:Software',
			CASE WHEN path LIKE '%P1000001%' THEN 'DxO PureRAW 3' ELSE 'DxO PureRAW 6' END)
		FROM file WHERE file.id = file_id`); err != nil {
		t.Fatal(err)
	}
	want := "PureRAW 3  no RAW file for " + album + "/20210906-120000-P1000001-DxO.dng\n" +
		"older than PureRAW 6  1\n--- errors\n--- exit code 0\n"
	if got := output(t, outdated...); got != want {
		t.Errorf("output:\n%s\nwant:\n%s", got, want)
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
