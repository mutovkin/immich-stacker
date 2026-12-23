package immichtest

import (
	"fmt"
	"slices"
	"time"
)

// Root is the folder that holds the simulated library.
const Root = "/mnt/photos"

// Album is an album of the simulated library. Its name tests letters outside ASCII.
const Album = "2021/2021-09-06 - Größe"

// Photo describes one file of a simulated library.
type Photo struct {
	Name     string
	Folder   string    // below the root; Album if empty
	Taken    time.Time // zero for a file without EXIF data
	Exposure any       // text or number, as the API sends it
	Model    string
	Modified time.Time
}

// JSON returns the photo as the API describes it. Its ID is derived from its path.
func (p Photo) JSON() map[string]any {
	if p.Folder == "" {
		p.Folder = Album
	}
	if p.Modified.IsZero() {
		p.Modified = time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	}
	asset := map[string]any{
		"id":               p.Folder + "/" + p.Name,
		"libraryId":        "photos",
		"originalFileName": p.Name,
		"originalPath":     Root + "/" + p.Folder + "/" + p.Name,
		"fileModifiedAt":   p.Modified.Format(time.RFC3339Nano),
		"localDateTime":    "2026-01-01T00:00:00.000Z",
		"isTrashed":        false,
		"isOffline":        false,
	}
	if !p.Taken.IsZero() {
		asset["exifInfo"] = map[string]any{
			"dateTimeOriginal": p.Taken.Format("2006-01-02T15:04:05.000-07:00"),
			"exposureTime":     p.Exposure,
			"fNumber":          5.6,
			"iso":              200,
			"make":             "Panasonic",
			"model":            p.Model,
		}
	}
	return asset
}

// builder collects photos. Every shot gets the next minute and a new range of counters.
type builder struct {
	assets []map[string]any
	shots  int
}

// sequence adds RAW frames 0.2 seconds apart, one per exposure, and returns their names
// without extension.
func (b *builder) sequence(exposures ...any) []string {
	b.shots++
	start := time.Date(2021, 9, 6, 8, b.shots, 0, 0, time.UTC)
	stems := make([]string, 0, len(exposures))
	for i, exposure := range exposures {
		taken := start.Add(time.Duration(i) * 200 * time.Millisecond)
		stem := fmt.Sprintf("%s-P%07d", taken.Format("20060102-150405"), 1000000+100*b.shots+i)
		stems = append(stems, stem)
		b.add(Photo{Name: stem + ".rw2", Taken: taken, Exposure: exposure, Model: "DC-G9"})
	}
	return stems
}

// version adds an edited file of the current shot.
func (b *builder) version(name, folder string, modifiedDay int) {
	b.add(Photo{
		Name: name, Folder: folder, Model: "DC-G9", Exposure: "1/60",
		Taken:    time.Date(2021, 9, 6, 8, b.shots, 0, 0, time.UTC),
		Modified: time.Date(2026, 1, modifiedDay, 0, 0, 0, 0, time.UTC),
	})
}

func (b *builder) add(p Photo) { b.assets = append(b.assets, p.JSON()) }

// Library returns an invented library with at least one case of every rule and every plan.
func Library() ([]map[string]any, []Stack) {
	const processed = Album + "/DxO"
	var b builder
	var stacks []Stack
	id := func(name string) string { return Album + "/" + name }

	// Versions of one shot, enough of them for several result pages.
	for i := range 30 {
		stem := b.sequence("1/60")[0]
		b.version(stem+".jpg", "", 1)
		b.version(stem+"-DxO_DeepPRIME.dng", processed, 1)
		switch i % 3 {
		case 0:
			b.version(stem+"-DxO_DeepPRIME_final.jxl", processed, 1)
			b.version(stem+"-Übersicht.jpg", processed, 2)
		case 1:
			b.version(stem+"-HDR.dng", "", 1)
		}
	}
	// Brackets with odd and even numbers of frames, repeated brackets and bursts.
	b.sequence("1/100", "1/50", "1/200", "1/25", "1/400")
	b.sequence("1/100", "1/50")
	b.sequence("1/125", "1/60", "1/250", "1/30")
	b.sequence("1/160", "1/80", "1/320", "1/40", "1/640", "1/20")
	b.sequence("1/100", "1/50", "1/200", "1/100", "1/50", "1/200")
	b.sequence("1/60", "1/60", "1/60", "1/60")
	b.sequence(0.5, 1, 0.25)
	b.sequence("0.5", nil, "1/8")
	for _, stem := range b.sequence("1/100", "1/50", "1/200", "1/25")[1:3] {
		b.version(stem+"-DxO_DeepPRIME.dng", processed, 1)
	}

	// Existing stacks: right, another cover, too small, and mixed with an unrelated file.
	pair := func() (raw, export string) {
		stem := b.sequence("1/60")[0]
		b.version(stem+"-a.jxl", "", 1)
		return id(stem + ".rw2"), id(stem + "-a.jxl")
	}
	raw, export := pair()
	stacks = append(stacks, Stack{ID: "right", Cover: export, Assets: []string{raw, export}})
	raw, export = pair()
	stacks = append(stacks, Stack{ID: "other-cover", Cover: raw, Assets: []string{raw, export}})
	raw, _ = pair()
	stacks = append(stacks, Stack{ID: "mixed", Cover: raw, Assets: []string{raw, "unrelated"}})
	frames := b.sequence("1/100", "1/50", "1/200", "1/25")
	stacks = append(
		stacks,
		Stack{ID: "small-2", Cover: id(frames[3] + ".rw2"), Assets: []string{id(frames[2] + ".rw2"), id(frames[3] + ".rw2")}},
		Stack{ID: "small-1", Cover: id(frames[0] + ".rw2"), Assets: []string{id(frames[0] + ".rw2"), id(frames[1] + ".rw2")}},
	)
	b.sequence("1/60", "1/60") // a change planned after the regroup

	// Files that are left alone.
	b.add(Photo{Name: "DSCF1799.jpg"})
	b.add(Photo{Name: "19991011-122330.jpg"})
	for i := range 3 {
		b.add(Photo{Name: fmt.Sprintf("2005010%d-120000-IMG_100%d.jpg", i+1, i)})
	}
	stem := b.sequence("1/60")[0]
	b.version(stem+".jpg", "2021/Zweites Album", 1)
	for _, state := range []string{"isTrashed", "isOffline"} {
		gone := Photo{Name: stem + "-" + state + ".jxl"}.JSON()
		gone[state] = true
		b.assets = append(b.assets, gone)
	}
	other := Photo{Name: stem + "-other.jxl"}.JSON()
	other["libraryId"] = "other"
	b.assets = append(b.assets, other, b.assets[0]) // the last one is a repeated asset
	return b.assets, slices.Clip(stacks)
}
