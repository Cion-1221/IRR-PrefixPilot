// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package junos

import (
	"testing"

	"irr-prefixpilot/internal/routerdriver"
)

func TestParseCollectedPrefixListsAndDiffSafety(t *testing.T) {
	sampleJSON := `{
		"configuration": {
			"policy-options": {
				"prefix-list": [
					{
						"name": "PL-C-VR-VR-PUBLIC-01-CUST01-AS64501",
						"prefix-list-item": [
							{"name": "203.0.113.0/24"},
							{"name": "198.51.100.0/22"}
						]
					}
				]
			},
			"logical-systems": [
				{
					"name": "LS-CORE-01",
					"policy-options": {
						"prefix-list": [
							{
								"name": "PL-C-LS-LS-CORE-01-CUST01-AS64501",
								"prefix-list-item": [
									{"name": "192.0.2.0/24"}
								]
							}
						]
					}
				}
			]
		}
	}`

	collected, err := ParseCollectedPrefixListsJSON([]byte(sampleJSON))
	if err != nil {
		t.Fatalf("ParseCollectedPrefixListsJSON: %v", err)
	}
	if len(collected) != 2 {
		t.Fatalf("expected 2 collected prefix-lists (global + LS-CORE-01), got %d", len(collected))
	}

	// Valid candidate diff strictly inside prefix-lists
	safeDiff := `
[edit policy-options prefix-list PL-C-VR-VR-PUBLIC-01-CUST01-AS64501]
-    0.0.0.0/0;
+    203.0.113.0/24;
[edit logical-systems LS-CORE-01 policy-options]
+   prefix-list PL-C-LS-LS-CORE-01-CUST01-AS64501 {
+       192.0.2.0/24;
+   }
`
	if err := AssertDiffStrictlyPrefixListOnly(safeDiff); err != nil {
		t.Fatalf("expected safeDiff to pass assertion, got: %v", err)
	}

	// Malicious / buggy diff touching protocols bgp MUST be rejected!
	unsafeDiff := `
[edit protocols bgp group CUST01-AS64501]
-    neighbor 192.0.2.2;
`
	if err := AssertDiffStrictlyPrefixListOnly(unsafeDiff); err == nil {
		t.Fatalf("expected unsafeDiff touching protocols bgp to fail assertion!")
	}

	// Verify replace payload generation
	payload, lines, err := BuildJunosReplacePayload([]routerdriver.PrefixListUpdateItem{
		{LogicalSystem: "", PrefixListName: "PL-C-VR-VR-PUBLIC-01-CUST01", Prefixes: []string{"203.0.113.0/24"}},
		{LogicalSystem: "LS-CORE-01", PrefixListName: "PL-C-LS-LS-CORE-01-CUST01", Prefixes: []string{"192.0.2.0/24"}},
	})
	if err != nil || lines != 2 || payload == "" {
		t.Fatalf("BuildJunosReplacePayload failed: err=%v lines=%d", err, lines)
	}
}
