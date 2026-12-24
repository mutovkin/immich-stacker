package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

func encoded(t *testing.T, picture image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// withBars puts a wide picture between two black bars, as cameras do in thumbnails of a fixed shape.
func withBars(picture image.Image, bar int) image.Image {
	size := picture.Bounds().Size()
	framed := image.NewGray(image.Rect(0, 0, size.X, size.Y+2*bar))
	for y := range size.Y {
		for x := range size.X {
			framed.Set(x, y+bar, picture.At(picture.Bounds().Min.X+x, picture.Bounds().Min.Y+y))
		}
	}
	return framed
}

func TestReadFindsTheSameMovementAsBefore(t *testing.T) {
	view := scene(1, 600, 400)
	a, errA := Read(encoded(t, window(view, 200, 140, 1)), 4.0/3)
	b, errB := Read(encoded(t, window(view, 240, 140, 0.6)), 4.0/3)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if got := Compare(a, b); math.Abs(got.Right-0.25) > 0.02 || math.Abs(got.Down) > 0.02 || got.Match < 5 {
		t.Errorf("got %+v", got)
	}
}

func TestReadCutsOffBars(t *testing.T) {
	view := scene(1, 600, 400)
	crop := func(x int) image.Image { return view.SubImage(image.Rect(x, 100, x+160, 100+106)) }
	a, errA := Read(encoded(t, withBars(crop(200), 7)), 1.5)
	b, errB := Read(encoded(t, withBars(crop(248), 7)), 1.5)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if a.height*3 > a.width*2 {
		t.Errorf("size = %d x %d, so the bars are still there", a.width, a.height)
	}
	if got := Compare(a, b); math.Abs(got.Right-0.3) > 0.02 || got.Match < 5 {
		t.Errorf("got %+v", got)
	}
}

func TestReadRefusesWhatIsNoPicture(t *testing.T) {
	whole := encoded(t, scene(1, 160, 120))
	huge := bytes.Clone(whole)
	start := bytes.Index(huge, []byte{0xFF, 0xC0}) + 5 // height and width in the header of the frame
	copy(huge[start:], []byte{0xFF, 0xFF, 0xFF, 0xFF})
	tiny := image.NewGray(image.Rect(0, 0, 4, 4))
	tiny.SetGray(0, 0, color.Gray{Y: 200})
	for name, data := range map[string][]byte{
		"empty": nil, "text": []byte("no picture"), "cut off": whole[:len(whole)/2], "huge": huge,
		"tiny": encoded(t, tiny),
	} {
		if got, err := Read(data, 0); err == nil {
			t.Errorf("%s: got a picture of %d x %d", name, got.width, got.height)
		}
	}
}

func TestReaderForTheApp(t *testing.T) {
	var reader ports.Pictures = Reader{}
	view := scene(1, 600, 400)
	a, errA := reader.Read(encoded(t, window(view, 200, 140, 1)), 0)
	b, errB := reader.Read(encoded(t, window(view, 240, 140, 1)), 0)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if got := a.ShiftTo(b); math.Abs(got.Right-0.25) > 0.02 || got.Match < 5 {
		t.Errorf("got %+v", got)
	}
	if picture, err := reader.Read(nil, 0); err == nil || picture != nil {
		t.Errorf("no picture gives %v, %v", picture, err)
	}
}
