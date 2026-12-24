package domain

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The tags that the rules use, with the names that ExifTool gives them.
const (
	tagTaken           = "ExifIFD:DateTimeOriginal"
	tagSubSecond       = "ExifIFD:SubSecTimeOriginal"
	tagSerial          = "ExifIFD:SerialNumber"
	tagFileNumber      = "Composite:FileNumber"
	tagBurstMode       = "Panasonic:BurstMode"
	tagPosition        = "Panasonic:SequenceNumber"
	tagBracketType     = "Panasonic:BracketSettings"
	tagPanasonicSerial = "Panasonic:InternalSerialNumber"
	tagCanonSerial     = "Canon:SerialNumber"
	tagCanonDrive      = "Canon:ContinuousDrive"
	tagCanonBracket    = "Canon:BracketMode"
	tagCanonAEB        = "Canon:AutoExposureBracketing"
	tagBracketOffset   = "Canon:AEBBracketValue"
	tagSoftware        = "IFD0:Software"
	tagRating          = "XMP-xmp:Rating"
	tagPick            = "XMP-xmpDM:Pick"
	tagHDR             = "XMP-aux:IsMergedHDR"
	tagPanorama        = "XMP-aux:IsMergedPanorama"
	tagDocument        = "XMP-xmpMM:OriginalDocumentID"
	tagSourceName      = "XMP-xmpMM:PreservedFileName"
)

// CaptureTags returns the names of the tags that NewCapture reads.
func CaptureTags() []string {
	return append(viewTags(),
		tagTaken, tagSubSecond, tagSerial, tagFileNumber, tagBurstMode, tagPosition, tagBracketType,
		tagPanasonicSerial, tagCanonSerial, tagCanonDrive, tagCanonBracket, tagCanonAEB, tagBracketOffset,
		tagPanorama, tagDocument, tagSourceName, tagSoftware, tagRating, tagPick, tagHDR,
	)
}

// drive is the way the camera released the shutter.
type drive int

const (
	driveUnknown drive = iota
	driveSingle        // one frame, or a burst whose frames have no position
	driveSeries        // a bracket or burst in which each frame has a position
	driveBracket       // a bracket in which each frame has an exposure offset
)

// Capture is what the camera wrote into a file about the way it was taken.
type Capture struct {
	Drive      drive
	Series     string    // kind of a series, equal for all its frames
	Position   uint64    // position in a series, from 1
	Offset     float64   // exposure offset in a bracket
	FileNumber uint64    // number that the camera gave the file, zero if unknown
	Serial     string    // serial number of the camera
	Taken      time.Time // without a time zone
	Exact      bool      // Taken has a fraction of the second
	Panorama   bool      // merged from several frames
	HDR        bool      // merged from several exposures
	Document   string    // identifier that a file shares with the files made from it
	SourceName string    // name of the file that this one was made from
	DxO        bool      // made by a DxO program
	PureRAW    int       // version of DxO PureRAW, zero for other programs
	Edited     bool      // written by an editing program, not by a camera
	Rating     int       // stars, zero if there are none
	Rejected   bool
	View       View
}

