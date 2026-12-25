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

	"github.com/mutovkin/immich-stacker/internal/domain"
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
	Database   Database `mapstructure:"database"`
	Scan       Scan     `mapstructure:"scan"`
	Grouping   Grouping `mapstructure:"grouping"`
	Cover      Cover    `mapstructure:"cover"`
	Albums     Albums   `mapstructure:"albums"`
	Service    Service  `mapstructure:"service"`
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
	Mount      string `mapstructure:"mount"`
	ID         string `mapstructure:"id"`
	PathPrefix string `mapstructure:"path-prefix"`
}

// Database says where the tags of the photo files are kept.
type Database struct {
	URL          string `mapstructure:"url"`
	PasswordFile string `mapstructure:"password-file"`
}

// Scan holds the choices for reading the photo folder.
type Scan struct {
	Workers int `mapstructure:"workers"`
}

// Grouping holds the choices for the grouping rules.
type Grouping struct {
	Gap               time.Duration `mapstructure:"gap"`
	CameraTags        bool          `mapstructure:"camera-tags"`
	QuickShotPause    time.Duration `mapstructure:"quick-shot-pause"`
	Panoramas         bool          `mapstructure:"panoramas"`
	PanoramaGap       time.Duration `mapstructure:"panorama-gap"`
	FindPanoramas     bool          `mapstructure:"find-panoramas"`
	PanoramaPositions int           `mapstructure:"panorama-positions"`
	PanoramaMovement  float64       `mapstructure:"panorama-movement"`
	PanoramaDrift     float64       `mapstructure:"panorama-drift"`
	PanoramaStep      float64       `mapstructure:"panorama-step"`
	PanoramaPause     time.Duration `mapstructure:"panorama-pause"`
	NamePatterns      []string      `mapstructure:"name-patterns"`
}

// Cover holds the choices for the cover of a stack.
type Cover struct {
	Rating       bool     `mapstructure:"rating"`
	SkipRejected bool     `mapstructure:"skip-rejected"`
	Prefer       string   `mapstructure:"prefer"`
	Formats      []string `mapstructure:"formats"`
}

// The choices for Cover.Prefer.
const (
	PreferNewest = "newest"
	PreferFormat = "format"
)

// Albums holds the names of the albums to fill. An empty one means none.
type Albums struct {
	Edited    string `mapstructure:"edited"`
	HDR       string `mapstructure:"hdr"`
	Panoramas string `mapstructure:"panoramas"`
}

// Service says how often the service works.
type Service struct {
	Interval         time.Duration `mapstructure:"interval"`
	CompleteInterval time.Duration `mapstructure:"complete-interval"`
	Timeout          time.Duration `mapstructure:"timeout"`
}

// Output says what is printed.
type Output struct {
	LogFormat string `mapstructure:"log-format"`
	Show      int    `mapstructure:"show"`
}

// defaults has every setting. A key that is not in here is unknown.
var defaults = map[string]any{
	"immich.url":                  "",
	"immich.key-file":             "",
	"library.root":                "/mnt/photos",
	"library.mount":               "",
	"library.id":                  "",
	"library.path-prefix":         "",
	"database.url":                "",
	"database.password-file":      "",
	"scan.workers":                2,
	"grouping.name-patterns":      []string{},
	"grouping.gap":                2 * time.Second,
	"grouping.camera-tags":        true,
	"grouping.quick-shot-pause":   500 * time.Millisecond,
	"grouping.panoramas":          false,
	"grouping.panorama-gap":       3 * time.Minute,
	"grouping.find-panoramas":     false,
	"grouping.panorama-positions": 4,
	"grouping.panorama-movement":  0.5,
	"grouping.panorama-drift":     0.06,
	"grouping.panorama-step":      3.0,
	"grouping.panorama-pause":     30 * time.Second,
	"cover.rating":                true,
	"cover.skip-rejected":         true,
	"cover.prefer":                PreferNewest,
	"cover.formats":               domain.ExportFormats,
	"albums.edited":               "",
	"albums.hdr":                  "",
	"albums.panoramas":            "",
	"service.interval":            time.Hour,
	"service.complete-interval":   24 * time.Hour, //nolint:mnd // a day
	"service.timeout":             6 * time.Hour,  //nolint:mnd // enough for most libraries
	"output.log-format":           FormatText,
	"output.show":                 8,
	"journal-dir":                 "~/.local/state/immich-stack",
}

