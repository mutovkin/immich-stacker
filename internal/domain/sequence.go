package domain

import (
	"cmp"
	"slices"
	"time"
)

// frame stands for one shot in sequence detection.
type frame struct {
	key      versionKey
	number   uint64    // counter from the file name, or else the file number of the camera
	clock    time.Time // from the file name
	taken    time.Time // EXIF capture date, zero if there is none
	exposure float64
	ev       EV
	capture  Capture
}

// stream is a run of counters from one camera within an album.
type stream struct {
	album  string
	prefix string
	camera Camera
	serial string
	byName bool // whether the number comes from the file name
}

// sequences maps every shot that continues a sequence to the first shot of that sequence.
func (r Rules) sequences(shots versions) map[versionKey]versionKey {
	streams := map[stream][]frame{}
	for _, key := range shots.keys {
		f, camera, ok := r.newFrame(key, shots.files[key])
		if !ok {
			continue
		}
		id := stream{
			album: key.album, prefix: key.shot.Prefix, camera: camera,
			serial: f.capture.Serial, byName: key.shot.Counted,
		}
		streams[id] = append(streams[id], f)
	}

	first := map[versionKey]versionKey{}
	for _, frames := range streams {
		slices.SortStableFunc(frames, func(a, b frame) int {
			return cmp.Or(cmp.Compare(a.number, b.number), a.clock.Compare(b.clock))
		})
		start := 0
		for i := 1; i < len(frames); i++ {
			if r.continues(frames[start:i], frames[i]) {
				first[frames[i].key] = frames[start].key
			} else {
				start = i
			}
		}
	}
	return first
}

// newFrame describes a shot by its best files. It returns false for a shot that cannot be part
// of a sequence, because nothing says which shots are next to it.
func (r Rules) newFrame(key versionKey, files Group) (frame, Camera, bool) {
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
	if r.CameraTags {
		capture := bestCapture(files)
		if capture == nil {
			return frame{}, Camera{}, false
		}
		f.capture = *capture
	}
	f.number = f.capture.FileNumber
	if key.shot.Counted {
		f.number = key.shot.Counter
	}
	return f, best.Camera, key.shot.Counted || f.number > 0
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

// bestCapture returns the capture of the file closest to the camera original that knows the drive
// mode, or any other one, or nil if no file of the shot was read.
func bestCapture(files Group) *Capture {
	var best *Asset
	for _, a := range files {
		if a.Capture == nil {
			continue
		}
		if best == nil || cmp.Or(
			compareBool(a.Capture.Drive != driveUnknown, best.Capture.Drive != driveUnknown),
			cmp.Compare(a.Kind, best.Kind),
		) > 0 {
			best = a
		}
	}
	if best == nil {
		return nil
	}
	return best.Capture
}

// Cameras number a file with its folder, from 100, and four digits from 0001 to 9999. The digits go
// on when a new folder begins, as in 1197343 and 1207344.
const (
	filesPerFolder = 10000
	firstFolder    = 100
)

// steps returns how many files after the first number the second one is. It must not be smaller.
func steps(from, to uint64) uint64 {
	folder, file := from/filesPerFolder, from%filesPerFolder
	nextFolder, nextFile := to/filesPerFolder, to%filesPerFolder
	if folder < firstFolder || nextFolder != folder+1 {
		return to - from
	}
	if nextFile <= file {
		nextFile += filesPerFolder - 1 // there is no file 0000
	}
	return nextFile - file
}

// darkFrames is the pause that a camera needs after a long exposure, in exposure times. It takes
// a dark frame of the same length to remove noise. The largest pause seen was 2.3.
const darkFrames = 3

// seriesPause is the longest pause in seconds between two frames whose positions follow each
// other. A full buffer has delayed the next frame by 13 seconds. The limit only keeps frames
// apart that have fitting numbers by chance, for example after the counter was reset.
const seriesPause = 60

// continues reports whether a frame belongs to the sequence before it. What the camera says
// wins over times and exposures. Frames of which it says different things are not joined.
func (r Rules) continues(sequence []frame, next frame) bool {
	prev := sequence[len(sequence)-1]
	step := steps(prev.number, next.number)
	a, b := prev.capture, next.capture
	if step < 1 || a.Drive != b.Drive {
		return false
	}
	if a.Drive == driveSeries {
		// Frames can be missing, because their files were deleted.
		pause := r.Gap
		if step == 1 {
			pause = seriesPause
		}
		return a.Series == b.Series && b.Position == a.Position+step &&
			near(prev, next, pause+darkFrames*prev.exposure)
	}
	if step > 1 {
		return false
	}
	switch a.Drive {
	case driveBracket:
		repeated := slices.ContainsFunc(sequence, func(f frame) bool { return f.capture.Offset == b.Offset })
		return !repeated && near(prev, next, r.Gap+darkFrames*prev.exposure)
	case driveSingle:
		return r.quick(prev, next)
	default:
		return follows(prev, next, r.Gap) && !startsNewBracket(sequence, next.ev)
	}
}

// quick reports whether the pause between two frames is within the limit for single shots. It
// lasts from the end of one exposure to the start of the next.
func (r Rules) quick(prev, next frame) bool {
	from, to := prev.capture.Taken, next.capture.Taken
	if r.QuickShotPause <= 0 || from.IsZero() || to.Before(from) {
		return false
	}
	exposure := time.Duration(prev.exposure * float64(time.Second))
	return to.Sub(from)-exposure <= r.QuickShotPause
}

// near reports whether one of the clocks says that two frames were taken within this many
// seconds. One is enough, because programs that correct the time zone have changed single files
// of a sequence.
func near(prev, next frame, seconds float64) bool {
	return within(prev.taken, next.taken, seconds) ||
		within(prev.clock, next.clock, seconds+1) // file names carry whole seconds
}

func within(from, to time.Time, seconds float64) bool {
	pause := to.Sub(from).Seconds()
	return !from.IsZero() && !to.IsZero() && pause >= 0 && pause <= seconds
}

// follows reports whether both clocks say that two frames were taken moments apart.
func follows(prev, next frame, gap float64) bool {
	allowed := gap + prev.exposure
	return within(prev.taken, next.taken, allowed) &&
		within(prev.clock, next.clock, allowed+1) // file names carry whole seconds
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
