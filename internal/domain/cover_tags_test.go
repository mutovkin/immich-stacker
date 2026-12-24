package domain

import (
	"fmt"
	"testing"
)

func software(name string) string { return fmt.Sprintf(`{"IFD0:Software": %q}`, name) }

func rated(stars int) string { return fmt.Sprintf(`{"XMP-xmp:Rating": %d}`, stars) }

func TestKindFromTags(t *testing.T) {
	t.Parallel()
	const shot = "20210906-120000-P1000001"
	for _, tt := range []struct {
		name, tags string
		want       Kind
	}{
		{shot + "-rw2_DeepPRIME_XD_3.dng", software("DxO PureRAW 5"), KindDxO},
		{shot + "-rw2_DeepPRIME_XD_3.dng", software("DxO PureRAW"), KindDxO},
		{shot + ".dng", software("DxO PhotoLab 8"), KindDxO},
		{shot + ".dng", software("Ver.1.4"), KindDNG},
		{shot + ".dng", `{"XMP-aux:IsMergedHDR": true}`, KindMerged},
		{shot + ".dng", `{"XMP-aux:IsMergedPanorama": true}`, KindMerged},
		{shot + "-DxO_DeepPRIME-HDR.dng", `{"XMP-aux:IsMergedHDR": true, "IFD0:Software": "Adobe Photoshop Lightroom"}`, KindMerged},
		{shot + "-DxO-HDR.dng", `{"XMP-aux:IsMergedHDR": true, "IFD0:Software": "DxO PureRAW 3"}`, KindMerged},
		{shot + "-DxO_DeepPRIME.dng", `{}`, KindDxO}, // the name counts without such tags
		{shot + "-HDR.dng", software("Adobe Photoshop Lightroom"), KindMerged},
		{shot + "-HDR.jxl", `{"XMP-aux:IsMergedHDR": true}`, KindExport},
		{shot + "-final.jpg", software("DxO PureRAW 5"), KindFinal},
		{shot + ".rw2", `{"XMP-aux:IsMergedHDR": true}`, KindRaw},
	} {
		if got := (photo{name: tt.name, tags: tt.tags}).asset().Kind; got != tt.want {
			t.Errorf("%s with %s: kind = %v, want %v", tt.name, tt.tags, got, tt.want)
		}
	}
	asset := photo{name: shot + "-DxO.dng"}.asset()
	if asset.SetCapture(nil); asset.Kind != KindDxO || asset.Capture != nil {
		t.Errorf("without tags: kind = %v", asset.Kind)
	}
}

func TestPureRAWVersion(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{
		"DxO PureRAW": 1, "DxO PureRAW 3": 3, "DxO PureRAW 12": 12, "DxO PureRAW 5.2": 5, "dxo pureraw 6": 6,
		"DxO PhotoLab 8": 0, "Adobe": 0, "": 0, "DxO PureRAW 99999999999999999999": 1,
	} {
		if got := (photo{name: "x", tags: software(name)}).asset().Capture.PureRAW; got != want {
			t.Errorf("%q: version = %d, want %d", name, got, want)
		}
	}
}

func TestRatingFromTags(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		photo, sidecar string
		rating         int
		rejected       bool
	}{
		{`{}`, ``, 0, false},
		{rated(4), ``, 4, false},
		{`{"XMP-xmp:Rating": "3"}`, ``, 3, false},
		{rated(0), rated(5), 5, false}, // cameras write a rating of 0
		{rated(5), rated(2), 2, false}, // the sidecar is newer
		{rated(5), `{}`, 5, false},
		{rated(-1), ``, 0, true},
		{rated(-1), rated(3), 3, false},
		{rated(4), `{"XMP-xmpDM:Pick": -1}`, 4, true},
		{`{"XMP-xmpDM:Pick": -1}`, `{"XMP-xmpDM:Pick": 0}`, 0, false},
		{`{"XMP-xmpDM:Pick": 1}`, ``, 0, false},
		{rated(99), `{"XMP-xmpDM:Pick": "x"}`, 5, false},
	} {
		got := photo{name: "x", tags: tt.photo, sidecar: tt.sidecar}.asset().Capture
		if got.Rating != tt.rating || got.Rejected != tt.rejected {
			t.Errorf("photo %s, sidecar %s: rating = %d, rejected = %t; want %d, %t",
				tt.photo, tt.sidecar, got.Rating, got.Rejected, tt.rating, tt.rejected)
		}
	}
}

