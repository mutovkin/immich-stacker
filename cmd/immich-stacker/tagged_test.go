package main

import (
	"encoding/json/v2"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mutovkin/immich-stacker/internal/immichtest"
	"github.com/mutovkin/immich-stacker/internal/postgrestest"
)

// TestTaggedLibrary scans an invented album, replaces the tags in the database and plans its stacks.
// The files themselves are copies of one small photo, because no camera file is small enough.
func TestTaggedLibrary(t *testing.T) {
	t.Parallel()
	const samples = "../../internal/adapters/exif/testdata/"
	photo, err := os.ReadFile(samples + "plain.jpg")
	if err != nil {
		t.Fatal(err)
	}
	sidecar, err := os.ReadFile(samples + "sidecar.xmp")
	if err != nil {
		t.Fatal(err)
	}
	url, mount := postgrestest.Database(t), t.TempDir()
	photos, stacks := immichtest.Tagged()
	var assets []map[string]any
	tags := map[string]map[string]any{}
	for _, p := range photos {
		assets = append(assets, p.JSON())
		if p.Tags != nil {
			writeFile(t, string(photo)+string(p.Preview), mount, p.Folder, p.Name)
			if p.Preview != nil {
				p.Tags["IFD1:ThumbnailOffset"], p.Tags["IFD1:ThumbnailLength"] = len(photo), len(p.Preview)
			}
			tags[p.Folder+"/"+p.Name] = p.Tags
		}
		if p.Sidecar != nil {
			name := strings.TrimSuffix(p.Name, ".rw2") + ".xmp"
			writeFile(t, string(sidecar), mount, p.Folder, name)
			tags[p.Folder+"/"+name] = p.Sidecar
		}
	}
	access := []string{"--database-url", url, "--mount", mount}
	result := func(args ...string) string {
		text := output(t, args...)
		if !strings.HasSuffix(text, "exit code 0\n") {
			t.Errorf("%q failed", args[0])
		}
		return text
	}
	if got := output(t, append([]string{"scan"}, access...)...); !strings.HasSuffix(got, "exit code 0\n") {
		t.Fatalf("scan:\n%s", got)
	}
	replaceTags(t, url, tags)

	web := httptest.NewServer(immichtest.New(assets, stacks))
	defer web.Close()
	immich := []string{"--url", web.URL, "--key-file", keyFile(t, immichtest.Key), "--show", "1000"}
	var b strings.Builder
	for _, tt := range []struct {
		title, config string
		tagged        bool
	}{
		{"without database", "", false},
		{"with database", "", true},
		{"with panoramas", "grouping: {panoramas: true}\n", true},
		{"with panoramas found by their pictures", "grouping: {find-panoramas: true}\n", true},
		{"with albums", "albums: {edited: Edited, hdr: HDR, panoramas: Panoramas}\ngrouping: {panoramas: true, find-panoramas: true}\n", true},
		{"without ratings", "cover: {rating: false, skip-rejected: false}\n", true},
	} {
		args := append([]string{"run"}, immich...)
		if tt.tagged {
			args = append(args, access...)
		}
		if tt.config != "" {
			file := t.TempDir() + "/config.yaml"
			writeFile(t, tt.config, file)
			args = append(args, "--config", file)
		}
		b.WriteString("=== " + tt.title + "\n" + result(args...))
	}
	for name, content := range map[string]string{
		"without a database": "grouping: {find-panoramas: true}\n",
		"in an album":        "albums: {panoramas: Panoramas}\n",
		"without tags":       "grouping: {find-panoramas: true, camera-tags: false}\ndatabase: {url: \"" + url + "\"}\n",
	} {
		file := t.TempDir() + "/config.yaml"
		writeFile(t, content, file)
		if got := output(t, append(append([]string{"run"}, immich...), "--config", file)...); !strings.HasSuffix(got, "exit code 2\n") {
			t.Errorf("panoramas %s:\n%s", name, got)
		}
	}
	b.WriteString("=== outdated\n" + result("outdated", "6", "--database-url", url))
	wantStored(t, "tagged", regexp.MustCompile(`(?m)^duration .*\n`).ReplaceAllString(b.String(), ""))
}

// replaceTags gives files in the database the tags of a camera or program.
func replaceTags(t *testing.T, url string, tags map[string]map[string]any) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(t.Context()) }()
	text, err := json.Marshal(tags)
	if err != nil {
		t.Fatal(err)
	}
	done, err := conn.Exec(t.Context(), `
		UPDATE file_tags SET tags = new.value
		FROM file, jsonb_each($1::jsonb) AS new
		WHERE file.id = file_id AND file.path = new.key`, string(text))
	if err != nil || done.RowsAffected() != int64(len(tags)) {
		t.Fatalf("%d of %d files got tags, %v", done.RowsAffected(), len(tags), err)
	}
}
