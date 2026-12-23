// Package config collects the settings from flags, environment variables, a config file and
// built-in defaults, in this order.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

const (
	envPrefix   = "IMMICH_STACKER"
	envFile     = envPrefix + "_CONFIG"
	defaultFile = "~/.config/immich-stacker/config.yaml"
	configFlag  = "config"
)

// maxSeconds keeps a number of seconds far below the limit of a duration.
const maxSeconds = 1e9

// envKeys turns the name of a setting into the end of its environment variable.
var envKeys = strings.NewReplacer(".", "_", "-", "_")

// The log formats.
const (
	FormatText = "text"
	FormatJSON = "json"
)

// Settings are all settings that a config file can hold.
type Settings struct {
	Immich     Immich   `mapstructure:"immich"`
	Library    Library  `mapstructure:"library"`
	Grouping   Grouping `mapstructure:"grouping"`
	Output     Output   `mapstructure:"output"`
	JournalDir string   `mapstructure:"journal-dir"`
}

// Immich says how to reach the server.
type Immich struct {
	URL     string `mapstructure:"url"`
	KeyFile string `mapstructure:"key-file"`
}

// Library limits the assets to consider.
type Library struct {
	Root       string `mapstructure:"root"`
	ID         string `mapstructure:"id"`
	PathPrefix string `mapstructure:"path-prefix"`
}

// Grouping holds the choices for the grouping rules.
type Grouping struct {
	Gap time.Duration `mapstructure:"gap"`
}

// Output says what is printed.
type Output struct {
	LogFormat string `mapstructure:"log-format"`
	Show      int    `mapstructure:"show"`
}

// defaults has every setting. A key that is not in here is unknown.
var defaults = map[string]any{
	"immich.url":          "",
	"immich.key-file":     "",
	"library.root":        "/mnt/photos",
	"library.id":          "",
	"library.path-prefix": "",
	"grouping.gap":        2 * time.Second,
	"output.log-format":   FormatText,
	"output.show":         8,
	"journal-dir":         "~/.local/state/immich-stack",
}

// flagKeys maps the flags to the settings they change.
var flagKeys = map[string]string{
	"url":         "immich.url",
	"key-file":    "immich.key-file",
	"root":        "library.root",
	"library-id":  "library.id",
	"path-prefix": "library.path-prefix",
	"gap":         "grouping.gap",
	"log-format":  "output.log-format",
	"show":        "output.show",
	"journal-dir": "journal-dir",
}

// AddCommonFlags adds the flags that every command has.
func AddCommonFlags(flags *pflag.FlagSet) {
	flags.String(configFlag, "", "config `file` (default "+defaultFile+")")
	addText(flags, "url", "Immich `address`, without /api")
	addText(flags, "key-file", "`file` that holds the API key")
	addText(flags, "journal-dir", "`folder` for the journals of runs with --apply")
	addText(flags, "log-format", "`format` of the output: text for a report, json for one log event per line")
}

// AddRunFlags adds the flags that choose and group assets.
func AddRunFlags(flags *pflag.FlagSet) {
	addText(flags, "root", "library `folder` as Immich sees it")
	addText(flags, "path-prefix", "only consider assets whose `path` starts with this")
	addText(flags, "library-id", "only consider assets of the library with this `ID`")
	addText(flags, "gap", "longest `pause` between the frames of a sequence, such as 2s or 500ms")
	flags.Int("show", defaults[flagKeys["show"]].(int), "`number` of planned stacks to print") //nolint:forcetypeassert // set above
}

func addText(flags *pflag.FlagSet, name, usage string) {
	flags.String(name, fmt.Sprint(defaults[flagKeys[name]]), usage)
}

// Load returns the settings. Every error is a mistake in one of the sources.
func Load(flags *pflag.FlagSet) (Settings, error) {
	v := viper.New()
	for key, value := range defaults {
		v.SetDefault(key, value)
	}
	if err := checkSources(flags); err != nil {
		return Settings{}, err
	}
	if err := readFile(v, flags); err != nil {
		return Settings{}, err
	}
	v.SetEnvPrefix(envPrefix)
	v.SetEnvKeyReplacer(envKeys)
	v.AutomaticEnv()
	for name, key := range flagKeys {
		if flag := flags.Lookup(name); flag != nil {
			if err := v.BindPFlag(key, flag); err != nil {
				return Settings{}, err
			}
		}
	}
	var s Settings
	if err := v.Unmarshal(&s, viper.DecodeHook(mapstructure.DecodeHookFuncType(decodeDuration))); err != nil {
		return Settings{}, err
	}
	for key, path := range map[string]*string{"immich.key-file": &s.Immich.KeyFile, "journal-dir": &s.JournalDir} {
		var err error
		if *path, err = ExpandHome(*path); err != nil {
			return Settings{}, fmt.Errorf("%s: %w", key, err)
		}
	}
	return s, s.check()
}

// readFile reads the config file named by the flag or the environment. The default file may
// be missing.
func readFile(v *viper.Viper, flags *pflag.FlagSet) error {
	name, err := flags.GetString(configFlag)
	if err != nil {
		return err
	}
	if name == "" {
		name = os.Getenv(envFile)
	}
	named := name != ""
	if !named {
		name = defaultFile
	}
	if name, err = ExpandHome(name); err != nil {
		return fmt.Errorf("config file: %w", err)
	}
	text, err := os.ReadFile(name) //nolint:gosec // the user names the file
	if !named && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("config file: %w", err)
	}
	settings, err := parseFile(text)
	if err != nil {
		return fmt.Errorf("config file %s: %w", name, err)
	}
	return v.MergeConfigMap(settings)
}

