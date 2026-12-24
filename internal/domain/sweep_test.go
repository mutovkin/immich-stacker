package domain

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// turned are the rules with the usual limits. The view of the i-th position is at the i-th place, in
// widths of a picture. Pictures without a common part do not match.
func turned(places ...float64) Rules {
	rules := byTags
	rules.Sweeps = Sweeps{Positions: 4, Movement: 0.5, Drift: 0.06, Step: 3, Pause: 30 * time.Second}
	rules.Shift = func(a, b *Asset) (Shift, bool) {
		from, to := places[position(a)], places[position(b)]
		if to-from > 0.9 || from-to > 0.9 {
			return Shift{Match: 2}, true
		}
		return Shift{Right: to - from, Down: 0.01, Match: 12}, true
	}
	return rules
}

// position returns the place of a frame of sweep, which takes one position every three seconds.
func position(a *Asset) int { return int(a.Taken.Sub(a.Taken.Truncate(time.Minute)).Seconds()) / 3 }

func with(rules Rules, change func(*Rules)) Rules {
	change(&rules)
	return rules
}

// edited returns the frames with another text in the tags of some of them.
func edited(list []photo, tag string, which ...int) []photo {
	list = slices.Clone(list)
	for _, i := range which {
		list[i].tags = strings.TrimSuffix(list[i].tags, "}") + ", " + tag + "}"
	}
	return list
}

func all(list []photo) []int {
	indexes := make([]int, len(list))
	for i := range indexes {
		indexes[i] = i
	}
	return indexes
}

func TestSweeps(t *testing.T) {
	t.Parallel()
	const upright = `"IFD0:Orientation": 8`
	sideDown := func(places ...float64) Rules {
		rules := turned(places...)
		inner := rules.Shift
		rules.Shift = func(a, b *Asset) (Shift, bool) {
			s, ok := inner(a, b)
			s.Right, s.Down = s.Down, s.Right
			return s, ok
		}
		return rules
	}
	late := func(list []photo, from int, seconds float64) []photo {
		list = slices.Clone(list)
		for i := from; i < len(list); i++ {
			list[i].sec += seconds
			list[i].name = fmt.Sprintf("20210906-12%02d%02d-P%d.rw2", int(list[i].sec)/60, int(list[i].sec)%60, 1000001+i)
		}
		return list
	}
	seven, four := sweep(7, false), sweep(4, false)
	for name, tt := range map[string]struct {
		photos []photo
		rules  Rules
		want   []int
	}{
		"to the right":              {seven, turned(0, .25, .5, .7, 1, 1.2, 1.5), []int{7}},
		"to the left":               {seven, turned(0, -.25, -.5, -.7, -1, -1.2, -1.5), []int{7}},
		"brackets":                  {sweep(4, true), turned(0, .25, .5, .75), []int{12}},
		"upright camera":            {edited(four, upright, all(four)...), sideDown(0, .25, .5, .75), []int{4}},
		"level camera, up":          {four, sideDown(0, .25, .5, .75), nil},
		"upright camera, up":        {edited(four, upright, all(four)...), turned(0, .25, .5, .75), nil},
		"three positions":           {sweep(3, false), turned(0, .4, .8), nil},
		"changed framing":           {four, turned(0, .1, .2, .3), nil},
		"there and back":            {sweep(8, false), turned(0, .25, .5, .75, .5, .25, 0, -.25), []int{4, 4}},
		"nothing in common":         {four, turned(0, 5, 10, 15), nil},
		"another scene between":     {sweep(9, false), turned(0, .25, .5, .75, 9, 20, 20.25, 20.5, 20.75), []int{4, 4}},
		"hesitation":                {seven, turned(0, .25, .5, .52, .75, 1, 1.25), []int{7}},
		"small step":                {seven, turned(0, .25, .5, .57, .82, 1.07, 1.3), []int{7}},
		"one step too large":        {seven, turned(0, .1, .2, .3, 1.1, 1.2, 1.3), nil},
		"steps first small":         {seven, turned(0, .06, .3, .55, .8, 1.05, 1.3), []int{6}},
		"other zoom":                {edited(seven, `"ExifIFD:FocalLength": 40`, 3, 4, 5, 6), turned(0, .25, .5, .7, 1, 1.2, 1.5), []int{4}},
		"camera turned in between":  {edited(seven, upright, 3, 4, 5, 6), turned(0, .25, .5, .7, 1, 1.2, 1.5), nil},
		"pause within the limit":    {late(four, 2, 20), afterPause(turned(0, .25, .5, .75), 2, 20), []int{4}},
		"pause beyond the limit":    {late(four, 2, 40), afterPause(turned(0, .25, .5, .75), 2, 40), nil},
		"switched off":              {seven, with(turned(0, .25, .5, .7, 1, 1.2, 1.5), func(r *Rules) { r.Sweeps = Sweeps{} }), nil},
		"no tags of the camera":     {seven, with(turned(0, .25, .5, .7, 1, 1.2, 1.5), func(r *Rules) { r.CameraTags = false }), nil},
		"fewer positions are fine":  {sweep(3, false), with(turned(0, .4, .8), func(r *Rules) { r.Sweeps.Positions = 3 }), []int{3}},
		"no pictures":               {seven, with(turned(), func(r *Rules) { r.Shift = nil }), nil},
		"picture in the middle bad": {seven, damaged(turned(0, .25, .5, .7, 1, 1.2, 1.5), 3), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wantSizes(t, BuildGroups(assets(tt.photos...), tt.rules).Groups, tt.want...)
		})
	}
}

