package app

import (
	"iter"
	"slices"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// history is what the journals know about stacks. An undo creates a stack again under a new ID, so
// older journals need it to find their stacks.
type history struct {
	successor   map[string]string // new ID of a stack that an undo created again
	undone      map[string]string // stacks that an undo removed if they are gone, with their files
	predecessor map[string]string // the other way round
	created     map[string]bool   // stacks that a run or an undo created
	replaced    map[string]bool   // stacks that a run removed
	nameless    bool              // a run removed stacks, but its older journal has no IDs
	damaged     bool              // a journal cannot be read
	made        map[string]made   // stacks that a run created, by their first ID
	unsure      map[string]bool   // removed stacks that may have been created again, but nobody noted the new ID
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
	covers []string // the first one, and those that a later run gave it
}

// readHistory reads all journals. One that is damaged is reported and left out.
func (s Service) readHistory() *history {
	h := &history{
		successor: map[string]string{}, predecessor: map[string]string{}, undone: map[string]string{},
		created: map[string]bool{}, unsure: map[string]bool{}, replaced: map[string]bool{}, made: map[string]made{},
	}
	for entries, err := range s.Journals.Journals() {
		if err != nil {
			s.Report.unreadableJournal(err)
			h.damaged = true // some stacks may be left alone
		}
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
	if !ok || m.files != fileKey(stack.Assets) {
		return domain.Made{}, false
	}
	return domain.Made{Covers: m.covers}, true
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
	if entry.Action != ports.ActionUndo {
		h.addMade(entry)
	}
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
	if entry.Created != "" && len(entry.Assets) > 0 { // older journals do not name the files
		h.made[entry.Created] = made{files: fileKey(entry.Assets), covers: entry.Assets[:1:1]}
	}
	id := h.origin(entry.Stack)
	if m, ok := h.made[id]; ok && entry.Error == "" {
		m.covers = append(m.covers, entry.NewCover)
		h.made[id] = m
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
