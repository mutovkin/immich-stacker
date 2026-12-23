// Package domain holds the rules that decide which files form a stack, which file is its
// cover and how the result compares with the stacks that already exist. It does no input
// or output.
package domain

import (
	"cmp"
	"fmt"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// shotPattern matches YYYYMMDD-HHMMSS-, an optional camera prefix and the counter.
var shotPattern = regexp.MustCompile(`^(\d{8})-(\d{6})-([A-Za-z_]*?)(\d{3,})`)

// Shot identifies one press of the shutter, as written in the file name.
type Shot struct {
	Date    string // YYYYMMDD
	Time    string // HHMMSS
	Prefix  string // letters before the counter, such as P or IMG_
	Counter uint64
}

// ParseShot reads the shot from a file name. It reports false for other naming schemes.
func ParseShot(name string) (Shot, bool) {
	shot, _, ok := splitShot(name)
	return shot, ok
}

// splitShot also returns the part of the name after the counter.
func splitShot(name string) (Shot, string, bool) {
	m := shotPattern.FindStringSubmatch(name)
	if m == nil {
		return Shot{}, "", false
	}
	counter, err := strconv.ParseUint(m[4], 10, 64)
	if err != nil {
		return Shot{}, "", false
	}
	return Shot{Date: m[1], Time: m[2], Prefix: m[3], Counter: counter}, name[len(m[0]):], true
}

func (s Shot) String() string {
	return fmt.Sprintf("%s-%s-%s%d", s.Date, s.Time, s.Prefix, s.Counter)
}

func (s Shot) compare(other Shot) int {
	return cmp.Or(
		cmp.Compare(s.Date, other.Date),
		cmp.Compare(s.Time, other.Time),
		cmp.Compare(s.Prefix, other.Prefix),
		cmp.Compare(s.Counter, other.Counter),
	)
}

// clock returns the time in the file name, or the zero time if it is not a valid one.
func (s Shot) clock() time.Time {
	t, err := time.Parse("20060102150405", s.Date+s.Time)
	if err != nil {
		return time.Time{}
	}
	return t
}

// EV is an exposure value normalised to ISO 100. A lower value is a brighter exposure.
type EV struct {
	Value float64
	Known bool
}

// Source is what the photo library knows about a file. Unknown values are empty or zero.
type Source struct {
	ID               string
	FileName         string
	Path             string
	DateTimeOriginal string // EXIF capture date
	LocalDateTime    string // the library's date, which can come from the file system
	ModifiedAt       string
	ExposureTime     string // seconds, as a number or a fraction such as 1/60
	FNumber          float64
	ISO              float64
	Make             string
	Model            string
	StackID          string
}

// Camera is a make and model. EXIF data in the library has no body serial number.
type Camera struct {
	Make  string
	Model string
}

// Asset is one file of the photo library.
type Asset struct {
	ID       string
	Name     string
	Path     string
	Album    string
	Kind     Kind
	Shot     Shot
	HasShot  bool // the name follows the shot naming scheme
	Taken    time.Time
	Modified time.Time
	// HasCaptureDate is false when Taken comes from the file system. Files written in one
	// batch are seconds apart there, whatever day they were taken.
	HasCaptureDate bool
	Exposure       float64 // seconds, zero if unknown
	EV             EV
	Camera         Camera
	StackID        string // existing stack, empty if there is none
}

// NewAsset derives an asset from library data. The root is the library folder.
func NewAsset(src Source, root string) *Asset {
	name := src.FileName
	if name == "" && src.Path != "" {
		name = path.Base(src.Path)
	}
	shot, hasShot := ParseShot(name)
	captured := parseTime(src.DateTimeOriginal)
	taken := captured
	if taken.IsZero() {
		taken = parseTime(src.LocalDateTime)
	}
	seconds := exposureSeconds(src.ExposureTime)
	return &Asset{
		ID:             src.ID,
		Name:           name,
		Path:           src.Path,
		Album:          albumOf(src.Path, root),
		Kind:           kindOf(name),
		Shot:           shot,
		HasShot:        hasShot,
		Taken:          taken,
		Modified:       parseTime(src.ModifiedAt),
		HasCaptureDate: !captured.IsZero(),
		Exposure:       seconds,
		EV:             exposureValue(seconds, src.FNumber, src.ISO),
		Camera:         Camera{Make: src.Make, Model: src.Model},
		StackID:        src.StackID,
	}
}

// albumDepth is the number of folders below the root that make up an album: year/album.
const albumDepth = 2

func albumOf(file, root string) string {
	root = strings.TrimRight(root, "/") + "/"
	rel, ok := strings.CutPrefix(file, root)
	if !ok {
		rel = strings.TrimLeft(file, "/")
	}
	folders := strings.Split(rel, "/")
	folders = folders[:len(folders)-1]
	return strings.Join(folders[:min(albumDepth, len(folders))], "/")
}

// parseTime reads an ISO 8601 date. Without a zone it is taken as UTC. It returns the zero
// time for anything it cannot read.
func parseTime(value string) time.Time {
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Truncate(time.Microsecond)
		}
	}
	return time.Time{}
}

// exposureSeconds returns zero for values it cannot read.
func exposureSeconds(value string) float64 {
	numerator, denominator, isFraction := strings.Cut(value, "/")
	seconds, err := strconv.ParseFloat(strings.TrimSpace(numerator), 64)
	if err != nil {
		return 0
	}
	if isFraction {
		divisor, err := strconv.ParseFloat(strings.TrimSpace(denominator), 64)
		if err != nil {
			return 0
		}
		seconds /= divisor
	}
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return 0
	}
	return seconds
}

const baseISO = 100

func exposureValue(seconds, aperture, iso float64) EV {
	if seconds <= 0 || aperture <= 0 || iso <= 0 {
		return EV{}
	}
	return EV{Value: math.Log2(aperture*aperture/seconds) - math.Log2(iso/baseISO), Known: true}
}
