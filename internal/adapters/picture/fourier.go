package picture

import (
	"math"
	"math/bits"
	"math/cmplx"
)

// side is the length of the square that is transformed. It holds two pictures side by side, so that
// a shift does not wrap around.
const side = 256

// correlate multiplies the pixels that lie on each other and adds them up, for every shift of the second
// picture. The result for a shift is at its wrapped place.
func correlate(a, b *Picture) []float64 {
	// Both pictures are real numbers, so one transform can do both of them.
	plane := make([]complex128, side*side)
	for i, value := range a.pixels {
		plane[i/a.width*side+i%a.width] = complex(value, b.pixels[i])
	}
	transform(plane, false)
	product := make([]complex128, len(plane))
	for i, value := range plane {
		opposite := cmplx.Conj(plane[wrapped(-(i/side))*side+wrapped(-(i%side))])
		first, second := (value+opposite)/2, (value-opposite)/2i
		product[i] = first * cmplx.Conj(second)
	}
	transform(product, true)
	result := make([]float64, len(product))
	for i, value := range product {
		result[i] = real(value) / (side * side)
	}
	return result
}

// wrapped returns the place of a number that can be negative.
func wrapped(i int) int { return i & (side - 1) }

// roots are the points on the unit circle that the transform needs.
var roots = func() (roots [side / 2]complex128) {
	for i := range roots {
		roots[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/side)
	}
	return roots
}()

// transform applies the Fourier transform to every row and then to every column. The inverse is not
// divided by the number of points.
func transform(plane []complex128, inverse bool) {
	for range 2 {
		for row := range side {
			line(plane[row*side:(row+1)*side], inverse)
		}
		for y := range side {
			for x := range y {
				plane[y*side+x], plane[x*side+y] = plane[x*side+y], plane[y*side+x]
			}
		}
	}
}

func line(values []complex128, inverse bool) {
	shift := bits.LeadingZeros(side - 1)
	for i := range values {
		if j := int(bits.Reverse(uint(i)) >> shift); i < j { //nolint:gosec // both are below side
			values[i], values[j] = values[j], values[i]
		}
	}
	for size := 2; size <= side; size *= 2 {
		for start := 0; start < side; start += size {
			for i := range size / 2 {
				root := roots[i*side/size]
				if inverse {
					root = cmplx.Conj(root)
				}
				low, high := values[start+i], values[start+i+size/2]*root
				values[start+i], values[start+i+size/2] = low+high, low-high
			}
		}
	}
}
