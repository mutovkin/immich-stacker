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

// Rules are the choices for grouping shots.
type Rules struct {
	// Gap is the longest pause in seconds between two frames of a sequence, where the time
	// decides.
	Gap float64
	// CameraTags says that the tags of the files were read. Shots without any then stay out of
	// sequences.
	CameraTags bool
	// QuickShotPause is the longest pause between single shots of one sequence. With zero they
	// are never joined. It needs CameraTags.
	QuickShotPause time.Duration
	// Panoramas says whether a merged panorama is joined with its frames. It needs CameraTags.
	Panoramas bool
	// PanoramaGap is the longest pause between two frames of a panorama.
	PanoramaGap time.Duration
	// Sweeps are the limits for panoramas that are found by their pictures. It needs CameraTags and Shift.
	Sweeps Sweeps
	// Shift returns how the view moved between two files, or false if they cannot be compared.
	Shift func(from, to *Asset) (Shift, bool)
}

// Grouping is the result of BuildGroups.
type Grouping struct {
	Groups     []Group      // intended stacks of two files or more, in order of appearance
	Unmatched  []*Asset     // files whose names do not identify a shot
	CrossAlbum []CrossAlbum // reported only, sorted by shot
	Untagged   []*Asset     // files without the tags that the rules need
	Blind      int          // shots without a picture, which are in no panorama found by pictures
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

// newVersions leaves out the files whose names stand for no shot.
func newVersions(assets []*Asset) versions {
	shots := versions{files: map[versionKey]Group{}}
	for _, a := range assets {
		if !a.HasShot {
			continue
		}
		key := versionKey{album: a.Album, shot: a.Shot}
		if _, seen := shots.files[key]; !seen {
			shots.keys = append(shots.keys, key)
		}
		shots.files[key] = append(shots.files[key], a)
	}
	return shots
}

// BuildGroups sorts files into the stacks they belong in. It marks in-camera JPEGs and the
// positions of panoramas on the given assets.
func BuildGroups(assets []*Asset, rules Rules) Grouping {
	// In a fixed order, so that equal files are always chosen in the same way.
	assets = slices.SortedFunc(slices.Values(assets), func(a, b *Asset) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.ID, b.ID))
	})
	var result Grouping
	for _, a := range assets {
		if rules.CameraTags && a.Capture == nil {
			result.Untagged = append(result.Untagged, a)
		}
		if !a.HasShot {
			result.Unmatched = append(result.Unmatched, a)
		}
	}
	shots := newVersions(assets)
	result.Unmatched = append(result.Unmatched, shots.removeAmbiguous()...)
	for _, files := range shots.files {
		markCameraJPEGs(files)
	}
	result.CrossAlbum = shots.crossAlbum()
	streams, joined := rules.streams(shots), joins{}
	rules.sequences(streams, joined)
	result.Blind = rules.sweeps(streams, joined)
	if rules.CameraTags && rules.Panoramas {
		rules.panoramas(streams, joined)
	}
	result.Groups = shots.merge(joined)
	return result
}

// ambiguous reports whether the files belong to several pictures. That is so if a name with only a
// time or only a counter has several originals.
func ambiguous(shot Shot, files Group) bool {
	if shot.Counted && shot.Time != "" {
		return false
	}
	raws, negatives := 0, 0
	for _, a := range files {
		switch {
		case a.Kind == KindRaw:
			raws++
		case a.BareName && format(a.Name) == "dng": // from the camera, or converted from the RAW file
			negatives++
		}
	}
	return max(raws, negatives) > 1
}

// removeAmbiguous takes out the files of which nothing tells to what picture they belong.
func (v *versions) removeAmbiguous() (removed []*Asset) {
	v.keys = slices.DeleteFunc(v.keys, func(key versionKey) bool {
		if !ambiguous(key.shot, v.files[key]) {
			return false
		}
		removed = append(removed, v.files[key]...)
		delete(v.files, key)
		return true
	})
	return removed
}

// markCameraJPEGs finds JPEGs written by the camera beside its RAW file. They are not
// exports of the RAW. Often only a DNG made from the RAW file is left. Files in other formats, and those
// whose tags name an editing program, are exports whatever their name is.
func markCameraJPEGs(files Group) {
	fromCamera := slices.ContainsFunc(files, func(a *Asset) bool {
		return a.Kind == KindRaw || format(a.Name) == "dng"
	})
	if !fromCamera {
		return
	}
	for _, a := range files {
		edited := a.Capture != nil && a.Capture.Edited
		if a.Kind == KindExport && a.BareName && cameraFormats[format(a.Name)] && !edited {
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

// joins maps shots to an earlier member of the group that they belong to.
type joins map[versionKey]versionKey

// group returns the shot that stands for the group of a shot.
func (j joins) group(key versionKey) versionKey {
	for {
		next, ok := j[key]
		if !ok {
			return key
		}
		key = next
	}
}

// add puts two shots, and all that belong to them, into one group.
func (j joins) add(a, b versionKey) {
	if a, b = j.group(a), j.group(b); a != b {
		j[b] = a
	}
}

// merge joins the files of the shots that belong together and drops groups of one file.
func (v versions) merge(groups joins) []Group {
	joined := versions{files: map[versionKey]Group{}}
	for _, key := range v.keys {
		target := groups.group(key)
		if _, seen := joined.files[target]; !seen {
			joined.keys = append(joined.keys, target)
		}
		joined.files[target] = append(joined.files[target], v.files[key]...)
	}
	var result []Group
	for _, key := range joined.keys {
		if files := joined.files[key]; len(files) > 1 {
			result = append(result, files)
		}
	}
	return result
}
