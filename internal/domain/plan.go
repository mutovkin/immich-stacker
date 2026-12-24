package domain

import (
	"cmp"
	"slices"
)

// Stack is an existing stack in the photo library.
type Stack struct {
	ID     string
	Cover  string   // asset ID
	Assets []string // asset IDs, including the cover
}

// Verb says what to do with a group.
type Verb string

// The possible plans for a group.
const (
	VerbCreate       Verb = "create"
	VerbOK           Verb = "ok"
	VerbRecover      Verb = "recover" // set the chosen cover on a stack with the right files
	VerbCoverDiffers Verb = "cover-differs"
	VerbRegroup      Verb = "regroup" // replace smaller stacks with one larger stack
	VerbRestack      Verb = "restack" // one of the new stacks for others that no longer match
	VerbConflict     Verb = "conflict"
)

// Changes reports whether carrying out the plan changes the library.
func (v Verb) Changes() bool {
	return v == VerbCreate || v == VerbRecover || v == VerbRegroup
}

// Action is the plan for one group.
type Action struct {
	Verb     Verb
	Group    Group
	Cover    *Asset
	Chosen   bool     // the owner chose this cover, and the rules would take another one
	StackIDs []string // existing stacks that hold files of the group, sorted
}

// OrderedIDs lists the files for a new stack. The library uses the first one as cover.
func (a Action) OrderedIDs() []string {
	files := slices.Clone(a.Group)
	slices.SortStableFunc(files, func(x, y *Asset) int {
		return cmp.Or(compareBool(y == a.Cover, x == a.Cover), cmp.Compare(x.Name, y.Name))
	})
	ids := make([]string, 0, len(files))
	for _, f := range files {
		ids = append(ids, f.ID)
	}
	return ids
}

// AssignStacks records the existing stack of every asset.
func AssignStacks(assets []*Asset, stacks []Stack) {
	memberOf := map[string]string{}
	for _, stack := range stacks {
		for _, id := range stack.Assets {
			memberOf[id] = stack.ID
		}
	}
	for _, a := range assets {
		if id, ok := memberOf[a.ID]; ok {
			a.StackID = id
		}
	}
}

// Plan compares the intended groups with the existing stacks. With fixCovers it also
// replaces covers that differ, which may have been the owner's own choice.
func Plan(groups []Group, stacks []Stack, rules CoverRules, fixCovers bool) []Action {
	existing := make(map[string]Stack, len(stacks))
	for _, stack := range stacks {
		existing[stack.ID] = stack
	}
	actions := make([]Action, 0, len(groups))
	for _, group := range groups {
		action := Action{Group: group, Cover: group.Cover(rules), StackIDs: group.stackIDs()}
		action.Verb = action.decide(existing, fixCovers)
		actions = append(actions, action)
	}
	return actions
}

func (g Group) stackIDs() []string {
	var ids []string
	for _, a := range g {
		if a.StackID != "" {
			ids = append(ids, a.StackID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (a Action) decide(existing map[string]Stack, fixCovers bool) Verb {
	if len(a.StackIDs) == 0 {
		return VerbCreate
	}
	wanted := make(map[string]bool, len(a.Group))
	for _, file := range a.Group {
		wanted[file.ID] = true
	}
	for _, id := range a.StackIDs {
		stack, listed := existing[id]
		foreign := slices.ContainsFunc(stack.Assets, func(asset string) bool { return !wanted[asset] })
		if !listed || foreign {
			return VerbConflict
		}
	}
	stack := existing[a.StackIDs[0]]
	switch {
	case len(a.StackIDs) > 1 || len(stack.Assets) != len(wanted):
		return VerbRegroup
	case stack.Cover == a.Cover.ID:
		return VerbOK
	case fixCovers:
		return VerbRecover
	default:
		return VerbCoverDiffers
	}
}
