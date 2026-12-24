package domain

import (
	"cmp"
	"errors"
	"fmt"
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
	Copy    string // number of a further shot with the same time, for names without a counter
}

func (s Shot) String() string {
	parts := make([]string, 0, 3)
	for _, part := range []string{s.Date, s.Time, s.Copy} {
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

// ownNumber finds the number in names such as 20210906-120000-P12-DxO.dng, _IMG_1234.jpg or
// -IMG-1234.jpg. The default patterns take no counter from them, but it may be all that tells two
// pictures of one second apart. A short number after a hyphen counts versions, as in -HDR-2.jpg.
var ownNumber = regexp.MustCompile(`^[-_ ](?:[A-Za-z][A-Za-z0-9]*?(?:_?\d+|-\d{3,})|\d{3,})(?:[^A-Za-z0-9]|$)`)

// hasOwnNumber looks at the rest of a name without a counter. The format of the RAW file can come
// first, as in -CR2_DxO.dng.
func hasOwnNumber(rest string) bool {
	if end := strings.IndexFunc(rest[min(1, len(rest)):], isSeparator) + 1; end > 1 && rawFormats[strings.ToLower(rest[1:end])] {
		rest = rest[end:]
	}
	return ownNumber.MatchString(rest)
}

func isSeparator(r rune) bool { return strings.ContainsRune("-_ .", r) }

// Parse returns the shot and the part of the name that tells its versions apart. It reports
// false for a name that matches no pattern.
func (n Names) Parse(name string) (shot Shot, rest string, ok bool) {
	if n.patterns == nil {
		n = defaultNames
	}
	for _, pattern := range n.patterns {
		if shot, rest, ok = parseName(pattern, name); ok {
			return shot, rest, shot.Counted || !hasOwnNumber(rest)
		}
	}
	return Shot{}, "", false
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
