package immichtest

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"maps"
	"math/rand/v2"
	"time"
)

// TaggedPhoto is a photo with the tags that a scan stores for it.
type TaggedPhoto struct {
	Photo

	Tags    map[string]any // nil for a file that is not in the photo folder
	Sidecar map[string]any // nil if there is no sidecar
	Preview []byte         // small JPEG to put into the file, nil if there is none
}

// taggedBuilder collects photos. Every case gets the next minute and a new range of counters.
type taggedBuilder struct {
	photos []TaggedPhoto
	cases  int
	start  time.Time
}

func (b *taggedBuilder) next() {
	b.cases++
	b.start = time.Date(2021, 9, 6, 9, b.cases, 0, 0, time.UTC)
}

// stem returns the usual file name of a frame of the current case.
func (b *taggedBuilder) stem(frame int, after time.Duration) string {
	return fmt.Sprintf("%s-P%07d", b.start.Add(after).Format("20060102-150405"), 2000000+100*b.cases+frame)
}

// add adds a photo that was taken some time after the start of the case.
func (b *taggedBuilder) add(name, exposure string, after time.Duration, tags map[string]any) *TaggedPhoto {
	taken := b.start.Add(after)
	all := map[string]any{
		"ExifIFD:DateTimeOriginal":   taken.Format("2006:01:02 15:04:05"),
		"ExifIFD:SubSecTimeOriginal": taken.Format(".000")[1:],
	}
	maps.Copy(all, tags)
	b.photos = append(b.photos, TaggedPhoto{
		Photo: Photo{Name: name, Folder: "2021/2021-09-07 - Tags", Taken: taken, Exposure: exposure, Model: "DC-G9"},
		Tags:  all,
	})
	return &b.photos[len(b.photos)-1]
}

func panasonic(mode, position int) map[string]any {
	return map[string]any{"Panasonic:BurstMode": mode, "Panasonic:SequenceNumber": position, "Panasonic:BracketSettings": 3}
}

func canon(offset float64, fileNumber int) map[string]any {
	tags := map[string]any{"Canon:ContinuousDrive": 5, "Canon:BracketMode": 1, "Canon:AEBBracketValue": offset}
	if fileNumber > 0 {
		tags["Composite:FileNumber"] = fileNumber
	}
	return tags
}

func software(name string) map[string]any { return map[string]any{"IFD0:Software": name} }

