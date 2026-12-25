package app

import (
	"iter"
	"maps"
	"slices"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// history is what the journals know about stacks. An undo creates a stack again under a new ID, so
// older journals need it to find their stacks.
type history struct {
	successor   map[string]string                // new ID of a stack that an undo created again
	undone      map[string]string                // stacks that an undo removed if they are gone, with their files
	predecessor map[string]string                // the other way round
	created     map[string]bool                  // stacks that a run or an undo created
	replaced    map[string]bool                  // stacks that a run removed
	nameless    bool                             // a run removed stacks, but its older journal has no IDs
	damaged     bool                             // a journal cannot be read
	made        map[string]*made                 // stacks that a run created, by their first ID
	journals    int                              // number of journals
	panoramas   map[string][]string              // files of the stacks that a run found by their pictures, by their first ID
	albums      map[[2]string]string             // last album that was filled for a topic and a name in the settings
	photos      map[string]map[string]membership // what the tool did last with a photo, by the album
	unsure      map[string]bool                  // removed stacks that may have been created again, but nobody noted the new ID
}

// outcomes yields the entries that count, newest first. A line that announces a change does only if no
// other one follows, because the program ended.
func outcomes(entries []ports.Entry) iter.Seq[ports.Entry] {
	return func(yield func(ports.Entry) bool) {
		for i, entry := range slices.Backward(entries) {
			if (!entry.Begun || i == len(entries)-1) && !yield(entry) {
				return
			}
		}
	}
}

// made is a stack as a run left it.
type made struct {
	files  string
	covers []string // those that the tool gave it and no undo took back, the last one counts
	undone string   // cover that the last undo took back
}

// setCover notes a cover that a run gave the stack.
func (m *made) setCover(id string) { m.covers, m.undone = append(m.covers, id), "" }

// undoCover notes a change of an undo, which can also bring back what another undo has taken back.
func (m *made) undoCover(entry ports.Entry) {
	last := len(m.covers) - 1
	switch {
	case m.undone != "" && entry.NewCover == m.undone:
		m.setCover(entry.NewCover)
	case last >= 0 && entry.OldCover == m.covers[last]:
		m.covers, m.undone = m.covers[:last], entry.OldCover
	}
}

// readHistory reads all journals. One that is damaged is reported and left out.
func (s Service) readHistory() *history {
	h := &history{
		successor: map[string]string{}, predecessor: map[string]string{}, undone: map[string]string{},
		created: map[string]bool{}, unsure: map[string]bool{}, replaced: map[string]bool{}, made: map[string]*made{},
		panoramas: map[string][]string{}, albums: map[[2]string]string{}, photos: map[string]map[string]membership{},
	}
	for entries, err := range s.Journals.Journals() {
		if err != nil {
			s.Report.unreadableJournal(err)
			h.damaged = true // some stacks may be left alone
		}
		h.journals++
		for entry := range outcomes(entries) {
			h.add(entry)
		}
	}
	return h
}

// own tells what the tool knows about a stack that it made, or created again after an undo. A stack with
// other files was changed by somebody else, so it counts as made by hand.
func (h *history) own(stack domain.Stack) (domain.Made, bool) {
	m, ok := h.made[h.origin(stack.ID)]
	if !ok {
		return domain.Made{}, false
	}
	known := domain.Made{}
	if len(m.covers) > 0 {
		known.Cover = m.covers[len(m.covers)-1]
	}
	return known, m.files == fileKey(stack.Assets)
}

func (h *history) add(entry ports.Entry) {
	if entry.Created != "" {
		h.created[entry.Created] = true
		if entry.Replaces != "" {
			h.successor[entry.Replaces] = entry.Created
			h.predecessor[entry.Created] = entry.Replaces
		}
	}
	if entry.Replaces != "" {
		h.unsure[entry.Replaces] = entry.Begun || entry.Unknown
	}
	h.addMade(entry)
	h.addAlbum(entry)
	for _, old := range entry.Removed {
		if entry.Action == ports.ActionUndo { // also if it did not end properly
			h.undone[old.ID] = fileKey(old.Assets)
			continue
		}
		h.replaced[old.ID] = true
		h.nameless = h.nameless || old.ID == ""
	}
}

func (h *history) addMade(entry ports.Entry) {
	undo := entry.Action == ports.ActionUndo
	if !undo && entry.Created != "" && len(entry.Assets) > 0 { // older journals do not name the files
		m := &made{files: fileKey(entry.Assets)}
		if !entry.ChosenCover {
			m.setCover(entry.Assets[0])
		}
		h.made[entry.Created] = m
		if entry.Panorama {
			h.panoramas[entry.Created] = entry.Assets
		}
	}
	m, ok := h.made[h.origin(entry.Stack)]
	switch {
	case !ok || entry.Error != "":
	case undo:
		m.undoCover(entry)
	default:
		m.setCover(entry.NewCover)
	}
}

// current returns the ID that a stack has now.
func (h *history) current(id string) string { return follow(h.successor, id) }

// origin returns the ID that a stack had before undos created it again.
func (h *history) origin(id string) string { return follow(h.predecessor, id) }

func follow(links map[string]string, id string) string {
	for range len(links) { // a damaged journal must not lead into a circle
		next, ok := links[id]
		if !ok {
			break
		}
		id = next
	}
	return id
}

// sweeps are the panoramas that runs found by their pictures.
type sweeps struct {
	present, gone sharing
}

// sharing has the numbers of the panoramas of each file, by its ID.
type sharing map[string][]int

func (s sharing) both(a, b string) bool {
	return slices.ContainsFunc(s[a], func(number int) bool { return slices.Contains(s[b], number) })
}

// dissolved reports whether somebody took a panorama with both files apart. It does not count if another
// panorama with them is still there.
func (s sweeps) dissolved(a, b string) bool { return s.gone.both(a, b) && !s.present.both(a, b) }

// sweeps sorts the panoramas into those that are present and those whose stack is gone although no run
// replaced it.
func (h *history) sweeps(stacks []domain.Stack) sweeps {
	present := map[string]bool{}
	for _, stack := range stacks {
		present[h.origin(stack.ID)] = true
	}
	found := sweeps{present: sharing{}, gone: sharing{}}
	for number, id := range slices.Sorted(maps.Keys(h.panoramas)) {
		files := found.gone
		switch {
		case present[id]:
			files = found.present
		case h.replaced[h.current(id)]:
			continue
		}
		for _, file := range h.panoramas[id] {
			files[file] = append(files[file], number)
		}
	}
	return found
}
