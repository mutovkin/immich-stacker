package domain

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"testing"
)

func TestView(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		tags string
		want View
	}{
		"RAW file": {
			`{"IFD0:Orientation": 8, "ExifIFD:FocalLength": 12, "Composite:ImageSize": "5184 3888",
			  "IFD1:ThumbnailOffset": 1004, "IFD1:ThumbnailLength": 10000}`,
			View{Zoom: 12, Upright: true, Small: Place{1004, 10000}, Ratio: 4.0 / 3},
		},
		"DNG file": {
			`{"IFD0:Orientation": 1, "SubIFD1:PreviewImageStart": 104510, "SubIFD1:PreviewImageLength": 1000011}`,
			View{Small: Place{104510, 1000011}},
		},
		"thumbnail before preview": {
			`{"IFD1:ThumbnailOffset": 7, "IFD1:ThumbnailLength": 8, "IFD0:PreviewImageStart": 9, "IFD0:PreviewImageLength": 10}`,
			View{Small: Place{7, 8}},
		},
		"empty preview":   {`{"IFD0:PreviewImageStart": 900, "IFD0:PreviewImageLength": 0}`, View{}},
		"length missing":  {`{"IFD1:ThumbnailOffset": 1004}`, View{}},
		"beyond any file": {`{"IFD1:ThumbnailOffset": 18446744073709551615, "IFD1:ThumbnailLength": 5}`, View{}},
		"negative":        {`{"IFD1:ThumbnailOffset": -4, "IFD1:ThumbnailLength": 5}`, View{}},
		"only a width":    {`{"Composite:ImageSize": "5184"}`, View{}},
		"upside down":     {`{"IFD0:Orientation": 3}`, View{}},
		"nothing":         {`{}`, View{}},
	} {
		var tags map[string]jsontext.Value
		if err := json.Unmarshal([]byte(tt.tags), &tags); err != nil {
			t.Fatal(err)
		}
		got := NewCapture(tags, nil).View
		if math.Abs(got.Ratio-tt.want.Ratio) > 1e-9 {
			t.Errorf("%s: ratio = %v, want %v", name, got.Ratio, tt.want.Ratio)
		}
		got.Ratio = tt.want.Ratio
		if got != tt.want {
			t.Errorf("%s: view = %+v, want %+v", name, got, tt.want)
		}
	}
}
