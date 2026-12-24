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
		"20100123-153505_2.CR2":                              {Shot{Date: "20100123", Time: "153505", Copy: "_2"}, ".CR2"},
		"20100123-153505_2-CR2_DxO_DeepPRIME.dng":            {Shot{Date: "20100123", Time: "153505", Copy: "_2"}, "-CR2_DxO_DeepPRIME.dng"},
		"20100123-153505 (2).CR2":                            {Shot{Date: "20100123", Time: "153505", Copy: " (2)"}, ".CR2"},
		"20100123-153505_DxO_DeepPRIME_2.jpg":                {Shot{Date: "20100123", Time: "153505"}, "_DxO_DeepPRIME_2.jpg"},
	} {
		if shot, rest, ok := (Names{}).Parse(name); shot != want.shot || rest != want.rest || !ok {
			t.Errorf("Parse(%q) = %+v, %q, %v, want %+v, %q", name, shot, rest, ok, want.shot, want.rest)
		}
	}
	for _, name := range []string{
		"DSCF1799.jpg", "20210906.jpg", "20210906-1200.jpg", "x20210906-120000.jpg", "20210906-120000", "",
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

// The number after the time may be the only difference between two pictures of one second.
func TestPicturesOfOneSecond(t *testing.T) {
	t.Parallel()
	const start = "20210906-120000"
	for _, pair := range [][2]string{
		{"-P12.jpg", "-P13.jpg"},
		{"-P12-DxO.dng", "-P13-DxO.dng"},
		{"_IMG_1234.jpg", "_IMG_1235.jpg"},
		{"_IMG_1234-DxO.dng", "_IMG_1235-DxO.dng"},
		{"-IMG-1234.jpg", "-IMG-1235.jpg"},
		{"-G9_1000.jpg", "-G9_1001.jpg"},
		{"__DSC1234.jpg", "__DSC1235.jpg"},
		{"_IMG_E1234.jpg", "_IMG_E1235.jpg"},
		{"-Smith-Wedding-1234.jpg", "-Smith-Wedding-1235.jpg"},
		{"_New_York_0123.jpg", "_New_York_0124.jpg"},
		{" - 1234.jpg", " - 1235.jpg"},
		{"-Größe1234.jpg", "-Größe1235.jpg"},
		{".IMG_1234.jpg", ".IMG_1235.jpg"},
		{"-CR2_1234.jpg", "-CR2_1235.jpg"},
		{"-100_1234.jpg", "-100_1235.jpg"},
		{"-100-1234.cr2", "-100-1235.cr2"},
		{"-20210906_120000_07.jpg", "-20210906_120000_08.jpg"},
		{"-20210906_120000(0).jpg", "-20210906_120000(1).jpg"},
		{"-20210906_120000.jpg", "-20210906_120000(1).jpg"},
		{"-IMG_20210906_120000_00_004.jpg", "-IMG_20210906_120000_00_005.jpg"},
		{"-20210906-120000-IMG_1097.jpg", "-20210906-120000-IMG_1098.jpg"},
		{"-20210906120000123.jpg", "-20210906120000124.jpg"},
		{"-99999999999999999999991.jpg", "-99999999999999999999992.jpg"},
		{"-Photo_1234.jpg", ".jpg"},
		{"-WhatsApp Image 2021-09-06 at 12.00.00.jpeg", "-WhatsApp Image 2021-09-06 at 12.00.00 (1).jpeg"},
		{"-WhatsApp Image 2021-09-06 at 12.00.00 (1).jpeg", "-WhatsApp Image 2021-09-06 at 12.00.00 (2).jpeg"},
		{"-Paris_2021_0012.jpg", "-Paris_2021_0013.jpg"},
		{"-Wedding_2021-0012.cr2", "-Wedding_2021-0013.cr2"},
		{"-Trip_2021_12.jpg", "-Trip_2021_13.jpg"},
		{"-IMG_210906_120000_01.jpg", "-IMG_210906_120000_02.jpg"},
		{"-IMG_100_1234.jpg", "-IMG_100_1235.jpg"},
		{"-IMG_2021_0012.jpg", "-IMG_2021_0013.jpg"},
		{"-100CANON_IMG_1234.jpg", "-100CANON_IMG_1235.jpg"},
		{"-Smith-Wedding-12.jpg", "-Smith-Wedding-13.jpg"},
		{"_New_York_12.jpg", "_New_York_13.jpg"},
		{"_DSC-12.jpg", "_DSC-13.jpg"},
		{"-20210906_120000_Burst01.jpg", "-20210906_120000_Burst02.jpg"},
		{"-IMG_20210906_120000_BURST1.jpg", "-IMG_20210906_120000_BURST2.jpg"},
		{"-IMAG0049_BURST002.jpg", "-IMAG0049_BURST003.jpg"},
		{"-IMAG0049_BURST2.jpg", "-IMAG0049_BURST3.jpg"},
		{"-2.jpg", " (2).jpg"},
		{"-HDR-12-7.jpg", "-HDR-12-8.jpg"},
		{"-NYC_2021_12.cr2", "-NYC_2021_13.cr2"},
		{"-Paris_1234_12.cr2", "-Paris_1234_13.cr2"},
		{"-IMG_210906_12.jpg", "-IMG_210906_13.jpg"},
		{"-IMG_100_12.jpg", "-IMG_100_13.jpg"},
		{"_V1234.jpg", "_V1235.jpg"},
		{"_V12.jpg", "_V13.jpg"},
		{"_HDR_0012.jpg", "_HDR_0013.jpg"},
		{" Pano 0012.jpg", " Pano 0013.jpg"},
		{"-Wedding-Edit-0012.jpg", "-Wedding-Edit-0013.jpg"},
		{"-P1000001-BURST002.jpg", "-P1000001-BURST003.jpg"},
	} {
		first, _, ok1 := (Names{}).Parse(start + pair[0])
		second, _, ok2 := (Names{}).Parse(start + pair[1])
		if !ok1 || !ok2 || first == second {
			t.Errorf("%q: shots = %v, %t and %v, %t; want two", pair, first, ok1, second, ok2)
		}
	}
	for _, versions := range [][]string{
		{
			".cr2", ".jpg", "-CR2_DxO_DeepPRIME.dng", "_RW2-DxO.dng", "-cr2.dng", "-Pano.dng", "-HDR-2.jpg", "-Edit-3.tif",
			"-DxO_DeepPRIME XD2s-HDR.dng", "-CR2_DxO_DeepPRIME-Pano-556-ProPhotoRGB.jpg", "-clear_luminar4.jpeg",
		},
		{"_2.cr2", "_2-CR2_DxO.dng", "_2-HDR.jpg"},
		{"_IMG_1234.cr2", "_IMG_1234-DxO.dng", "_IMG_1234-Edit-2.tif", "_IMG_1234 copy.jpg"},
		{"-20210906_120000.heic", "-20210906_120000-denoise-clear_luminar4.jpeg"},
		{"-P1000001.rw2", "-P1000001-1234.jpg", "-P1000001_20210906.jpg", "-P1000001-2.jpg"},
		{
			"-IMG_1234.cr2", "-IMG_1234-2.jpg", "-IMG_1234 (2).jpg", "-IMG_1234-Pano-556-ProPhotoRGB.jpg",
			"-IMG_1234-0041-Optimal.tiff", "-IMG_1234_aurora2019_051321_topaz_final.jxl",
		},
		{"-DSC01160.arw", "-DSC01160-359.jpg"},
		{
			".rw2", "-rw2_DeepPRIME_XD_3.dng", "-HDR2.jpg", "-Edit2.tif", "-v2.jpg", "-DeepPRIME3.dng", "_Pano_556.jpg",
			"-Edit-2048px.jpg", "-HDR-Pano-3.dng", "-denoise-gigapixel-2_00x.jpg", "-copy 2.jpg", "-Edit-8bit.tif", "-CR2_DxO_DeepPRIME_XD3-1.dng", "-Enhanced-NR-2.dng", "-crop-2.jpg", "-DxO_PL8-2.jpg", "_Perfectly_Clear_3.jpg",
		},
	} {
		first, _, _ := (Names{}).Parse(start + versions[0])
		for _, rest := range versions {
			if shot, _, ok := (Names{}).Parse(start + rest); !ok || shot != first {
				t.Errorf("%s: shot = %q, %t, want %q as for %s", rest, shot.Copy, ok, first.Copy, versions[0])
			}
		}
	}
	// Dates and folder numbers count no pictures, so they must not form sequences.
	for _, rest := range []string{"-20210906_120000.jpg", "-IMG_20210906_120000.jpg", "-100_1234.jpg", "-Paris_2021_0012.jpg"} {
		if shot, _, _ := (Names{}).Parse(start + rest); shot.Counted {
			t.Errorf("%s: counter %d", rest, shot.Counter)
		}
	}
}

// An own pattern decides alone what belongs to a shot.
func TestOwnPatternIsNotOverruled(t *testing.T) {
	t.Parallel()
	names, err := NewNames([]string{`(?P<date>\d{8})_(?P<time>\d{6})`})
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := names.Parse("20210906_120000.cr2")
	for _, name := range []string{"20210906_120000-Edit2.jpg", "20210906_120000_1234.jpg"} {
		if shot, _, ok := names.Parse(name); !ok || shot != first {
			t.Errorf("%s: shot = %v, %t, want %v", name, shot, ok, first)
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
