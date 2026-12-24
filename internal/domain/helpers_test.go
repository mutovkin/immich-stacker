package domain

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"
	"time"
)

const testRoot = "/mnt/photos"

// photo describes a test file. Zero values stand for the usual case: a frame from a
// Panasonic DC-G9 in album 2021/Album, taken at 12:00:00 with 1/60 s, f/5.6 and ISO 200.
type photo struct {
	name      string
	sub       string  // subfolder below the album
	sec       float64 // capture time in seconds after 12:00
	shutter   string
	modified  string
	album     string
	stack     string
	model     string
	noModel   bool
	noCapture bool    // no EXIF data at all
	fileSec   float64 // file date in seconds, for photos without a capture date
	tags      string  // JSON object with the tags of a scan, empty for a file that was not scanned
	sidecar   string  // JSON object with the tags of the sidecar
	noSidecar bool    // the sidecar cannot be read
}

func (p photo) source() Source {
	if p.shutter == "" {
		p.shutter = "1/60"
	}
	if p.modified == "" {
		p.modified = "2025-09-01T00:00:00Z"
	}
	if p.album == "" {
		p.album = "2021/Album"
	}
	if p.model == "" && !p.noModel {
		p.model = "DC-G9"
	}
	folder := testRoot + "/" + p.album + "/"
	if p.sub != "" {
		folder += p.sub + "/"
	}
	src := Source{
		ID:         p.name + "@" + p.album,
		FileName:   p.name,
		Path:       folder + p.name,
		ModifiedAt: p.modified,
		StackID:    p.stack,
	}
	if p.noCapture {
		src.LocalDateTime = fmt.Sprintf("2026-01-01T00:00:%06.3fZ", p.fileSec)
		return src
	}
	src.LocalDateTime = fmt.Sprintf("2026-01-01T00:00:%06.3fZ", p.sec)
	src.DateTimeOriginal = fmt.Sprintf("2021-09-06T12:00:%06.3f+00:00", p.sec)
	src.ExposureTime = p.shutter
	src.FNumber = 5.6
	src.ISO = 200
	src.Make = "Panasonic"
	src.Model = p.model
	return src
}

func (p photo) asset() *Asset {
	asset := NewAsset(p.source(), testRoot, Names{})
	asset.SidecarUnread = p.noSidecar
	if p.tags != "" {
		var tags, sidecar map[string]jsontext.Value
		if err := json.Unmarshal([]byte(p.tags), &tags); err != nil {
			panic(err)
		}
		if err := json.Unmarshal([]byte(cmp.Or(p.sidecar, "null")), &sidecar); err != nil {
			panic(err)
		}
		asset.SetCapture(NewCapture(tags, sidecar))
	}
	return asset
}

func assets(photos ...photo) []*Asset {
	list := make([]*Asset, 0, len(photos))
	for _, p := range photos {
		list = append(list, p.asset())
	}
	return list
}

// frames returns consecutive RAW frames, one per shutter speed, step seconds apart.
func frames(first int, step float64, speeds ...string) []photo {
	list := make([]photo, 0, len(speeds))
	noon := time.Date(2021, 9, 6, 12, 0, 0, 0, time.UTC)
	for i, speed := range speeds {
		at := time.Duration(float64(i) * step * float64(time.Second))
		list = append(list, photo{
			name:    fmt.Sprintf("%s-P%07d.rw2", noon.Add(at).Format("20060102-150405"), first+i),
			sec:     float64(i) * step,
			shutter: speed,
		})
	}
	return list
}

func sizes(groups []Group) []int {
	list := make([]int, 0, len(groups))
	for _, g := range groups {
		list = append(list, len(g))
	}
	slices.Sort(list)
	return list
}

func wantSizes(t *testing.T, got []Group, want ...int) {
	t.Helper()
	if s := sizes(got); !slices.Equal(s, want) {
		t.Fatalf("group sizes = %v, want %v", s, want)
	}
}

func wantCover(t *testing.T, groups []Group, want string) {
	t.Helper()
	if len(groups) != 1 {
		t.Fatalf("got %d groups, want 1", len(groups))
	}
	if got := groups[0].Cover(CoverRules{}).Name; got != want {
		t.Errorf("cover = %q, want %q", got, want)
	}
}
