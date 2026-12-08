// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package scheduler

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	_ "time/tzdata" // Embed IANA timezone database for portable static Linux binaries

	"github.com/robfig/cron/v3"
)

// PipelineFunc is the callback invoked on scheduled ticks or manual full-sync triggers.
type PipelineFunc func(ctx context.Context, trigger string) (string, error)

// Status represents the live state of the dynamic Cron scheduler for Dashboard display.
type Status struct {
	Running        bool       `json:"running"`
	CronExpr       string     `json:"cron_expr"`
	Timezone       string     `json:"timezone"`
	NextRunAt      *time.Time `json:"next_run_at"`
	LastRunAt      *time.Time `json:"last_run_at"`
	LastRunSummary string     `json:"last_run_summary"`
}

// Scheduler wraps robfig/cron/v3 with zero-downtime hot schedule replacement and overlap protection.
type Scheduler struct {
	mu             sync.RWMutex
	pipelineMu     sync.Mutex
	running        atomic.Bool
	cronEngine     *cron.Cron
	entryID        cron.EntryID
	cronExpr       string
	timezone       string
	lastRunAt      *time.Time
	lastRunSummary string
	pipelineFn     PipelineFunc
	parser         cron.Parser
}

// New creates and starts a dynamic Scheduler.
func New(initialExpr, initialTZ string, fn PipelineFunc) (*Scheduler, error) {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	c := cron.New(cron.WithParser(parser))

	s := &Scheduler{
		cronEngine: c,
		pipelineFn: fn,
		parser:     parser,
	}
	if err := s.UpdateSchedule(initialExpr, initialTZ); err != nil {
		return nil, err
	}
	c.Start()
	return s, nil
}

// UpdateSchedule validates and hot-swaps the active Cron expression and IANA timezone in memory.
func (s *Scheduler) UpdateSchedule(cronExpr, timezone string) error {
	expr := strings.TrimSpace(cronExpr)
	if expr == "" {
		expr = "0 */2 * * *"
	}
	tz := strings.TrimSpace(timezone)
	if tz == "" {
		tz = "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("invalid IANA timezone %q: %w", tz, err)
	}
	if _, err := s.parser.Parse(expr); err != nil {
		return fmt.Errorf("invalid cron expression %q: %w", expr, err)
	}

	fullSpec := fmt.Sprintf("CRON_TZ=%s %s", tz, expr)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.entryID != 0 {
		s.cronEngine.Remove(s.entryID)
		s.entryID = 0
	}

	id, err := s.cronEngine.AddFunc(fullSpec, func() {
		s.executePipeline("scheduled")
	})
	if err != nil {
		return fmt.Errorf("schedule cron job %q: %w", fullSpec, err)
	}

	s.entryID = id
	s.cronExpr = expr
	s.timezone = tz
	return nil
}

// PreviewNextRuns computes the next `count` execution timestamps for a given Cron expression and timezone.
func PreviewNextRuns(cronExpr, timezone string, count int) ([]time.Time, error) {
	if count <= 0 {
		count = 5
	}
	if count > 20 {
		count = 20
	}
	tz := strings.TrimSpace(timezone)
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	sched, err := parser.Parse(strings.TrimSpace(cronExpr))
	if err != nil {
		return nil, fmt.Errorf("invalid cron expression %q: %w", cronExpr, err)
	}

	cur := time.Now().In(loc)
	out := make([]time.Time, 0, count)
	for i := 0; i < count; i++ {
		cur = sched.Next(cur)
		if cur.IsZero() {
			break
		}
		out = append(out, cur)
	}
	return out, nil
}

// TriggerAsync launches a full synchronization pipeline in the background if one is not already active.
func (s *Scheduler) TriggerAsync(trigger string) bool {
	if s.running.Load() {
		return false
	}
	go s.executePipeline(trigger)
	return true
}

func (s *Scheduler) executePipeline(trigger string) {
	if !s.pipelineMu.TryLock() {
		return
	}
	defer s.pipelineMu.Unlock()

	s.running.Store(true)
	defer s.running.Store(false)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Minute)
	defer cancel()

	var summary string
	if s.pipelineFn != nil {
		res, err := s.pipelineFn(ctx, trigger)
		if err != nil {
			summary = fmt.Sprintf("Failed (%s): %v", trigger, err)
		} else {
			summary = res
		}
	}

	now := time.Now()
	s.mu.Lock()
	s.lastRunAt = &now
	s.lastRunSummary = summary
	s.mu.Unlock()
}

// SeedLastRun restores the latest persisted pipeline execution timestamp and summary on startup.
func (s *Scheduler) SeedLastRun(lastAt *time.Time, summary string) {
	if lastAt == nil && strings.TrimSpace(summary) == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastRunAt == nil {
		s.lastRunAt = lastAt
		s.lastRunSummary = summary
	}
}

// GetStatus returns a snapshot of the scheduler's configuration, next run time, and last execution summary.
func (s *Scheduler) GetStatus() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()

	st := Status{
		Running:        s.running.Load(),
		CronExpr:       s.cronExpr,
		Timezone:       s.timezone,
		LastRunAt:      s.lastRunAt,
		LastRunSummary: s.lastRunSummary,
	}
	if s.entryID != 0 {
		entry := s.cronEngine.Entry(s.entryID)
		if !entry.Next.IsZero() {
			next := entry.Next
			st.NextRunAt = &next
		}
	}
	return st
}

// Stop halts future cron triggers and waits for any active job to finish.
func (s *Scheduler) Stop() {
	ctx := s.cronEngine.Stop()
	<-ctx.Done()
}
