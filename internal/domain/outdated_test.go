package domain

import (
	"fmt"
	"slices"
	"testing"
)

func TestOutdated(t *testing.T) {
	t.Parallel()
	const shot = "20210906-120000-P1000001"
	made := func(version string) string { return fmt.Sprintf(`{"IFD0:Software": "DxO PureRAW%s"}`, version) }
	raw := photo{name: shot + ".rw2", tags: `{}`}
	for _, tt := range []struct {
		name   string
		photos []photo
		want   []string // version, RAW file and conversion
	}{
		{"older version", []photo{raw, {name: shot + "-a.dng", tags: made(" 3")}}, []string{"3 " + shot + ".rw2 " + shot + "-a.dng"}},
		{"first version", []photo{raw, {name: shot + "-a.dng", tags: made("")}}, []string{"1 " + shot + ".rw2 " + shot + "-a.dng"}},
		{"newer one exists", []photo{raw, {name: shot + "-a.dng", tags: made(" 3")}, {name: shot + "-b.dng", tags: made(" 6")}}, nil},
		{
			"newest of two old ones",
			[]photo{raw, {name: shot + "-a.dng", tags: made(" 5")}, {name: shot + "-b.dng", tags: made(" 3")}},
			[]string{"5 " + shot + ".rw2 " + shot + "-a.dng"},
		},
		{"no RAW file", []photo{{name: shot + "-a.dng", tags: made(" 3")}}, []string{"3  " + shot + "-a.dng"}},
		{"no conversion", []photo{raw, {name: shot + ".jpg", tags: `{}`}}, nil},
		{"JPEG of an old version", []photo{raw, {name: shot + "-a.jpg", tags: made(" 3")}}, []string{"3 " + shot + ".rw2 " + shot + "-a.jpg"}},
		{"TIFF of the newer version", []photo{raw, {name: shot + "-a.dng", tags: made(" 3")}, {name: shot + "-b.tif", tags: made(" 6")}}, nil},
		{"numbers after the time", []photo{
			{name: "20210906-120000_IMG_1234.cr2", tags: `{}`},
			{name: "20210906-120000_IMG_1234-a.dng", tags: made(" 3")},
			{name: "20210906-120000_IMG_1234-b.dng", tags: made(" 6")},
			{name: "20210906-120000_IMG_1235.cr2", tags: `{}`},
			{name: "20210906-120000_IMG_1235-a.dng", tags: made(" 3")},
		}, []string{"3 20210906-120000_IMG_1235.cr2 20210906-120000_IMG_1235-a.dng"}},
		{
			"strange names",
			[]photo{{name: "b.dng", tags: made(" 3")}, {name: "a.dng", tags: made(" 5")}, {name: "c.dng", tags: made(" 6")}},
			[]string{"5  a.dng", "3  b.dng"},
		},
		{
			"several pictures with one name",
			[]photo{
				{name: "20210906-120000.cr2", sub: "a", tags: `{}`},
				{name: "20210906-120000.CR2", sub: "b", tags: `{}`},
				{name: "20210906-120000-a.dng", tags: made(" 3")},
				{name: "20210906-120000-b.dng", tags: made(" 6")},
			},
			[]string{"3  20210906-120000-a.dng"},
		},
		{
			"two albums",
			[]photo{
				{name: shot + ".rw2", album: "2021/B", tags: `{}`},
				{name: shot + "-a.dng", album: "2021/B", tags: made(" 3")},
				{name: shot + "-a.dng", album: "2021/A", tags: made(" 6")},
			},
			[]string{"3 " + shot + ".rw2 " + shot + "-a.dng"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			list := assets(tt.photos...)
			for range 2 {
				var got []string
				for _, found := range Outdated(list, 6) {
					raw := ""
					if found.Raw != nil {
						raw = found.Raw.Name
					}
					got = append(got, fmt.Sprintf("%d %s %s", found.Version, raw, found.File.Name))
				}
				if !slices.Equal(got, tt.want) {
					t.Errorf("outdated = %q, want %q", got, tt.want)
				}
				slices.Reverse(list) // the order does not matter
			}
		})
	}
}
