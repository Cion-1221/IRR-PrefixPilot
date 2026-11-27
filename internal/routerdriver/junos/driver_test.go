// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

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
						"name": "PL-C-VR-AS18013-DIA-ALLCLOUD-AS136038",
						"prefix-list-item": [
							{"name": "203.0.113.0/24"},
							{"name": "198.51.100.0/22"}
						]
					}
				]
			},
			"logical-systems": [
				{
					"name": "ASLINE",
					"policy-options": {
						"prefix-list": [
							{
								"name": "PL-C-LS-ASLINE-ALLCLOUD-AS136038",
								"prefix-list-item": [
									{"name": "103.10.20.0/22"}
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
		t.Fatalf("expected 2 collected prefix-lists (global + ASLINE), got %d", len(collected))
	}

	// Valid candidate diff strictly inside prefix-lists
	safeDiff := `
[edit policy-options prefix-list PL-C-VR-AS18013-DIA-ALLCLOUD-AS136038]
-    0.0.0.0/0;
+    203.0.113.0/24;
[edit logical-systems ASLINE policy-options]
+   prefix-list PL-C-LS-ASLINE-ALLCLOUD-AS136038 {
+       103.10.20.0/22;
+   }
`
	if err := AssertDiffStrictlyPrefixListOnly(safeDiff); err != nil {
		t.Fatalf("expected safeDiff to pass assertion, got: %v", err)
	}

	// Malicious / buggy diff touching protocols bgp MUST be rejected!
	unsafeDiff := `
[edit protocols bgp group ALLCLOUD-AS136038]
-    neighbor 10.1.10.151;
`
	if err := AssertDiffStrictlyPrefixListOnly(unsafeDiff); err == nil {
		t.Fatalf("expected unsafeDiff touching protocols bgp to fail assertion!")
	}

	// Verify replace payload generation
	payload, lines, err := BuildJunosReplacePayload([]routerdriver.PrefixListUpdateItem{
		{LogicalSystem: "", PrefixListName: "PL-C-VR-AS18013-DIA-ALLCLOUD", Prefixes: []string{"203.0.113.0/24"}},
		{LogicalSystem: "ASLINE", PrefixListName: "PL-C-LS-ASLINE-ALLCLOUD", Prefixes: []string{"103.10.20.0/22"}},
	})
	if err != nil || lines != 2 || payload == "" {
		t.Fatalf("BuildJunosReplacePayload failed: err=%v lines=%d", err, lines)
	}
}
