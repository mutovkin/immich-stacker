package domain

import (
	"cmp"
	"slices"
)

// Restack is a set of stacks that no longer match the rules, and what takes their place. The stacks and
// groups are connected through shared files, so they can only be changed together.
type Restack struct {
	Stacks   []Stack  // stacks to be replaced
	ByHand   []string // IDs of those not known as made by the tool, or that somebody changed since
	Actions  []Action // new stacks
	Loose    []*Asset // files that are left without a stack
	Obstacle Obstacle // why it must not be done, empty if it can
}

// Obstacle says why stacks cannot be replaced, whoever made them.
type Obstacle string

// The reasons to leave stacks alone.
const (
	ObstacleScope  Obstacle = "a stack holds files outside the scope of the run"
	ObstacleNames  Obstacle = "the names of some files do not tell which photo they belong to"
	ObstacleUnread Obstacle = "the tags of some files were not read"
)

// Made is what the journals know about a stack.
type Made struct {
	Cover string // the last one that the tool gave it, empty if none; any other one is a choice of the owner
}

// Restacking finds the stacks that no longer match.
type Restacking struct {
	Rules     Rules
	Covers    CoverRules
	FixCovers bool                     // replace covers that the owner chose
	Unmatched []*Asset                 // files that the rules leave alone because of their names
	Made      func(Stack) (Made, bool) // false for a stack made by hand, or changed by hand since
}

// Plan returns a restack for the conflicts in a plan. An own stack without any group is part of it too,
// because the rules no longer join its files. One made by hand is not: nothing would take its place.
func (r Restacking) Plan(assets []*Asset, stacks []Stack, actions []Action) []Restack {
	inScope := make(map[string]*Asset, len(assets))
	for _, a := range assets {
		inScope[a.ID] = a
	}
	existing := make(map[string]Stack, len(stacks))
	for _, stack := range stacks {
		existing[stack.ID] = stack
	}
	var units []Restack
	grouped := map[string]bool{}
	for _, action := range actions {
		for _, file := range action.Group {
			grouped[file.ID] = true
		}
	}
	for _, connected := range connect(actions) {
		unit := Restack{Actions: connected}
		for _, id := range stackIDs(connected) {
			if stack, listed := existing[id]; listed {
				unit.Stacks = append(unit.Stacks, stack)
			} else {
				unit.Obstacle = ObstacleScope // its files are unknown
			}
		}
		units = append(units, r.complete(unit, inScope, grouped))
	}
	for _, stack := range stacks {
		if slices.ContainsFunc(stack.Assets, func(id string) bool { return grouped[id] }) ||
			!slices.ContainsFunc(stack.Assets, func(id string) bool { return inScope[id] != nil }) {
			continue
		}
		if _, own := r.Made(stack); own {
			units = append(units, r.complete(Restack{Stacks: []Stack{stack}}, inScope, grouped))
		}
	}
	return units
}

// connect returns the conflicts, those with a common stack together.
func connect(actions []Action) [][]Action {
	var units [][]Action
	unitOf := map[string]int{} // by stack
	for _, action := range actions {
		if action.Verb != VerbConflict {
			continue
		}
		target := len(units)
		units = append(units, []Action{action})
		for _, id := range action.StackIDs {
			other, ok := unitOf[id]
			if !ok || other == target {
				unitOf[id] = target
				continue
			}
			for _, moved := range stackIDs(units[other]) {
				unitOf[moved] = target
			}
			units[target] = append(units[other], units[target]...)
			units[other] = nil
		}
	}
	return slices.DeleteFunc(units, func(unit []Action) bool { return len(unit) == 0 })
}

func stackIDs(actions []Action) []string {
	var ids []string
	for _, action := range actions {
		ids = append(ids, action.StackIDs...)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// complete adds what follows from the stacks and groups of a unit.
func (r Restacking) complete(unit Restack, inScope map[string]*Asset, grouped map[string]bool) Restack {
	chosen := map[string]bool{} // covers that are not from the tool
	unread, unmatched := false, false
	isUnread := func(a *Asset) bool { return a.Capture == nil || a.SidecarUnread }
	for _, stack := range unit.Stacks {
		made, own := r.Made(stack)
		if !own {
			unit.ByHand = append(unit.ByHand, stack.ID)
		}
		if stack.Cover != made.Cover {
			chosen[stack.Cover] = true
		}
		for _, id := range stack.Assets {
			file := inScope[id]
			if file == nil {
				unit.Obstacle = ObstacleScope
				continue
			}
			unread = unread || isUnread(file)
			unmatched = unmatched || slices.Contains(r.Unmatched, file)
			if !grouped[id] {
				unit.Loose = append(unit.Loose, file)
			}
		}
	}
	unit.Actions = slices.Clone(unit.Actions)
	for i, action := range unit.Actions {
		unread = unread || slices.ContainsFunc(action.Group, isUnread)
		covers := slices.DeleteFunc(slices.Clone(action.Group), func(a *Asset) bool { return !chosen[a.ID] })
		if len(covers) > 0 && !r.FixCovers {
			cover := covers.Cover(r.Covers)
			unit.Actions[i].Cover, unit.Actions[i].Chosen = cover, cover != action.Cover
		}
		unit.Actions[i].Verb = VerbRestack
	}
	switch {
	case unit.Obstacle != "":
	case unmatched:
		unit.Obstacle = ObstacleNames
	case unread && r.Rules.CameraTags:
		unit.Obstacle = ObstacleUnread
	}
	slices.SortFunc(unit.Loose, func(a, b *Asset) int { return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.ID, b.ID)) })
	return unit
}
