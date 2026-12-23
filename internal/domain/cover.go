package domain

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// Cover returns the file that should be shown for the group.
func (g Group) Cover() *Asset {
	best := slices.MinFunc(g, func(a, b *Asset) int { return cmp.Compare(a.Kind, b.Kind) }).Kind
	var pool Group
	for _, a := range g {
		if a.Kind == best {
			pool = append(pool, a)
		}
	}
	pool = g.nearestToMedian(pool)

	cover := pool[0]
	for _, a := range pool[1:] {
		if cmp.Or(
			orEpoch(a.Modified).Compare(orEpoch(cover.Modified)),
			cmp.Compare(formatRank(cover.Name), formatRank(a.Name)),
			cmp.Compare(a.Name, cover.Name),
		) > 0 {
			cover = a
		}
	}
	return cover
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
