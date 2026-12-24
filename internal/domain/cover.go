package domain

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// CoverRules are the choices for covers. Ratings and rejected files are known only from tags.
type CoverRules struct {
	Rating       bool     // the shot with the highest rating beats the middle exposure
	SkipRejected bool     // a rejected file is a cover only if there is no other
	FormatFirst  bool     // for files of one shot, the format counts more than the date
	Formats      []string // formats of exports, best first; ExportFormats if empty
}

// Cover returns the file that should be shown for the group.
func (g Group) Cover(rules CoverRules) *Asset {
	pool := g
	if rules.SkipRejected {
		pool = pool.unless(func(a *Asset) bool { return a.Capture != nil && a.Capture.Rejected })
	}
	best := slices.MinFunc(pool, func(a, b *Asset) int { return cmp.Compare(a.Kind, b.Kind) }).Kind
	pool = pool.unless(func(a *Asset) bool { return a.Kind != best })
	if rules.Rating {
		pool = g.highestRated(pool)
	}
	pool, g = g.middlePosition(pool)
	pool = g.nearestToMedian(pool)
	return slices.MaxFunc(pool, rules.compare)
}

// unless returns the files that the condition does not hold for, or all if it holds for each.
func (g Group) unless(condition func(*Asset) bool) Group {
	if rest := slices.DeleteFunc(slices.Clone(g), condition); len(rest) > 0 {
		return rest
	}
	return g
}

// compare ranks two files of one shot and kind. The better one is larger.
func (r CoverRules) compare(a, b *Asset) int {
	date := orEpoch(a.Modified).Compare(orEpoch(b.Modified))
	form := cmp.Compare(r.formatRank(b.Name), r.formatRank(a.Name))
	if r.FormatFirst {
		date, form = form, date
	}
	return cmp.Or(cmp.Compare(a.pureRAW(), b.pureRAW()), date, form, cmp.Compare(a.Name, b.Name))
}

func (r CoverRules) formatRank(name string) int {
	formats := r.Formats
	if len(formats) == 0 {
		formats = ExportFormats
	}
	if rank := slices.Index(formats, format(name)); rank >= 0 {
		return rank
	}
	return len(formats)
}

// pureRAW returns the version of DxO PureRAW that made the file, or zero.
func (a *Asset) pureRAW() int {
	if a.Capture == nil || a.Kind != KindDxO {
		return 0
	}
	return a.Capture.PureRAW
}

// highestRated reduces the pool to the shots with the highest rating. The rating of a shot is the
// highest one of all its files in the group.
func (g Group) highestRated(pool Group) Group {
	ratings := map[Shot]int{}
	for _, a := range g {
		if a.Capture != nil {
			ratings[a.Shot] = max(ratings[a.Shot], a.Capture.Rating)
		}
	}
	highest := 0
	for _, a := range pool {
		highest = max(highest, ratings[a.Shot])
	}
	return pool.unless(func(a *Asset) bool { return ratings[a.Shot] < highest })
}

// middlePosition reduces the pool to the position nearest to the middle of a panorama that was found by its
// pictures. It returns all files of that position as well, because their exposures decide next.
func (g Group) middlePosition(pool Group) (nearest, position Group) {
	rank := func(a *Asset) int {
		if a.FromMiddle == 0 {
			return math.MaxInt // from elsewhere, such as another frame that a merged file names
		}
		return a.FromMiddle
	}
	best := rank(slices.MinFunc(pool, func(a, b *Asset) int { return cmp.Compare(rank(a), rank(b)) }))
	elsewhere := func(a *Asset) bool { return rank(a) != best }
	return pool.unless(elsewhere), g.unless(elsewhere)
}

// nearestToMedian reduces the pool to the shot nearest the middle exposure. The median is
// taken over all shots of the group, not over the pool. When only some frames of a bracket
// were processed, the cover is still the processed frame nearest the bracket's middle.
func (g Group) nearestToMedian(pool Group) Group {
	exposures := map[Shot]float64{}
	for _, a := range g {
		if _, seen := exposures[a.Shot]; !seen && a.EV.Known {
			exposures[a.Shot] = a.EV.Value
		}
	}
	oneShot := !slices.ContainsFunc(pool, func(a *Asset) bool { return a.Shot != pool[0].Shot })
	if oneShot || len(exposures) == 0 {
		return pool
	}
	values := make([]float64, 0, len(exposures))
	for _, value := range exposures {
		values = append(values, value)
	}
	middle := median(values)
	distance := func(a *Asset) float64 {
		value, known := exposures[a.Shot]
		if !known {
			return math.Inf(1)
		}
		return math.Abs(value - middle)
	}
	nearest := slices.MinFunc(pool, func(a, b *Asset) int {
		return cmp.Or(
			cmp.Compare(distance(a), distance(b)),
			orEpoch(a.Taken).Compare(orEpoch(b.Taken)),
			cmp.Compare(a.Name, b.Name),
		)
	})
	return slices.DeleteFunc(pool, func(a *Asset) bool { return a.Shot != nearest.Shot })
}

func median(values []float64) float64 {
	slices.Sort(values)
	half := len(values) / 2
	if len(values)%2 == 1 {
		return values[half]
	}
	return (values[half-1] + values[half]) / 2
}

// orEpoch puts unknown dates before every date a camera can write.
func orEpoch(t time.Time) time.Time {
	if t.IsZero() {
		return time.Unix(0, 0)
	}
	return t
}
