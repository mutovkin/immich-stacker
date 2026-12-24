package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mutovkin/immich-stacker/internal/domain"
)

// tally counts things and remembers the order in which they first appeared.
type tally struct {
	names  []string
	counts map[string]int
}

func (t *tally) add(name string) { t.addN(name, 1) }

func (t *tally) addN(name string, n int) {
	if n == 0 {
		return
	}
	if t.counts == nil {
		t.counts = map[string]int{}
	}
	if t.counts[name] == 0 {
		t.names = append(t.names, name)
	}
	t.counts[name] += n
}

// or returns the counts as text, or the given text if nothing was counted.
func (t *tally) or(empty string) string {
	if len(t.names) == 0 {
		return empty
	}
	parts := make([]string, 0, len(t.names))
	for _, name := range t.names {
		parts = append(parts, fmt.Sprintf("%s: %d", name, t.counts[name]))
	}
	return strings.Join(parts, ", ")
}

// report describes the plan. It lists the largest stacks, up to the number to show.
func report(p plan) string {
	grouping, actions, show := p.grouping, p.all(), p.show
	largest := slices.Clone(actions)
	slices.SortStableFunc(largest, func(a, b domain.Action) int {
		return cmp.Compare(len(b.Group), len(a.Group))
	})
	var sizes, kinds tally
	for _, action := range slices.Backward(largest) {
		sizes.add(strconv.Itoa(len(action.Group)))
	}
	for _, action := range actions {
		kinds.add(action.Cover.Kind.String())
	}
	stacked, singles, verbs := p.counts()

	var b strings.Builder
	fmt.Fprintf(&b, "assets in scope      %d\n", p.assets)
	fmt.Fprintf(&b, "intended stacks      %d  covering %d assets; %d singles\n", len(actions), stacked, singles)
	fmt.Fprintf(&b, "stack sizes          %s\n", sizes.or("none"))
	fmt.Fprintf(&b, "cover by kind        %s\n", kinds.or("none"))
	fmt.Fprintf(&b, "plan                 %s\n", verbs.or("none"))
	fmt.Fprintf(&b, "unmatched file names %d (left alone)\n", len(grouping.Unmatched))
	if p.tagged {
		fmt.Fprintf(&b, "files without tags   %d (left out of brackets and bursts)\n", len(grouping.Untagged))
	}
	if p.sweeps {
		fmt.Fprintf(&b, "panoramas found      %d by their pictures (%d shots without a picture)\n", p.panoramas(), grouping.Blind)
	}
	fmt.Fprintf(&b, "shots in >1 album    %d (reported, not merged)\n", len(grouping.CrossAlbum))
	for _, shared := range grouping.CrossAlbum[:min(show, len(grouping.CrossAlbum))] {
		fmt.Fprintf(&b, "    %s: %s\n", shared.Shot, strings.Join(shared.Albums, ", "))
	}
	for _, action := range largest[:min(show, len(largest))] {
		writeStack(&b, action)
	}
	for _, action := range actions {
		switch action.Verb {
		case domain.VerbConflict:
			fmt.Fprintf(&b, "  [conflict] existing stack(s) %s mix in other files; left alone: %s\n",
				strings.Join(action.StackIDs, ", "), action.Cover.Name)
		case domain.VerbCoverDiffers:
			fmt.Fprintf(&b, "  [cover-differs] stack %s keeps its cover; this tool would pick %s\n",
				action.StackIDs[0], action.Cover.Name)
		case domain.VerbCreate, domain.VerbOK, domain.VerbRecover, domain.VerbRegroup, domain.VerbRestack:
			// The list and the counts say enough.
		}
	}
	if len(p.restacks) > 0 {
		fmt.Fprintf(&b, "to be replaced       %d existing stack(s) that no longer match\n", p.replacedStacks())
	}
	for _, unit := range p.restacks {
		writeRestack(&b, unit)
	}
	for _, unit := range p.blocked() {
		fmt.Fprintf(&b, "  [no restack] %s: %s\n", unit.Obstacle, nameOf(unit))
	}
	if n := p.replaceable(RestackOwn); n > 0 {
		fmt.Fprintf(&b, "--restack would replace %d stack(s) that this tool made and that no longer match\n", n)
	}
	if n := p.replaceable(RestackAll); n > p.replaceable(RestackOwn) {
		fmt.Fprintf(&b, "--restack=all would replace %d stack(s), also those that are not from this tool or were changed since\n", n)
	}
	for _, album := range p.albums {
		writeAlbum(&b, album, show)
	}
	return b.String()
}

func writeAlbum(b *strings.Builder, album albumPlan, show int) {
	state := ""
	if album.isNew() {
		state = "new, "
	}
	fmt.Fprintf(b, "album %-14s %s%d to add, %d to take out", album.name, state, len(album.add), len(album.take))
	if album.kept > 0 {
		fmt.Fprintf(b, " (%d not added again, because somebody took them out)", album.kept)
	}
	b.WriteString("\n")
	for _, photo := range album.add[:min(show, len(album.add))] {
		fmt.Fprintf(b, "    + %s\n", photo.Path)
	}
	for _, photo := range album.take[:min(show, len(album.take))] {
		fmt.Fprintf(b, "    - %s\n", photo.Path)
	}
}

func writeRestack(b *strings.Builder, unit domain.Restack) {
	fmt.Fprintf(b, "  [restack] replaces %d stack(s) with %d: %s\n", len(unit.Stacks), len(unit.Actions), nameOf(unit))
	for _, stack := range unit.Stacks {
		hand := ""
		if slices.Contains(unit.ByHand, stack.ID) {
			hand = " (not from this tool, or changed since)"
		}
		fmt.Fprintf(b, "      old %s, %d files%s\n", stack.ID, len(stack.Assets), hand)
	}
	for _, action := range unit.Actions {
		fmt.Fprintf(b, "      new %d files, cover: %s\n", len(action.Group), action.Cover.Name)
	}
	for _, file := range unit.Loose {
		fmt.Fprintf(b, "      without a stack: %s\n", file.Name)
	}
}

func writeStack(b *strings.Builder, action domain.Action) {
	fmt.Fprintf(b, "  [%s] %d files, cover: %s\n", action.Verb, len(action.Group), action.Cover.Name)
	files := slices.Clone(action.Group)
	slices.SortStableFunc(files, func(x, y *domain.Asset) int { return cmp.Compare(x.Name, y.Name) })
	for _, file := range files {
		mark := " "
		if file == action.Cover {
			mark = "*"
		}
		exposure := "EV   ?  "
		if file.EV.Known {
			exposure = fmt.Sprintf("EV %5.2f", file.EV.Value)
		}
		fmt.Fprintf(b, "      %s %s  %-12s  %s\n", mark, exposure, file.Kind, file.Name)
	}
}
