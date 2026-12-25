package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"
)

// load runs Load with a config file, environment variables and command-line arguments.
func load(t *testing.T, file string, env map[string]string, args ...string) (Settings, error) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for name, value := range env {
		t.Setenv(name, value)
	}
	if file != "" {
		name := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(name, []byte(file), 0o600); err != nil { //nolint:gosec // a temporary folder
			t.Fatal(err)
		}
		args = append(args, "--config", name)
	}
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	AddCommonFlags(flags)
	AddImmichFlags(flags)
	AddScopeFlags(flags)
	AddScanFlags(flags)
	AddServiceFlags(flags)
	addText(flags, "gap", "")
	if err := flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	return Load(flags)
}

const required = "immich: {url: http://immich.example.com, key-file: /key}\n"

func TestDefaults(t *testing.T) {
	got, err := load(t, "", nil, "--url", "http://immich.example.com", "--key-file", "/key")
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Immich:     Immich{URL: "http://immich.example.com", KeyFile: "/key"},
		Library:    Library{Root: "/mnt/photos", Mount: "/mnt/photos"},
		Scan:       Scan{Workers: 2},
		Grouping:   Grouping{Gap: 2 * time.Second, CameraTags: true, QuickShotPause: 500 * time.Millisecond, PanoramaGap: 3 * time.Minute, NamePatterns: []string{}, PanoramaPositions: 4, PanoramaMovement: 0.5, PanoramaDrift: 0.06, PanoramaStep: 3, PanoramaPause: 30 * time.Second},
		Cover:      Cover{Rating: true, SkipRejected: true, Prefer: "newest", Formats: []string{"jxl", "jpg", "heic", "tif", "png"}},
		Service:    Service{Interval: time.Hour, CompleteInterval: 24 * time.Hour, Timeout: 6 * time.Hour},
		Output:     Output{LogFormat: "text", Show: 8},
		JournalDir: filepath.Join(os.Getenv("HOME"), ".local/state/immich-stack"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %+v, want %+v", got, want)
	}
}

func TestOrderOfSources(t *testing.T) {
	const file = required + "grouping: {gap: 3s}\n"
	env := map[string]string{"IMMICH_STACKER_GROUPING_GAP": "4s"}
	for _, tt := range []struct {
		name string
		env  map[string]string
		args []string
		want time.Duration
	}{
		{"file beats default", nil, nil, 3 * time.Second},
		{"environment beats file", env, nil, 4 * time.Second},
		{"flag beats environment", env, []string{"--gap", "5s"}, 5 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := load(t, file, tt.env, tt.args...)
			if err != nil || got.Grouping.Gap != tt.want {
				t.Errorf("gap = %v, %v, want %v", got.Grouping.Gap, err, tt.want)
			}
		})
	}
}

