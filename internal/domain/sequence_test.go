package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// byTags are the default rules with a database.
var byTags = Rules{Gap: 2, CameraTags: true, QuickShotPause: 500 * time.Millisecond}

// panasonic returns the tags of a frame. Position 0 is a single shot.
func panasonic(burst, bracket, position int) string {
	return fmt.Sprintf(`{"Panasonic:BurstMode": %d, "Panasonic:BracketSettings": %d, "Panasonic:SequenceNumber": %d}`,
		burst, bracket, position)
}

// canon returns the tags of a bracketed frame with a file number from the camera, taken milliseconds after
// 12:00:00.
func canon(number int, offset float64, millis int) string {
	return fmt.Sprintf(`{"Composite:FileNumber": %d, "Canon:BracketMode": 1, "Canon:AEBBracketValue": %g,
		"Canon:ContinuousDrive": 0, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:%02d", "ExifIFD:SubSecTimeOriginal": "%03d"}`,
		number, offset, millis/1000, millis%1000)
}

// single returns the tags of a single shot, taken milliseconds after 12:00:00.
func single(millis int) string {
	return fmt.Sprintf(`{"Panasonic:BurstMode": 0, "Panasonic:SequenceNumber": 0,
		"ExifIFD:DateTimeOriginal": "2021:09:06 12:00:%02d", "ExifIFD:SubSecTimeOriginal": "%03d"}`,
		millis/1000, millis%1000)
}

// tagged gives the photos these tags, in order.
func tagged(photos []photo, tags ...string) []photo {
	for i := range photos {
		photos[i].tags = tags[i]
	}
	return photos
}