// flagKeys maps the flags to the settings they change.
var flagKeys = map[string]string{
	"url":                    "immich.url",
	"key-file":               "immich.key-file",
	"root":                   "library.root",
	"mount":                  "library.mount",
	"library-id":             "library.id",
	"database-url":           "database.url",
	"database-password-file": "database.password-file",
	"workers":                "scan.workers",
	"path-prefix":            "library.path-prefix",
	"gap":                    "grouping.gap",
	"interval":               "service.interval",
	"complete-interval":      "service.complete-interval",
	"timeout":                "service.timeout",
	"log-format":             "output.log-format",
	"show":                   "output.show",
	"journal-dir":            "journal-dir",
}

// AddCommonFlags adds the flags that every command has.
func AddCommonFlags(flags *pflag.FlagSet) {
	flags.String(configFlag, "", "config `file` (default "+defaultFile+")")
	addText(flags, "log-format", "`format` of the output: text for a report, json for one log event per line")
}

// AddImmichFlags adds the flags of the commands that change stacks.
func AddImmichFlags(flags *pflag.FlagSet) {
	addText(flags, "url", "Immich `address`, without /api")
	addText(flags, "key-file", "`file` that holds the API key")
	AddJournalFlag(flags)
}

// AddJournalFlag adds the flag for the folder of the journals.
func AddJournalFlag(flags *pflag.FlagSet) {
	addText(flags, "journal-dir", "`folder` for the journals of runs with --apply")
}

// AddScopeFlags adds the flags that choose files.
func AddScopeFlags(flags *pflag.FlagSet) {
	addText(flags, "root", "library `folder` as Immich sees it")
	addText(flags, "path-prefix", "only consider files whose `path` in Immich starts with this")
}

// AddDatabaseFlags adds the flags for access to the database.
func AddDatabaseFlags(flags *pflag.FlagSet) {
	addText(flags, "database-url", "`address` of the PostgreSQL database for tags, without a password")
	addText(flags, "database-password-file", "`file` that holds the password of the database")
}

// AddFolderFlags adds the flags for reading the photo folder into the database.
func AddFolderFlags(flags *pflag.FlagSet) {
	addText(flags, "mount", "library `folder` as this program sees it (default: the same as --root)")
	addNumber(flags, "workers", "`number` of files to read at the same time, with about 100 MB of memory each")
}

// AddScanFlags adds the flags of the scan alone.
func AddScanFlags(flags *pflag.FlagSet) {
	addNumber(flags, "show", "`number` of problems to print")
}

// AddRunFlags adds the flags that group assets.
func AddRunFlags(flags *pflag.FlagSet) {
	addText(flags, "library-id", "only consider assets of the library with this `ID`")
	addText(flags, "gap", "longest `pause` between the frames of a sequence, such as 2s or 500ms")
	addNumber(flags, "show", "`number` of planned stacks and of problems to print")
}

// AddServiceFlags adds the flags of the service alone.
func AddServiceFlags(flags *pflag.FlagSet) {
	addText(flags, "interval", "`time` from the start of one run to that of the next, such as 1h or 30m")
	addText(flags, "complete-interval", "`time` after which a run looks at everything, even if nothing seems to be new")
	addText(flags, "timeout", "longest `time` for one run")
}

func addNumber(flags *pflag.FlagSet, name, usage string) {
	flags.Int(name, defaults[flagKeys[name]].(int), usage) //nolint:forcetypeassert // set above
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
	for key, path := range map[string]*string{
		"immich.key-file": &s.Immich.KeyFile, "journal-dir": &s.JournalDir,
		"library.mount": &s.Library.Mount, "database.password-file": &s.Database.PasswordFile,
	} {
		var err error
		if *path, err = ExpandHome(*path); err != nil {
			return Settings{}, fmt.Errorf("%s: %w", key, err)
		}
	}
	s.Cover.Formats = words(s.Cover.Formats)
	if s.Library.Mount == "" {
		s.Library.Mount = s.Library.Root
	}
	return s, s.check()
}

