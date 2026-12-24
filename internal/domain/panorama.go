package domain

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// panoramas joins every merged panorama with the frames it was made from. Lightroom records three
// of them: the panorama is named after one, has the capture time of the last one, and keeps the
// document of the first one. In a panorama of brackets, each of the three can be any frame of its
// bracket. All frames in between belong to the panorama, and the brackets are complete already.
func (r Rules) panoramas(streams map[stream][]frame, joined joins) {
	for id, frames := range streams {
		frames = inOrder(id, frames)
		for i, f := range frames {
			for _, panorama := range f.merged {
				for _, source := range r.sources(frames, i, panorama.Capture) {
					joined.add(f.key, source.key)
				}
			}
		}
	}
}

// inOrder returns the frames as the camera took them.
func inOrder(id stream, frames []frame) []frame {
	return slices.SortedStableFunc(slices.Values(frames), func(a, b frame) int {
		if id.byName {
			return cmp.Or(cmp.Compare(a.number, b.number), a.clock.Compare(b.clock))
		}
		return cmp.Or(a.clock.Compare(b.clock), cmp.Compare(a.number, b.number))
	})
}

// sources returns the frames of a panorama that is named after one of the frames. It returns none
// if a pause between them is too long, because then one of the ends must be wrong.
func (r Rules) sources(frames []frame, named int, panorama *Capture) []frame {
	low, high := named, named
	for _, i := range []int{firstSource(frames, panorama), lastSource(frames, panorama)} {
		if i >= 0 {
			low, high = min(low, i), max(high, i)
		}
	}
	for i := low; i < high; i++ {
		if !near(frames[i], frames[i+1], r.PanoramaGap.Seconds()+darkFrames*frames[i].exposure) {
			return nil
		}
	}
	return frames[low : high+1]
}

// firstSource returns the index of the frame whose document or name the panorama keeps, or -1 if
// there is none or more than one.
func firstSource(frames []frame, panorama *Capture) int {
	if i := only(frames, func(a *Asset) bool {
		return panorama.Document != "" && a.Capture != nil && a.Capture.Document == panorama.Document
	}); i >= 0 {
		return i
	}
	return only(frames, func(a *Asset) bool {
		return sameName(a.Name, panorama.SourceName)
	})
}

// aNumber is what a name must have to stand for one picture. HDR.dng could be any.
var aNumber = regexp.MustCompile(`\d{3}`)

// sameName reports whether one name contains the other as whole parts, without extensions. A
// source P1000001.RW2 can have got a longer name since, and the source of a panorama can be a
// conversion that was deleted.
func sameName(a, b string) bool {
	if !aNumber.MatchString(stem(a)) || !aNumber.MatchString(stem(b)) {
		return false
	}
	a, b = "-"+stem(a)+"-", "-"+stem(b)+"-"
	return strings.Contains(a, b) || strings.Contains(b, a)
}

func only(frames []frame, matches func(*Asset) bool) int {
	found := -1
	for i, f := range frames {
		if !slices.ContainsFunc(f.files, matches) {
			continue
		}
		if found >= 0 {
			return -1
		}
		found = i
	}
	return found
}

func stem(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, path.Ext(name)))
}

// sameTime is the largest difference between the time of a panorama and that of its last frame.
// Lightroom adds a digit to the fraction of the second, which is a tenth if there was none.
const sameTime = 150 * time.Millisecond

// lastSource returns the index of the frame with the capture time of the panorama, or -1.
func lastSource(frames []frame, panorama *Capture) int {
	found, smallest := -1, sameTime+1
	for i, f := range frames {
		if f.capture.Taken.IsZero() || panorama.Taken.IsZero() {
			continue
		}
		if difference := f.capture.Taken.Sub(panorama.Taken).Abs(); difference < smallest {
			found, smallest = i, difference
		}
	}
	return found
}
