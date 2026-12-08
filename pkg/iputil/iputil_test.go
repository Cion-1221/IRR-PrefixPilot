// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package iputil

import (
	"testing"
)

func TestNormalizeAndSortPrefixes(t *testing.T) {
	raw := []string{
		"203.0.113.0/24;",
		"10.1.0.5/16",
		"198.51.100.0/22",
		"198.51.100.0/24",
		"203.0.113.0/24", // duplicate
		"",
	}
	pfxs, err := NormalizeAndSortPrefixes(raw, 4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pfxs) != 4 {
		t.Fatalf("expected 4 deduplicated prefixes, got %d", len(pfxs))
	}
	text, sha := FormatCanonical(pfxs)
	want := "10.1.0.0/16\n198.51.100.0/22\n198.51.100.0/24\n203.0.113.0/24"
	if text != want {
		t.Fatalf("canonical mismatch:\ngot:\n%s\nwant:\n%s", text, want)
	}
	if len(sha) != 64 {
		t.Fatalf("expected 64-char sha256, got %q", sha)
	}
}
