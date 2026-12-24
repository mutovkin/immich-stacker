package domain

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Sweeps are the limits for a panorama that is found by its pictures. Each of its positions is a single
// shot, a bracket or a burst.
type Sweeps struct {
	Positions int           // at least this many, from 2; with zero nothing is searched
	Movement  float64       // of all steps together, in widths of a picture
	Drift     float64       // largest movement to the other side in one step, in parts of the picture
	Step      float64       // largest step, as a multiple of the usual one
	Pause     time.Duration // longest pause between two positions
}

const (
	sureMatch = 5    // pictures of different scenes seldom reach this
	still     = 0.05 // part of a picture by which the view of a camera in the hand moves anyway
	// sameExposure is the largest difference in stops within a burst, because the light may change.
	sameExposure = 0.4
	mostSteps    = 0.85 // of a picture; the rest is too small to compare
)

// place is one position of the camera with the frames taken there.
type place struct {
	frames      []frame
	first, last *Asset // pictures to compare with the position before and after, nil if there are none
}

// step is the movement from one position to the next.
type step struct {
	known bool    // the pictures show the same scene from nearly the same height
	side  float64 // in widths of a picture, positive to the right
}

// moved reports whether the view changed by more than a hand shakes.
func (s step) moved() bool { return math.Abs(s.side) >= still }

// Neighbours returns the pairs of files whose pictures decide about panoramas.
func Neighbours(assets []*Asset, rules Rules) [][2]*Asset {
	var pairs [][2]*Asset
	if !rules.FindsSweeps() {
		return nil
	}
	rules.Shift = func(a, b *Asset) (Shift, bool) {
		pairs = append(pairs, [2]*Asset{a, b})
		return Shift{}, false
	}
	BuildGroups(assets, rules)
	slices.SortFunc(pairs, func(x, y [2]*Asset) int {
		return cmp.Or(cmp.Compare(x[0].Path, y[0].Path), cmp.Compare(x[1].Path, y[1].Path))
	})
	return slices.Compact(pairs)
}

// FindsSweeps reports whether panoramas are found by their pictures.
func (r Rules) FindsSweeps() bool { return r.CameraTags && r.Sweeps.Positions > 0 }

// Sweep reports whether the group is a panorama that was found by its pictures.
func (g Group) Sweep() bool {
	return slices.ContainsFunc(g, func(a *Asset) bool { return a.FromMiddle > 0 })
}

// sweeps joins the positions of every panorama that its pictures show. It returns the number of positions
// without a picture.
func (r Rules) sweeps(streams map[stream][]frame, joined joins) (blind int) {
	if !r.FindsSweeps() || r.Shift == nil {
		return 0
	}
	for id, frames := range streams {
		places := positions(inOrder(id, frames), joined)
		for _, place := range places {
			if place.first == nil {
				blind++
			}
		}
		steps := make([]step, max(len(places)-1, 0))
		for i := range steps {
			steps[i] = r.step(places[i], places[i+1])
		}
		for start := 0; start < len(steps); start++ {
			end := r.Sweeps.follow(steps, start)
			if r.Sweeps.panorama(steps[start:end]) {
				unite(places[start:end+1], steps[start:end], joined)
				start = end // the position at a turn belongs to the first panorama
			}
		}
	}
	return blind
}

// positions puts the frames that are joined already into one position each.
func positions(frames []frame, joined joins) []place {
	var places []place
	for i, f := range frames {
		if i > 0 && joined.group(frames[i-1].key) == joined.group(f.key) {
			last := &places[len(places)-1]
			last.frames = append(last.frames, f)
			continue
		}
		places = append(places, place{frames: []frame{f}})
	}
	for i := range places {
		places[i].first, places[i].last = places[i].views()
	}
	return places
}

// views returns the first and the last picture with the middle exposure, because it can be compared best. In
// a bracket both are the same. The frames of a burst are equal, and the camera may move during the burst.
func (p place) views() (first, last *Asset) {
	var files Group
	for _, f := range p.frames {
		if best := f.files.bestView(); best != nil {
			files = append(files, best)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	middle := files.nearestToMedian(slices.Clone(files))[0].EV
	files = files.unless(func(a *Asset) bool {
		return a.EV.Known && middle.Known && math.Abs(a.EV.Value-middle.Value) > sameExposure
	})
	return files[0], files[len(files)-1]
}

// bestView returns the file closest to the camera original that has a small picture. An export can be cut.
func (g Group) bestView() *Asset {
	var best *Asset
	for _, a := range g {
		cut := a.Kind == KindExport && a.Capture != nil && a.Capture.Edited
		if a.Capture == nil || !a.Capture.View.Small.Known() || cut {
			continue
		}
		if best == nil || a.Kind > best.Kind {
			best = a
		}
	}
	return best
}

// step compares two positions that follow each other.
func (r Rules) step(from, to place) step {
	if from.last == nil || to.first == nil {
		return step{}
	}
	a, b := from.last.Capture.View, to.first.Capture.View
	last := from.frames[len(from.frames)-1]
	if a.Zoom != b.Zoom || a.Upright != b.Upright ||
		!near(last, to.frames[0], r.Sweeps.Pause.Seconds()+darkFrames*last.exposure) {
		return step{}
	}
	shift, ok := r.Shift(from.last, to.first)
	side, drift := shift.Right, shift.Down
	if a.Upright {
		side, drift = drift, side
	}
	known := ok && shift.Match >= sureMatch && math.Abs(drift) <= r.Sweeps.Drift && math.Abs(side) <= mostSteps
	return step{known: known, side: side}
}

// follow returns the end of the steps that go the same way from a start. A step that is much larger than
// the ones before it leads to another scene.
func (s Sweeps) follow(steps []step, start int) int {
	var sizes []float64
	way := 0.0
	for i := start; i < len(steps); i++ {
		next := steps[i]
		if !next.known {
			return i
		}
		if !next.moved() {
			continue
		}
		size := math.Abs(next.side)
		if len(sizes) > 0 && (way*next.side < 0 || size > s.Step*median(slices.Clone(sizes))) {
			return i
		}
		way, sizes = next.side, append(sizes, size)
	}
	return len(steps)
}

func (s Sweeps) panorama(steps []step) bool {
	var sizes []float64
	movement := 0.0
	for _, step := range steps {
		if step.moved() {
			sizes = append(sizes, math.Abs(step.side))
			movement += math.Abs(step.side)
		}
	}
	// The first step has had nothing to compare it with until now.
	return len(sizes) > 0 && len(sizes)+1 >= s.Positions && movement >= s.Movement && slices.Max(sizes) <= s.Step*median(sizes)
}

// unite joins the positions of a panorama and notes how far each one is from the middle.
func unite(places []place, steps []step, joined joins) {
	numbers := make([]int, len(places)) // positions with the same view have the same number
	for i, step := range steps {
		numbers[i+1] = numbers[i]
		if step.moved() {
			numbers[i+1]++
		}
	}
	middle := numbers[len(numbers)-1] / 2
	for i, place := range places {
		joined.add(places[0].frames[0].key, place.frames[0].key)
		for _, f := range place.frames {
			for _, a := range f.files {
				a.FromMiddle = fromMiddle(numbers[i], middle)
			}
		}
	}
}

// fromMiddle ranks a position of a panorama. The middle one is 1, then come the ones before and after it.
func fromMiddle(number, middle int) int {
	if number < middle {
		return 2 * (middle - number)
	}
	return 2*(number-middle) + 1
}
