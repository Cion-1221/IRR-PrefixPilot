// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package logger

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDailyRotateCompressAndPrune(t *testing.T) {
	dir := t.TempDir()
	cur := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return cur }

	w, err := NewDailyRotateWriter(dir, "peer-sync", 3, true, clock)
	if err != nil {
		t.Fatalf("NewDailyRotateWriter: %v", err)
	}
	defer w.Close()

	// Write across 6 consecutive days.
	for day := 0; day < 6; day++ {
		cur = time.Date(2026, 11, 20+day, 12, 0, 0, 0, time.UTC)
		msg := `{"time":"2026-11-20T12:00:00Z","level":"INFO","msg":"sync completed","peer_id":42,"cust":"CUST01"}` + "\n"
		if _, err := w.Write([]byte(msg)); err != nil {
			t.Fatalf("write day %d: %v", day, err)
		}
		w.WaitBackground()
	}

	// Active file must exist as peer-sync.log
	if _, err := os.Stat(filepath.Join(dir, "peer-sync.log")); err != nil {
		t.Fatalf("expected active peer-sync.log: %v", err)
	}

	// Current day is 2026-11-25, retentionDays = 3 -> cutoff is 2026-11-22.
	// 2026-11-20 and 2026-11-21 should be pruned; 2026-11-22, 23, 24 should exist as .gz!
	for _, expired := range []string{"peer-sync.log.2026-11-20.gz", "peer-sync.log.2026-11-21.gz"} {
		if _, err := os.Stat(filepath.Join(dir, expired)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be pruned, got err=%v", expired, err)
		}
	}
	for _, kept := range []string{"peer-sync.log.2026-11-22.gz", "peer-sync.log.2026-11-23.gz", "peer-sync.log.2026-11-24.gz"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("expected %s to exist as compressed archive: %v", kept, err)
		}
	}
}
