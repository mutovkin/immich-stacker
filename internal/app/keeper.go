package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/mutovkin/immich-stacker/internal/ports"
)

const (
	firstPause   = time.Minute      // after a failed run; twice as long after each further one
	heartbeat    = 30 * time.Second // between two signs of life
	silence      = 2 * time.Minute  // without a sign of life, the service counts as broken
	grace        = 5 * time.Minute  // for a run that was stopped to end
	mostFailures = 3                // in a row, then the service counts as broken
)

// Times say how often a service works.
type Times struct {
	Interval time.Duration // from the start of one run to that of the next one
	Complete time.Duration // after it, a run is complete even if nothing seems to be new
	Timeout  time.Duration // for one run
}

// Keeper repeats a run.
type Keeper struct {
	Service Service // without a Scanner
	Options Options
	Times   Times
	// Connect opens the database and the photo folder for one run. It is nil without a database.
	Connect func(context.Context, func(Scanner, ScanOptions) error) error
	Status  ports.StatusStore
	Report  *ServiceReporter
}

// Serve repeats the run until the context ends. Failures do not end it.
func (k Keeper) Serve(ctx context.Context) error {
	k.Options.Unattended = true
	k.Service.Report, k.Service.sight = k.Report, &sight{}
	k.Report.serving(k.Options, k.Times, k.Service.readHistory())
	pulse := &pulse{store: k.Status, report: k.Report}
	beating, stop := context.WithCancel(ctx)
	var life sync.WaitGroup
	life.Go(func() { pulse.beat(beating) })
	defer life.Wait()
	defer stop()

	failures, reason := 0, ""
	for ctx.Err() == nil {
		start := time.Now()
		pulse.set(func(s *ports.Status) { s.Deadline = start.Add(k.Times.Timeout + grace) })
		err := k.attempt(ctx)
		if ctx.Err() != nil {
			break
		}
		wait := max(0, k.Times.Interval-time.Since(start))
		switch {
		case err == nil:
			failures, reason = 0, ""
		case errors.Is(err, ports.ErrLocked): // no failure, somebody else works
			k.Report.postponed(wait)
		default:
			failures, reason = failures+1, err.Error()
			wait = pauseAfter(failures, k.Times.Interval)
			k.Report.failing(err, failures, wait)
		}
		pulse.set(func(s *ports.Status) {
			s.Deadline, s.Ended, s.Failures, s.Error = time.Time{}, time.Now(), failures, reason
		})
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
	k.Report.stopped()
	return nil
}

// pauseAfter returns the pause after some failed runs in a row.
func pauseAfter(failures int, longest time.Duration) time.Duration {
	pause := firstPause
	for range failures - 1 {
		if pause *= 2; pause >= longest {
			break
		}
	}
	return min(pause, longest)
}

// attempt makes one run and stops it if it takes too long.
func (k Keeper) attempt(ctx context.Context) error {
	late := fmt.Errorf("the run was stopped after %v", k.Times.Timeout)
	ctx, cancel := context.WithTimeoutCause(ctx, k.Times.Timeout, late)
	defer cancel()
	var err error
	if k.Connect == nil {
		err = k.once(ctx, k.Service, k.Options)
	} else {
		err = k.Connect(ctx, func(scanner Scanner, scan ScanOptions) error {
			service, options := k.Service, k.Options
			scanner.Report, scan.Show = k.Report, math.MaxInt // the reporter limits all problems together
			service.Scanner, options.Scan = &scanner, scan
			return k.once(ctx, service, options)
		})
	}
	if err != nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

// once makes a complete run, or a short one if nothing is new.
func (k Keeper) once(ctx context.Context, service Service, options Options) error {
	seen := service.sight
	if seen.covers(k.Times.Complete) {
		start := time.Now()
		isNews, err := service.isNews(ctx, options)
		if err != nil {
			seen.complete = false
			return err
		}
		if !isNews {
			k.Report.idle(time.Since(start))
			return nil
		}
	}
	seen.complete, seen.at, seen.unread = false, time.Now(), unread{}
	err := service.Run(ctx, options)
	if errors.Is(err, ErrFailedFiles) { // the run came to its end and has reported them
		err = nil
	}
	seen.complete = err == nil
	return err
}

// pulse writes the status of a service.
type pulse struct {
	store  ports.StatusStore
	report *ServiceReporter

	mutex  sync.Mutex
	status ports.Status
	silent bool // the last status could not be written
}

// set changes the status and writes it with a new sign of life.
func (p *pulse) set(change func(*ports.Status)) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	change(&p.status)
	p.status.Alive = time.Now()
	err := p.store.WriteStatus(p.status)
	if err != nil && !p.silent {
		p.report.noStatus(err)
	}
	p.silent = err != nil
}

func (p *pulse) beat(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(heartbeat):
			p.set(func(*ports.Status) {})
		}
	}
}

// Health returns the reason why the service with this status counts as broken, or nil if it works.
func Health(status ports.Status, now time.Time) error {
	switch age := now.Sub(status.Alive); {
	case age > silence:
		return fmt.Errorf("the service gave no sign of life for %v", age.Round(time.Second))
	case !status.Deadline.IsZero() && now.After(status.Deadline):
		return errors.New("a run hangs and cannot be stopped")
	case status.Failures >= mostFailures:
		return fmt.Errorf("the last %d runs failed: %s", status.Failures, status.Error)
	}
	return nil
}
