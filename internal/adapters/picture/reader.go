package picture

import (
	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// method is the version of the comparison. Raise it after any change that can give other results, so that
// all photos are compared again.
const method = 1

// Reader reads small pictures for the app.
type Reader struct{}

// Method returns the version of the comparison.
func (Reader) Method() int { return method }

// Read decodes a small JPEG.
func (Reader) Read(data []byte, ratio float64) (ports.Picture, error) {
	picture, err := Read(data, ratio)
	if err != nil {
		return nil, err // not the nil picture, which would not be nil in the interface
	}
	return picture, nil
}

// ShiftTo returns how the view moved from this picture to the next one.
func (p *Picture) ShiftTo(next ports.Picture) domain.Shift {
	other, ok := next.(*Picture)
	if !ok {
		return domain.Shift{}
	}
	return Compare(p, other)
}
