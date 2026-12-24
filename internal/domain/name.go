package domain

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Shot identifies one press of the shutter, as written in the file name.
type Shot struct {
	Date    string // YYYYMMDD
	Time    string // HHMMSS and up to nine digits for the fraction of the second
	Prefix  string // letters before the counter, such as P or IMG_
	Counter uint64
	Counted bool   // the name has a counter
	Copy    string // what tells shots with the same time apart, for names without a counter
}

func (s Shot) String() string {
	parts := make([]string, 0, 3)
	for _, part := range []string{s.Date, s.Time, strings.TrimLeft(s.Copy, "-_ ")} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if s.Counted {
		parts = append(parts, fmt.Sprintf("%s%d", s.Prefix, s.Counter))
	}
	return strings.Join(parts, "-")
}

func (s Shot) compare(other Shot) int {
	return cmp.Or(
		cmp.Compare(s.Date, other.Date),
		cmp.Compare(s.Time, other.Time),
		cmp.Compare(s.Prefix, other.Prefix),
		cmp.Compare(s.Counter, other.Counter),
		cmp.Compare(s.Copy, other.Copy),
		compareBool(s.Counted, other.Counted),
	)
}

// clock returns the time in the file name, or the zero time if it is not a valid one.
func (s Shot) clock() time.Time {
	const wholeSeconds = len("150405")
	if len(s.Time) < wholeSeconds {
		return time.Time{}
	}
	value := s.Date + s.Time[:wholeSeconds]
	if fraction := s.Time[wholeSeconds:]; fraction != "" {
		value += "." + fraction
	}
	t, err := time.Parse("20060102150405", value) // it accepts a fraction by itself
	if err != nil {
		return time.Time{}
	}
	return t
}

// The parts of a name that a pattern can mark, as in (?P<counter>[0-9]+).
const (
	partDate    = "date"
	partTime    = "time"
	partPrefix  = "prefix"
	partCounter = "counter"
	partCopy    = "copy"
	partRest    = "rest"
)

// DefaultNamePatterns are used if no others are configured. The second one is for names without
// a counter. It takes a short number after the time as part of the shot, because programs add one
// to tell pictures of the same second apart. It refuses a longer number, which can be a counter
// in another scheme.
var DefaultNamePatterns = []string{
	`(?P<date>\d{8})-(?P<time>\d{6})-(?P<prefix>[A-Za-z_]*?)(?P<counter>\d{3,})`,
	`(?P<date>\d{8})-(?P<time>\d{6}\d{0,9})(?:[-_ ]\(?(?P<copy>\d{1,2})\)?)?(?P<rest>(?:\.|[-_ ]\D).*)$`,
}

// Names reads shots from file names. The zero value uses the default patterns.
type Names struct{ patterns []*regexp.Regexp }

var defaultNames = mustNames(DefaultNamePatterns)

func mustNames(patterns []string) Names {
	names, err := NewNames(patterns)
	if err != nil {
		panic(err)
	}
	return names
}

// NewNames uses the first pattern that matches the start of a name. Files of one folder whose
// marked parts are equal are versions of one shot, so a pattern must mark a time or a counter.
func NewNames(patterns []string) (Names, error) {
	var names Names
	for _, pattern := range patterns {
		compiled, err := regexp.Compile("^(?:" + pattern + ")")
		if err != nil {
			return Names{}, fmt.Errorf("pattern %q: %w", pattern, err)
		}
		identifies := false
		for _, part := range compiled.SubexpNames() {
			switch part {
			case partTime, partCounter:
				identifies = true
			case "", partDate, partPrefix, partCopy, partRest:
			default:
				return Names{}, fmt.Errorf("pattern %q: unknown part %q", pattern, part)
			}
		}
		if !identifies {
			return Names{}, fmt.Errorf("pattern %q: %w", pattern, errNoIdentity)
		}
		names.patterns = append(names.patterns, compiled)
	}
	return names, nil
}

var errNoIdentity = errors.New("it must mark a (?P<time>...) or a (?P<counter>...)")

// The built-in patterns begin with the time as 20210906-120000, and take a counter only after it.
const (
	dateLength = len("20210906-")
	// folderAndFile is the length of a counter such as P1000001, which has the number of the folder too.
	folderAndFile = 7
)

// notPictures finds the parts of a name whose numbers do not count pictures: formats, sizes, and
// numbers after a word that says how a version was made, as in -CR2_DxO_DeepPRIME XD2s-HDR-2. A counter
// often begins with a zero, and a version never does.
var notPictures = regexp.MustCompile(`(?i)(^|[^\p{L}\d])(?:` +
	`cr2|cr3|rw2|k25|` +
	`\d+(?:[._]\d+)?(?:x|px|mp|bit|dpi)|\d+x\d+|` +
	`v[1-9]|(?:xd|pl)\d?s?(?:[-_ ][1-9])?|` +
	`(?:hdr|pano|panorama|edit|edited|copy|final|version|dxo|pureraw|deepprime|luminar|clear|denoise|gigapixel|topaz|nr|crop|bw|web)` +
	`(?:[-_ ]?\(?[1-9]\d{0,3}\)?)?` +
	`)($|[^\p{L}\d])`)