// afterPause makes up for the pause in the times, from which the places are found.
func afterPause(rules Rules, from, seconds int) Rules {
	inner := rules.Shift
	at := func(a *Asset) *Asset {
		moved := *a
		if since := int(a.Taken.Sub(a.Taken.Truncate(time.Hour)).Seconds()); since >= from*3+seconds {
			moved.Taken = a.Taken.Add(-time.Duration(seconds) * time.Second)
		}
		return &moved
	}
	rules.Shift = func(a, b *Asset) (Shift, bool) { return inner(at(a), at(b)) }
	return rules
}

func damaged(rules Rules, bad int) Rules {
	inner := rules.Shift
	rules.Shift = func(a, b *Asset) (Shift, bool) {
		if position(a) == bad || position(b) == bad {
			return Shift{}, false
		}
		return inner(a, b)
	}
	return rules
}

func TestSweepComparesTheMiddleExposure(t *testing.T) {
	t.Parallel()
	photos := sweep(4, true)
	for i := range photos {
		photos[i].shutter = []string{"1/60", "1/250", "1/15"}[i%3]
	}
	rules := turned(0, .25, .5, .75)
	inner := rules.Shift
	rules.Shift = func(a, b *Asset) (Shift, bool) {
		if a.Exposure != 1.0/60 || b.Exposure != 1.0/60 {
			t.Errorf("compared %s and %s", a.Name, b.Name)
		}
		return inner(a, b)
	}
	wantSizes(t, BuildGroups(assets(photos...), rules).Groups, 12)
}

// Some panoramas are taken in bursts while the camera turns. The movement between two bursts is then
// from the last frame of one to the first frame of the next.
func TestSweepComparesTheEndsOfBursts(t *testing.T) {
	t.Parallel()
	photos := sweep(4, true)
	for i := range photos {
		photos[i].tags = strings.Replace(photos[i].tags, `"Panasonic:BurstMode": 2, "Panasonic:BracketSettings": 1`, `"Panasonic:BurstMode": 1`, 1)
	}
	var got []string
	for _, pair := range Neighbours(assets(photos...), turned()) {
		got = append(got, pair[0].Name+" "+pair[1].Name)
	}
	var want []string
	for i := 2; i+1 < len(photos); i += 3 {
		want = append(want, photos[i].name+" "+photos[i+1].name)
	}
	if !slices.Equal(got, want) {
		t.Errorf("compared %q, want %q", got, want)
	}
}

func TestNeighbours(t *testing.T) {
	t.Parallel()
	photos := sweep(3, true)
	for i := range photos {
		photos[i].shutter = []string{"1/60", "1/250", "1/15"}[i%3]
	}
	photos = append(photos, photo{name: "20210906-120000-P1000001-DxO_DeepPRIME.dng", tags: `{}`})
	list := assets(photos...)
	var got []string
	for _, pair := range Neighbours(list, with(turned(), func(r *Rules) { r.Shift = nil })) {
		got = append(got, pair[0].Name+" "+pair[1].Name)
	}
	want := []string{
		"20210906-120000-P1000001.rw2 20210906-120003-P1000004.rw2",
		"20210906-120003-P1000004.rw2 20210906-120006-P1000007.rw2",
	}
	if !slices.Equal(got, want) {
		t.Errorf("neighbours = %q, want %q", got, want)
	}
	if got := Neighbours(list, byTags); len(got) != 0 {
		t.Errorf("%d neighbours although the rule is off", len(got))
	}
}

func TestSweepCover(t *testing.T) {
	t.Parallel()
	seven := sweep(7, false)
	rules := turned(0, .25, .5, .7, 1, 1.2, 1.5)
	brackets := sweep(5, true)
	for i := range brackets {
		brackets[i].shutter = []string{"1/60", "1/250", "1/15"}[i%3]
	}
	processed := func(i int) photo {
		return photo{name: strings.TrimSuffix(seven[i].name, ".rw2") + "-DxO_DeepPRIME.dng", sec: seven[i].sec, tags: seven[i].tags}
	}
	pano := merged(seven[0], seven[6], `"XMP-xmpMM:OriginalDocumentID": "DOC1000001"`)
	for name, tt := range map[string]struct {
		photos []photo
		rules  Rules
		want   string
	}{
		"single frames":       {seven, rules, seven[3].name},
		"even number":         {seven[:6], rules, seven[2].name},
		"brackets":            {brackets, turned(0, .25, .5, .75, 1), brackets[6].name},
		"two processed":       {append(slices.Clone(seven), processed(0), processed(1)), rules, processed(1).name},
		"rated":               {edited(seven, `"XMP-xmp:Rating": 4`, 5), rules, seven[5].name},
		"middle one rejected": {edited(seven, `"XMP-xmp:Rating": -1`, 3), rules, seven[2].name},
		"merged": {
			append(slices.Clone(seven), pano),
			with(rules, func(r *Rules) { r.Panoramas, r.PanoramaGap = true, time.Minute }), pano.name,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			groups := BuildGroups(assets(tt.photos...), tt.rules).Groups
			if len(groups) != 1 {
				t.Fatalf("got %d groups, want 1", len(groups))
			}
			if got := groups[0].Cover(CoverRules{Rating: true, SkipRejected: true}).Name; got != tt.want {
				t.Errorf("cover = %q, want %q", got, tt.want)
			}
		})
	}
}
