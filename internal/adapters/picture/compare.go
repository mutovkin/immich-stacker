package picture

import (
	"image"
	"math"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

const (
	leastOverlap = 0.12 // of the picture
	detail       = 36   // pixels that look alike by chance, because details are larger than one pixel
	perfect      = 0.999
)

// Compare lays the second picture over the first one at every possible shift and returns the shift
// at which the overlapping parts match best. The match grows with the size of the overlap, because
// small parts look alike by chance. It is zero if the pictures cannot be compared.
func Compare(a, b *Picture) domain.Shift {
	if a.width != b.width || a.height != b.height {
		return domain.Shift{}
	}
	products := correlate(a, b)
	var best domain.Shift
	whole := image.Rect(0, 0, a.width, a.height)
	for down := 1 - a.height; down < a.height; down++ {
		for right := 1 - a.width; right < a.width; right++ {
			inA := whole.Intersect(whole.Add(image.Pt(right, down)))
			pixels := float64(inA.Dx() * inA.Dy())
			if pixels < leastOverlap*float64(a.width*a.height) {
				continue
			}
			inB := inA.Sub(image.Pt(right, down))
			sumA, sumB := a.area(a.sums, inA), b.area(b.sums, inB)
			product := products[wrapped(down)*side+wrapped(right)] - sumA*sumB/pixels
			if product <= 0 {
				continue
			}
			spreadA := a.area(a.squares, inA) - sumA*sumA/pixels
			spreadB := b.area(b.squares, inB) - sumB*sumB/pixels
			alike := product / math.Sqrt(max(spreadA, 1e-3)*max(spreadB, 1e-3))
			if match := math.Atanh(min(alike, perfect)) * math.Sqrt(pixels/detail); match > best.Match {
				best = domain.Shift{
					Right: float64(right) / float64(a.width), Down: float64(down) / float64(a.height), Match: match,
				}
			}
		}
	}
	return best
}
