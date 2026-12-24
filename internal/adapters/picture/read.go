package picture

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
)

const (
	largest    = 100e6 // pixels, so that a damaged header cannot fill the memory
	difference = 0.03  // between two shapes that count as equal; sizes are rounded
)

// Read decodes a small JPEG of a photo. The ratio of width to height is that of the photo, or zero if it
// is unknown. Cameras fill a thumbnail of another shape with black bars, which are cut off.
func Read(data []byte, ratio float64) (*Picture, error) {
	header, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read a small picture: %w", err)
	}
	if float64(header.Width)*float64(header.Height) > largest {
		return nil, fmt.Errorf("a small picture says that it has %d x %d pixels", header.Width, header.Height)
	}
	if max(header.Width, header.Height) < longSide {
		return nil, errors.New("the small picture has too few pixels")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read a small picture: %w", err)
	}
	return New(withoutBars(decoded, ratio)), nil
}

// withoutBars cuts a picture to the shape of its photo. It takes one more pixel on each side, because the
// edge of a bar is blurred.
func withoutBars(picture image.Image, ratio float64) image.Image {
	part, ok := picture.(interface {
		SubImage(part image.Rectangle) image.Image
	})
	bounds := picture.Bounds()
	width, height := float64(bounds.Dx()), float64(bounds.Dy())
	if !ok || ratio <= 0 {
		return picture
	}
	x, y := 0, 0
	switch shape := width / height / ratio; {
	case shape < 1-difference:
		y = int(math.Round((height-width/ratio)/2)) + 1
	case shape > 1+difference:
		x = int(math.Round((width-height*ratio)/2)) + 1
	default:
		return picture
	}
	inner := image.Rect(bounds.Min.X+x, bounds.Min.Y+y, bounds.Max.X-x, bounds.Max.Y-y)
	if inner.Empty() {
		return picture
	}
	return part.SubImage(inner)
}