func TestEverySettingFromTheEnvironment(t *testing.T) {
	got, err := load(t, "", map[string]string{
		"IMMICH_STACKER_IMMICH_URL":                  "http://a",
		"IMMICH_STACKER_IMMICH_KEY_FILE":             "~/key",
		"IMMICH_STACKER_LIBRARY_ROOT":                "/photos",
		"IMMICH_STACKER_LIBRARY_ID":                  "lib",
		"IMMICH_STACKER_LIBRARY_MOUNT":               "~/photos",
		"IMMICH_STACKER_DATABASE_URL":                "postgres://me@db/tags",
		"IMMICH_STACKER_DATABASE_PASSWORD_FILE":      "/password",
		"IMMICH_STACKER_GROUPING_NAME_PATTERNS":      `(?P<counter>\d{3,5}), x`,
		"IMMICH_STACKER_SCAN_WORKERS":                "5",
		"IMMICH_STACKER_LIBRARY_PATH_PREFIX":         "/photos/2021",
		"IMMICH_STACKER_GROUPING_GAP":                "500ms",
		"IMMICH_STACKER_GROUPING_CAMERA_TAGS":        "false",
		"IMMICH_STACKER_GROUPING_QUICK_SHOT_PAUSE":   "0.2",
		"IMMICH_STACKER_GROUPING_PANORAMAS":          "true",
		"IMMICH_STACKER_GROUPING_PANORAMA_GAP":       "1m",
		"IMMICH_STACKER_GROUPING_FIND_PANORAMAS":     "true",
		"IMMICH_STACKER_GROUPING_PANORAMA_POSITIONS": "3",
		"IMMICH_STACKER_GROUPING_PANORAMA_MOVEMENT":  "1",
		"IMMICH_STACKER_GROUPING_PANORAMA_DRIFT":     "0.1",
		"IMMICH_STACKER_GROUPING_PANORAMA_STEP":      "2.5",
		"IMMICH_STACKER_GROUPING_PANORAMA_PAUSE":     "1m",
		"IMMICH_STACKER_COVER_RATING":                "false",
		"IMMICH_STACKER_COVER_SKIP_REJECTED":         "false",
		"IMMICH_STACKER_COVER_PREFER":                "format",
		"IMMICH_STACKER_COVER_FORMATS":               "tif, jpg",
		"IMMICH_STACKER_ALBUMS_EDITED":               "Edited",
		"IMMICH_STACKER_ALBUMS_HDR":                  "Merged HDR",
		"IMMICH_STACKER_ALBUMS_PANORAMAS":            "Panoramas",
		"IMMICH_STACKER_SERVICE_INTERVAL":            "10m",
		"IMMICH_STACKER_SERVICE_COMPLETE_INTERVAL":   "12h",
		"IMMICH_STACKER_SERVICE_TIMEOUT":             "90",
		"IMMICH_STACKER_OUTPUT_LOG_FORMAT":           "json",
		"IMMICH_STACKER_OUTPUT_SHOW":                 "3",
		"IMMICH_STACKER_JOURNAL_DIR":                 "/journals",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Immich:     Immich{URL: "http://a", KeyFile: filepath.Join(os.Getenv("HOME"), "key")},
		Library:    Library{Root: "/photos", ID: "lib", PathPrefix: "/photos/2021", Mount: filepath.Join(os.Getenv("HOME"), "photos")},
		Database:   Database{URL: "postgres://me@db/tags", PasswordFile: "/password"},
		Scan:       Scan{Workers: 5},
		Grouping:   Grouping{Gap: 500 * time.Millisecond, QuickShotPause: 200 * time.Millisecond, Panoramas: true, PanoramaGap: time.Minute, NamePatterns: []string{`(?P<counter>\d{3,5}), x`}, FindPanoramas: true, PanoramaPositions: 3, PanoramaMovement: 1, PanoramaDrift: 0.1, PanoramaStep: 2.5, PanoramaPause: time.Minute},
		Cover:      Cover{Prefer: "format", Formats: []string{"tif", "jpg"}},
		Albums:     Albums{Edited: "Edited", HDR: "Merged HDR", Panoramas: "Panoramas"},
		Service:    Service{Interval: 10 * time.Minute, CompleteInterval: 12 * time.Hour, Timeout: 90 * time.Second},
		Output:     Output{LogFormat: "json", Show: 3},
		JournalDir: "/journals",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %+v, want %+v", got, want)
	}
}

func TestNumbersAreSeconds(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"2": 2 * time.Second, "0.5": 500 * time.Millisecond, "0": 0, "1m": time.Minute, "1h30m": 90 * time.Minute,
	} {
		if got, err := load(t, required+"grouping: {gap: "+value+"}\n", nil); err != nil || got.Grouping.Gap != want {
			t.Errorf("file %s: gap = %v, %v, want %v", value, got.Grouping.Gap, err, want)
		}
		if got, err := load(t, required, nil, "--gap", value); err != nil || got.Grouping.Gap != want {
			t.Errorf("flag %s: gap = %v, %v, want %v", value, got.Grouping.Gap, err, want)
		}
	}
}

