package picture

import (
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"testing"
)

// scene is a wide view with details of several sizes. Equal seeds give equal scenes.
func scene(seed uint64, width, height int) *image.Gray {
	random := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // the same scene in every run
	values := make([]float64, width*height)
	for _, size := range []int{4, 9, 23} {
		columns, rows := width/size+2, height/size+2
		grid := make([]float64, columns*rows)
		for i := range grid {
			grid[i] = random.Float64()
		}
		for y := range height {
			for x := range width {
				column, row := float64(x)/float64(size), float64(y)/float64(size)
				left, top := int(column), int(row)
				right, down := column-float64(left), row-float64(top)
				upper := grid[top*columns+left]*(1-right) + grid[top*columns+left+1]*right
				lower := grid[(top+1)*columns+left]*(1-right) + grid[(top+1)*columns+left+1]*right
				values[y*width+x] += upper*(1-down) + lower*down
			}
		}
	}
	view := image.NewGray(image.Rect(0, 0, width, height))
	for i, value := range values {
		view.Pix[i] = uint8(40 + value*50) //nolint:gosec // at most 190
	}
	return view
}

// window is what a camera sees of a scene. The exposure multiplies the light.
func window(view *image.Gray, x, y int, exposure float64) image.Image {
	const width, height = 160, 120
	seen := image.NewGray(image.Rect(0, 0, width, height))
	for row := range height {
		for column := range width {
			light := float64(view.GrayAt(x+column, y+row).Y) * exposure
			seen.SetGray(column, row, color.Gray{Y: uint8(min(light, 255))})
		}
	}
	return seen
}

func TestCompareFindsTheMovement(t *testing.T) {
	view := scene(1, 600, 400)
	for name, test := range map[string]struct {
		x, y     int
		exposure float64
	}{
		"none":                  {0, 0, 1},
		"right":                 {40, 0, 1},
		"left":                  {-56, 0, 1},
		"down":                  {0, 30, 1},
		"up and right":          {24, -12, 1},
		"most of the picture":   {112, 0, 1},
		"one stop darker":       {40, 0, 0.5},
		"two stops darker":      {40, 0, 0.25},
		"brighter, some washed": {-40, 0, 1.6},
	} {
		t.Run(name, func(t *testing.T) {
			got := Compare(New(window(view, 200, 140, 1)), New(window(view, 200+test.x, 140+test.y, test.exposure)))
			right, down := float64(test.x)/160, float64(test.y)/120
			if math.Abs(got.Right-right) > 0.02 || math.Abs(got.Down-down) > 0.02 {
				t.Errorf("got %+v, want right %.3f and down %.3f", got, right, down)
			}
			if got.Match < 5 {
				t.Errorf("match %.1f is too weak", got.Match)
			}
		})
	}
}

func TestCompareIsUnsureWithoutACommonScene(t *testing.T) {
	strongest := 0.0
	for seed := range uint64(40) {
		a := New(window(scene(100+seed, 200, 150), 0, 0, 1))
		b := New(window(scene(200+seed, 200, 150), 0, 0, 1))
		strongest = max(strongest, Compare(a, b).Match)
	}
	if strongest >= 5 {
		t.Errorf("different scenes match with %.1f", strongest)
	}
}

func TestCompareIsUnsureWithoutDetails(t *testing.T) {
	plain := func(level uint8) *Picture {
		sky := image.NewGray(image.Rect(0, 0, 160, 120))
		for i := range sky.Pix {
			sky.Pix[i] = level
		}
		return New(sky)
	}
	got := Compare(plain(120), plain(140))
	if got.Match != 0 || got.Right != 0 || got.Down != 0 {
		t.Errorf("got %+v for two plain pictures", got)
	}
	if got := Compare(plain(120), New(window(scene(1, 200, 150), 0, 0, 1))); got.Match >= 5 {
		t.Errorf("a plain picture matches a scene with %.1f", got.Match)
	}
}

func TestCompareNeedsTheSameShape(t *testing.T) {
	view := scene(1, 300, 300)
	upright := New(view.SubImage(image.Rect(0, 0, 120, 160)))
	if got := Compare(upright, New(window(view, 0, 0, 1))); got.Match != 0 {
		t.Errorf("got %+v for pictures of different shapes", got)
	}
}

func TestCompareWorksBothWays(t *testing.T) {
	view := scene(3, 400, 200)
	a, b := New(window(view, 20, 20, 1)), New(window(view, 70, 20, 1))
	there, back := Compare(a, b), Compare(b, a)
	if math.Abs(there.Right+back.Right) > 1e-9 || math.Abs(there.Match-back.Match) > 1e-6 {
		t.Errorf("there %+v, back %+v", there, back)
	}
}

func BenchmarkCompare(b *testing.B) {
	view := scene(1, 400, 200)
	first, second := New(window(view, 20, 20, 1)), New(window(view, 60, 20, 1))
	for b.Loop() {
		Compare(first, second)
	}
}
