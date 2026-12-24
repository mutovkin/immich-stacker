package domain

import (
	"fmt"
	"testing"
	"time"
)

// sweep returns the frames of a panorama from left to right, three seconds apart. With a bracket
// type, each position is a bracket of three frames.
func sweep(positions int, bracketed bool) []photo {
	var list []photo
	noon := time.Date(2021, 9, 6, 12, 0, 0, 0, time.UTC)
	add := func(at time.Duration, drive string) {
		taken := noon.Add(at)
		number := 1000001 + len(list)
		list = append(list, photo{
			name: fmt.Sprintf("%s-P%d.rw2", taken.Format("20060102-150405"), number), sec: at.Seconds(),
			tags: fmt.Sprintf(`{%s, "XMP-xmpMM:OriginalDocumentID": "DOC%d", "ExifIFD:DateTimeOriginal": "%s", "ExifIFD:SubSecTimeOriginal": "%s",
				"IFD1:ThumbnailOffset": 1004, "IFD1:ThumbnailLength": 10000}`,
				drive, number, taken.Format("2006:01:02 15:04:05"), taken.Format(".000")[1:]),
		})
	}
	for i := range positions {
		start := time.Duration(i) * 3 * time.Second
		if !bracketed {
			add(start, `"Panasonic:BurstMode": 0`)
			continue
		}
		for k := range 3 {
			add(start+time.Duration(k)*100*time.Millisecond, fmt.Sprintf(
				`"Panasonic:BurstMode": 2, "Panasonic:BracketSettings": 1, "Panasonic:SequenceNumber": %d`, k+1))
		}
	}
	return list
}

// merged returns the panorama that Lightroom makes. It has the name of one frame, the time of the
// last one with another digit, and the document of the first one.
func merged(named, last photo, source string) photo {
	stem := named.name[:len(named.name)-len(".rw2")]
	return photo{
		name: stem + "-Pano.dng", sec: last.sec,
		tags: fmt.Sprintf(`{"XMP-aux:IsMergedPanorama": true, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:%02d",
			"ExifIFD:SubSecTimeOriginal": "%03d1", %s}`, int(last.sec), int(last.sec*1000+0.5)%1000, source),
	}
}

// A version with a number in its name is a shot of its own. The panorama must still get all frames.
func TestPanoramaWithANumberedVersion(t *testing.T) {
	t.Parallel()
	byTags := byTags
	byTags.Panoramas, byTags.PanoramaGap = true, 2*time.Minute
	var frames []photo
	for i, second := range []int{0, 3, 3, 6} {
		name := fmt.Sprintf("20210906-12000%d", second)
		name += []string{".cr2", ".cr2", "-Lake7.tif", ".cr2"}[i]
		frames = append(frames, photo{name: name, sec: float64(second), tags: fmt.Sprintf(
			`{"Composite:FileNumber": %d, "Canon:ContinuousDrive": 0, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:0%d",
			"ExifIFD:SubSecTimeOriginal": "000", "XMP-xmpMM:OriginalDocumentID": "DOC%d"}`, 100+second, second, second)})
	}
	pano := photo{name: "20210906-120003-Pano.dng", sec: 6, tags: `{"XMP-aux:IsMergedPanorama": true,
		"ExifIFD:DateTimeOriginal": "2021:09:06 12:00:06", "ExifIFD:SubSecTimeOriginal": "0001", "XMP-xmpMM:OriginalDocumentID": "DOC0"}`}
	wantSizes(t, BuildGroups(assets(append(frames, pano)...), byTags).Groups, 5)
}

