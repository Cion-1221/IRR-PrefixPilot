// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package diff

import (
	"fmt"
	"strings"
	"testing"
)

func TestComputeUnified(t *testing.T) {
	oldTxt := "198.51.100.0/24\n198.51.101.0/24\n198.51.102.0/24\n198.51.103.0/24\n203.0.113.0/24"
	newTxt := "198.51.100.0/22\n203.0.113.0/24"

	res := ComputeUnified("router/PL-TEST", "irr/PL-TEST", oldTxt, newTxt)
	if !res.HasChanges {
		t.Fatalf("expected changes")
	}
	if res.RemovedCount != 4 || res.AddedCount != 1 {
		t.Fatalf("expected +1 / -4, got +%d / -%d\n%s", res.AddedCount, res.RemovedCount, res.Unified)
	}
	if !strings.Contains(res.Unified, "+198.51.100.0/22") {
		t.Fatalf("missing added line in unified diff:\n%s", res.Unified)
	}
}

func TestComputeUnified10KScale(t *testing.T) {
	var oldLines, newLines []string
	for i := 0; i < 10000; i++ {
		line := fmt.Sprintf("10.%d.%d.0/24", i/256, i%256)
		oldLines = append(oldLines, line)
		if i != 500 && i != 5000 {
			newLines = append(newLines, line)
		}
	}
	newLines = append(newLines, "203.0.113.0/24")

	res := ComputeUnified("router", "irr", strings.Join(oldLines, "\n"), strings.Join(newLines, "\n"))
	if res.AddedCount != 1 || res.RemovedCount != 2 {
		t.Fatalf("expected +1 / -2 on 10K list, got +%d / -%d", res.AddedCount, res.RemovedCount)
	}
}