// words splits texts at commas, because an environment variable holds a list in one text. Patterns for
// names can have commas themselves, so they are not split.
func words(list []string) []string {
	var all []string
	for _, text := range list {
		for word := range strings.SplitSeq(text, ",") {
			all = append(all, strings.TrimSpace(word))
		}
	}
	return all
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
	case bool:
		_, valid = value.(bool)
		want = "true or false"
	case float64:
		switch value.(type) {
		case int, float64:
			valid = true
		}
		want = "a number"
	case time.Duration:
		switch value.(type) {
		case string, int, float64:
			valid = true
		}
		want = "a duration, such as 2s or 500ms"
	case []string:
		list, isList := value.([]any)
		valid = isList && !slices.ContainsFunc(list, func(entry any) bool {
			text, isText := entry.(string)
			return !isText || text == ""
		})
		want = "a list of texts"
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
	case s.Library.Root == "": // the albums could not be told apart
		return missing("library.root", "root")
	case s.JournalDir == "":
		return missing("journal-dir", "journal-dir")
	case passwordPattern.MatchString(s.Database.URL):
		return errors.New("database.url must not hold a password: use database.password-file")
	case s.Scan.Workers < 1:
		return errors.New("scan.workers must be at least 1")
	case s.Grouping.Gap < 0:
		return errors.New("grouping.gap must not be negative")
	case s.Grouping.QuickShotPause < 0:
		return errors.New("grouping.quick-shot-pause must not be negative")
	case s.Grouping.PanoramaGap < 0:
		return errors.New("grouping.panorama-gap must not be negative")
	case s.Cover.Prefer != PreferNewest && s.Cover.Prefer != PreferFormat:
		return fmt.Errorf("cover.prefer must be %s or %s", PreferNewest, PreferFormat)
	case !validFormats(s.Cover.Formats):
		return fmt.Errorf("cover.formats must hold some of %s, each once", strings.Join(domain.ExportFormats, ", "))
	case s.Output.Show < 0:
		return errors.New("output.show must not be negative")
	case s.Output.LogFormat != FormatText && s.Output.LogFormat != FormatJSON:
		return fmt.Errorf("output.log-format must be %s or %s", FormatText, FormatJSON)
	}
	return errors.Join(s.Grouping.checkSweeps(), s.Albums.check(), s.Service.check())
}

// check refuses times that would never let Immich rest, or a run end.
func (s Service) check() error {
	switch {
	case s.Interval < time.Minute:
		return errors.New("service.interval must be at least 1m")
	case s.CompleteInterval < time.Minute:
		return errors.New("service.complete-interval must be at least 1m")
	case s.Timeout < time.Minute:
		return errors.New("service.timeout must be at least 1m")
	}
	return nil
}

// check refuses names that Immich or a reader could mix up.
func (a Albums) check() error {
	used := map[string]bool{}
	for _, name := range []string{a.Edited, a.HDR, a.Panoramas} {
		switch {
		case name == "":
		case strings.TrimSpace(name) != name:
			return fmt.Errorf("albums: the name %q must not begin or end with a space", name)
		case used[name]:
			return fmt.Errorf("albums: %q must not be the name of two of them", name)
		}
		used[name] = true
	}
	return nil
}

// checkSweeps checks the limits for panoramas that are found by their pictures. A text such as nan is a
// number too, so each condition says what is right.
func (g Grouping) checkSweeps() error {
	right := func(value, least, most float64) bool { return value >= least && value <= most }
	switch {
	case g.PanoramaPositions < 2: //nolint:mnd // one position is no panorama
		return errors.New("grouping.panorama-positions must be at least 2")
	case !right(g.PanoramaMovement, 0, 100): //nolint:mnd // more than a full turn
		return errors.New("grouping.panorama-movement must be from 0 to 100 widths of the picture")
	case !right(g.PanoramaDrift, 0, 1):
		return errors.New("grouping.panorama-drift must be from 0 to 1")
	case !right(g.PanoramaStep, 1, 100): //nolint:mnd // any step
		return errors.New("grouping.panorama-step must be from 1 to 100")
	case g.PanoramaPause < 0:
		return errors.New("grouping.panorama-pause must not be negative")
	}
	return nil
}

func validFormats(formats []string) bool {
	for i, format := range formats {
		if !slices.Contains(domain.ExportFormats, format) || slices.Contains(formats[:i], format) {
			return false
		}
	}
	return len(formats) > 0
}

// passwordPattern finds a password in both forms of a PostgreSQL address.
var passwordPattern = regexp.MustCompile(`(?i)://[^/@]*:[^/@]*@|\bpassword\s*=`)

// NeedImmich returns an error if a setting for access to Immich is missing.
func (s Settings) NeedImmich() error {
	switch {
	case s.Immich.URL == "":
		return missing("immich.url", "url")
	case s.Immich.KeyFile == "":
		return missing("immich.key-file", "key-file")
	}
	return nil
}

// NeedDatabase returns an error if the address of the database is missing.
func (s Settings) NeedDatabase() error {
	if s.Database.URL == "" {
		return missing("database.url", "database-url")
	}
	return nil
}

// Scope returns the path prefix inside the photo folder, which is the one in Immich without
// the library root.
func (l Library) Scope() (string, error) {
	root := strings.TrimRight(l.Root, "/") + "/"
	if strings.HasPrefix(root, l.PathPrefix) {
		return "", nil
	}
	scope, ok := strings.CutPrefix(l.PathPrefix, root)
	if !ok {
		return "", fmt.Errorf("library.path-prefix is not inside library.root (%s)", l.Root)
	}
	return scope, nil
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
