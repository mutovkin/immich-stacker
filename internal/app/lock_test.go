package app

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/mutovkin/immich-stacker/internal/domain"
	"github.com/mutovkin/immich-stacker/internal/ports"
)

// door is the lock of a journal store.
type door struct {
	taken  bool // by another program
	locked bool
	locks  int
}

func (d *door) Lock() (release func(), err error) {
	if d.taken || d.locked {
		return nil, ports.ErrLocked
	}
	d.locked = true
	d.locks++
	return func() { d.locked = false }, nil
}

// guarded is a library that looks at the lock whenever its stacks are read or changed.
type guarded struct {
	*library
	door *door
	open int // uses without the lock
	uses int
}

func (g *guarded) use() {
	g.uses++
	if !g.door.locked {
		g.open++
	}
}

func (g *guarded) Stacks(ctx context.Context) ([]domain.Stack, error) {
	g.use()
	return g.library.Stacks(ctx)
}

func (g *guarded) CreateStack(ctx context.Context, ids []string) (string, error) {
	g.use()
	return g.library.CreateStack(ctx, ids)
}

func (g *guarded) DeleteStack(ctx context.Context, stack string) error {
	g.use()
	return g.library.DeleteStack(ctx, stack)
}

func TestLockOfTheJournals(t *testing.T) {
	t.Parallel()
	run := func(apply bool) func(Service) error {
		return func(s Service) error { return s.Run(t.Context(), Options{Root: "/mnt/photos", Apply: apply}) }
	}
	undo := func(s Service) error {
		return s.Undo(t.Context(), []ports.Entry{{Action: "create", Cover: shotA, Created: "s1"}})
	}
	for _, tt := range []struct {
		name  string
		work  func(Service) error
		locks int
	}{
		{"run with apply", run(true), 1},
		{"dry run", run(false), 0},
		{"undo", undo, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			journals := &memory{}
			stacks := &guarded{library: sample(), door: &journals.door}
			service := Service{Assets: stacks, Stacks: stacks, Journals: journals, Report: NewTextReporter(io.Discard, io.Discard)}
			_ = tt.work(service)
			if journals.locks != tt.locks || journals.locked {
				t.Errorf("locked %d times, still locked: %v; want %d", journals.locks, journals.locked, tt.locks)
			}
			if stacks.uses == 0 || (tt.locks > 0 && stacks.open > 0) {
				t.Errorf("%d of %d uses of the stacks were without the lock", stacks.open, stacks.uses)
			}

			journals.taken, stacks.uses, stacks.open = true, 0, 0
			err := tt.work(service)
			if locked := errors.Is(err, ports.ErrLocked); locked != (tt.locks > 0) {
				t.Errorf("beside another run: %v", err)
			}
			if tt.locks > 0 && stacks.uses > 0 {
				t.Errorf("the stacks were used %d times beside another run", stacks.uses)
			}
		})
	}
}
