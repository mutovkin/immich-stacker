package domain

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const (
	shotOne = "20210906-120000-P1000001"
	shotTwo = "20210906-120500-P1000050"
)

// twoShots are two pictures that the rules keep apart, each with a RAW file and a DNG.
func twoShots() []photo {
	return []photo{
		{name: shotOne + ".rw2"},
		{name: shotOne + "-DxO.dng"},
		{name: shotTwo + ".rw2", sec: 300},
		{name: shotTwo + "-DxO.dng", sec: 300},
	}
}

func idsOf(photos []photo) []string {
	ids := make([]string, 0, len(photos))
	for _, p := range photos {
		ids = append(ids, p.source().ID)
	}
	return ids
}

func TestPlanRestacks(t *testing.T) {
	t.Parallel()
	photos := twoShots()
	ids := idsOf(photos)
	single := photo{name: "20210906-121000-P1000090.rw2", sec: 600}
	unnamed := photo{name: "holiday.jpg", sec: 900}
	other := photo{name: "20210906-122000-P1000095.rw2", sec: 1200}
	both := Stack{ID: "s", Cover: ids[1], Assets: ids}
	made := map[string]Made{"s": {Cover: ids[1]}}

	tests := []struct {
		name     string
		photos   []photo
		stacks   []Stack
		made     map[string]Made
		changed  Made // for the other stacks
		rules    Rules
		fix      bool
		want     string // new stacks with the cover first, then the files without one
		byHand   []string
		obstacle Obstacle
		none     bool
	}{
		{name: "split", photos: photos, stacks: []Stack{both}, made: made, want: "1 0 | 3 2 |"},
		{name: "made by hand", photos: photos, stacks: []Stack{both}, want: "1 0 | 3 2 |", byHand: []string{"s"}},
		{
			name: "file without a group", photos: append(slices.Clone(photos[:2]), single), made: made,
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: []string{ids[0], ids[1], single.source().ID}}}, want: "1 0 | loose 2",
		},
		{
			name: "own stack without any group", photos: []photo{single, other}, made: map[string]Made{"s": {}},
			stacks: []Stack{{ID: "s", Cover: single.source().ID, Assets: idsOf([]photo{single, other})}}, want: "| loose 0 1",
		},
		{
			name: "stack by hand without any group", photos: []photo{single, other}, none: true,
			stacks: []Stack{{ID: "s", Cover: single.source().ID, Assets: idsOf([]photo{single, other})}},
		},
		{
			name: "file in the wrong stack", photos: photos, made: map[string]Made{"a": {Cover: ids[0]}, "b": {Cover: ids[3]}},
			stacks: []Stack{{ID: "a", Cover: ids[0], Assets: ids[:3]}, {ID: "b", Cover: ids[3], Assets: ids[3:]}}, want: "1 0 | 3 2 |",
		},
		{
			name: "one of the connected stacks by hand", photos: photos, made: map[string]Made{"a": {Cover: ids[0]}},
			stacks: []Stack{{ID: "a", Cover: ids[0], Assets: ids[:3]}, {ID: "b", Cover: ids[3], Assets: ids[3:]}}, want: "1 0 | 3 2 |",
			byHand: []string{"b"},
		},
		{
			name: "file outside the scope", photos: photos, made: made, obstacle: ObstacleScope, want: "1 0 | 3 2 |",
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: append(slices.Clone(ids), "elsewhere")}},
		},
		{
			name: "own stack without a group, partly outside the scope", photos: []photo{single}, made: map[string]Made{"s": {}},
			stacks: []Stack{{ID: "s", Cover: "elsewhere", Assets: []string{single.source().ID, "elsewhere"}}}, obstacle: ObstacleScope, want: "| loose 0",
		},
		{
			name: "own stack outside the scope", photos: []photo{single}, made: map[string]Made{"s": {}}, none: true,
			stacks: []Stack{{ID: "s", Cover: "elsewhere", Assets: []string{"elsewhere", "elsewhere too"}}},
		},
		{
			name: "file that was not read", photos: photos, stacks: []Stack{both}, made: made,
			rules: Rules{Gap: 2, CameraTags: true}, obstacle: ObstacleUnread, want: "1 0 | 3 2 |",
		},
		{
			name: "file without a group that was not read", made: made, rules: Rules{Gap: 2, CameraTags: true},
			photos: []photo{{name: shotOne + ".rw2", tags: "{}"}, {name: shotOne + "-DxO.dng", tags: "{}"}, single}, obstacle: ObstacleUnread,
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: []string{ids[0], ids[1], single.source().ID}}}, want: "1 0 | loose 2",
		},
		{
			name: "file without a group whose sidecar was not read", made: made, rules: Rules{Gap: 2, CameraTags: true},
			photos: []photo{
				{name: shotOne + ".rw2", tags: "{}"},
				{name: shotOne + "-DxO.dng", tags: "{}"},
				{name: single.name, sec: single.sec, tags: "{}", noSidecar: true},
			},
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: []string{ids[0], ids[1], single.source().ID}}}, want: "1 0 | loose 2",
			obstacle: ObstacleUnread,
		},
		{
			name: "file of the group whose sidecar was not read", made: made, rules: Rules{Gap: 2, CameraTags: true},
			photos: []photo{
				{name: shotOne + ".rw2", tags: "{}", noSidecar: true},
				{name: shotOne + "-DxO.dng", tags: "{}"},
				{name: single.name, sec: single.sec, tags: "{}"},
			},
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: []string{ids[0], ids[1], single.source().ID}}}, want: "1 0 | loose 2",
			obstacle: ObstacleUnread,
		},
		{
			name: "file outside the stack that was not read", made: made, rules: Rules{Gap: 2, CameraTags: true},
			photos: []photo{{name: shotOne + ".rw2", tags: "{}"}, {name: shotOne + "-DxO.dng"}, {name: single.name, sec: single.sec, tags: "{}"}},
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: []string{ids[0], single.source().ID}}}, want: "1 0 | loose 2",
			obstacle: ObstacleUnread,
		},
		{
			name: "file whose name says nothing", made: made, photos: []photo{photos[0], photos[1], unnamed}, obstacle: ObstacleNames,
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: []string{ids[0], ids[1], unnamed.source().ID}}}, want: "1 0 | loose 2",
		},
		{
			name: "own stack of files whose names say nothing", made: map[string]Made{"s": {}}, photos: []photo{unnamed, single},
			stacks:   []Stack{{ID: "s", Cover: unnamed.source().ID, Assets: idsOf([]photo{unnamed, single})}},
			obstacle: ObstacleNames, want: "| loose 1 0",
		},
		{
			name: "stack changed by hand with the cover of the tool", photos: photos, stacks: []Stack{{ID: "s", Cover: ids[2], Assets: ids}},
			changed: Made{Cover: ids[2]}, want: "1 0 | 3 2 |", byHand: []string{"s"},
		},
		{
			name: "stack that is not listed", obstacle: ObstacleScope, want: "1 0 |",
			photos: []photo{{name: shotOne + ".rw2", stack: "ghost"}, photos[1]},
		},
		{
			name: "cover chosen by the owner", photos: photos, stacks: []Stack{{ID: "s", Cover: ids[2], Assets: ids}},
			made: made, want: "1 0 | 2 3 |",
		},
		{
			name: "cover chosen by the owner, but all are reset", photos: photos, fix: true,
			stacks: []Stack{{ID: "s", Cover: ids[2], Assets: ids}}, made: made, want: "1 0 | 3 2 |",
		},
		{
			name: "cover of a stack by hand", photos: photos, stacks: []Stack{{ID: "s", Cover: ids[0], Assets: ids}},
			want: "0 1 | 3 2 |", byHand: []string{"s"},
		},
		{
			name: "nothing wrong", photos: photos, made: made, none: true,
			stacks: []Stack{{ID: "s", Cover: ids[1], Assets: ids[:2]}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rules := tt.rules
			if rules.Gap == 0 {
				rules = byTime
			}
			list := assets(tt.photos...)
			AssignStacks(list, tt.stacks)
			grouping := BuildGroups(list, rules)
			actions := Plan(grouping.Groups, tt.stacks, CoverRules{}, tt.fix)
			units := Restacking{Rules: rules, FixCovers: tt.fix, Unmatched: grouping.Unmatched, Made: madeBy(tt.made, tt.changed)}.Plan(list, tt.stacks, actions)
			if tt.none {
				if len(units) != 0 {
					t.Errorf("units = %+v, want none", units)
				}
				return
			}
			if len(units) != 1 {
				t.Fatalf("got %d units, want 1", len(units))
			}
			unit := units[0]
			if got := describe(unit, list); got != tt.want {
				t.Errorf("unit = %q, want %q", got, tt.want)
			}
			for _, action := range unit.Actions {
				if tool := action.Group.Cover(CoverRules{}); action.Chosen != (action.Cover != tool) {
					t.Errorf("cover %s: chosen = %v, that of the rules is %s", action.Cover.Name, action.Chosen, tool.Name)
				}
			}
			if !slices.Equal(unit.ByHand, tt.byHand) || unit.Obstacle != tt.obstacle {
				t.Errorf("by hand %v, obstacle %q, want %v, %q", unit.ByHand, unit.Obstacle, tt.byHand, tt.obstacle)
			}
		})
	}
}