func TestCoverFromTags(t *testing.T) {
	t.Parallel()
	const shot, other = "20210906-120000-P1000001", "20210906-120000-P1000002"
	standard := CoverRules{Rating: true, SkipRejected: true}
	with := func(change func(*CoverRules)) CoverRules {
		rules := standard
		change(&rules)
		return rules
	}
	// Five frames of a bracket: 0 +1 -1 +2 -2.
	bracket := func(tags map[int]string, more ...photo) []photo {
		list := frames(1000001, 0.1, "1/100", "1/50", "1/200", "1/25", "1/400")
		for i := range list {
			list[i].tags = fmt.Sprintf(`{"Panasonic:BurstMode": 2, "Panasonic:SequenceNumber": %d}`, i+1)
			list[i].sidecar = tags[i]
		}
		return append(list, more...)
	}
	const rejected = `{"XMP-xmpDM:Pick": -1}`
	versions := []photo{
		{name: shot + ".rw2", tags: `{}`},
		{name: shot + "-a.dng", tags: software("DxO PureRAW 3"), modified: "2026-05-01T00:00:00Z"},
		{name: shot + "-b.dng", tags: software("DxO PureRAW 6"), modified: "2026-01-01T00:00:00Z"},
		{name: shot + "-c.dng", tags: software("DxO PureRAW 6"), modified: "2025-01-01T00:00:00Z"},
	}
	exports := []photo{
		{name: shot + ".jxl", tags: `{}`, modified: "2025-01-01T00:00:00Z"},
		{name: shot + ".tiff", tags: `{}`, modified: "2026-01-01T00:00:00Z"},
		{name: shot + ".jpeg", tags: `{}`, modified: "2025-06-01T00:00:00Z"},
	}

	for _, tt := range []struct {
		name   string
		rules  CoverRules
		photos []photo
		want   string
	}{
		{"newer PureRAW version", standard, versions, shot + "-b.dng"},
		{"export before a PureRAW file", standard, append(versions[:4:4], photo{name: shot + "-old.jpg", tags: `{}`}), shot + "-old.jpg"},
		{"rated frame", standard, bracket(map[int]string{1: rated(4), 3: rated(3)}), other + ".rw2"},
		{"ratings turned off", with(func(r *CoverRules) { r.Rating = false }), bracket(map[int]string{1: rated(4)}), shot + ".rw2"},
		{"equal ratings", standard, bracket(map[int]string{3: rated(4), 1: rated(4)}), other + ".rw2"},
		{
			"final export before a rated frame", standard,
			bracket(map[int]string{1: rated(5)}, photo{name: shot + "-final.jpg", tags: `{}`}), shot + "-final.jpg",
		},
		{
			"rating of another file of the shot", standard,
			bracket(map[int]string{1: rated(4)}, photo{name: shot + ".jpg", tags: `{}`}, photo{name: other + ".jpg", tags: `{}`}),
			other + ".jpg",
		},
		{
			"rejected export", standard,
			[]photo{{name: shot + ".jpg", sub: "x", tags: rejected}, {name: shot + "-DxO.dng", tags: `{}`}},
			shot + "-DxO.dng",
		},
		{
			"rejected files allowed", with(func(r *CoverRules) { r.SkipRejected = false }),
			[]photo{{name: shot + "-1.jpg", tags: rejected}, {name: shot + "-DxO.dng", tags: `{}`}},
			shot + "-1.jpg",
		},
		{
			"everything rejected", standard,
			[]photo{{name: shot + "-1.jpg", tags: rejected}, {name: shot + "-DxO.dng", tags: rejected}},
			shot + "-1.jpg",
		},
		{"rejected middle frame", standard, bracket(map[int]string{0: rejected}), other + ".rw2"},
		{"newest export", standard, exports, shot + ".tiff"},
		{"format first", with(func(r *CoverRules) { r.FormatFirst = true }), exports, shot + ".jxl"},
		{
			"another order of formats", with(func(r *CoverRules) { r.FormatFirst, r.Formats = true, []string{"jpg"} }),
			exports, shot + ".jpeg",
		},
		{
			"formats that are not in the list", with(func(r *CoverRules) { r.FormatFirst, r.Formats = true, []string{"png"} }),
			exports, shot + ".tiff",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			groups := BuildGroups(assets(tt.photos...), byTags).Groups
			if len(groups) != 1 {
				t.Fatalf("got %d groups, want 1", len(groups))
			}
			if got := groups[0].Cover(tt.rules).Name; got != tt.want {
				t.Errorf("cover = %q, want %q", got, tt.want)
			}
		})
	}
}

// A JPEG with a plain name is from the camera, unless the tags or its format say something else.
func TestCameraFileOrExport(t *testing.T) {
	t.Parallel()
	const shot = "20210906-120000-P1000001"
	raw := photo{name: shot + ".rw2", tags: `{}`}
	for _, tt := range []struct {
		name   string
		beside photo
		file   photo
		want   Kind
	}{
		{"firmware", raw, photo{name: shot + ".jpg", tags: `{"IFD0:Software": "Ver.1.5"}`}, KindCameraJPEG},
		{"phone", photo{name: shot + ".dng", tags: `{}`}, photo{name: shot + ".jpg", tags: `{"IFD0:Software": "S1.2.3"}`}, KindCameraJPEG},
		{"no tags", raw, photo{name: shot + ".heic"}, KindCameraJPEG},
		{"editor", raw, photo{name: shot + ".jpg", tags: `{"IFD0:Software": "Adobe Photoshop Lightroom Classic 13.0 (Macintosh)"}`}, KindExport},
		{"older editor", raw, photo{name: shot + ".jpg", tags: `{"IFD0:Software": "Bibble 5.2.2"}`}, KindExport},
		{"JPEG XL", raw, photo{name: shot + ".jxl", tags: `{}`}, KindExport},
		{"TIFF without tags", raw, photo{name: shot + ".tiff"}, KindExport},
		{"beside a converted DNG", photo{name: shot + "-DxO_DeepPRIME.dng", tags: `{}`}, photo{name: shot + ".jpg", tags: `{}`}, KindCameraJPEG},
		{"beside a bare converted DNG", photo{name: shot + ".dng", tags: `{"IFD0:Software": "DxO PureRAW 5"}`}, photo{name: shot + ".jpg", tags: `{}`}, KindCameraJPEG},
		{"beside a merged DNG", photo{name: shot + "-HDR.dng", tags: `{}`}, photo{name: shot + ".jpg", tags: `{}`}, KindCameraJPEG},
		{"alone with an export", photo{name: shot + "-a.jpg", tags: `{}`}, photo{name: shot + ".jpg", tags: `{}`}, KindExport},
	} {
		list := assets(tt.beside, tt.file)
		BuildGroups(list, byTags)
		if list[1].Kind != tt.want {
			t.Errorf("%s: kind = %v, want %v", tt.name, list[1].Kind, tt.want)
		}
	}
}