func TestFileLocation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	flags := func(args ...string) *pflag.FlagSet {
		set := pflag.NewFlagSet("test", pflag.ContinueOnError)
		AddCommonFlags(set)
		if err := set.Parse(args); err != nil {
			t.Fatal(err)
		}
		return set
	}
	write := func(name, url string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("immich: {url: "+url+", key-file: /key}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".config/immich-stacker/config.yaml"), "http://home")
	write(filepath.Join(home, "env.yaml"), "http://env")
	write(filepath.Join(home, "flag.yaml"), "http://flag")

	check := func(want string, args ...string) {
		t.Helper()
		if got, err := Load(flags(args...)); err != nil || got.Immich.URL != want {
			t.Errorf("url = %q, %v, want %q", got.Immich.URL, err, want)
		}
	}
	check("http://home")
	t.Setenv("IMMICH_STACKER_CONFIG", "~/env.yaml")
	check("http://env")
	check("http://flag", "--config", "~/flag.yaml")
	if _, err := Load(flags("--config", "~/missing.yaml")); err == nil {
		t.Error("no error for a named file that does not exist")
	}
}

func TestMistakes(t *testing.T) {
	for _, tt := range []struct {
		name, file string
		args       []string
		want       string
	}{
		{"misspelled key", required + "grouping: {gaps: 2s}\n", nil, "grouping.gaps"},
		{"apply in the file", required + "apply: true\n", nil, "apply"},
		{"fix-covers in the file", required + "fix-covers: true\n", nil, "fix-covers"},
		{"value instead of a section", required + "grouping: 2s\n", nil, "grouping"},
		{"interval too short", required + "service: {interval: 59s}\n", nil, "service.interval must be at least 1m"},
		{"interval without a unit", required, []string{"--interval", "30"}, "service.interval must be at least 1m"},
		{"complete interval too short", required + "service: {complete-interval: 0}\n", nil, "service.complete-interval must be at least 1m"},
		{"timeout too short", required + "service: {timeout: -1h}\n", nil, "service.timeout must be at least 1m"},
		{"apply for the service", required + "service: {apply: true}\n", nil, "service.apply"},
		{"no duration", required + "grouping: {gap: long}\n", nil, "grouping.gap"},
		{"not a number", required + "grouping: {gap: .nan}\n", nil, "grouping.gap"},
		{"pattern without a list", required + "grouping: {name-patterns: x}\n", nil, "name-patterns must be a list"},
		{"pattern as a number", required + "grouping: {name-patterns: [1]}\n", nil, "name-patterns must be a list"},
		{"empty pattern", required + "grouping: {name-patterns: ['']}\n", nil, "name-patterns must be a list"},
		{"endless gap", required + "grouping: {gap: 1e300}\n", nil, "grouping.gap"},
		{"negative pause", required + "grouping: {quick-shot-pause: -1ms}\n", nil, "grouping.quick-shot-pause"},
		{"negative panorama gap", required + "grouping: {panorama-gap: -1s}\n", nil, "grouping.panorama-gap"},
		{"one position", required + "grouping: {panorama-positions: 1}\n", nil, "grouping.panorama-positions"},
		{"negative movement", required + "grouping: {panorama-movement: -1}\n", nil, "grouping.panorama-movement"},
		{"movement as text", required + "grouping: {panorama-movement: '1'}\n", nil, "panorama-movement must be a number"},
		{"drift that is no number", required + "grouping: {panorama-drift: .nan}\n", nil, "grouping.panorama-drift"},
		{"endless step", required + "grouping: {panorama-step: .inf}\n", nil, "grouping.panorama-step"},
		{"step below the usual one", required + "grouping: {panorama-step: 0.5}\n", nil, "grouping.panorama-step"},
		{"negative panorama pause", required + "grouping: {panorama-pause: -1s}\n", nil, "grouping.panorama-pause"},
		{"text instead of a switch", required + "grouping: {camera-tags: 'false'}\n", nil, "camera-tags must be true or false"},
		{"number instead of a switch", required + "grouping: {camera-tags: 0}\n", nil, "camera-tags must be true or false"},
		{"one album for two topics", required + "albums: {edited: Best, hdr: Best}\n", nil, "must not be the name of two"},
		{"album name with a space", required + "albums: {edited: 'Best '}\n", nil, "must not begin or end with a space"},
		{"unknown preference", required + "cover: {prefer: oldest}\n", nil, "cover.prefer must be newest or format"},
		{"unknown format", required + "cover: {formats: [jxl, cr2]}\n", nil, "cover.formats"},
		{"format twice", required + "cover: {formats: [jxl, jxl]}\n", nil, "cover.formats"},
		{"no format", required + "cover: {formats: []}\n", nil, "cover.formats"},
		{"negative gap", required + "grouping: {gap: -1s}\n", nil, "grouping.gap"},
		{"no number", required + "output: {show: many}\n", nil, "output.show"},
		{"negative number", required, []string{"--show", "-1"}, "output.show"},
		{"fraction in a flag", required, []string{"--gap", "1,5"}, "grouping.gap"},
		{"log format", required, []string{"--log-format", "xml"}, "output.log-format"},
		{"password in the address", "database: {url: 'postgres://me:secret@db/tags'}\n", nil, "database.password-file"},
		{"password as a word", "database: {url: 'host=db password=secret'}\n", nil, "database.password-file"},
		{"no workers", "scan: {workers: 0}\n", nil, "scan.workers"},
		{"not YAML", "immich: [\n", nil, "config.yaml"},
		{"list instead of settings", "- immich\n", nil, "config.yaml"},
		{"second document", required + "---\nlibrary: {path-prefix: /a}\n", nil, "more than one document"},
		{"broken second document", required + "---\nlibrary: [\n", nil, "more than one document"},
		{"repeated section", required + "library: {root: /a}\nlibrary: {id: a}\n", nil, "a repeated key, at line 3"},
		{"section in another case", required + "library: {path-prefix: /a}\nLibrary: {root: /b}\n", nil, "Library"},
		{"key in another case", required + "library: {Path-Prefix: /a}\n", nil, "library.Path-Prefix"},
		{"key with dots", required + "library.path-prefix: /a\n", nil, "library.path-prefix"},
		{"number as key", required + "library: {1: /a}\n", nil, "library must hold settings"},
		{"unknown empty section", required + "covers: {}\n", nil, "unknown key covers"},
		{"unknown empty key", required + "library: {pathprefix: {}}\n", nil, "library.pathprefix"},
		{"apply without value", required + "apply:\n", nil, "apply"},
		{"map instead of a value", required + "library: {path-prefix: {}}\n", nil, "library.path-prefix"},
		{"list instead of a value", required + "library: {path-prefix: [/a]}\n", nil, "library.path-prefix"},
		{"missing value", required + "library: {path-prefix: }\n", nil, "library.path-prefix has no value"},
		{"number instead of text", required + "library: {path-prefix: 2021}\n", nil, "library.path-prefix"},
		{"fraction instead of a number", required + "output: {show: 1.9}\n", nil, "output.show"},
		{"switch instead of a number", required + "output: {show: true}\n", nil, "output.show"},
		{"text instead of a number", required + "output: {show: ''}\n", nil, "output.show"},
		{"switch instead of a pause", required + "grouping: {gap: true}\n", nil, "grouping.gap"},
		{"no root", required + "library: {root: ''}\n", nil, "library.root is not set"},
		{"no journal folder", required + "journal-dir: ''\n", nil, "journal-dir is not set"},
		{"empty prefix flag", required, []string{"--path-prefix", ""}, "--path-prefix is empty"},
		{"empty config flag", "", []string{"--config", ""}, "--config is empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(t, tt.file, nil, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestNeededSettings(t *testing.T) {
	t.Parallel()
	full := Settings{Immich: Immich{URL: "http://a", KeyFile: "/key"}, Database: Database{URL: "postgres://db"}}
	if err := errors.Join(full.NeedImmich(), full.NeedDatabase()); err != nil {
		t.Error(err)
	}
	for want, err := range map[string]error{
		"immich.url is not set":      Settings{Immich: Immich{KeyFile: "/key"}}.NeedImmich(),
		"immich.key-file is not set": Settings{Immich: Immich{URL: "http://a"}}.NeedImmich(),
		"database.url is not set":    Settings{}.NeedDatabase(),
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want it to contain %q", err, want)
		}
	}
}

func TestScope(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ root, prefix, want string }{
		{"/mnt/photos", "", ""},
		{"/mnt/photos", "/mnt/photos", ""},
		{"/mnt/photos/", "/mnt/photos/", ""},
		{"/mnt/photos", "/mnt/", ""},
		{"/mnt/photos", "/mnt/photos/2021", "2021"},
		{"/mnt/photos/", "/mnt/photos/2021/A/", "2021/A/"},
		{"/", "/2021", "2021"},
	} {
		if got, err := (Library{Root: tt.root, PathPrefix: tt.prefix}).Scope(); err != nil || got != tt.want {
			t.Errorf("%+v: scope = %q, %v", tt, got, err)
		}
	}
	for _, prefix := range []string{"2021", "/other", "/mnt/photos2/x"} {
		if got, err := (Library{Root: "/mnt/photos", PathPrefix: prefix}).Scope(); err == nil {
			t.Errorf("%s: scope = %q, want an error", prefix, got)
		}
	}
}

func TestUnknownVariable(t *testing.T) {
	// Without an error, a misspelled path prefix would widen the run to the whole library.
	for _, name := range []string{"IMMICH_STACKER_LIBRARY_PATHPREFIX", "IMMICH_STACKER_APPLY"} {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, required, map[string]string{name: "x"})
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("error = %v, want it to name %s", err, name)
			}
		})
	}
}

