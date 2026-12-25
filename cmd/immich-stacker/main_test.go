package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/adapters/config"
	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/immichtest"
)

func keyFile(t *testing.T, text string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestExitCodes(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(immichtest.New(nil, nil))
	t.Cleanup(server.Close) // after the parallel subtests
	good, empty := keyFile(t, immichtest.Key+"\n"), keyFile(t, " \n")
	access := []string{"run", "--url", server.URL, "--key-file", good}

	patternFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(patternFile, []byte("grouping: {name-patterns: ['[0-9]+']}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"version", []string{"--version"}, exitOK, "dev", ""},
		{"no command", []string{}, exitOK, "immich-stacker [command]", ""},
		{"help", []string{"run", "--help"}, exitOK, "--key-file", ""},
		{"unknown command", []string{"stack"}, exitUsage, "", `unknown command "stack"`},
		{"option without command", []string{"--apply"}, exitUsage, "", "unknown flag: --apply"},
		{"unknown option", []string{"run", "--nope"}, exitUsage, "", "unknown flag: --nope"},
		{"shortened option", []string{"run", "--path", "x"}, exitUsage, "", "unknown flag: --path"},
		{"no settings", []string{"run"}, exitUsage, "", "immich.url is not set"},
		{"extra argument", append(slices.Clone(access), "apply"), exitUsage, "", `unknown command "apply"`},
		{"unknown restack", append(slices.Clone(access), "--restack=some"), exitUsage, "", "own or all"},
		{"empty restack", append(slices.Clone(access), "--restack="), exitUsage, "", "own or all"},
		{"negative show", append(slices.Clone(access), "--show", "-1"), exitUsage, "", "output.show"},
		{"unknown log format", append(slices.Clone(access), "--log-format", "xml"), exitUsage, "", "output.log-format"},
		{"missing config file", append(slices.Clone(access), "--config", good+"x"), exitUsage, "", "config file"},
		{"bad address", []string{"run", "--url", "immich", "--key-file", good}, exitUsage, "", "not an http"},
		{"missing key file", []string{"run", "--url", server.URL, "--key-file", good + "x"}, exitError, "", "immich.key-file cannot be read: no such file"},
		{"empty key file", []string{"run", "--url", server.URL, "--key-file", empty}, exitError, "", "immich.key-file is an empty file"},
		{"nothing in scope", access, exitError, "", "no assets in scope"},
		{"no server", []string{"run", "--url", "http://127.0.0.1:1", "--key-file", good}, exitError, "", "Immich API: "},
		{"scan without database", []string{"scan"}, exitUsage, "", "database.url is not set"},
		{"pattern without a time", []string{"run", "--config", patternFile}, exitUsage, "", "grouping.name-patterns"},
		{"scan of another folder", []string{"scan", "--path-prefix", "/other"}, exitUsage, "", "not inside library.root"},
		{
			"run without database server", append(slices.Clone(access), "--database-url", "postgres://me@127.0.0.1:1/x"),
			exitError, "", "127.0.0.1",
		},
		{
			"run with a database and another folder",
			append(slices.Clone(access), "--database-url", "postgres://me@127.0.0.1:1/x", "--path-prefix", "/other"),
			exitUsage, "", "not inside library.root",
		},
		{"scan without server", []string{"scan", "--database-url", "postgres://me@127.0.0.1:1/x"}, exitError, "", "127.0.0.1"},
		{"outdated without version", []string{"outdated"}, exitUsage, "", "accepts 1 arg"},
		{"outdated with a name", []string{"outdated", "six"}, exitUsage, "", "must be a whole number"},
		{"outdated with zero", []string{"outdated", "0"}, exitUsage, "", "must be a whole number"},
		{"outdated with workers", []string{"outdated", "6", "--workers", "3"}, exitUsage, "", "unknown flag"},
		{"outdated without database", []string{"outdated", "6"}, exitUsage, "", "database.url is not set"},
		{"outdated in another folder", []string{"outdated", "6", "--path-prefix", "/other"}, exitUsage, "", "not inside library.root"},
		{"serve without settings", []string{"serve"}, exitUsage, "", "immich.url is not set"},
		{"serve with restack", []string{"serve", "--restack"}, exitUsage, "", "unknown flag: --restack"},
		{"serve with covers", []string{"serve", "--fix-covers"}, exitUsage, "", "unknown flag: --fix-covers"},
		{"serve too often", []string{"serve", "--url", server.URL, "--key-file", good, "--interval", "10s"}, exitUsage, "", "service.interval"},
		{"serve with a wrong pattern", []string{"serve", "--config", patternFile}, exitUsage, "", "grouping.name-patterns"},
		{"serve without a key", []string{"serve", "--url", server.URL, "--key-file", good + "x"}, exitError, "", "immich.key-file cannot be read"},
		{
			"serve with a database and another folder",
			[]string{"serve", "--url", server.URL, "--key-file", good, "--database-url", "postgres://me@127.0.0.1:1/x", "--path-prefix", "/other"},
			exitUsage, "", "not inside library.root",
		},
		{"health without a service", []string{"healthcheck", "--journal-dir", t.TempDir()}, exitError, "", "no service has run with this journal folder"},
		{"health of a folder that is none", []string{"healthcheck", "--journal-dir", good}, exitError, "", "read the status of the service"},
		{"health with a server", []string{"healthcheck", "--url", server.URL}, exitUsage, "", "unknown flag: --url"},
		{"undo without journal", []string{"undo", "--url", server.URL, "--key-file", good}, exitUsage, "", "accepts 1 arg"},
		{"missing journal", []string{"undo", good + "x", "--url", server.URL, "--key-file", good}, exitError, "", "read journal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr strings.Builder
			if got := run(tt.args, &stdout, &stderr); got != tt.wantCode {
				t.Errorf("exit code = %d, want %d", got, tt.wantCode)
			}
			if got := stdout.String(); !strings.Contains(got, tt.wantStdout) || (got == "") != (tt.wantStdout == "") {
				t.Errorf("stdout = %q, want %q", got, tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestCoverRules(t *testing.T) {
	t.Parallel()
	formats := []string{"tif"}
	for _, tt := range []struct {
		cover config.Cover
		want  domain.CoverRules
	}{
		{config.Cover{Rating: true, Prefer: config.PreferNewest}, domain.CoverRules{Rating: true}},
		{config.Cover{SkipRejected: true, Prefer: config.PreferNewest}, domain.CoverRules{SkipRejected: true}},
		{config.Cover{Prefer: config.PreferFormat, Formats: formats}, domain.CoverRules{FormatFirst: true, Formats: formats}},
	} {
		if got := coverRules(tt.cover); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("rules of %+v = %+v, want %+v", tt.cover, got, tt.want)
		}
	}
}

func TestJSONLog(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(immichtest.New(immichtest.Library()))
	t.Cleanup(server.Close)
	key := keyFile(t, immichtest.Key)
	for name, tt := range map[string]struct {
		url      string
		wantCode int
		wantLast string
	}{
		"dry run":   {server.URL, exitOK, `"msg":"dry run finished"`},
		"no server": {"http://127.0.0.1:1", exitError, `"level":"ERROR","msg":"run failed"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr strings.Builder
			// The last value counts, so an option can override the one set by the image.
			code := run([]string{"run", "--log-format", "text", "--url", tt.url, "--key-file", key, "--log-format", "json"}, &stdout, &stderr)
			lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
			for _, line := range lines {
				if !json.Valid([]byte(line)) {
					t.Errorf("%q is not JSON", line)
				}
			}
			last := lines[len(lines)-1]
			if code != tt.wantCode || stderr.Len() > 0 || !strings.Contains(last, tt.wantLast) || !strings.Contains(last, `"version":"dev"`) {
				t.Errorf("code = %d, stderr = %q, last event = %s", code, stderr.String(), last)
			}
		})
	}
}

func TestVersionIsPlain(t *testing.T) {
	t.Parallel()
	var stdout strings.Builder
	if code := run([]string{"--version"}, &stdout, &stdout); code != exitOK || stdout.String() != "dev\n" {
		t.Errorf("code = %d, output = %q", code, stdout.String())
	}
}