func TestPanoramas(t *testing.T) {
	t.Parallel()
	byTags := byTags
	byTags.Panoramas, byTags.PanoramaGap = true, 2*time.Minute
	const document, source = `"XMP-xmpMM:OriginalDocumentID": "DOC%d"`, `"XMP-xmpMM:PreservedFileName": "P%d.RW2"`
	first := func(form string, number int) string { return fmt.Sprintf(form, number) }
	plain, brackets := sweep(8, false), sweep(5, true)
	without := func(list []photo, i int) []photo {
		return append(append([]photo{}, list[:i]...), list[i+1:]...)
	}
	change := func(list []photo, i int, edit func(*photo)) []photo {
		list = append([]photo{}, list...)
		edit(&list[i])
		return list
	}

	tests := []struct {
		name   string
		photos []photo
		want   []int
	}{
		{"named after the first frame", append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000003))), []int{5}},
		{"named after the last frame", append(plain[:8:8], merged(plain[5], plain[5], first(document, 1000003))), []int{5}},
		{"original name instead of the document", append(plain[:8:8], merged(plain[5], plain[5], first(source, 1000003))), []int{5}},
		{
			"source converted and deleted",
			append(plain[:8:8], merged(plain[5], plain[5], `"XMP-xmpMM:PreservedFileName": "20210906-120006-P1000003-RW2_DxO.dng"`)),
			[]int{5},
		},
		{
			"several frames have the name of the source",
			append(plain[:8:8], merged(plain[5], plain[5], `"XMP-xmpMM:PreservedFileName": "20210906.RW2"`)),
			[]int{2},
		},
		{
			"document wins over the name",
			append(plain[:8:8], merged(plain[5], plain[5], first(document, 1000004)+", "+first(source, 1000001))),
			[]int{4},
		},
		{
			"the frame it is named after was deleted",
			[]photo{merged(plain[2], plain[5], first(source, 1000005)), plain[4], plain[5]},
			nil,
		},
		{
			"numbers that start again",
			change(append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000003))), 3, func(p *photo) {
				p.name, p.sec = "20210905-120000-P1000004.rw2", -86000
			}),
			[]int{2},
		},
		{
			"named after a frame in the middle of a bracket",
			append(brackets[:15:15], merged(brackets[4], brackets[7], first(document, 1000004))),
			[]int{3, 3, 3, 7},
		},
		{
			"neither the panorama nor one of the frames has a document",
			change(append(plain[:8:8], merged(plain[2], plain[5], `"XMP-aux:IsMergedHDR": false`)), 7, func(p *photo) {
				p.tags = `{"Panasonic:BurstMode": 0}`
			}),
			[]int{5},
		},
		{
			"time of no frame",
			append(plain[:8:8], merged(plain[2], photo{sec: 16}, first(document, 1000001))),
			[]int{4},
		},
		{
			"no source name and a strange name of a frame",
			append(change(plain[:8:8], 0, func(p *photo) { p.name = "20210906-120000-P1000001-DxO--v2.jpg" }),
				merged(plain[5], plain[5], `"XMP-aux:IsMergedHDR": false`)),
			[]int{2},
		},
		{
			"source name without a number",
			append(plain[:8:8], photo{name: "20210906-120000-P1000001-HDR.dng", tags: `{}`},
				merged(plain[5], plain[5], `"XMP-xmpMM:PreservedFileName": "HDR.dng"`)),
			[]int{2, 2},
		},
		{"only one frame known", append(plain[:8:8], merged(plain[5], plain[5], first(document, 7))), []int{2}},
		{
			"panorama of brackets", // named after the first frame of the last bracket
			append(brackets[:15:15], merged(brackets[9], brackets[10], first(document, 1000005))),
			[]int{3, 3, 10},
		},
		{
			"brackets that were not merged stay apart",
			brackets,
			[]int{3, 3, 3, 3, 3},
		},
		{
			"another camera in between",
			change(append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000003))), 3, func(p *photo) { p.model = "EOS" }),
			[]int{4},
		},
		{
			"another album",
			change(append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000003))), 3, func(p *photo) { p.album = "2021/B" }),
			[]int{4},
		},
		{
			"a frame was deleted",
			append(without(plain, 3), merged(plain[2], plain[5], first(document, 1000003))),
			[]int{4},
		},
		{
			"versions of the frames",
			append(
				plain[:4:4], merged(plain[0], plain[3], first(document, 1000001)),
				photo{name: "20210906-120003-P1000002-DxO.dng", sec: 3, tags: `{"XMP-xmpMM:OriginalDocumentID": "DOC1000002"}`},
				photo{name: "20210906-120000-P1000001-Pano.jxl", tags: `{}`},
			),
			[]int{7},
		},
		{
			"two panoramas that share a frame",
			append(plain[:8:8], merged(plain[0], plain[3], first(document, 1000001)), merged(plain[6], plain[6], first(document, 1000004))),
			[]int{9},
		},
		{
			"two panoramas in a row",
			append(plain[:8:8], merged(plain[0], plain[3], first(document, 1000001)), merged(plain[7], plain[7], first(document, 1000005))),
			[]int{5, 5},
		},
		{
			"names without a counter",
			[]photo{
				{name: "20210906-120000000.cr2", tags: canon(0, 0, 0)},
				{name: "20210906-120004000.cr2", sec: 4, tags: canon(0, 0, 4000)},
				{name: "20210906-120008000.cr2", sec: 8, tags: canon(0, 0, 8000)},
				{name: "20210906-120000000-CR2_DxO-Pano.dng", sec: 8, tags: merged(plain[0], photo{sec: 8}, first(document, 1)).tags},
			},
			[]int{4},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantSizes(t, BuildGroups(assets(tt.photos...), byTags).Groups, tt.want...)
		})
	}
	t.Run("time without a fraction", func(t *testing.T) {
		t.Parallel()
		var list []photo
		for i := range 4 {
			list = append(list, photo{
				name: fmt.Sprintf("20210906-12000%d-DJI_000%d.dng", i*3, i+1), sec: float64(i * 3),
				tags: fmt.Sprintf(`{"ExifIFD:DateTimeOriginal": "2021:09:06 12:00:0%d"}`, i*3),
			})
		}
		list = append(list, photo{
			name: "20210906-120000-DJI_0001-Pano.dng", sec: 6.1,
			tags: `{"XMP-aux:IsMergedPanorama": true, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:06", "ExifIFD:SubSecTimeOriginal": 1}`,
		})
		wantSizes(t, BuildGroups(assets(list...), byTags).Groups, 4)
	})
	t.Run("several frames in the second of the last one", func(t *testing.T) {
		t.Parallel()
		var list []photo
		for i, second := range []int{0, 3, 3, 3} {
			list = append(list, photo{
				name: fmt.Sprintf("20210906-12000%d-DJI_000%d.dng", second, i+1), sec: float64(second),
				tags: fmt.Sprintf(`{"Panasonic:BurstMode": 0, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:0%d"}`, second),
			})
		}
		list = append(list, photo{
			name: "20210906-120000-DJI_0001-Pano.dng", sec: 3.1,
			tags: `{"XMP-aux:IsMergedPanorama": true, "ExifIFD:DateTimeOriginal": "2021:09:06 12:00:03", "ExifIFD:SubSecTimeOriginal": 1}`,
		})
		wantSizes(t, BuildGroups(assets(list...), byTags).Groups, 3)
	})
	t.Run("long exposures", func(t *testing.T) {
		t.Parallel()
		rules := byTags
		rules.PanoramaGap = time.Second
		photos := append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000003)))
		for i := range photos {
			photos[i].shutter = "1"
		}
		wantSizes(t, BuildGroups(assets(photos...), rules).Groups, 5)
	})
	t.Run("turned off", func(t *testing.T) {
		t.Parallel()
		rules := byTags
		rules.Panoramas = false
		photos := append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000003)))
		wantSizes(t, BuildGroups(assets(photos...), rules).Groups, 2)
	})
	t.Run("without camera tags", func(t *testing.T) {
		t.Parallel()
		rules := byTags
		rules.CameraTags = false
		photos := append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000001)))
		wantSizes(t, BuildGroups(assets(photos...), rules).Groups, 2)
	})
	t.Run("pause over the limit", func(t *testing.T) {
		t.Parallel()
		rules := byTags
		rules.PanoramaGap = time.Second
		photos := append(plain[:8:8], merged(plain[2], plain[5], first(document, 1000003)))
		wantSizes(t, BuildGroups(assets(photos...), rules).Groups, 2)
	})
}