// NewCapture reads the tags of a file and of its sidecar, which can be nil. Values that it does not
// understand count as absent.
func NewCapture(tags, sidecar map[string]jsontext.Value) *Capture {
	c := &Capture{
		FileNumber: counted(tags[tagFileNumber]),
		Serial:     cmp.Or(text(tags[tagPanasonicSerial]), text(tags[tagCanonSerial]), text(tags[tagSerial])),
		HDR:        tags[tagHDR].Kind() == jsontext.KindTrue,
		Panorama:   tags[tagPanorama].Kind() == jsontext.KindTrue,
		Document:   cmp.Or(text(tags[tagDocument]), text(sidecar[tagDocument])),
		SourceName: text(tags[tagSourceName]),
		View:       newView(tags),
	}
	c.Taken, c.Exact = captureTime(text(tags[tagTaken]), text(tags[tagSubSecond]))
	c.DxO, c.PureRAW = dxo(text(tags[tagSoftware]))
	c.Edited = editorPattern.MatchString(text(tags[tagSoftware]))
	c.Rating, c.Rejected = rating(tags, sidecar)
	burst, position := number(tags[tagBurstMode]), counted(tags[tagPosition])
	offset := number(tags[tagBracketOffset])
	switch {
	case burst > 0 && position > 0:
		// Single shots of some models also have a position, but it counts all shots of a day.
		c.Drive, c.Position = driveSeries, position
		c.Series = text(tags[tagBurstMode]) + "/" + text(tags[tagBracketType])
	case number(tags[tagCanonBracket]) > 0 || number(tags[tagCanonAEB]) != 0 || offset != 0:
		// Older models mark the frame without an offset only with the second tag.
		c.Drive, c.Offset = driveBracket, offset
	case isNumber(tags[tagBurstMode]) || isNumber(tags[tagCanonDrive]):
		c.Drive = driveSingle
	}
	return c
}

// editorPattern finds the names of editing programs in the software tag. Cameras and phones write the
// version of their firmware there.
var editorPattern = regexp.MustCompile(`(?i)\b(?:adobe|lightroom|photoshop|camera raw|dxo|capture one|aperture|bibble|corel|` +
	`aftershot|luminar|skylum|aurora hdr|topaz|gigapixel|on1|darktable|rawtherapee|gimp|affinity|pixelmator|photomatix|` +
	`acdsee|exposure x|nik collection|perfectly clear|imagemagick|picasa|snapseed)\b`)

var dxoPattern = regexp.MustCompile(`(?i)^DxO (PureRAW)?(?: (\d+))?`)

// dxo reports whether a program is from DxO, and which version of PureRAW it is. The first version
// writes no number.
func dxo(software string) (made bool, version int) {
	match := dxoPattern.FindStringSubmatch(software)
	switch {
	case match == nil:
		return false, 0
	case match[1] == "":
		return true, 0
	}
	version, err := strconv.Atoi(match[2])
	if err != nil {
		version = 1
	}
	return true, version
}

const maxRating = 5

// rating returns the stars of a photo and whether it was rejected, which can be a rating of -1 or a
// flag. A sidecar beats the photo, because editing programs write only the sidecar of a RAW file.
func rating(tags, sidecar map[string]jsontext.Value) (stars int, rejected bool) {
	latest := func(tag string) float64 {
		if isNumber(sidecar[tag]) {
			return number(sidecar[tag])
		}
		return number(tags[tag])
	}
	value := latest(tagRating)
	return int(min(max(value, 0), maxRating)), value < 0 || latest(tagPick) < 0
}

// text returns a string or number as it was written, and nothing for other values.
func text(value jsontext.Value) string {
	switch value.Kind() {
	case jsontext.KindNumber:
		return string(value)
	case jsontext.KindString:
		var s string
		if err := json.Unmarshal(value, &s); err == nil {
			return strings.TrimSpace(s)
		}
	default:
	}
	return ""
}

func isNumber(value jsontext.Value) bool {
	_, ok := parseNumber(value)
	return ok
}

// number returns zero for a value that is not a number.
func number(value jsontext.Value) float64 {
	n, _ := parseNumber(value)
	return n
}

func parseNumber(value jsontext.Value) (float64, bool) {
	n, err := strconv.ParseFloat(text(value), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}

// counted returns zero for a value that is not a whole number above zero.
func counted(value jsontext.Value) uint64 {
	n, err := strconv.ParseUint(text(value), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// captureTime joins the time and its fraction, whose digits follow the decimal point. It reports
// whether there is a fraction.
func captureTime(seconds, fraction string) (taken time.Time, exact bool) {
	const layout = "2006:01:02 15:04:05"
	if t, err := time.Parse(layout+".999999999", seconds+"."+fraction); fraction != "" && err == nil {
		return t, true
	}
	t, err := time.Parse(layout, seconds)
	if err != nil {
		return time.Time{}, false
	}
	return t, false
}
