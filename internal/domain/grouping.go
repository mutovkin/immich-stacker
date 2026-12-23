package domain

import (
	"cmp"
	"slices"
	"time"
)

// Group is a list of files that belong in one stack.
type Group []*Asset

// CrossAlbum is a shot whose files are spread over several albums.
type CrossAlbum struct {
	Shot   Shot
	Albums []string
}

// Grouping is the result of BuildGroups.
type Grouping struct {
	Groups     []Group      // intended stacks of two files or more, in order of appearance
	Unmatched  []*Asset     // files whose names do not identify a shot
	CrossAlbum []CrossAlbum // reported only, sorted by shot
}

// versionKey identifies the files of one shot within one album.
type versionKey struct {
	album string
	shot  Shot
}

// versions keeps the files of every shot in order of appearance.
type versions struct {
	keys  []versionKey
	files map[versionKey]Group
}

// BuildGroups sorts files into the stacks they belong in. The gap is the longest pause in
// seconds between two frames of a sequence. It marks in-camera JPEGs on the given assets.
func BuildGroups(assets []*Asset, gap float64) Grouping {
	var result Grouping
	shots := versions{files: map[versionKey]Group{}}
	for _, a := range assets {
		if !a.HasShot {
			result.Unmatched = append(result.Unmatched, a)
			continue
		}
		key := versionKey{album: a.Album, shot: a.Shot}
		if _, seen := shots.files[key]; !seen {
			shots.keys = append(shots.keys, key)
		}
		shots.files[key] = append(shots.files[key], a)
	}
	result.Unmatched = append(result.Unmatched, shots.removeAmbiguous()...)
	for _, files := range shots.files {
		markCameraJPEGs(files)
	}
	result.CrossAlbum = shots.crossAlbum()
	result.Groups = shots.merge(shots.sequences(gap))
	return result
}

// removeAmbiguous takes out the files of names without a counter that have several RAW files.
// These are different pictures with the same time, and nothing tells whose versions the other
// files are.
func (v *versions) removeAmbiguous() (removed []*Asset) {
	v.keys = slices.DeleteFunc(v.keys, func(key versionKey) bool {
		raws := 0
		for _, a := range v.files[key] {
			if a.Kind == KindRaw {
				raws++
			}
		}
		if key.shot.Counted || raws < 2 {
			return false
		}
		removed = append(removed, v.files[key]...)
		delete(v.files, key)
		return true
	})
	return removed
}

// markCameraJPEGs finds JPEGs written by the camera beside its RAW file. They are not
// exports of the RAW.
func markCameraJPEGs(files Group) {
	fromCamera := slices.ContainsFunc(files, func(a *Asset) bool {
		return a.Kind == KindRaw || a.Kind == KindDNG
	})
	if !fromCamera {
		return
	}
	for _, a := range files {
		if a.Kind == KindExport && a.BareName {
			a.Kind = KindCameraJPEG
		}
	}
}

func (v versions) crossAlbum() []CrossAlbum {
	albums := map[Shot][]string{}
	for _, key := range v.keys {
		albums[key.shot] = append(albums[key.shot], key.album)
	}
	var result []CrossAlbum
	for shot, names := range albums {
		if len(names) > 1 {
			slices.Sort(names)
			result = append(result, CrossAlbum{Shot: shot, Albums: names})
		}
	}
	slices.SortFunc(result, func(a, b CrossAlbum) int { return a.Shot.compare(b.Shot) })
	return result
}

// frame stands for one shot in sequence detection.
type frame struct {
	key      versionKey
	clock    time.Time // from the file name
	taken    time.Time // EXIF capture date, zero if there is none
	exposure float64
	ev       EV
}

// stream is a run of counters from one camera within an album.
type stream struct {
	album  string
	prefix string
	camera Camera
}

// sequences maps every shot that continues a sequence to the first shot of that sequence.
func (v versions) sequences(gap float64) map[versionKey]versionKey {
	streams := map[stream][]frame{}
	for _, key := range v.keys {
		if !key.shot.Counted {
			continue // nothing in the name says that two shots follow each other
		}
		files := v.files[key]
		best := representative(files)
		f := frame{key: key, clock: key.shot.clock(), exposure: best.Exposure, ev: best.EV}
		if best.HasCaptureDate {
			f.taken = best.Taken
		}
		for _, a := range files {
			if !f.ev.Known {
				f.ev = a.EV
			}
		}
		id := stream{album: key.album, prefix: key.shot.Prefix, camera: best.Camera}
		streams[id] = append(streams[id], f)
	}

	first := map[versionKey]versionKey{}
	for _, frames := range streams {
		slices.SortStableFunc(frames, func(a, b frame) int {
			return cmp.Or(cmp.Compare(a.key.shot.Counter, b.key.shot.Counter), a.clock.Compare(b.clock))
		})
		start := 0
		for i := 1; i < len(frames); i++ {
			if follows(frames[i-1], frames[i], gap) && !startsNewBracket(frames[start:i], frames[i].ev) {
				first[frames[i].key] = frames[start].key
			} else {
				start = i
			}
		}
	}
	return first
}

// representative returns the file closest to the camera original. Files of an unknown type
// or without a capture date are a last resort.
func representative(files Group) *Asset {
	best := files[0]
	for _, a := range files[1:] {
		if cmp.Or(
			compareBool(a.Kind != KindOther, best.Kind != KindOther),
			compareBool(a.HasCaptureDate, best.HasCaptureDate),
			cmp.Compare(a.Kind, best.Kind),
		) > 0 {
			best = a
		}
	}
	return best
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

// follows reports whether two frames have consecutive counters and both clocks say they
// were taken moments apart.
func follows(prev, next frame, gap float64) bool {
	if next.key.shot.Counter != prev.key.shot.Counter+1 {
		return false
	}
	if prev.taken.IsZero() || next.taken.IsZero() || prev.clock.IsZero() || next.clock.IsZero() {
		return false
	}
	allowed := gap + prev.exposure
	byEXIF := next.taken.Sub(prev.taken).Seconds()
	byName := next.clock.Sub(prev.clock).Seconds()
	// File names carry whole seconds, hence the extra second.
	return byEXIF >= 0 && byEXIF <= allowed && byName >= 0 && byName <= allowed+1
}

const (
	burstSpread   = 0.45 // exposures of a burst stay within this many EV
	bracketMargin = 0.15 // tolerance for a base exposure that moves between brackets
)

// startsNewBracket reports whether an exposure restarts a bracket. In the common orders
// every frame after the first widens the exposure range. A frame that lands back inside
// the range is taken as the first of the next bracket.
func startsNewBracket(sequence []frame, ev EV) bool {
	var known []float64
	for _, f := range sequence {
		if f.ev.Known {
			known = append(known, f.ev.Value)
		}
	}
	if !ev.Known || len(known) < 2 {
		return false
	}
	low, high := slices.Min(known), slices.Max(known)
	if high-low <= burstSpread {
		return false
	}
	return low-bracketMargin <= ev.Value && ev.Value <= high+bracketMargin
}

// merge joins the files of every sequence and drops groups of one file.
func (v versions) merge(first map[versionKey]versionKey) []Group {
	joined := versions{files: map[versionKey]Group{}}
	for _, key := range v.keys {
		target, continues := first[key]
		if !continues {
			target = key
		}
		if _, seen := joined.files[target]; !seen {
			joined.keys = append(joined.keys, target)
		}
		joined.files[target] = append(joined.files[target], v.files[key]...)
	}
	var groups []Group
	for _, key := range joined.keys {
		if files := joined.files[key]; len(files) > 1 {
			groups = append(groups, files)
		}
	}
	return groups
}
