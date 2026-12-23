package config

import (
	"os"
	"path/filepath"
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
	AddRunFlags(flags)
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
		Library:    Library{Root: "/mnt/photos"},
		Grouping:   Grouping{Gap: 2 * time.Second},
		Output:     Output{LogFormat: "text", Show: 8},
		JournalDir: filepath.Join(os.Getenv("HOME"), ".local/state/immich-stack"),
	}
	if got != want {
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
		"IMMICH_STACKER_IMMICH_URL":          "http://a",
		"IMMICH_STACKER_IMMICH_KEY_FILE":     "~/key",
		"IMMICH_STACKER_LIBRARY_ROOT":        "/photos",
		"IMMICH_STACKER_LIBRARY_ID":          "lib",
		"IMMICH_STACKER_LIBRARY_PATH_PREFIX": "/photos/2021",
		"IMMICH_STACKER_GROUPING_GAP":        "500ms",
		"IMMICH_STACKER_OUTPUT_LOG_FORMAT":   "json",
		"IMMICH_STACKER_OUTPUT_SHOW":         "3",
		"IMMICH_STACKER_JOURNAL_DIR":         "/journals",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Immich:     Immich{URL: "http://a", KeyFile: filepath.Join(os.Getenv("HOME"), "key")},
		Library:    Library{Root: "/photos", ID: "lib", PathPrefix: "/photos/2021"},
		Grouping:   Grouping{Gap: 500 * time.Millisecond},
		Output:     Output{LogFormat: "json", Show: 3},
		JournalDir: "/journals",
	}
	if got != want {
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
		{"no duration", required + "grouping: {gap: long}\n", nil, "grouping.gap"},
		{"not a number", required + "grouping: {gap: .nan}\n", nil, "grouping.gap"},
		{"endless gap", required + "grouping: {gap: 1e300}\n", nil, "grouping.gap"},
		{"negative gap", required + "grouping: {gap: -1s}\n", nil, "grouping.gap"},
		{"no number", required + "output: {show: many}\n", nil, "output.show"},
		{"negative number", required, []string{"--show", "-1"}, "output.show"},
		{"log format", required, []string{"--log-format", "xml"}, "output.log-format"},
		{"no address", "immich: {key-file: /key}\n", nil, "immich.url is not set"},
		{"no key file", "immich: {url: http://a}\n", nil, "immich.key-file is not set"},
		{"not YAML", "immich: [\n", nil, "config.yaml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(t, tt.file, nil, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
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

func TestEmptySectionIsAllowed(t *testing.T) {
	// A section stays behind when all its lines are commented out.
	if _, err := load(t, required+"grouping:\n", nil); err != nil {
		t.Error(err)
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
	if got != want {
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
		if got := ExpandHome(name); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", name, got, want)
		}
	}
}
