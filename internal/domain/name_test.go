package domain

import (
	"strings"
	"testing"
	"time"
)

func TestDefaultNames(t *testing.T) {
	t.Parallel()
	counted := func(date, clock, prefix string, counter uint64) Shot {
		return Shot{Date: date, Time: clock, Prefix: prefix, Counter: counter, Counted: true}
	}
	for name, want := range map[string]struct {
		shot Shot
		rest string
	}{
		"20210906-155821-P1220530.rw2":                       {counted("20210906", "155821", "P", 1220530), ".rw2"},
		"20210906-120000-P1000001-DxO_DeepPRIME XD2s_XD.dng": {counted("20210906", "120000", "P", 1000001), "-DxO_DeepPRIME XD2s_XD.dng"},
		"20210906-120000-IMG_1234.cr2":                       {counted("20210906", "120000", "IMG_", 1234), ".cr2"},
		"20210906-120000-0042.jpg":                           {counted("20210906", "120000", "", 42), ".jpg"},
		"19991011-122330.jpg":                                {Shot{Date: "19991011", Time: "122330"}, ".jpg"},
		"20100123-153505000.CR2":                             {Shot{Date: "20100123", Time: "153505000"}, ".CR2"},
		"20100123-153505000-CR2_DxO_DeepPRIME.dng":           {Shot{Date: "20100123", Time: "153505000"}, "-CR2_DxO_DeepPRIME.dng"},
		"20100123-153505_2.CR2":                              {Shot{Date: "20100123", Time: "153505", Copy: "2"}, ".CR2"},
		"20100123-153505_2-CR2_DxO_DeepPRIME.dng":            {Shot{Date: "20100123", Time: "153505", Copy: "2"}, "-CR2_DxO_DeepPRIME.dng"},
		"20100123-153505 (2).CR2":                            {Shot{Date: "20100123", Time: "153505", Copy: "2"}, ".CR2"},
		"20100123-153505_DxO_DeepPRIME_2.jpg":                {Shot{Date: "20100123", Time: "153505"}, "_DxO_DeepPRIME_2.jpg"},
	} {
		if shot, rest, ok := (Names{}).Parse(name); shot != want.shot || rest != want.rest || !ok {
			t.Errorf("Parse(%q) = %+v, %q, %v, want %+v, %q", name, shot, rest, ok, want.shot, want.rest)
		}
	}
	for _, name := range []string{
		"DSCF1799.jpg", "20210906.jpg", "20210906-1200.jpg", "x20210906-120000.jpg", "20210906-120000", "",
		// The number may tell different pictures apart.
		"20210906-120000-P12.rw2", "20210906-120000-IMG_12.jpg", "20210906-120000-P99999999999999999999999.rw2",
		"20210906-12000012-130000-P1000001.jpg", "20210906-1200001234567890.jpg", "20210906-120000x.jpg",
	} {
		if shot, _, ok := (Names{}).Parse(name); ok {
			t.Errorf("Parse(%q) = %+v, want no match", name, shot)
		}
	}
}

func TestConfiguredNames(t *testing.T) {
	t.Parallel()
	names, err := NewNames([]string{
		`(?P<date>\d{4}-\d\d-\d\d) (?P<time>\d\d\.\d\d\.\d\d)`,
		`(?P<prefix>DSCF)(?P<counter>\d{4})`,
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]Shot{
		"2021-09-06 12.00.00-HDR.jpg": {Date: "20210906", Time: "120000"},
		"DSCF1799-Edit.jpg":           {Prefix: "DSCF", Counter: 1799, Counted: true},
	} {
		if shot, _, ok := names.Parse(name); shot != want || !ok {
			t.Errorf("Parse(%q) = %+v, %v, want %+v", name, shot, ok, want)
		}
	}
	for _, name := range []string{"20210906-155821-P1220530.rw2", "copy of DSCF1799.jpg"} {
		if shot, _, ok := names.Parse(name); ok {
			t.Errorf("Parse(%q) = %+v, want no match", name, shot)
		}
	}
	for pattern, want := range map[string]string{
		`(?P<counter>\d+`:    "missing closing",
		`(?P<number>\d+)`:    `unknown part "number"`,
		`(?P<date>\d{8})`:    "must mark",
		`\d{8}-\d{6}`:        "must mark",
		`(?P<prefix>IMG_)\d`: "must mark",
	} {
		if _, err := NewNames([]string{pattern}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("NewNames(%q): error = %v, want %q", pattern, err, want)
		}
	}
}

func TestShotClockAndText(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]struct {
		clock time.Time
		text  string
	}{
		"20100123-153505.jpg":      {time.Date(2010, 1, 23, 15, 35, 5, 0, time.UTC), "20100123-153505"},
		"20100123-15350525_2.jpg":  {time.Date(2010, 1, 23, 15, 35, 5, 250e6, time.UTC), "20100123-15350525-2"},
		"20100123-153505-P100.jpg": {time.Date(2010, 1, 23, 15, 35, 5, 0, time.UTC), "20100123-153505-P100"},
		"20101323-153505.jpg":      {time.Time{}, "20101323-153505"},
	} {
		shot, _, _ := (Names{}).Parse(name)
		if got := shot.clock(); !got.Equal(want.clock) || shot.String() != want.text {
			t.Errorf("%s: clock = %v, text = %q, want %v, %q", name, got, shot, want.clock, want.text)
		}
	}
}