func madeBy(made map[string]Made, others Made) func(Stack) (Made, bool) {
	return func(stack Stack) (Made, bool) {
		if m, ok := made[stack.ID]; ok {
			return m, true
		}
		return others, false
	}
}

// describe names the files of a unit by their place in the list.
func describe(unit Restack, list []*Asset) string {
	place := map[string]int{}
	for i, a := range list {
		place[a.ID] = i
	}
	var b strings.Builder
	for _, action := range unit.Actions {
		for _, id := range action.OrderedIDs() {
			fmt.Fprintf(&b, "%d ", place[id])
		}
		b.WriteString("| ")
	}
	if len(unit.Actions) == 0 {
		b.WriteString("| ")
	}
	if len(unit.Loose) > 0 {
		b.WriteString("loose")
	}
	for _, a := range unit.Loose {
		fmt.Fprintf(&b, " %d", place[a.ID])
	}
	return strings.TrimSpace(b.String())
}

// In random libraries, a restack never puts a file into two stacks or touches one of another unit. The next
// plan finds nothing to do.
func TestRestackOfRandomLibraries(t *testing.T) {
	t.Parallel()
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // repeatable on purpose
		var photos []photo
		for shot := range 2 + r.IntN(5) {
			for _, suffix := range []string{".rw2", "-DxO.dng", ".jxl"} {
				if r.IntN(4) > 0 {
					photos = append(photos, photo{name: fmt.Sprintf("20210906-12%02d00-P10000%02d%s", shot, 10*shot, suffix), sec: float64(60 * shot)})
				}
			}
		}
		stacks := randomStacks(r, idsOf(photos))
		made := func(stack Stack) (Made, bool) { return Made{Cover: stack.Cover}, len(stack.ID)%2 == 0 }

		list := assets(photos...)
		AssignStacks(list, stacks)
		actions := Plan(BuildGroups(list, byTime).Groups, stacks, CoverRules{}, false)
		units := Restacking{Rules: byTime, Made: made}.Plan(list, stacks, actions)
		after := apply(t, stacks, actions, units)

		list = assets(photos...)
		AssignStacks(list, after)
		actions = Plan(BuildGroups(list, byTime).Groups, after, CoverRules{}, false)
		for _, action := range actions {
			if action.Verb != VerbOK && action.Verb != VerbCoverDiffers {
				t.Fatalf("seed %d: %s %v is left, stacks %v", seed, action.Verb, action.OrderedIDs(), after)
			}
		}
		if units := (Restacking{Rules: byTime, Made: made}).Plan(list, after, actions); len(units) != 0 {
			t.Fatalf("seed %d: units %+v are left", seed, units)
		}
	}
}

