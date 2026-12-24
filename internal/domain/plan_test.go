package domain

import (
	"slices"
	"testing"
)

func TestPlan(t *testing.T) {
	t.Parallel()
	const shot = "20210906-120000-P1000001"
	raw, jxl, dxo := photo{name: shot + ".rw2"}, photo{name: shot + ".jxl"}, photo{name: shot + "-DxO_DeepPRIME.dng"}
	rawID, jxlID := raw.source().ID, jxl.source().ID
	pair := []photo{raw, jxl}

	tests := []struct {
		name      string
		photos    []photo
		stacks    []Stack
		fixCovers bool
		want      Verb
		wantIDs   []string
	}{
		{name: "no stack yet", photos: pair, want: VerbCreate},
		{
			name: "same files and cover", photos: pair, want: VerbOK, wantIDs: []string{"s"},
			stacks: []Stack{{ID: "s", Cover: jxlID, Assets: []string{rawID, jxlID}}},
		},
		{
			name: "same files, other cover", photos: pair, want: VerbCoverDiffers, wantIDs: []string{"s"},
			stacks: []Stack{{ID: "s", Cover: rawID, Assets: []string{rawID, jxlID}}},
		},
		{
			name: "same files, other cover to be fixed", photos: pair, fixCovers: true, want: VerbRecover, wantIDs: []string{"s"},
			stacks: []Stack{{ID: "s", Cover: rawID, Assets: []string{rawID, jxlID}}},
		},
		{
			name: "stack holds a foreign file", photos: pair, want: VerbConflict, wantIDs: []string{"s"},
			stacks: []Stack{{ID: "s", Cover: rawID, Assets: []string{rawID, "foreign"}}},
		},
		{
			name: "stack is a subset", photos: []photo{raw, jxl, dxo}, want: VerbRegroup, wantIDs: []string{"s"},
			stacks: []Stack{{ID: "s", Cover: jxlID, Assets: []string{rawID, jxlID}}},
		},
		{
			name: "several smaller stacks", photos: []photo{raw, jxl, dxo}, want: VerbRegroup, wantIDs: []string{"a", "b"},
			stacks: []Stack{
				{ID: "b", Cover: rawID, Assets: []string{rawID}},
				{ID: "a", Cover: jxlID, Assets: []string{jxlID}},
			},
		},
		{
			name: "one of two stacks is foreign", photos: pair, want: VerbConflict, wantIDs: []string{"a", "b"},
			stacks: []Stack{
				{ID: "a", Cover: rawID, Assets: []string{rawID}},
				{ID: "b", Cover: jxlID, Assets: []string{jxlID, "foreign"}},
			},
		},
		{
			name:   "stack is not listed",
			photos: []photo{{name: shot + ".rw2", stack: "ghost"}, jxl},
			want:   VerbConflict, wantIDs: []string{"ghost"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			list := assets(tt.photos...)
			AssignStacks(list, tt.stacks)
			actions := Plan(BuildGroups(list, byTime).Groups, tt.stacks, CoverRules{}, tt.fixCovers)
			if len(actions) != 1 {
				t.Fatalf("got %d actions, want 1", len(actions))
			}
			if actions[0].Verb != tt.want || !slices.Equal(actions[0].StackIDs, tt.wantIDs) {
				t.Errorf("plan = %s %v, want %s %v", actions[0].Verb, actions[0].StackIDs, tt.want, tt.wantIDs)
			}
		})
	}
}

func TestOrderedIDs(t *testing.T) {
	t.Parallel()
	list := assets(photo{name: "20210906-120000-P1000001.rw2"}, photo{name: "20210906-120000-P1000001-b.jpg"}, photo{name: "20210906-120000-P1000001-a.jpg"})
	action := Action{Verb: VerbCreate, Group: list, Cover: list[1]}
	want := []string{list[1].ID, list[2].ID, list[0].ID}
	if got := action.OrderedIDs(); !slices.Equal(got, want) {
		t.Errorf("OrderedIDs = %v, want %v", got, want)
	}
}
