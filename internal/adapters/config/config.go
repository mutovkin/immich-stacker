// Package config collects the settings from flags, environment variables, a config file and
// built-in defaults, in this order.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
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
	"grouping.gap":        "2s",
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
	if err := readFile(v, flags); err != nil {
		return Settings{}, err
	}
	if err := checkVariables(); err != nil {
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
	s.Immich.KeyFile = ExpandHome(s.Immich.KeyFile)
	s.JournalDir = ExpandHome(s.JournalDir)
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
	name = ExpandHome(name)
	file := viper.New()
	file.SetConfigFile(name)
	file.SetConfigType("yaml")
	if err := file.ReadInConfig(); err != nil {
		if !named && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("config file %s: %w", name, err)
	}
	keys := file.AllKeys()
	slices.Sort(keys)
	for _, key := range keys {
		if _, known := defaults[key]; !known && (file.Get(key) != nil || !isSection(key)) {
			return fmt.Errorf("config file %s: unknown key %s", name, key)
		}
	}
	return v.MergeConfigMap(file.AllSettings())
}

// checkVariables finds misspelled environment variables. Ignoring one could widen the scope
// of a run.
func checkVariables() error {
	known := map[string]bool{envFile: true}
	for key := range defaults {
		known[variable(key)] = true
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, envPrefix+"_") && !known[name] {
			return fmt.Errorf("unknown environment variable %s", name)
		}
	}
	return nil
}

// variable returns the environment variable of a setting.
func variable(key string) string {
	return envPrefix + "_" + strings.ToUpper(envKeys.Replace(key))
}

// isSection reports whether settings exist below the key.
func isSection(key string) bool {
	for name := range defaults {
		if strings.HasPrefix(name, key+".") {
			return true
		}
	}
	return false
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
func ExpandHome(name string) string {
	if name != "~" && !strings.HasPrefix(name, "~/") {
		return name
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return name
	}
	return filepath.Join(home, name[1:])
}