func TestNamesWithoutCounter(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		files     []string
		groups    []int
		unmatched int
	}{
		"versions": {[]string{
			"20100123-153505000.CR2", "20100123-153505000.JPG", "20100123-153505000-CR2_DxO_DeepPRIME.dng",
		}, []int{3}, 0},
		"pictures of the same second": {[]string{
			"20100123-153505.CR2", "20100123-153505_2.CR2", "20100123-153505_2-CR2_DxO_DeepPRIME.dng",
		}, []int{2}, 0},
		"moments apart":               {[]string{"20100123-153505000.CR2", "20100123-153505200.CR2"}, nil, 0},
		"next to a name with counter": {[]string{"20100123-153505.CR2", "20100123-153505-0001.CR2"}, nil, 0},
		"several RAW files": {[]string{
			"20100123-153505.CR2", "20100123-153505.ORF", "20100123-153505.JPG", "20100123-153506.CR2",
		}, nil, 3},
	} {
		var photos []photo
		for i, file := range test.files {
			photos = append(photos, photo{name: file, sec: float64(i) / 10})
		}
		got := BuildGroups(assets(photos...), byTime)
		wantSizes(t, got.Groups, test.groups...)
		if len(got.Unmatched) != test.unmatched {
			t.Errorf("%s: %d unmatched, want %d", name, len(got.Unmatched), test.unmatched)
		}
	}
	camera := BuildGroups(assets(photo{name: "20100123-153505.CR2"}, photo{name: "20100123-153505.JPG"}), byTime)
	wantCover(t, camera.Groups, "20100123-153505.JPG")
	if kind := camera.Groups[0][1].Kind; kind != KindCameraJPEG {
		t.Errorf("kind = %v, want %v", kind, KindCameraJPEG)
	}
}

// Names without a counter that hold a number of their own, which may be the only difference
// between two pictures of one second.
func TestNumbersAfterTheTime(t *testing.T) {
	t.Parallel()
	const start = "20210906-120000"
	for _, rest := range []string{
		"-P12.jpg", "-P12-DxO.dng", "_IMG_1234.cr2", "_IMG_1234-DxO.dng", "-IMG-1234.jpg", "-IMG-1234-Edit.tif",
		"-G9_1000.jpg", "_DJI_0051-Pano.dng", " DSC01234.arw", "-CR2_1234.jpg", "-v2.jpg", "_IMG_1234 copy.jpg", "_IMG_1234(1).jpg",
	} {
		if shot, _, ok := (Names{}).Parse(start + rest); ok {
			t.Errorf("%s: shot = %v, want none", rest, shot)
		}
	}
	for _, rest := range []string{
		".cr2", "-CR2_DxO_DeepPRIME.dng", "_RW2-DxO.dng", "-cr2.dng", "-Pano.dng", "-HDR-2.jpg", "-Edit-3.tif", "-denoise-gigapixel-2_00x.jpg",
		"_2.cr2", "_2-CR2_DxO.dng", "-DxO_DeepPRIME XD2s-HDR.dng", "-CR2_DxO_DeepPRIME-Pano-556-ProPhotoRGB.jpg",
	} {
		if shot, _, ok := (Names{}).Parse(start + rest); !ok || shot.Counted {
			t.Errorf("%s: shot = %v, %t, want one without a counter", rest, shot, ok)
		}
	}
}

func TestSeveralOriginalsWithOneName(t *testing.T) {
	t.Parallel()
	names, err := NewNames([]string{`(?P<prefix>DSCF)(?P<counter>\d{4})`})
	if err != nil {
		t.Fatal(err)
	}
	file := func(path string) *Asset {
		return NewAsset(Source{ID: path, Path: testRoot + "/2021/A/" + path}, testRoot, names)
	}
	for _, tt := range []struct {
		name  string
		files []*Asset
		want  int
	}{
		{"counter used twice", []*Asset{file("day1/DSCF0001.raf"), file("day9/DSCF0001.raf")}, 2},
		{"counter used once", []*Asset{file("day1/DSCF0001.raf"), file("day1/DSCF0001.jpg")}, 0},
		{"two camera DNG files", assets(photo{name: "20210906-120000.dng", sub: "a"}, photo{name: "20210906-120000.DNG", sub: "b"}), 2},
		{"two PureRAW files", assets(
			photo{name: "20210906-120000.dng", sub: "a", tags: `{"IFD0:Software": "DxO PureRAW 5"}`},
			photo{name: "20210906-120000.DNG", sub: "b", tags: `{"IFD0:Software": "DxO PureRAW 5"}`},
		), 2},
		{"RAW file and its DNG", assets(photo{name: "20210906-120000.cr2"}, photo{name: "20210906-120000.dng"}), 0},
	} {
		got := BuildGroups(tt.files, byTime)
		if len(got.Unmatched) != tt.want || len(got.Groups) != 1-tt.want/2 {
			t.Errorf("%s: %d unmatched, %d groups", tt.name, len(got.Unmatched), len(got.Groups))
		}
	}
}