func TestEmptyVariable(t *testing.T) {
	// This happens when a variable is filled from another one that is not set.
	for _, name := range []string{"IMMICH_STACKER_LIBRARY_PATH_PREFIX", "IMMICH_STACKER_CONFIG"} {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, "", map[string]string{name: ""}, "--url", "http://a", "--key-file", "/key")
			if err == nil || !strings.Contains(err.Error(), name+" is empty") {
				t.Errorf("error = %v, want it to name %s", err, name)
			}
		})
	}
}

func TestAllowedFiles(t *testing.T) {
	for name, file := range map[string]string{
		// A section stays behind when all its lines are commented out.
		"empty section":        required + "grouping:\n",
		"explicitly no prefix": required + "library: {path-prefix: ''}\n",
		"start and end marks":  "---\n" + required + "...\n",
	} {
		if _, err := load(t, file, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := load(t, "# only a comment\n", nil, "--url", "http://a", "--key-file", "/key"); err != nil {
		t.Errorf("only a comment: %v", err)
	}
}

func TestErrorsHideTheContent(t *testing.T) {
	// The file named by mistake can be the one with the API key.
	const secret = "s3cr3tk3y"
	for _, file := range []string{secret, secret + "\n", secret + ": 1\n" + secret + ": 2\n", "[" + secret} {
		if _, err := load(t, file, nil); err == nil || strings.Contains(err.Error(), secret[:4]) {
			t.Errorf("file %q: error = %v", file, err)
		}
	}
}

func TestWithoutHomeFolder(t *testing.T) {
	flags := func() *pflag.FlagSet {
		set := pflag.NewFlagSet("test", pflag.ContinueOnError)
		AddCommonFlags(set)
		return set
	}
	t.Setenv("HOME", "")
	t.Setenv("IMMICH_STACKER_IMMICH_URL", "http://a")
	t.Setenv("IMMICH_STACKER_IMMICH_KEY_FILE", "/key")
	t.Setenv("IMMICH_STACKER_JOURNAL_DIR", "/journals")
	if _, err := Load(flags()); err == nil {
		t.Error("the default config file was skipped without an error")
	}
	name := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(name, []byte("output: {show: 1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IMMICH_STACKER_CONFIG", name)
	if _, err := Load(flags()); err != nil {
		t.Errorf("no path needs the home folder: %v", err)
	}
}

func TestExampleFileHoldsTheDefaults(t *testing.T) {
	text, err := os.ReadFile("../../../config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got, err := load(t, string(text), nil)
	if err != nil {
		t.Fatal(err)
	}
	want, err := load(t, "", nil, "--url", got.Immich.URL, "--key-file", got.Immich.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	got.JournalDir, want.JournalDir = "", "" // each call has its own home folder
	if !reflect.DeepEqual(got, want) {
		t.Errorf("example = %+v, defaults = %+v", got, want)
	}
	for key := range defaults {
		name := key[strings.LastIndex(key, ".")+1:]
		if !strings.Contains(string(text), name+":") {
			t.Errorf("the example does not mention %s", key)
		}
	}
}

func TestExpandHome(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	for name, want := range map[string]string{
		"~/x": "/home/me/x", "~": "/home/me", "/a/~/b": "/a/~/b", "~other/x": "~other/x", "x": "x",
	} {
		if got, err := ExpandHome(name); err != nil || got != want {
			t.Errorf("ExpandHome(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
}