func TestSequencesFromCameraTags(t *testing.T) {
	t.Parallel()
	const bracket = 3 // five frames
	five := []string{
		panasonic(2, bracket, 1), panasonic(2, bracket, 2), panasonic(2, bracket, 3),
		panasonic(2, bracket, 4), panasonic(2, bracket, 5),
	}

	tests := []struct {
		name   string
		photos []photo
		want   []int
	}{
		{"any exposure order", tagged(frames(1000001, 0.1, "1/25", "1/200", "1/100", "1/50", "1/400"), five...), []int{5}},
		{
			"two brackets in a row",
			tagged(frames(1000001, 0.1, "1/100", "1/50", "1/200", "1/25", "1/400", "1/100", "1/50", "1/200", "1/25", "1/400"),
				append(five[:5:5], five...)...),
			[]int{5, 5},
		},
		{
			"position wins over the pause",
			tagged(frames(1000001, 13, "1/100", "1/50", "1/200"), five...),
			[]int{3},
		},
		{
			"dark frames after long exposures",
			tagged(frames(1000001, 125, "60", "30"), five...),
			[]int{2},
		},
		{
			"a missing frame",
			tagged([]photo{
				{name: "20210906-120000-P1000001.rw2"},
				{name: "20210906-120000-P1000003.rw2", sec: 0.2},
				{name: "20210906-120000-P1000004.rw2", sec: 0.3},
			}, five[0], five[2], five[3]),
			[]int{3},
		},
		{
			"a missing frame and a long pause",
			tagged([]photo{
				{name: "20210906-120000-P1000001.rw2"},
				{name: "20210906-120013-P1000003.rw2", sec: 13},
			}, five[0], five[2]),
			nil,
		},
		{
			"the end of one bracket and the start of another",
			tagged(frames(1000001, 0.1, "1/100", "1/50", "1/200", "1/100"), five[3], five[4], five[0], five[1]),
			[]int{2, 2},
		},
		{
			"rising positions of another kind of series",
			tagged(frames(1000001, 0.1, "1/100", "1/100"), panasonic(2, bracket, 1), panasonic(1, 0, 2)),
			nil,
		},
		{
			"rising positions from two days",
			tagged([]photo{
				{name: "20210906-120000-P1000001.rw2"},
				{name: "20210907-120000-P1000002.rw2", sec: 86400},
			}, five...),
			nil,
		},
		{
			"single shots beside a bracket",
			tagged(frames(1000001, 0.1, "1/100", "1/100", "1/50", "1/100"), single(0), five[0], five[1], single(300)),
			[]int{2},
		},
		{
			"single shot beside a file whose tags say nothing",
			tagged(frames(1000001, 0.1, "1/100", "1/100", "1/100"), single(0), `{}`, single(200)),
			nil,
		},
		{"burst", tagged(frames(1000001, 0.1, "1/100", "1/100", "1/100"), panasonic(1, 0, 1), panasonic(1, 0, 2), panasonic(1, 0, 3)), []int{3}},
		{
			"position of a single shot has no meaning",
			tagged(frames(1000001, 0.9, "1/100", "1/100"), panasonic(0, 0, 41), panasonic(0, 0, 42)),
			nil,
		},
		{
			"two cameras of one model",
			tagged(frames(1000001, 0.1, "1/100", "1/100"),
				`{"Panasonic:InternalSerialNumber": "A", "Panasonic:BurstMode": 1, "Panasonic:SequenceNumber": 1}`,
				`{"Panasonic:InternalSerialNumber": "B", "Panasonic:BurstMode": 1, "Panasonic:SequenceNumber": 2}`),
			nil,
		},
		{
			"Canon bracket",
			tagged(frames(1000001, 0.3, "1/100", "1/400", "1/25", "1/100", "1/400"),
				canon(1, 0, 0), canon(2, -2, 300), canon(3, 2, 600), canon(4, 0, 900), canon(5, -2, 1200)),
			[]int{2, 3},
		},
		{
			"Canon bracket with a pause",
			tagged([]photo{
				{name: "20210906-120000-IMG_0001.cr2"},
				{name: "20210906-120004-IMG_0002.cr2", sec: 4},
			}, canon(1, 0, 0), canon(2, -2, 4000)),
			nil,
		},
		{
			"file number of the camera instead of one in the name",
			tagged([]photo{
				{name: "20210906-120000000.cr2"},
				{name: "20210906-120000170.cr2", sec: 0.17},
				{name: "20210906-120000570.cr2", sec: 0.57},
				{name: "20210906-120000900.cr2", sec: 0.9},
			}, canon(1006749, -2.3, 0), canon(1006750, 0, 170), canon(1006751, 2.3, 570), canon(1006753, -2.3, 900)),
			[]int{3},
		},
		{
			"other makers are grouped by time",
			tagged(frames(1000001, 0.3, "1/100", "1/50", "1/200", "1/100"), `{}`, `{}`, `{}`, `{}`),
			[]int{3},
		},
		{
			"a file that could not be read",
			tagged(frames(1000001, 0.3, "1/100", "1/50", "1/200"), `{}`, ``, `{}`),
			nil,
		},
		{
			"tags from another file of the shot",
			append(
				tagged(frames(1000001, 0.1, "1/100", "1/50"), "", five[1]),
				photo{name: "20210906-120000-P1000001-DxO.dng", tags: five[0]},
				photo{name: "20210906-120000-P1000001.jxl", tags: `{}`},
			),
			[]int{4},
		},
		{"milliseconds apart", tagged(frames(1000001, 0.2, "1/100", "1/100"), single(0), single(200)), []int{2}},
		{"one second apart", tagged(frames(1000001, 1, "1/100", "1/100"), single(0), single(1010)), nil},
		{"pause of exactly the limit", tagged(frames(1000001, 1, "1/2", "1/2"), single(0), single(1000)), []int{2}},
		{"pause just over the limit", tagged(frames(1000001, 1, "1/2", "1/2"), single(0), single(1001)), nil},
		{"nominal exposure a little too long", tagged(frames(1000001, 1, "13", "1/100"), single(0), single(12700)), []int{2}},
		{"overlap of exactly the limit", tagged(frames(1000001, 1, "2", "1/100"), single(0), single(1500)), []int{2}},
		{"starts long before the exposure before it ends", tagged(frames(1000001, 17, "20", "0.6"), single(0), single(16550)), nil},
		{"high resolution mode writes two files of one moment", tagged(frames(1000001, 0, "1", "1"), single(174), single(174)), []int{2}},
		{"camera whose clock stands still", tagged(frames(1000001, 0, "1/800", "1/800"), single(0), single(0)), nil},
		{"clock without fractions", tagged(frames(1000001, 0, "1/100", "1/100"),
			`{"Canon:ContinuousDrive": 0, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:00"}`,
			`{"Canon:ContinuousDrive": 0, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:00"}`), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantSizes(t, BuildGroups(assets(tt.photos...), byTags).Groups, tt.want...)
		})
	}
	t.Run("clock of one frame is hours off", func(t *testing.T) {
		t.Parallel()
		list := assets(tagged(frames(1000001, 0.1, "1/100", "1/50", "1/200"), five...)...)
		list[2].Taken = list[2].Taken.Add(8 * time.Hour)
		wantSizes(t, BuildGroups(list, byTags).Groups, 3)
	})
	t.Run("quick shots turned off", func(t *testing.T) {
		t.Parallel()
		rules := byTags
		rules.QuickShotPause = 0
		photos := append(tagged(frames(1000001, 0, "1/100", "1/100"), single(0), single(10)),
			tagged(frames(1000011, 0.1, "1/100", "1/100"), five...)...)
		wantSizes(t, BuildGroups(assets(photos...), rules).Groups, 2)
	})
}