// parseFile reads the settings of a config file. viper alone would skip or convert much of
// what is wrong in a file, and a lost path prefix widens a run to the whole library.
func parseFile(text []byte) (map[string]any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(text))
	var content any
	if err := decoder.Decode(&content); err != nil && !errors.Is(err, io.EOF) {
		return nil, describe(err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one document, or an error after the first")
	}
	if content == nil {
		return nil, nil
	}
	settings, ok := content.(map[string]any)
	if !ok {
		return nil, errors.New("no settings found")
	}
	return settings, checkSection("", settings)
}

var yamlLine = regexp.MustCompile(`line \d+`)

// describe keeps only the line of a YAML error. Its text can quote the file, which may be the
// one with the API key if somebody mixed up the names.
func describe(err error) error {
	if line := yamlLine.FindString(err.Error()); line != "" {
		return fmt.Errorf("not valid YAML, or a repeated key, at %s", line)
	}
	return errors.New("not valid YAML")
}

// checkSection reports the first key, in order of name, that is unknown or has a wrong value.
func checkSection(prefix string, section map[string]any) error {
	for _, name := range slices.Sorted(maps.Keys(section)) {
		key, value := prefix+name, section[name]
		example, isSetting := defaults[key]
		var err error
		switch content, isMap := value.(map[string]any); {
		case strings.Contains(name, "."):
			err = fmt.Errorf("unknown key %s: write it as sections", key)
		case isSetting:
			err = checkValue(key, value, example)
		case !isSection(key):
			err = fmt.Errorf("unknown key %s", key)
		case isMap:
			err = checkSection(key+".", content)
		case value != nil:
			// A map with a key that is not text also ends here.
			err = fmt.Errorf("%s must hold settings, such as %s", key, firstSetting(key))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkValue compares the type of a value with that of the default.
func checkValue(key string, value, example any) error {
	if value == nil {
		return fmt.Errorf("%s has no value", key)
	}
	valid, want := false, ""
	switch example.(type) {
	case string:
		_, valid = value.(string)
		want = "text, in quotes if it looks like a number"
	case int:
		_, valid = value.(int)
		want = "a whole number"
	case time.Duration:
		switch value.(type) {
		case string, int, float64:
			valid = true
		}
		want = "a duration, such as 2s or 500ms"
	}
	if !valid {
		return fmt.Errorf("%s must be %s", key, want)
	}
	return nil
}

// checkSources finds misspelled and empty environment variables and empty flags. Ignoring one
// could widen a run.
func checkSources(flags *pflag.FlagSet) error {
	known := map[string]bool{envFile: true}
	for key := range defaults {
		known[variable(key)] = true
	}
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		switch {
		case !strings.HasPrefix(name, envPrefix+"_"):
		case !known[name]:
			return fmt.Errorf("unknown environment variable %s", name)
		case value == "":
			return fmt.Errorf("environment variable %s is empty", name)
		}
	}
	var err error
	flags.Visit(func(flag *pflag.Flag) {
		if flag.Value.String() == "" && err == nil {
			err = fmt.Errorf("--%s is empty", flag.Name)
		}
	})
	return err
}

// variable returns the environment variable of a setting.
func variable(key string) string {
	return envPrefix + "_" + strings.ToUpper(envKeys.Replace(key))
}

func isSection(key string) bool { return firstSetting(key) != "" }

// firstSetting returns the first setting of a section, in order of name.
func firstSetting(section string) string {
	for _, name := range slices.Sorted(maps.Keys(defaults)) {
		if strings.HasPrefix(name, section+".") {
			return name
		}
	}
	return ""
}

// decodeDuration reads a number without a unit as seconds. The usual conversion would take
// it for nanoseconds.
func decodeDuration(_, to reflect.Type, value any) (any, error) {
	if to != reflect.TypeFor[time.Duration]() {
		return value, nil
	}
	text := fmt.Sprint(value)
	if seconds, err := strconv.ParseFloat(text, 64); err == nil && math.Abs(seconds) < maxSeconds {
		return time.Duration(seconds * float64(time.Second)), nil
	}
	return time.ParseDuration(text)
}

func (s Settings) check() error {
	switch {
	case s.Immich.URL == "":
		return missing("immich.url", "url")
	case s.Immich.KeyFile == "":
		return missing("immich.key-file", "key-file")
	case s.Library.Root == "": // the albums could not be told apart
		return missing("library.root", "root")
	case s.JournalDir == "":
		return missing("journal-dir", "journal-dir")
	case s.Grouping.Gap < 0:
		return errors.New("grouping.gap must not be negative")
	case s.Output.Show < 0:
		return errors.New("output.show must not be negative")
	case s.Output.LogFormat != FormatText && s.Output.LogFormat != FormatJSON:
		return fmt.Errorf("output.log-format must be %s or %s", FormatText, FormatJSON)
	}
	return nil
}

func missing(key, flag string) error {
	return fmt.Errorf("%s is not set: use --%s, %s or the config file", key, flag, variable(key))
}

// ExpandHome replaces a leading ~ with the home folder. A shell does not do this for
// default values, quoted text or config files.
func ExpandHome(name string) (string, error) {
	if name != "~" && !strings.HasPrefix(name, "~/") {
		return name, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot replace ~ in %s: %w", name, err)
	}
	return filepath.Join(home, name[1:]), nil
}
