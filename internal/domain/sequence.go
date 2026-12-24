package domain

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// frame stands for one shot in the detection of sequences and panoramas.
type frame struct {
	key      versionKey
	files    Group     // without panoramas
	merged   Group     // panoramas that are named after this frame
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

// streams sorts the shots by camera.
func (r Rules) streams(shots versions) map[stream][]frame {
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
	return streams
}

// sequences joins the shots of every sequence.
func (r Rules) sequences(streams map[stream][]frame, joined joins) {
	for _, frames := range streams {
		slices.SortStableFunc(frames, func(a, b frame) int {
			return cmp.Or(
				cmp.Compare(a.number, b.number), a.clock.Compare(b.clock),
				cmp.Compare(len(a.key.shot.Copy), len(b.key.shot.Copy)), cmp.Compare(a.key.shot.Copy, b.key.shot.Copy),
			)
		})
		// A version with a number in its name is a shot of its own with the tags of the first one. The
		// shortest name is the original. Later, the camera can use the same number for another picture.
		frames = slices.CompactFunc(slices.Clone(frames), func(a, b frame) bool {
			return a.number > 0 && a.number == b.number && a.taken.Sub(b.taken).Abs() < time.Minute
		})
		start := 0
		for i := 1; i < len(frames); i++ {
			if r.continues(frames[start:i], frames[i]) {
				joined.add(frames[start].key, frames[i].key)
			} else {
				start = i
			}
		}
	}
}

// numbered reports whether the camera or the name gives the shot a number. Without one, nothing says
// which shots are next to each other.
func (f frame) numbered() bool { return f.number > 0 || f.key.shot.Counted }

// newFrame describes a shot by its best files. It returns false if there is no file from the
// camera, or none with tags although the rules need them.
func (r Rules) newFrame(key versionKey, files Group) (frame, Camera, bool) {
	f := frame{key: key, clock: key.shot.clock()}
	for _, a := range files {
		if a.Capture != nil && a.Capture.Panorama {
			f.merged = append(f.merged, a)
		} else {
			f.files = append(f.files, a)
		}
	}
	if len(f.files) == 0 {
		return frame{}, Camera{}, false
	}
	best := representative(f.files)
	f.exposure, f.ev = best.Exposure, best.EV
	if best.HasCaptureDate {
		f.taken = best.Taken
	}
	for _, a := range f.files {
		if !f.ev.Known {
			f.ev = a.EV
		}
	}
	if r.CameraTags {
		capture := bestCapture(f.files)
		if capture == nil || capture.Drive == driveUnknown && slices.ContainsFunc(f.files, unreadOriginal) {
			return frame{}, Camera{}, false
		}
		f.capture = *capture
	}
	f.number = f.capture.FileNumber
	if key.shot.Counted {
		f.number = key.shot.Counter
	}
	return f, best.Camera, true
}

// unreadOriginal reports whether a file with the tags of the camera was not read. It may say more than
// the others. A DNG keeps these tags when a program converts the RAW file.
func unreadOriginal(a *Asset) bool {
	return a.Capture == nil && (a.Kind == KindRaw || format(a.Name) == "dng")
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
	a, b := prev.capture, next.capture
	if a.Drive != b.Drive || prev.numbered() != next.numbered() {
		return false
	}
	step := steps(prev.number, next.number)
	if !prev.numbered() && a.Drive == driveBracket {
		step = 1 // the offsets and the pause tell enough
	}
	if step < 1 {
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
		return !restartsBracket(sequence, b.Offset) && near(prev, next, r.Gap+darkFrames*prev.exposure)
	case driveSingle:
		return r.quick(prev, next)
	}
	if r.CameraTags && !prev.differs(next) && !r.quick(prev, next) {
		return false // nothing shows a bracket, so these are single shots
	}
	return follows(prev, next, r.Gap) && !startsNewBracket(sequence, next.ev)
}

// differs reports whether two frames have different exposures, as those of a bracket do.
func (f frame) differs(next frame) bool {
	return f.ev.Known && next.ev.Known && math.Abs(f.ev.Value-next.ev.Value) > burstSpread
}

// restartsBracket reports whether an exposure offset begins another bracket. That is one that the
// sequence has already, or none after both a shorter and a longer exposure: cameras take the frame
// without an offset first or between the two.
func restartsBracket(sequence []frame, offset float64) bool {
	shorter, longer := false, false
	for _, f := range sequence {
		if f.capture.Offset == offset {
			return true
		}
		shorter = shorter || f.capture.Offset < 0
		longer = longer || f.capture.Offset > 0
	}
	return offset == 0 && shorter && longer
}

// quick reports whether the pause between two frames is within the limit for single shots. It
// lasts from the end of one exposure to the start of the next. If neither the drive nor the exact time is
// known, two frames of the same second are close enough. The stated exposure can be a little longer than
// the real one, so the frames may seem to overlap. If they overlap by more than the limit, their
// times are wrong and prove nothing.
func (r Rules) quick(prev, next frame) bool {
	from, to := prev.capture.Taken, next.capture.Taken
	switch {
	case r.QuickShotPause <= 0:
		return false
	case prev.capture.Drive == driveUnknown && (!prev.capture.Exact || !next.capture.Exact):
		return prev.taken.Truncate(time.Second).Equal(next.taken.Truncate(time.Second))
	case !prev.capture.Exact || !next.capture.Exact || to.Before(from):
		return false
	case to.Equal(from):
		// Some cameras write two files of one exposure, such as the high resolution mode of Panasonic.
		// A clock that was never set gives every file the same full second, which proves nothing.
		return from.Nanosecond() != 0
	}
	exposure := time.Duration(prev.exposure * float64(time.Second))
	return (to.Sub(from) - exposure).Abs() <= r.QuickShotPause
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
