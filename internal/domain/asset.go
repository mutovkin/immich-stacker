// Package domain holds the rules that decide which files form a stack, which file is its
// cover and how the result compares with the stacks that already exist. It does no input
// or output.
package domain

import (
	"math"
	"path"
	"strconv"
	"strings"
	"time"
)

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
	AddedAt          string // when the library got the file
	UpdatedAt        string // last change of the asset in the library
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
	HasShot  bool // the name matches a pattern
	BareName bool // nothing but the extension follows the shot in the name
	Taken    time.Time
	Modified time.Time
	// HasCaptureDate is false when Taken comes from the file system. Files written in one
	// batch are seconds apart there, whatever day they were taken.
	HasCaptureDate bool
	Exposure       float64 // seconds, zero if unknown
	EV             EV
	Camera         Camera
	Capture        *Capture // from the tags of the file, nil if they were not read
	SidecarUnread  bool     // some tags are missing, because a sidecar could not be read
	StackID        string   // existing stack, empty if there is none
	FromMiddle     int      // rank in a panorama found by its pictures, 1 for the middle, zero for other files
}

// NewAsset derives an asset from library data. The root is the library folder.
func NewAsset(src Source, root string, names Names) *Asset {
	name := src.FileName
	if name == "" && src.Path != "" {
		name = path.Base(src.Path)
	}
	shot, rest, hasShot := names.Parse(name)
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
		BareName:       hasShot && isBare(rest),
		Taken:          taken,
		Modified:       parseTime(src.ModifiedAt),
		HasCaptureDate: !captured.IsZero(),
		Exposure:       seconds,
		EV:             exposureValue(seconds, src.FNumber, src.ISO),
		Camera:         Camera{Make: src.Make, Model: src.Model},
		StackID:        src.StackID,
	}
}

// SetCapture adds the tags of the file. They tell the kind of a DNG better than its name.
func (a *Asset) SetCapture(capture *Capture) {
	a.Capture = capture
	if capture == nil || format(a.Name) != "dng" {
		return
	}
	switch {
	case capture.HDR || capture.Panorama:
		a.Kind = KindMerged
	case capture.DxO:
		a.Kind = KindDxO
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
