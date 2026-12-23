package domain

import (
	"fmt"
	"testing"
)

func TestCover(t *testing.T) {
	t.Parallel()
	bracket := []string{"1/100", "1/50", "1/200", "1/25", "1/400"} // 0 +1 -1 +2 -2
	partly := frames(1000070, 0.2, bracket...)
	for _, i := range []int{0, 1, 3} {
		partly = append(partly, photo{
			name: fmt.Sprintf("20210906-120000-P10000%d-DxO_DeepPRIME.dng", 70+i),
			sub:  "DxO", sec: float64(i) * 0.2, shutter: bracket[i],
		})
	}
	var pairs []photo
	for i, raw := range frames(1000080, 0.2, "1/100", "1/50", "1/200") {
		jpeg := raw
		jpeg.name = fmt.Sprintf("20210906-120000-P10000%d.jpg", 80+i)
		jpeg.modified = fmt.Sprintf("2025-09-0%dT00:00:00Z", i+1) // the -1 frame is the newest
		pairs = append(pairs, raw, jpeg)
	}
	const shot = "20210906-120000-P1000001"
	tests := []struct {
		name   string
		photos []photo
		want   string
	}{
		{
			"latest export without a final",
			[]photo{
				{name: shot + ".rw2"},
				{name: shot + ".jxl", modified: "2025-01-01T00:00:00Z"},
				{name: shot + ".tif", modified: "2026-01-01T00:00:00Z"},
			},
			shot + ".tif",
		},
		{"middle exposure of a bracket", frames(1000010, 0.2, bracket...), "20210906-120000-P1000010.rw2"},
		{"bracket median when only some frames were processed", partly, "20210906-120000-P1000070-DxO_DeepPRIME.dng"},
		{"RAW and JPEG bracket", pairs, "20210906-120000-P1000080.jpg"},
		{
			"merged HDR DNG outranks DxO and RAW",
			[]photo{{name: shot + ".rw2"}, {name: shot + "-DxO_DeepPRIME.dng"}, {name: shot + "-HDR.dng"}},
			shot + "-HDR.dng",
		},
		{
			"in-camera JPEG does not outrank the DxO DNG",
			[]photo{{name: shot + ".rw2"}, {name: shot + ".jpg"}, {name: shot + "-DxO_DeepPRIME.dng", sub: "DxO"}},
			shot + "-DxO_DeepPRIME.dng",
		},
		{
			"equal dates are decided by format",
			[]photo{{name: shot + "-a.png"}, {name: shot + "-a.jpg"}, {name: shot + "-a.jxl"}, {name: shot + "-a.tif"}},
			shot + "-a.jxl",
		},
		{
			"equal dates and formats are decided by the last name",
			[]photo{{name: shot + "-b.jpg"}, {name: shot + "-c.jpg"}, {name: shot + "-a.jpg"}},
			shot + "-c.jpg",
		},
		{
			// A median between two frames is equally far from both.
			"equally near frames are decided by capture time",
			frames(1000090, 0.2, "1/200", "1/100"),
			"20210906-120000-P1000090.rw2",
		},
		{
			"equally near frames taken at the same time are decided by name",
			frames(1000095, 0, "1/200", "1/100"),
			"20210906-120000-P1000095.rw2",
		},
		{
			"frames without exposure data are never nearest",
			[]photo{
				{name: "20210906-120000-P1000001.rw2", shutter: "unknown"},
				{name: "20210906-120000-P1000002.rw2", sec: 0.1},
			},
			"20210906-120000-P1000002.rw2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantCover(t, BuildGroups(assets(tt.photos...), defaultGap).Groups, tt.want)
		})
	}
}