// If nothing says how the camera took the frames, different exposures show a bracket. Equal ones are single
// shots, which have to be milliseconds apart.
func TestFramesWithoutADrive(t *testing.T) {
	t.Parallel()
	exact := func(millis int) string {
		return fmt.Sprintf(`{"ExifIFD:DateTimeOriginal": "2021:09:06 12:00:%02d", "ExifIFD:SubSecTimeOriginal": "%03d"}`, millis/1000, millis%1000)
	}
	for _, tt := range []struct {
		name   string
		photos []photo
		want   []int
	}{
		{"bracket", tagged(frames(1000001, 1, "1/100", "1/50", "1/200", "1/25", "1/400"), "{}", "{}", "{}", "{}", "{}"), []int{5}},
		{"bracket and then a single shot", tagged(frames(1000001, 1, "1/100", "1/50", "1/200", "1/200"), "{}", "{}", "{}", "{}"), []int{3}},
		{"two seconds apart", tagged(frames(1000001, 2, "1/30", "1/30", "1/30"), "{}", "{}", "{}"), nil},
		{"one second apart", tagged(frames(1000001, 1, "1/30", "1/30"), "{}", "{}"), nil},
		{"almost the same exposure", tagged(frames(1000001, 1, "1/100", "1/125"), "{}", "{}"), nil},
		{"unknown exposure", tagged(frames(1000001, 1, "?", "?"), "{}", "{}"), nil},
		{"one exposure is unknown", tagged(frames(1000001, 1, "1/100", "?"), "{}", "{}"), nil},
		{"the same second", tagged(frames(1000001, 0, "1/30", "1/30"), "{}", "{}"), []int{2}},
		{"600 milliseconds apart", tagged(frames(1000001, 0.6, "1/100", "1/100"), exact(0), exact(610)), nil},
		{"400 milliseconds apart", tagged(frames(1000001, 0.4, "1/100", "1/100"), exact(0), exact(410)), []int{2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantSizes(t, BuildGroups(assets(tt.photos...), byTags).Groups, tt.want...)
		})
	}
	t.Run("quick shots turned off", func(t *testing.T) {
		t.Parallel()
		rules := byTags
		rules.QuickShotPause = 0
		photos := append(tagged(frames(1000001, 0, "1/30", "1/30"), "{}", "{}"), tagged(frames(1000011, 1, "1/100", "1/50", "1/200"), "{}", "{}", "{}")...)
		wantSizes(t, BuildGroups(assets(photos...), rules).Groups, 3)
	})
	t.Run("without a database", func(t *testing.T) {
		t.Parallel()
		wantSizes(t, BuildGroups(assets(frames(1000001, 1, "1/30", "1/30")...), byTime).Groups, 2)
	})
}