func randomStacks(r *rand.Rand, ids []string) []Stack {
	var stacks []Stack
	ids = slices.Clone(ids)
	r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	for len(ids) > 1 {
		size := min(1+r.IntN(5), len(ids))
		if size > 1 {
			stacks = append(stacks, Stack{ID: "s" + strings.Repeat("x", len(stacks)), Cover: ids[0], Assets: slices.Clone(ids[:size])})
		}
		ids = ids[size:]
	}
	return stacks
}

// apply carries out a plan and checks that every change finds the library as planned.
func apply(t *testing.T, stacks []Stack, actions []Action, units []Restack) []Stack {
	t.Helper()
	left := map[string]Stack{}
	for _, stack := range stacks {
		left[stack.ID] = stack
	}
	remove := func(id string) {
		if _, ok := left[id]; !ok {
			t.Fatalf("stack %s is replaced twice", id)
		}
		delete(left, id)
	}
	create := func(files []string) {
		for _, stack := range left {
			if slices.ContainsFunc(files, func(id string) bool { return slices.Contains(stack.Assets, id) }) {
				t.Fatalf("a file of %v is in stack %v", files, stack)
			}
		}
		id := fmt.Sprintf("new%d", len(left)+1000+len(files)*100+len(files[0]))
		left[id+files[0]] = Stack{ID: id + files[0], Cover: files[0], Assets: files}
	}
	for _, action := range actions {
		if action.Verb == VerbCreate || action.Verb == VerbRegroup {
			for _, id := range action.StackIDs {
				remove(id)
			}
			create(action.OrderedIDs())
		}
	}
	for _, unit := range units {
		for _, stack := range unit.Stacks {
			remove(stack.ID)
		}
		for _, action := range unit.Actions {
			create(action.OrderedIDs())
		}
	}
	var result []Stack
	for _, stack := range left {
		result = append(result, stack)
	}
	return result
}
