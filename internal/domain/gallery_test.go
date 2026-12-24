package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestGallery(t *testing.T) {
	t.Parallel()
	const hdr, pano = `{"XMP-aux:IsMergedHDR": true}`, `{"XMP-aux:IsMergedPanorama": true}`
	raw := photo{name: shotOne + ".rw2"}
	export, dng := photo{name: shotOne + "-a.jxl"}, photo{name: shotOne + "-DxO.dng"}
	stacked := func(cover photo, list ...photo) []Stack {
		for i := range list {
			list[i].stack = "s"
		}
		return []Stack{{ID: "s", Cover: cover.source().ID, Assets: idsOf(list)}}
	}
	single := func(name, tags string) photo { return photo{name: name, tags: tags} }

	tests := []struct {
		name                   string
		photos                 []photo
		cover                  *photo // of the existing stack with all photos, nil if there is none
		foreign                bool   // it has another file too
		edited, hdr, panoramas string
	}{
		{name: "export of a RAW file", photos: []photo{raw, export}, edited: export.name},
		{name: "export of a DNG", photos: []photo{dng, {name: shotOne + "-b.jpeg"}}, edited: shotOne + "-b.jpeg"},
		{name: "final export", photos: []photo{raw, {name: shotOne + "_final.jpg"}}, edited: shotOne + "_final.jpg"},
		{name: "converted only", photos: []photo{raw, dng}},
		{name: "other format", photos: []photo{raw, {name: shotOne + "-a.tif"}}},
		{name: "JPEG of the camera", photos: []photo{raw, {name: shotOne + ".jpg"}}},
		{name: "exports without a source", photos: []photo{export, {name: shotOne + "-b.jpg"}}},
		{name: "existing stack", photos: []photo{raw, export}, cover: &export, edited: export.name},
		{name: "cover chosen by the owner", photos: []photo{raw, export}, cover: &raw},
		{name: "stack with another file", photos: []photo{raw, export}, cover: &export, foreign: true},
		{name: "HDR by its name", photos: []photo{raw, {name: shotOne + "-HDR.dng"}}, hdr: shotOne + "-HDR.dng"},
		{
			name: "HDR by its tags", photos: []photo{raw, {name: shotOne + "-x.dng", tags: hdr}, export},
			edited: export.name, hdr: export.name,
		},
		{
			name: "HDR panorama with an export", photos: []photo{raw, {name: shotOne + "-HDR-Pano.dng"}, export},
			edited: export.name, hdr: export.name, panoramas: export.name,
		},
		{name: "panorama by its tags", photos: []photo{raw, {name: shotOne + "-x.dng", tags: pano}}, panoramas: shotOne + "-x.dng"},
		{name: "part of a word", photos: []photo{raw, {name: shotOne + "-hdr5 panoramic.dng"}}},
		{name: "merged file alone", photos: []photo{single("HDR.dng", hdr), single("P.dng", pano)}, hdr: "HDR.dng", panoramas: "P.dng"},
		{name: "phone photo alone", photos: []photo{single("20210906_120000_HDR.jpg", `{}`)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			photos := slices.Clone(tt.photos)
			var stacks []Stack
			if tt.cover != nil {
				stacks = stacked(*tt.cover, photos...)
				if tt.foreign {
					stacks[0].Assets = append(stacks[0].Assets, "foreign")
				}
			}
			files := assets(photos...)
			got := NewGallery(files, stacks, Plan(BuildGroups(files, Rules{Gap: 2}).Groups, stacks, CoverRules{}, false), nil)
			for topic, want := range map[Topic]string{TopicEdited: tt.edited, TopicHDR: tt.hdr, TopicPanoramas: tt.panoramas} {
				if names := namesIn(got.Photos[topic]); names != want {
					t.Errorf("%s = %q, want %q", topic, names, want)
				}
			}
		})
	}
}

func namesIn(photos []*Asset) string {
	names := make([]string, 0, len(photos))
	for _, a := range photos {
		names = append(names, a.Name)
	}
	return strings.Join(names, " ")
}

func TestGalleryHasFoundPanoramas(t *testing.T) {
	t.Parallel()
	files := assets(sweep(5, false)...)
	rules := turned(0, 0.25, 0.5, 0.75, 1)
	got := NewGallery(files, nil, Plan(BuildGroups(files, rules).Groups, nil, CoverRules{}, false), nil)
	if names := namesIn(got.Photos[TopicPanoramas]); names != files[2].Name {
		t.Errorf("panoramas = %q, want the middle frame %q", names, files[2].Name)
	}
}

func TestOutdatedPhotos(t *testing.T) {
	t.Parallel()
	const read = `{}`
	old, newer := photo{name: shotOne + "-a.jxl", stack: "s"}, photo{name: shotOne + "-b.jxl", modified: "2026-01-01T00:00:00Z"}
	raw := photo{name: shotOne + ".rw2", stack: "s"}
	single, unread := photo{name: shotTwo + "-a.jxl", tags: read}, photo{name: "20210906-130000-P1000070.jxl"}
	other := photo{name: "20210906-140000-P1000080.jxl", stack: "o", tags: read}
	files := assets(raw, old, newer, single, unread, other)
	stacks := []Stack{
		{ID: "s", Cover: files[1].ID, Assets: []string{files[0].ID, files[1].ID}},
		{ID: "o", Cover: files[5].ID, Assets: []string{files[5].ID, "elsewhere"}},
	}
	actions := Plan(BuildGroups(files, Rules{Gap: 2}).Groups, stacks, CoverRules{}, false)
	got := NewGallery(files, stacks, actions, nil)
	ids := []string{"elsewhere"}
	for _, file := range files {
		ids = append(ids, file.ID)
	}
	want := []*Asset{files[0], files[1], files[3]} // the RAW file, the old cover and the export without a stack
	if photos := got.Outdated(TopicEdited, ids); !slices.Equal(photos, want) {
		t.Errorf("outdated = %q, want %q", namesIn(photos), namesIn(want))
	}

	merged := assets(photo{name: shotOne + ".dng", tags: `{"XMP-aux:IsMergedHDR": true}`})
	alone := NewGallery(merged, nil, nil, nil)
	if n := len(alone.Outdated(TopicHDR, []string{merged[0].ID})); n != 0 {
		t.Error("a photo that belongs in the album is outdated")
	}

	// A restack replaces a stack. Its files are free, or in new stacks.
	pair := assets(raw, old)
	replaced := []Stack{{ID: "s", Cover: pair[1].ID, Assets: []string{pair[0].ID, pair[1].ID}}}
	unit := Restack{Stacks: replaced, Loose: pair}
	if got := NewGallery(pair, replaced, nil, []Restack{unit}); got.covers[pair[1].ID] {
		t.Error("the cover of a replaced stack still counts")
	}
}