func TestStepsBetweenNumbers(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ from, to, want uint64 }{
		{1000001, 1000002, 1},
		{999, 1000, 1},
		{5, 5, 0},
		{1197343, 1207344, 1}, // the camera has started folder 120
		{1197343, 1207346, 3},
		{1219999, 1220001, 1}, // and here also the numbers of the files start again
		{1219998, 1220001, 2},
		{1207344, 1207345, 1},
		{1197343, 1217344, 20001}, // a folder is missing
		{1197343, 1207343, 9999},  // a whole round of numbers
		{197343, 207344, 10001},   // too short to hold a folder
		{20210906000001, 20210906000002, 1},
	} {
		if got := steps(tt.from, tt.to); got != tt.want {
			t.Errorf("steps(%d, %d) = %d, want %d", tt.from, tt.to, got, tt.want)
		}
	}
	// A bracket during which the camera started a new folder.
	wantSizes(t, BuildGroups(assets(
		photo{name: "20210906-120000-P1197342.rw2", tags: panasonic(2, 1, 1)},
		photo{name: "20210906-120000-P1197343.rw2", tags: panasonic(2, 1, 2)},
		photo{name: "20210906-120000-P1207344.rw2", tags: panasonic(2, 1, 3)},
	), byTags).Groups, 3)
}

// rebel returns the tags of a frame from an older Canon camera. It marks the frame without an offset
// only with AutoExposureBracketing. Its time has no fraction.
func rebel(second int, bracketing, offset float64) string {
	return fmt.Sprintf(`{"Canon:BracketMode": 0, "Canon:AutoExposureBracketing": %g, "Canon:AEBBracketValue": %g,
		"Canon:ContinuousDrive": 0, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:%02d"}`, bracketing, offset, second)
}

func TestBracketsWithoutANumber(t *testing.T) {
	t.Parallel()
	const on, off = -1, 0
	for _, tt := range []struct {
		name   string
		photos []photo
		want   []int
	}{
		{"two brackets in a row", []photo{
			{name: "20210906-120000.cr2", tags: rebel(0, on, 0)},
			{name: "20210906-120000_1.cr2", tags: rebel(0, on, -1)},
			{name: "20210906-120000_2.cr2", tags: rebel(0, on, 1)},
			{name: "20210906-120001.cr2", sec: 1, tags: rebel(1, on, 0)},
			{name: "20210906-120002.cr2", sec: 2, tags: rebel(2, on, -1)},
			{name: "20210906-120002_1.cr2", sec: 2, tags: rebel(2, on, 1)},
		}, []int{3, 3}},
		{"more than ten pictures in a second", []photo{
			{name: "20210906-120000_9.cr2", tags: rebel(0, on, 0)},
			{name: "20210906-120000_10.cr2", tags: rebel(0, on, -1)},
			{name: "20210906-120000_11.cr2", tags: rebel(0, on, 1)},
			{name: "20210906-120000_12.cr2", tags: rebel(0, on, 0)},
		}, []int{3}},
		{"single shots", []photo{
			{name: "20210906-120000.cr2", tags: rebel(0, off, 0)},
			{name: "20210906-120000_1.cr2", tags: rebel(0, off, 0)},
		}, nil},
		{"a pause", []photo{
			{name: "20210906-120000.cr2", tags: rebel(0, on, 0)},
			{name: "20210906-120009.cr2", sec: 9, tags: rebel(9, on, -1)},
		}, nil},
		{"only one of them has a number", []photo{
			{name: "20210906-120000.cr2", tags: canon(0, 0, 0)},
			{name: "20210906-120001.cr2", sec: 1, tags: canon(1, -1, 1000)},
		}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantSizes(t, BuildGroups(assets(tt.photos...), byTags).Groups, tt.want...)
		})
	}
	// With counters in the names.
	wantSizes(t, BuildGroups(assets(tagged(frames(1000001, 1, "1/100", "1/200", "1/50"),
		rebel(0, on, 0), rebel(1, on, -1), rebel(2, on, 1))...), byTags).Groups, 3)
}

func TestFirstFrameOfABracketIsMissing(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		offsets []float64
		want    []int // in order of time
	}{
		{"zero first", []float64{-2, 2, 0, -2, 2}, []int{2, 3}},
		{"last frame missing", []float64{0, 2, -2, 0, 2}, []int{3, 2}},
		{"five frames", []float64{-1, 1, -2, 2, 0, -1, 1, -2, 2}, []int{4, 5}},
		{"rising", []float64{-2, 0, 2, -2, 0, 2}, []int{3, 3}},
		{"zero last after one side", []float64{2, 0}, []int{2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var list []photo
			for i, offset := range tt.offsets {
				list = append(list, photo{
					name: fmt.Sprintf("20210906-12000%d-IMG_%04d.cr2", i/4, i+1), sec: float64(i) * 0.25, tags: canon(i+1, offset, i*250),
				})
			}
			var got []int
			for _, group := range BuildGroups(assets(list...), byTags).Groups {
				got = append(got, len(group))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("group sizes = %v, want %v", got, tt.want)
			}
		})
	}
}