var (
	anyNumber    = regexp.MustCompile(`\d+\)?`)
	cameraPrefix = regexp.MustCompile(`^_*[A-Z]{1,4}_?$`) // IMG_, _DSC, P
	year         = regexp.MustCompile(`^(?:19|20)\d\d$`)
	burst        = regexp.MustCompile(`(?i)burst`)
)

// identity returns the start of a rest that belongs to the shot, up to the last number that may tell
// it from another one. Every number may, unless it is known to do something else.
func identity(rest string) string {
	stem := strings.TrimSuffix(rest, path.Ext(rest))
	for { // neighbours share a separator, so one pass can miss every second part
		hidden := notPictures.ReplaceAllStringFunc(stem, func(found string) string {
			parts := notPictures.FindStringSubmatch(found)
			return parts[1] + strings.Repeat("~", len(found)-len(parts[1])-len(parts[2])) + parts[2]
		})
		if hidden == stem {
			break
		}
		stem = hidden
	}
	numbers := anyNumber.FindAllStringIndex(stem, -1)
	if len(numbers) == 0 {
		return ""
	}
	return rest[:numbers[len(numbers)-1][1]]
}

// countsPictures reports whether the counter that a built-in pattern found is one of a camera, and what
// follows it is a version, as in -IMG_1234-2 and -DSC01160-359. A longer number is a date, as in
// -IMG_20210906_120000. Before another number, only four or five digits after the letters of a camera are
// safe. Others can be a folder, a year or a date, as in -100_1234, -Paris_2021_0012 and -IMG_210906_120000.
func countsPictures(match []string, rest string) bool {
	prefix, counter, more := match[3], match[4], identity(rest)
	switch {
	case len(counter) > folderAndFile || burst.MatchString(more):
		return false
	case len(counter) == folderAndFile || more == "":
		return true
	default:
		return cameraPrefix.MatchString(prefix) && (len(counter) == 4 || len(counter) == 5) && !year.MatchString(counter)
	}
}

// Parse returns the shot and the part of the name that tells its versions apart. It reports
// false for a name that matches no pattern.
func (n Names) Parse(name string) (shot Shot, rest string, ok bool) {
	if n.patterns == nil {
		return parseBuiltIn(name)
	}
	for _, pattern := range n.patterns {
		if shot, rest, ok = parseName(pattern, name); ok {
			return shot, rest, true
		}
	}
	return Shot{}, "", false
}

// parseBuiltIn uses the built-in patterns. A shot without a camera counter gets every number that may
// tell it from others, so that different pictures of one second stay apart.
func parseBuiltIn(name string) (shot Shot, rest string, ok bool) {
	counted, timed := defaultNames.patterns[0], defaultNames.patterns[1]
	match := counted.FindStringSubmatch(name)
	switch {
	case match == nil:
		if shot, _, ok = parseName(timed, name); !ok {
			return Shot{}, "", false
		}
	case countsPictures(match, name[len(match[0]):]):
		return parseName(counted, name)
	default:
		shot = Shot{Date: match[1], Time: match[2]}
	}
	rest = name[dateLength+len(shot.Time):]
	shot.Copy = identity(rest)
	return shot, rest[len(shot.Copy):], true
}

func parseName(pattern *regexp.Regexp, name string) (shot Shot, rest string, ok bool) {
	match := pattern.FindStringSubmatch(name)
	if match == nil {
		return Shot{}, "", false
	}
	rest = name[len(match[0]):]
	for i, part := range pattern.SubexpNames() {
		value := match[i]
		switch part {
		case partDate:
			shot.Date = digits(value)
		case partTime:
			shot.Time = digits(value)
		case partPrefix:
			shot.Prefix = value
		case partCopy:
			shot.Copy = value
		case partRest:
			rest = value + rest
		case partCounter:
			if value == "" {
				continue
			}
			counter, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return Shot{}, "", false
			}
			shot.Counter, shot.Counted = counter, true
		}
	}
	return shot, rest, shot.Counted || shot.Time != ""
}

// digits removes separators, so that 2021-09-06 and 20210906 are the same date.
func digits(value string) string {
	return strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, value)
}

// isBare reports whether nothing but the extension follows the marked parts of a name.
func isBare(rest string) bool {
	return strings.HasPrefix(rest, ".") && strings.Count(rest, ".") == 1
}
