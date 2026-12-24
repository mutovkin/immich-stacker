package domain

import (
	"path"
	"regexp"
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

// exportFormats ranks the export formats. Lower is preferred when dates are equal.
var exportFormats = map[string]int{
	"jxl": 0, "jpg": 1, "jpeg": 1, "heic": 2, "tif": 3, "tiff": 3, "png": 4,
}

const otherFormat = 9

var rawFormats = map[string]bool{
	"rw2": true, "cr2": true, "cr3": true, "crw": true, "arw": true, "sr2": true, "srf": true,
	"orf": true, "nef": true, "nrw": true, "raf": true, "srw": true, "pef": true, "mrw": true,
	"x3f": true, "dcr": true, "kdc": true, "raw": true, "rwl": true, "3fr": true, "erf": true,
	"iiq": true,
}

var (
	finalPattern  = regexp.MustCompile(`(?i)(?:^|[-_ ])final(?:[-_ .]|$)`)
	mergedPattern = regexp.MustCompile(`(?i)[-_ ](hdr|pano|panorama)(?:[-_ .]|$)`)
)

// format returns the lower-case file extension without the dot.
func format(name string) string {
	return strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
}

func formatRank(name string) int {
	if rank, ok := exportFormats[format(name)]; ok {
		return rank
	}
	return otherFormat
}

// otherImages are formats without a role of their own in a shot, but with tags. Together with
// the others, these are all image formats of Immich.
var otherImages = map[string]bool{
	"dng": true, "xmp": true, "psd": true, "psb": true, "webp": true, "avif": true, "heif": true, "gif": true,
	"ari": true, "bmp": true, "cap": true, "cin": true, "fff": true, "hif": true, "insp": true, "jfif": true,
	"jp2": true, "jpe": true, "k25": true, "mpo": true, "ori": true, "svg": true,
}

// HasTags reports whether a scan reads files with this name: images and XMP sidecars.
func HasTags(name string) bool {
	ext := format(name)
	_, isExport := exportFormats[ext]
	return isExport || rawFormats[ext] || otherImages[ext]
}

func kindOf(name string) Kind {
	stem := strings.TrimSuffix(name, path.Ext(name))
	ext := format(name)
	_, isExport := exportFormats[ext]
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

// isBareShotName reports whether nothing but the extension follows the counter.
func isBareShotName(name string) bool {
	_, rest, ok := splitShot(name)
	return ok && strings.HasPrefix(rest, ".") && strings.Count(rest, ".") == 1
}
