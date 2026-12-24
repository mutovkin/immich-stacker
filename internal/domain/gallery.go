package domain

import (
	"cmp"
	"path"
	"slices"
	"strings"
)

// Topic is what the photos of an album have in common.
type Topic string

// The topics that can have an album.
const (
	TopicEdited    Topic = "edited"    // exports of RAW files and DNGs
	TopicHDR       Topic = "hdr"       // merged from several exposures
	TopicPanoramas Topic = "panoramas" // merged from several views, or found by their pictures
)

// Topics are all topics in the order of a report.
var Topics = []Topic{TopicEdited, TopicHDR, TopicPanoramas}

// Gallery tells which photos belong in an album once a plan was carried out.
type Gallery struct {
	Photos  map[Topic][]*Asset
	inScope map[string]*Asset
	covers  map[string]bool // covers of all stacks, by their ID
	grouped map[string]bool // files of the intended stacks, by their ID
}

// NewGallery chooses the photos for albums. Every stack is represented by its cover. The actions are those
// without the restacks.
func NewGallery(assets []*Asset, stacks []Stack, actions []Action, restacks []Restack) Gallery {
	g := Gallery{
		Photos: map[Topic][]*Asset{}, inScope: make(map[string]*Asset, len(assets)), covers: map[string]bool{}, grouped: map[string]bool{},
	}
	for _, a := range assets {
		g.inScope[a.ID] = a
	}
	existing, replaced := map[string]Stack{}, map[string]bool{}
	for _, stack := range stacks {
		existing[stack.ID] = stack
	}
	all := slices.Clone(actions)
	for _, unit := range restacks {
		all = append(all, unit.Actions...)
		for _, stack := range unit.Stacks {
			replaced[stack.ID] = true
		}
	}
	for _, action := range all {
		for _, file := range action.Group {
			g.grouped[file.ID] = true
		}
		if action.Verb == VerbConflict {
			continue // its stacks stay as they are
		}
		cover := action.shown(existing)
		g.covers[cover.ID] = true
		for _, topic := range action.Group.topics(cover) {
			g.Photos[topic] = append(g.Photos[topic], cover)
		}
		if action.Verb.Changes() {
			for _, id := range action.StackIDs {
				replaced[id] = true
			}
		}
	}
	for _, stack := range stacks {
		if !replaced[stack.ID] {
			g.covers[stack.Cover] = true
		}
	}
	for _, a := range assets {
		if !g.grouped[a.ID] && (a.StackID == "" || g.covers[a.ID]) {
			for _, topic := range a.mergedTopics() {
				g.Photos[topic] = append(g.Photos[topic], a)
			}
		}
	}
	for _, photos := range g.Photos {
		slices.SortFunc(photos, func(a, b *Asset) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.ID, b.ID)) })
	}
	return g
}

// Outdated returns the photos of an album that do not belong there any more, given the IDs of those in it.
// The cover of a stack stays, because only the settings may have changed. So does a file outside the scope,
// or one whose tags are not known in this run.
func (g Gallery) Outdated(topic Topic, ids []string) (photos []*Asset) {
	for _, id := range ids {
		a := g.inScope[id]
		if a == nil || g.covers[id] || slices.Contains(g.Photos[topic], a) || !g.grouped[id] && a.Capture == nil {
			continue
		}
		photos = append(photos, a)
	}
	return photos
}

// shown returns the file that the library shows for the stack, which can be the choice of the owner.
func (a Action) shown(existing map[string]Stack) *Asset {
	if a.Verb == VerbCoverDiffers {
		for _, file := range a.Group {
			if file.ID == existing[file.StackID].Cover {
				return file
			}
		}
	}
	return a.Cover
}

func (g Group) topics(cover *Asset) (topics []Topic) {
	export := cover.Kind == KindFinal || cover.Kind == KindExport
	if picture := format(cover.Name); export && (picture == "jxl" || picture == "jpg") && slices.ContainsFunc(g, (*Asset).isNegative) {
		topics = append(topics, TopicEdited)
	}
	if slices.ContainsFunc(g, func(a *Asset) bool { return a.Capture != nil && a.Capture.HDR || a.isCalled("hdr") }) {
		topics = append(topics, TopicHDR)
	}
	if g.Sweep() || slices.ContainsFunc(g, func(a *Asset) bool {
		return a.Capture != nil && a.Capture.Panorama || a.isCalled("pano", "panorama")
	}) {
		topics = append(topics, TopicPanoramas)
	}
	return topics
}

// mergedTopics returns the topics of a file without a stack. Phones write such words into names too, so only
// its tags count.
func (a *Asset) mergedTopics() (topics []Topic) {
	if a.Capture != nil && a.Capture.HDR {
		topics = append(topics, TopicHDR)
	}
	if a.Capture != nil && a.Capture.Panorama {
		topics = append(topics, TopicPanoramas)
	}
	return topics
}

// isNegative reports whether an export can be made from the file.
func (a *Asset) isNegative() bool { return a.Kind == KindRaw || format(a.Name) == "dng" }

// isCalled reports whether a part of the name is one of the words, as in A-HDR-Pano-2.dng.
func (a *Asset) isCalled(words ...string) bool {
	name := strings.ToLower(strings.TrimSuffix(a.Name, path.Ext(a.Name)))
	parts := strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune("-_ .", r) })
	return slices.ContainsFunc(parts, func(part string) bool { return slices.Contains(words, part) })
}
