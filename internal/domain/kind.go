package domain

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Kind is the role of a file within a shot. Lower values make better covers.
type Kind int

// The file kinds, best cover first.
const (
	KindFinal  Kind = iota // export marked as final
	KindExport             // other export
	KindMerged             // HDR or panorama DNG
	KindDxO                // DNG processed by DxO
	KindDNG                // camera DNG
	KindCameraJPEG
	KindRaw
	KindOther
)

func (k Kind) String() string {
	return [...]string{
		"final export", "export", "merged DNG", "DxO DNG", "camera DNG", "camera JPEG",
		"camera RAW", "other",
	}[k]
}

// ExportFormats are the formats of finished pictures, in the usual order of preference.
var ExportFormats = []string{"jxl", "jpg", "heic", "tif", "png"}

// sameFormats maps other extensions to the one in ExportFormats.
var sameFormats = map[string]string{"jpeg": "jpg", "tiff": "tif"}

// cameraFormats are the export formats that cameras write too.
var cameraFormats = map[string]bool{"jpg": true, "heic": true}

var rawFormats = map[string]bool{
	"rw2": true, "cr2": true, "cr3": true, "crw": true, "arw": true, "sr2": true, "srf": true,
	"orf": true, "nef": true, "nrw": true, "raf": true, "srw": true, "pef": true, "mrw": true,
	"x3f": true, "dcr": true, "kdc": true, "raw": true, "rwl": true, "3fr": true, "erf": true,
	"iiq": true, "ari": true, "cap": true, "fff": true, "k25": true, "ori": true,
}

var (
	finalPattern  = regexp.MustCompile(`(?i)(?:^|[-_ ])final(?:[-_ .]|$)`)
	mergedPattern = regexp.MustCompile(`(?i)[-_ ](hdr|pano|panorama)(?:[-_ .]|$)`)
)

// format returns the lower-case file extension without the dot, and one name for equal formats.
func format(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	return cmp.Or(sameFormats[ext], ext)
}

// otherImages are formats without a role of their own in a shot, but with tags. Together with
// the others, these are all image formats of Immich.
var otherImages = map[string]bool{
	"dng": true, "xmp": true, "psd": true, "psb": true, "webp": true, "avif": true, "heif": true, "gif": true,
	"bmp": true, "cin": true, "hif": true, "insp": true, "jfif": true,
	"jp2": true, "jpe": true, "mpo": true, "svg": true,
}

// HasTags reports whether a scan reads files with this name: images and XMP sidecars.
func HasTags(name string) bool {
	ext := format(name)
	return slices.Contains(ExportFormats, ext) || rawFormats[ext] || otherImages[ext]
}

// IsRaw reports whether a file with this name comes straight from a camera.
func IsRaw(name string) bool { return rawFormats[format(name)] }

func kindOf(name string) Kind {
	stem := strings.TrimSuffix(name, path.Ext(name))
	ext := format(name)
	isExport := slices.Contains(ExportFormats, ext)
	switch {
	case isExport && finalPattern.MatchString(stem):
		return KindFinal
	case isExport:
		return KindExport
	case ext == "dng" && strings.Contains(strings.ToLower(stem), "dxo"):
		return KindDxO
	case ext == "dng" && mergedPattern.MatchString(stem):
		return KindMerged
	case ext == "dng":
		return KindDNG
	case rawFormats[ext]:
		return KindRaw
	default:
		return KindOther
	}
}
