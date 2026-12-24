// Package picture finds out how the view moved between two photos. It compares small pictures of them.
package picture

import (
	"image"
	"image/color"
	"math"
)

const (
	longSide = 96 // of the pictures that are compared, in pixels
	blur     = 6  // standard deviation; brightness that changes more slowly is removed
	limit    = 3  // no pixel differs more from its surroundings, in standard deviations
)

// Picture is a small version of a photo that shows only its details. Slow changes of brightness are
// gone, so that frames with different exposures look alike.
type Picture struct {
	width, height int
	pixels        []float64
	sums, squares []float64 // of all pixels above and to the left; see area
}

// New makes a picture that can be compared. It ignores the orientation.
func New(source image.Image) *Picture {
	bounds := source.Bounds()
	scale := longSide / float64(max(bounds.Dx(), bounds.Dy(), 1))
	p := &Picture{
		width:  max(int(math.Round(float64(bounds.Dx())*scale)), 1),
		height: max(int(math.Round(float64(bounds.Dy())*scale)), 1),
	}
	p.pixels = shrink(source, p.width, p.height)
	for i, light := range p.pixels {
		p.pixels[i] = math.Log1p(light) // a longer exposure then adds the same to every pixel
	}
	for i, slow := range p.blurred() {
		p.pixels[i] -= slow
	}
	p.normalize()
	p.sums = p.table(func(value float64) float64 { return value })
	p.squares = p.table(func(value float64) float64 { return value * value })
	return p
}

// shrink returns the brightness of each small pixel, which is the mean of the area it covers.
func shrink(source image.Image, width, height int) []float64 {
	bounds, light := source.Bounds(), brightness(source)
	columns, rows := covered(bounds.Dx(), width), covered(bounds.Dy(), height)
	pixels := make([]float64, width*height)
	for y, row := range rows {
		for x, column := range columns {
			sum, total := 0.0, 0.0
			for _, r := range row {
				for _, c := range column {
					sum += light(bounds.Min.X+c.index, bounds.Min.Y+r.index) * r.share * c.share
					total += r.share * c.share
				}
			}
			if total > 0 {
				pixels[y*width+x] = sum / total
			}
		}
	}
	return pixels
}

// part is a pixel of the source and how much of it counts, from 0 to 1.
type part struct {
	index int
	share float64
}

// covered returns the source pixels that lie under each small one, along one side.
func covered(source, target int) [][]part {
	parts := make([][]part, target)
	size := float64(source) / float64(target)
	for i := range parts {
		from, to := float64(i)*size, float64(i+1)*size
		for index := int(from); index < source && float64(index) < to; index++ {
			share := min(to, float64(index+1)) - max(from, float64(index))
			if share > 0 {
				parts[i] = append(parts[i], part{index, share})
			}
		}
	}
	return parts
}

// brightness returns a function for the light at a point, from 0 to 255.
func brightness(source image.Image) func(x, y int) float64 {
	if photo, ok := source.(*image.YCbCr); ok {
		return func(x, y int) float64 { return float64(photo.Y[photo.YOffset(x, y)]) }
	}
	return func(x, y int) float64 {
		gray, _ := color.GrayModel.Convert(source.At(x, y)).(color.Gray)
		return float64(gray.Y)
	}
}

// blurred returns the picture without its details.
func (p *Picture) blurred() []float64 {
	const reach = 4 * blur
	weights, total := make([]float64, 2*reach+1), 0.0
	for i := range weights {
		distance := float64(i-reach) / blur
		weights[i] = math.Exp(-distance * distance / 2)
		total += weights[i]
	}
	across, result := make([]float64, len(p.pixels)), make([]float64, len(p.pixels))
	for i := range p.pixels {
		x, y := i%p.width, i/p.width
		for j, weight := range weights {
			across[i] += p.pixels[y*p.width+mirrored(x+j-reach, p.width)] * weight / total
		}
	}
	for i := range across {
		x, y := i%p.width, i/p.width
		for j, weight := range weights {
			result[i] += across[mirrored(y+j-reach, p.height)*p.width+x] * weight / total
		}
	}
	return result
}

// mirrored returns the pixel to use for one beyond the edge.
func mirrored(i, size int) int {
	if size == 1 {
		return 0
	}
	period := 2 * (size - 1)
	i = ((i % period) + period) % period
	return min(i, period-i)
}

// normalize gives every picture the same contrast, so that one bright lamp does not count more than
// the rest. A plain picture becomes empty.
func (p *Picture) normalize() {
	const plain = 1e-6
	mean, square := 0.0, 0.0
	for _, value := range p.pixels {
		mean += value / float64(len(p.pixels))
	}
	for _, value := range p.pixels {
		square += (value - mean) * (value - mean) / float64(len(p.pixels))
	}
	deviation := math.Sqrt(square)
	for i, value := range p.pixels {
		if deviation < plain {
			p.pixels[i] = 0
			continue
		}
		p.pixels[i] = min(max(value/deviation, -limit), limit)
	}
}

// table adds up the values of all pixels above and to the left of each point.
func (p *Picture) table(of func(float64) float64) []float64 {
	stride := p.width + 1
	table := make([]float64, stride*(p.height+1))
	for y := range p.height {
		row := 0.0
		for x := range p.width {
			row += of(p.pixels[y*p.width+x])
			table[(y+1)*stride+x+1] = table[y*stride+x+1] + row
		}
	}
	return table
}

// area returns the sum of the values within a part of the picture.
func (p *Picture) area(table []float64, part image.Rectangle) float64 {
	stride := p.width + 1
	return table[part.Max.Y*stride+part.Max.X] - table[part.Min.Y*stride+part.Max.X] -
		table[part.Max.Y*stride+part.Min.X] + table[part.Min.Y*stride+part.Min.X]
}
