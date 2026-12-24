package domain

import (
	"cmp"
	"slices"
)

// Conversion is the newest file that DxO PureRAW made of a shot.
type Conversion struct {
	File    *Asset
	Raw     *Asset // the file to convert again, nil if there is none
	Version int
}

// Outdated returns the shots whose newest PureRAW file is from before the version, in order of path.
// If the name of a file does not tell its shot, the file stands for itself.
func Outdated(assets []*Asset, version int) []Conversion {
	shots := newVersions(assets)
	alone := shots.removeAmbiguous()
	for _, a := range assets {
		if !a.HasShot {
			alone = append(alone, a)
		}
	}
	var found []Conversion
	add := func(files Group) {
		if newest := files.conversion(); newest.Version > 0 && newest.Version < version {
			found = append(found, newest)
		}
	}
	for _, files := range shots.files {
		add(files)
	}
	for _, a := range alone {
		add(Group{a})
	}
	slices.SortFunc(found, func(a, b Conversion) int { return cmp.Compare(a.path(), b.path()) })
	return found
}

// conversion returns the newest PureRAW file. Its version is zero if there is none.
func (g Group) conversion() Conversion {
	var newest Conversion
	for _, a := range slices.SortedFunc(slices.Values(g), func(a, b *Asset) int { return cmp.Compare(a.Path, b.Path) }) {
		if newest.Raw == nil && a.Kind == KindRaw {
			newest.Raw = a
		}
		if a.Capture != nil && a.Capture.PureRAW > newest.Version {
			newest.File, newest.Version = a, a.Capture.PureRAW
		}
	}
	return newest
}

func (c Conversion) path() string {
	if c.Raw != nil {
		return c.Raw.Path
	}
	return c.File.Path
}