// A shot whose RAW file was not read must not be grouped by time, although its export was read.
func TestUnreadRawFile(t *testing.T) {
	t.Parallel()
	const first, second = "20210906-120000-P1000001", "20210906-120001-P1000002"
	shots := func(rawTags, exportTags string) []photo {
		return []photo{
			{name: first + ".rw2", tags: rawTags},
			{name: first + ".jxl", tags: exportTags},
			{name: second + ".rw2", sec: 1, shutter: "1/250", tags: rawTags},
			{name: second + ".jxl", sec: 1, shutter: "1/250", tags: exportTags},
		}
	}
	wantSizes(t, BuildGroups(assets(shots("", `{}`)...), byTags).Groups, 2, 2)
	wantSizes(t, BuildGroups(assets(shots(`{}`, `{}`)...), byTags).Groups, 4)
	// The converted file still knows the drive mode.
	wantSizes(t, BuildGroups(assets(
		photo{name: first + ".rw2"}, photo{name: first + "-DxO.dng", tags: panasonic(2, 1, 1)},
		photo{name: second + ".rw2", sec: 1, shutter: "1/250"}, photo{name: second + "-DxO.dng", sec: 1, shutter: "1/250", tags: panasonic(2, 1, 2)},
	), byTags).Groups, 4)
	// So does one with DxO in its name, if the RAW file was deleted.
	for _, conversion := range []string{"-DxO.dng", "-HDR.dng"} {
		wantSizes(t, BuildGroups(assets(
			photo{name: first + conversion}, photo{name: first + "-a.jxl", tags: `{}`},
			photo{name: second + conversion, sec: 1, shutter: "1/250"}, photo{name: second + "-a.jxl", sec: 1, shutter: "1/250", tags: `{}`},
		), byTags).Groups, 2, 2)
	}
	wantSizes(t, BuildGroups(assets(
		photo{name: first + ".dng"}, photo{name: first + "-a.jpg", tags: `{}`},
		photo{name: second + ".dng", sec: 1, shutter: "1/250"}, photo{name: second + "-a.jpg", sec: 1, shutter: "1/250", tags: `{}`},
	), byTags).Groups, 2, 2)
}

// Files of one shot can have different times. Which one counts must not depend on their order.
func TestOrderOfFilesDoesNotMatter(t *testing.T) {
	t.Parallel()
	list := assets(
		photo{name: "20210906-120000-P1000001-a.jpg", tags: canon(1, 0, 0)},
		photo{name: "20210906-120000-P1000001-b.tif", sec: 40, tags: canon(1, 1, 0)},
		photo{name: "20210906-120001-P1000002.jpg", sec: 1, tags: canon(2, 1, 0)},
	)
	for _, rules := range []Rules{byTime, byTags} {
		first := len(BuildGroups(list, rules).Groups[0])
		slices.Reverse(list)
		if second := len(BuildGroups(list, rules).Groups[0]); first != second {
			t.Errorf("first group has %d or %d files", first, second)
		}
	}
	copies := assets(photo{name: "20210906-120000-P1000001.jxl", sub: "a"}, photo{name: "20210906-120000-P1000001.jxl", sub: "b"})
	first := BuildGroups(copies, byTime).Groups[0].Cover(CoverRules{})
	slices.Reverse(copies)
	if second := BuildGroups(copies, byTime).Groups[0].Cover(CoverRules{}); first != second {
		t.Errorf("cover is %s or %s", first.Path, second.Path)
	}
}

