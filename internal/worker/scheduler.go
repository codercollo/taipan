package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/codercollo/taipan/internal/platform"
	"github.com/codercollo/taipan/internal/platform/logger"
)

type Job struct {
	Name     string
	Interval time.Duration
	Run      func(context.Context) error
}

type Scheduler struct {
	Clock   platform.Clock
	Jobs    []Job
	Log     *slog.Logger
	mu      sync.Mutex
	running map[string]bool
	last    map[string]time.Time
}

func NewScheduler(clock platform.Clock, jobs []Job) *Scheduler {
	if clock == nil {
		clock = platform.RealClock{}
	}
	return &Scheduler{Clock: clock, Jobs: jobs, Log: slog.Default(), running: make(map[string]bool), last: make(map[string]time.Time)}
}

func (s *Scheduler) RunOnce(ctx context.Context, job Job) error {
	s.mu.Lock()
	if s.running[job.Name] {
		s.mu.Unlock()
		return nil
	}
	s.running[job.Name] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.running, job.Name); s.mu.Unlock() }()
	started := s.Clock.Now()
	err := job.Run(ctx)
	log := logger.FromContext(ctx)
	if err != nil {
		log.Error("scheduled job failed", "job", job.Name, "started_at", started, "error", err)
		return err
	}
	log.Info("scheduled job completed", "job", job.Name, "started_at", started)
	return nil
}

func (s *Scheduler) Run(ctx context.Context) error {
	if len(s.Jobs) == 0 {
		<-ctx.Done()
		return nil
	}
	interval := time.Second
	for _, job := range s.Jobs {
		if job.Interval > 0 && job.Interval < interval {
			interval = job.Interval
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			for _, job := range s.Jobs {
				if job.Interval > 0 {
					last := s.last[job.Name]
					if !last.IsZero() && s.Clock.Now().Sub(last) < job.Interval {
						continue
					}
				}
				if err := s.RunOnce(ctx, job); err != nil {
					continue
				}
				s.last[job.Name] = s.Clock.Now()
			}
		}
	}
}
