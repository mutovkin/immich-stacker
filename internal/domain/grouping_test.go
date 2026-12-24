package domain

import (
	"fmt"
	"slices"
	"testing"
)

// byTime are the rules without a database.
var byTime = Rules{Gap: 2}

func TestVersionsAcrossSubfolders(t *testing.T) {
	t.Parallel()
	got := BuildGroups(assets(
		photo{name: "20210906-120000-P1000001.rw2"},
		photo{name: "20210906-120000-P1000001-DxO_DeepPRIME XD2s_XD.dng", sub: "DxO"},
		photo{name: "20210906-120000-P1000001-DxO_DeepPRIME XD2s_XD_final.jxl", sub: "DxO"},
		photo{name: "20210906-120000-P1000001-DxO_DeepPRIME XD2s_XD.jpg", sub: "DxO", modified: "2026-01-01T00:00:00Z"},
	), byTime)
	wantSizes(t, got.Groups, 4)
	wantCover(t, got.Groups, "20210906-120000-P1000001-DxO_DeepPRIME XD2s_XD_final.jxl")
	if len(got.Unmatched) != 0 || len(got.CrossAlbum) != 0 {
		t.Errorf("unmatched = %v, cross album = %v", got.Unmatched, got.CrossAlbum)
	}
}

func TestSingleFilesAndOtherNames(t *testing.T) {
	t.Parallel()
	got := BuildGroups(assets(
		photo{name: "20210906-120000-P1000001.rw2"},
		photo{name: "19991011-122330.jpg"},
		photo{name: "DSCF1799.jpg"},
	), byTime)
	wantSizes(t, got.Groups)
	if len(got.Unmatched) != 1 {
		t.Errorf("unmatched = %d, want 1", len(got.Unmatched))
	}
}

func TestSameShotInTwoAlbums(t *testing.T) {
	t.Parallel()
	got := BuildGroups(assets(
		photo{name: "20210906-120000-P1000001.rw2", album: "2021/B"},
		photo{name: "20210906-120000-P1000001.rw2", album: "2021/A"},
	), byTime)
	wantSizes(t, got.Groups)
	if len(got.CrossAlbum) != 1 || !slices.Equal(got.CrossAlbum[0].Albums, []string{"2021/A", "2021/B"}) {
		t.Errorf("cross album = %v", got.CrossAlbum)
	}
}

func TestSequences(t *testing.T) {
	t.Parallel()
	burst := frames(1000030, 0.1, "1/60", "1/60", "1/60", "1/60")
	tests := []struct {
		name   string
		photos []photo
		want   []int
	}{
		{"repeated bracket", frames(1000020, 0.3, "1/100", "1/50", "1/200", "1/100", "1/50", "1/200"), []int{3, 3}},
		{
			"repeated bracket with drifting base exposure",
			frames(1000040, 0.3, "1/100", "1/50", "1/200", "1/25", "1/400", "1/80", "1/40", "1/160", "1/20", "1/320"),
			[]int{5, 5},
		},
		{"burst with small drift", frames(1000060, 0.1, "1/100", "1/100", "1/125", "1/100", "1/125", "1/100"), []int{6}},
		{
			"pause and counter gap end a burst",
			append(
				slices.Clone(burst),
				photo{name: "20210906-120010-P1000034.rw2", sec: 10},
				photo{name: "20210906-120010-P1000036.rw2", sec: 10.1},
			),
			[]int{4},
		},
		{
			"file-name times disagree with EXIF",
			[]photo{
				{name: "20210906-120000-P1000001.rw2"},
				{name: "20210906-130000-P1000002.rw2", sec: 0.2},
			},
			nil,
		},
		{
			"long exposures extend the gap",
			[]photo{
				{name: "20210906-120000-P1000001.rw2", shutter: "8"},
				{name: "20210906-120009-P1000002.rw2", sec: 9, shutter: "8"},
			},
			[]int{2},
		},
		{
			"unknown file type does not represent the shot",
			[]photo{
				{name: "20210906-120000-P1000010.rw2"},
				{name: "20210906-120000-P1000011.rw2", sec: 0.2},
				{name: "20210906-120000-P1000011.webp", sec: 0.2, noModel: true},
			},
			[]int{3},
		},
		{
			// The middle RAW has no exposure data. Its DNG shows that it starts a new bracket.
			"exposure comes from another file of the shot",
			append(
				frames(1000110, 0.2, "1/100", "1/50", "unknown", "1/50"),
				photo{name: "20210906-120000-P1000112-DxO.dng", sec: 0.4, shutter: "1/100"},
			),
			[]int{2, 3},
		},
		{
			"cameras and prefixes are separate",
			[]photo{
				{name: "20210906-120000-IMG_1234.cr2", model: "EOS A"},
				{name: "20210906-120000-IMG_1235.cr2", sec: 0.5, model: "EOS B"},
				{name: "20210906-120000-P1001236.rw2", sec: 0.6},
				{name: "20210906-120000-DSC1237.arw", sec: 0.7},
			},
			nil,
		},
		{
			"albums are separate",
			[]photo{
				{name: "20210906-120000-P1000001.rw2", album: "2021/A"},
				{name: "20210906-120000-P1000002.rw2", album: "2021/B", sec: 0.2},
			},
			nil,
		},
		{
			"frames going back in time are not joined",
			[]photo{
				{name: "20210906-120000-P1000001.rw2", sec: 0.5},
				{name: "20210906-120000-P1000002.rw2", sec: 0.2},
			},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantSizes(t, BuildGroups(assets(tt.photos...), byTime).Groups, tt.want...)
		})
	}
}

func TestFilesWithoutCaptureDateAreNotChained(t *testing.T) {
	t.Parallel()
	// Scans from five different days, written to disk one second apart.
	var scans []photo
	for d := 1; d <= 5; d++ {
		scans = append(scans, photo{
			name: fmt.Sprintf("2005010%d-1%d0000-IMG_100%d.jpg", d, d, d), noCapture: true, fileSec: float64(d),
		})
	}
	wantSizes(t, BuildGroups(assets(scans...), byTime).Groups)

	// The same names and dates a moment apart still need an EXIF date.
	wantSizes(t, BuildGroups(assets(
		photo{name: "20050101-120000-IMG_1001.jpg", noCapture: true},
		photo{name: "20050101-120000-IMG_1002.jpg", noCapture: true, fileSec: 0.1},
	), byTime).Groups)
}

func TestGroupOrderIsStable(t *testing.T) {
	t.Parallel()
	var photos []photo
	for i := range 20 {
		name := fmt.Sprintf("20210906-12%02d00-P%07d", i, 1000000+i*10)
		photos = append(photos, photo{name: name + ".jxl"}, photo{name: name + ".rw2"})
	}
	got := BuildGroups(assets(photos...), byTime).Groups
	for i, g := range got {
		if want := photos[2*i].name; g[0].Name != want {
			t.Fatalf("group %d starts with %q, want %q", i, g[0].Name, want)
		}
	}
}
