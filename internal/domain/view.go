package domain

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"
)

const (
	tagOrientation = "IFD0:Orientation"
	tagZoom        = "ExifIFD:FocalLength"
	tagImageSize   = "Composite:ImageSize"
	tagThumbnail   = "IFD1:Thumbnail"
)

// previews are the groups that can name a preview, smallest preview first. Converted DNG files have one
// instead of a thumbnail.
var previews = []string{"SubIFD1:PreviewImage", "IFD0:PreviewImage", "SubIFD:PreviewImage"}

// View is what the tags tell about the picture itself.
type View struct {
	Zoom    float64 // focal length in millimetres, zero if unknown
	Upright bool    // the camera was turned by a quarter
	Small   Place   // a small JPEG of the photo inside its file
	Ratio   float64 // width to height of the photo as it is stored, zero if unknown
}

// Place is a part of a file.
type Place struct {
	Offset, Length int64
}

// Known reports whether there is such a part.
func (p Place) Known() bool { return p.Length > 0 }

func viewTags() []string {
	names := []string{tagOrientation, tagZoom, tagImageSize, tagThumbnail + "Offset", tagThumbnail + "Length"}
	for _, preview := range previews {
		names = append(names, preview+"Start", preview+"Length")
	}
	return names
}

func newView(tags map[string]jsontext.Value) View {
	const firstTurned, lastTurned = 5, 8
	orientation := counted(tags[tagOrientation])
	view := View{
		Zoom:    number(tags[tagZoom]),
		Upright: orientation >= firstTurned && orientation <= lastTurned,
		Small:   partAt(tags[tagThumbnail+"Offset"], tags[tagThumbnail+"Length"]),
	}
	for _, preview := range previews {
		if !view.Small.Known() {
			view.Small = partAt(tags[preview+"Start"], tags[preview+"Length"])
		}
	}
	width, height, _ := strings.Cut(text(tags[tagImageSize]), " ")
	w, errWidth := strconv.ParseFloat(width, 64)
	h, errHeight := strconv.ParseFloat(height, 64)
	if errWidth == nil && errHeight == nil && w > 0 && h > 0 {
		view.Ratio = w / h
	}
	return view
}

func partAt(offset, length jsontext.Value) Place {
	const largest = 1 << 40 // no photo is that long
	from, size := counted(offset), counted(length)
	if from == 0 || size == 0 || from > largest || size > largest {
		return Place{}
	}
	return Place{Offset: int64(from), Length: int64(size)}
}