// After 10,000 pictures the camera uses a number again.
func TestSameNumberOnAnotherDay(t *testing.T) {
	t.Parallel()
	photos := []photo{{name: "20210905-120000.cr2", sec: -86400, tags: strings.Replace(canon(100, 0, 0), "2021:09:06", "2021:09:05", 1)}}
	for i := range 3 {
		photos = append(photos, photo{name: fmt.Sprintf("20210906-12000%d.cr2", i), sec: float64(i), tags: canon(100+i, []float64{0, -1, 1}[i], 1000*i)})
	}
	wantSizes(t, BuildGroups(assets(photos...), byTags).Groups, 3)
}

// A version with a number in its name counts as a shot of its own. It must not take the place of the
// RAW file in the bracket.
func TestVersionBesideAFrame(t *testing.T) {
	t.Parallel()
	for frame := range 3 {
		var photos []photo
		for i := range 3 {
			photos = append(photos, photo{name: fmt.Sprintf("20210906-12000%d.cr2", i), sec: float64(i), tags: canon(100+i, []float64{0, -1, 1}[i], 0)})
		}
		version := photos[frame]
		version.name = strings.TrimSuffix(version.name, ".cr2") + "-Lake7.tif"
		version.sec++ // Immich can have another time than the tags
		version.tags = strings.Replace(version.tags, ":00:00", ":00:01", 1)
		got := BuildGroups(assets(append(photos, version)...), byTags).Groups
		if len(got) != 1 || len(got[0]) != 3 || slices.ContainsFunc(got[0], func(a *Asset) bool { return a.Kind != KindRaw }) {
			t.Errorf("version of frame %d: groups = %v, want the three RAW files", frame, got)
		}
	}
}

func TestSequenceNeedsANumber(t *testing.T) {
	t.Parallel()
	wantSizes(t, BuildGroups(assets(
		photo{name: "20210906-120000000.cr2", tags: single(0)},
		photo{name: "20210906-120000100.cr2", tags: canonSingle(1, 100)},
		photo{name: "20210906-120000200.cr2", tags: canonSingle(2, 200)},
	), byTags).Groups, 2)
}

// canonSingle returns the tags of a single shot with a file number from the camera.
func canonSingle(number, millis int) string {
	return fmt.Sprintf(`{"Composite:FileNumber": %d, "Canon:ContinuousDrive": 0,
		"ExifIFD:DateTimeOriginal": "2021:09:06 12:00:00", "ExifIFD:SubSecTimeOriginal": "%03d"}`, number, millis)
}

func TestUntagged(t *testing.T) {
	t.Parallel()
	list := assets(photo{name: "20210906-120000-P1000001.rw2"}, photo{name: "20210906-120000-P1000002.rw2", tags: `{}`})
	if got := BuildGroups(list, byTags).Untagged; len(got) != 1 || got[0] != list[0] {
		t.Errorf("untagged = %v, want the first file", got)
	}
	if got := BuildGroups(list, byTime).Untagged; len(got) != 0 {
		t.Errorf("untagged without a database = %v", got)
	}
}

func TestCaptureFromUnusualTags(t *testing.T) {
	t.Parallel()
	for name, tags := range map[string]string{
		"text":           `{"Panasonic:BurstMode": "?", "Panasonic:SequenceNumber": "x"}`,
		"lists":          `{"Panasonic:BurstMode": [1], "Composite:FileNumber": {"a": 1}}`,
		"bad date":       `{"ExifIFD:DateTimeOriginal": "0000:00:00 00:00:00", "ExifIFD:SubSecTimeOriginal": 5}`,
		"not a panorama": `{"XMP-aux:IsMergedPanorama": "x", "XMP-xmpMM:OriginalDocumentID": ["a"]}`,
	} {
		data := photo{name: "x", tags: tags}.asset().Capture
		if *data != (Capture{}) {
			t.Errorf("%s: capture = %+v, want none", name, *data)
		}
	}
	noon := time.Date(2021, 9, 6, 12, 0, 0, 0, time.UTC)
	for _, fraction := range []string{`"  "`, `-5`, `null`} {
		tags := `{"ExifIFD:DateTimeOriginal": "2021:09:06 12:00:00", "ExifIFD:SubSecTimeOriginal": ` + fraction + `}`
		if got := (photo{name: "x", tags: tags}).asset().Capture; *got != (Capture{Taken: noon}) {
			t.Errorf("fraction %s: capture = %+v, want a time without a fraction", fraction, *got)
		}
	}
}
