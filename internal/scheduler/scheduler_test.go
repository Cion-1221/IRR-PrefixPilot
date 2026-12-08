// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestSchedulerHotReloadAndExecution(t *testing.T) {
	var runs atomic.Int32
	s, err := New("0 */2 * * *", "Asia/Hong_Kong", func(_ context.Context, trigger string) (string, error) {
		runs.Add(1)
		return "ok:" + trigger, nil
	})
	if err != nil {
		t.Fatalf("New scheduler failed: %v", err)
	}
	defer s.Stop()

	// Hot-swap to Asia/Tokyo (UTC+9) and @every 1s to verify live cron firing
	if err := s.UpdateSchedule("@every 1s", "Asia/Tokyo"); err != nil {
		t.Fatalf("UpdateSchedule failed: %v", err)
	}

	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) && runs.Load() == 0 {
		time.Sleep(50 * time.Millisecond)
	}
	if runs.Load() == 0 {
		t.Fatalf("expected scheduled pipeline to fire at least once after hot-reload")
	}

	st := s.GetStatus()
	if st.Timezone != "Asia/Tokyo" || st.LastRunAt == nil || st.LastRunSummary != "ok:scheduled" {
		t.Fatalf("unexpected scheduler status: %+v", st)
	}
}
