//go:build devtools

package worker_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/codercollo/taipan/internal/devtools"
	"github.com/codercollo/taipan/internal/worker"
)

func TestSchedulerUsesFakeClockAndRunsEachJob(t *testing.T) {
	clock := devtools.NewFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	var calls atomic.Int32
	s := worker.NewScheduler(clock, nil)
	job := worker.Job{Name: "reminders", Interval: time.Hour, Run: func(context.Context) error { calls.Add(1); return nil }}
	if err := s.RunOnce(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	clock.Advance(24 * time.Hour)
	if err := s.RunOnce(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected two deterministic runs, got %d", calls.Load())
	}
}

func TestSchedulerPreventsOverlap(t *testing.T) {
	s := worker.NewScheduler(devtools.NewFakeClock(time.Now()), nil)
	started := make(chan struct{})
	release := make(chan struct{})
	job := worker.Job{Name: "reconciliation", Run: func(context.Context) error { close(started); <-release; return nil }}
	done := make(chan error, 1)
	go func() { done <- s.RunOnce(context.Background(), job) }()
	<-started
	if err := s.RunOnce(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