// Tagged returns an invented album with a case for every rule that needs tags. The comments say what
// becomes of each case.
func Tagged() ([]TaggedPhoto, []Stack) {
	const second = time.Second
	var b taggedBuilder

	// A bracket whose frames are too far apart for the rules without tags: one stack.
	b.next()
	for i, exposure := range []string{"8", "4", "15", "2", "30"} {
		b.add(b.stem(i, time.Duration(i)*20*second)+".rw2", exposure, time.Duration(i)*20*second, panasonic(2, i+1))
	}
	// Two brackets in a row, with the clock of one frame an hour off: two stacks.
	b.next()
	for i, exposure := range []string{"1/100", "1/200", "1/50", "1/100", "1/200", "1/50"} {
		after := time.Duration(i) * second / 5
		frame := b.add(b.stem(i, after)+".rw2", exposure, after, panasonic(2, i%3+1))
		if i == 1 {
			frame.Tags["ExifIFD:DateTimeOriginal"] = frame.Taken.Add(time.Hour).Format("2006:01:02 15:04:05")
		}
	}
	// A focus bracket with equal exposures: one stack.
	b.next()
	for i := range 4 {
		after := time.Duration(i) * 5 * second
		b.add(b.stem(i, after)+".rw2", "1/60", after, panasonic(3, i+1))
	}
	// Canon brackets in different orders, with file numbers in the tags and names without a counter:
	// two stacks. A third one has no numbers at all: one stack.
	b.next()
	for i, offset := range []float64{-2, 0, 2, 0, 2, -2} {
		after := time.Duration(i) * second / 2
		b.add(fmt.Sprintf("%s_%d.cr2", b.start.Add(after).Format("20060102-150405"), i), "1/60", after, canon(offset, 1000601+i))
	}
	b.next()
	for i, offset := range []float64{0, -1, 1} {
		after := time.Duration(i) * second
		b.add(b.start.Add(after).Format("20060102-150405")+".cr2", "1/60", after, canon(offset, 0))
	}
	// Single shots one second apart, each with an export: two stacks. The library has them in one,
	// from a run without tags.
	b.next()
	old := Stack{ID: "too-large"}
	for i := range 2 {
		after := time.Duration(i) * second
		for _, suffix := range []string{".rw2", "-a.jxl"} {
			photo := b.add(b.stem(i, after)+suffix, "1/60", after, panasonic(0, 0))
			old.Assets = append(old.Assets, photo.Folder+"/"+photo.Name)
		}
	}
	old.Cover = old.Assets[0]
	// Single shots 100 milliseconds apart: one stack.
	b.next()
	for i := range 2 {
		after := time.Duration(i) * second / 10
		b.add(b.stem(i, after)+".rw2", "1/60", after, panasonic(0, 0))
	}
	// Files of two versions of PureRAW, without its name in theirs: the newer version is the cover.
	b.next()
	b.add(b.stem(0, 0)+".rw2", "1/60", 0, panasonic(0, 0))
	b.add(b.stem(0, 0)+"-new.dng", "1/60", 0, software("DxO PureRAW 6"))
	b.add(b.stem(0, 0)+"-old.dng", "1/60", 0, software("DxO PureRAW 3")).Modified = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	// A bracket with stars in a sidecar and a rejected frame: the frame with the most stars is the cover.
	b.next()
	for i, exposure := range []string{"1/100", "1/200", "1/50"} {
		frame := b.add(b.stem(i, 0)+".rw2", exposure, time.Duration(i)*second/5, panasonic(2, i+1))
		frame.Sidecar = map[string]any{"XMP-xmp:Rating": []int{3, -1, 4}[i]}
	}
	// A rejected export: the converted file is the cover.
	b.next()
	b.add(b.stem(0, 0)+".rw2", "1/60", 0, panasonic(0, 0))
	b.add(b.stem(0, 0)+"-DxO.dng", "1/60", 0, software("DxO PureRAW 5"))
	b.add(b.stem(0, 0)+"-a.jpg", "1/60", 0, map[string]any{"XMP-xmpDM:Pick": -1})
	// A panorama of three brackets. It has the time of the last frame, the name of the last bracket and
	// the document of the first frame: one stack with all frames.
	b.next()
	for i := range 9 {
		after := time.Duration(i/3)*4*second + time.Duration(i%3)*second/5
		frame := b.add(b.stem(i, after)+".rw2", []string{"1/100", "1/200", "1/50"}[i%3], after, panasonic(2, i%3+1))
		if i == 0 {
			frame.Sidecar = map[string]any{"XMP-xmpMM:OriginalDocumentID": "FIRST"}
		}
	}
	last := 8*second + 2*second/5
	b.add(b.stem(6, last)+"-HDR-Pano.dng", "1/100", last, map[string]any{
		"XMP-aux:IsMergedPanorama": true, "XMP-aux:IsMergedHDR": true, "XMP-xmpMM:OriginalDocumentID": "FIRST",
	})
	// A frame that is not in the photo folder joins no bracket: a stack of two.
	b.next()
	for i := range 3 {
		b.add(b.stem(i, 0)+".rw2", "1/60", time.Duration(i)*second/5, panasonic(2, i+1))
	}
	b.photos[len(b.photos)-1].Tags = nil
	// Different pictures of one second, each with its converted file: two stacks.
	b.next()
	for i := range 2 {
		name := fmt.Sprintf("%s_IMG_%d", b.start.Format("20060102-150405"), 1234+i)
		b.add(name+".cr2", "1/60", 0, map[string]any{})
		b.add(name+"-DxO.dng", "1/60", 0, software("DxO PureRAW 5"))
	}
	// A panorama of five brackets that was never merged, with the camera held upright. Its view moves by a
	// quarter of the picture each time: one stack if panoramas are searched, otherwise five.
	b.next()
	for i := range 15 {
		after := time.Duration(i/3)*4*second + time.Duration(i%3)*second/5
		frame := b.add(b.stem(i, after)+".rw2", []string{"1/100", "1/200", "1/50"}[i%3], after, panasonic(2, i%3+1))
		frame.Tags["IFD0:Orientation"] = 8
		frame.Preview = view(i / 3 * 30)
	}
	// Four single shots of the same view from the same place: no stack.
	b.next()
	for i := range 4 {
		after := time.Duration(i) * 4 * second
		b.add(b.stem(i, after)+".rw2", "1/60", after, panasonic(0, 0)).Preview = view(0)
	}
	return b.photos, []Stack{old}
}

// view returns a JPEG of an invented scene, from the given height down.
func view(top int) []byte {
	const width, height = 160, 120
	random := rand.New(rand.NewPCG(1, 1)) //nolint:gosec // the same scene in every run
	scene := image.NewGray(image.Rect(0, 0, width, 4*height))
	for range 400 {
		x, y := random.IntN(width), random.IntN(4*height)
		patch := image.Rect(x, y, x+4+random.IntN(20), y+4+random.IntN(20))
		draw.Draw(scene, patch, image.NewUniform(color.Gray{Y: uint8(random.UintN(256))}), image.Point{}, draw.Src) //nolint:gosec // below 256
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, scene.SubImage(image.Rect(0, top, width, top+height)), nil); err != nil {
		panic(err) // a buffer takes everything
	}
	return out.Bytes()
}
