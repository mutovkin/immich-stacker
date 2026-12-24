package app

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// Restack says which stacks a run may replace if they no longer match the rules.
type Restack string

// The choices for a restack.
const (
	RestackNone Restack = ""
	RestackOwn  Restack = "own" // those that this tool made and nobody changed since
	RestackAll  Restack = "all" // also those made by hand
)

// Valid reports whether the text is one of the two choices.
func (r Restack) Valid() bool { return r == RestackOwn || r == RestackAll }

// allows reports whether the unit may be replaced.
func (r Restack) allows(unit domain.Restack) bool {
	return unit.Obstacle == "" && (r == RestackAll || r == RestackOwn && len(unit.ByHand) == 0)
}

// restacks finds the stacks that no longer match, whether they may be replaced or not. It reads the
// journals only if there are any.
func (s Service) restacks(
	options Options, assets []*domain.Asset, stacks []domain.Stack, grouping domain.Grouping, actions []domain.Action,
) []domain.Restack {
	journals := sync.OnceValue(s.readHistory)
	return domain.Restacking{
		Rules: options.Rules, Covers: options.Covers, FixCovers: options.FixCovers, Unmatched: grouping.Unmatched,
		Made: func(stack domain.Stack) (domain.Made, bool) { return journals().own(stack) },
	}.Plan(assets, stacks, actions)
}

// allowed splits the units into those that this run replaces and the others. The groups of the first
// ones are no conflicts any more.
func (r Restack) allowed(units []domain.Restack, actions []domain.Action) (now, left []domain.Restack, rest []domain.Action) {
	replaced := map[string]bool{}
	for _, unit := range units {
		if !r.allows(unit) {
			left = append(left, unit)
			continue
		}
		now = append(now, unit)
		for _, stack := range unit.Stacks {
			replaced[stack.ID] = true
		}
	}
	rest = slices.DeleteFunc(slices.Clone(actions), func(a domain.Action) bool {
		return slices.ContainsFunc(a.StackIDs, func(id string) bool { return replaced[id] })
	})
	return now, left, rest
}

// restack replaces the stacks of a unit. First all old ones are removed, because Immich moves the files
// of a stack along with its cover.
func (r *applying) restack(ctx context.Context, unit domain.Restack) error {
	var files []string
	for _, action := range unit.Actions {
		files = append(files, action.OrderedIDs()...)
	}
	removal := ports.Entry{Action: string(domain.VerbRestack), Cover: nameOf(unit)}
	for _, stack := range unit.Stacks {
		removal.Removed = append(removal.Removed, removed(stack))
	}
	err := r.step(removal, func(entry *ports.Entry) error {
		planned := entry.Removed
		entry.Removed = nil // until they are
		if err := r.stacks.unchanged(ctx, planned, files); err != nil {
			return err
		}
		for _, old := range planned {
			if err := r.stacks.remove(ctx, old, entry); err != nil {
				return err
			}
			r.end.done.add("stack replaced")
		}
		return nil
	})
	if err != nil {
		return ignoreReported(err) // the next run stacks the files that are free now
	}
	for _, action := range unit.Actions {
		entry := ports.Entry{Action: string(action.Verb), Cover: action.Cover.Name, Assets: action.OrderedIDs(), ChosenCover: action.Chosen}
		if err := r.change(ctx, entry); errors.Is(err, errJournal) {
			return err
		}
	}
	return nil
}

func ignoreReported(err error) error {
	if errors.Is(err, errJournal) {
		return err
	}
	return nil
}

// nameOf returns a file name for the reader.
func nameOf(unit domain.Restack) string {
	if len(unit.Actions) > 0 {
		return unit.Actions[0].Cover.Name
	}
	return unit.Loose[0].Name
}
