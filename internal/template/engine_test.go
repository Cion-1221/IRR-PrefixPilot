// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package template

import (
	"strings"
	"testing"

	"irr-prefixpilot/internal/model"
)

func TestRenderLSAndVRConfigs(t *testing.T) {
	cust := model.Customer{CustomerCode: "CUST01", ASN: 64501}

	// Test LS mode (LS-CORE-01)
	lsOut := RenderJunosPeerConfig(RenderInput{
		Customer:          cust,
		RouterName:        "edge-rtr-01",
		LogicalSystem:     "LS-CORE-01",
		AddressFamily:     4,
		DestTag:           "TRANSIT",
		NeighborIP:        "192.0.2.2",
		LocalIPCIDR:       "192.0.2.1/31",
		InterfaceName:     "ae0",
		VLANUnit:          100,
		RTBHCommunityName: "COMM-RTBH-ALL",
		SelectedCommunities: []model.SelectedCommunityItem{
			{PolicyName: "COMM-UPSTREAM-B-ADVERT", SortOrder: 100},
			{PolicyName: "COMM-UPSTREAM-A-ADVERT", SortOrder: 80},
		},
		Prefixes: []string{"198.51.100.0/22"},
	})

	for _, mustContain := range []string{
		`set logical-systems LS-CORE-01 interfaces ae0 unit 100 description "CUST:CUST01 (DEST=TRANSIT LS=LS-CORE-01)"`,
		`set logical-systems LS-CORE-01 policy-options prefix-list PL-C-LS-LS-CORE-01-CUST01-AS64501 198.51.100.0/22`,
		`term RTBH-ALL then next-hop discard`,
		`term IMPORT then community + COMM-UPSTREAM-A-ADVERT`,
		`term IMPORT then accept`,
		`bmp monitor enable`,
		`prefix-limit teardown 80 idle-timeout 30`,
	} {
		if !strings.Contains(lsOut, mustContain) {
			t.Fatalf("LS config missing %q:\n%s", mustContain, lsOut)
		}
	}
	if strings.Contains(lsOut, "then next term") || strings.Contains(lsOut, "0.0.0.0/0\n") {
		t.Fatalf("LS config must not contain vulnerable next-term fallthrough or 0.0.0.0/0 prefix-list")
	}

	// Test VR mode (VR-PUBLIC-01): policy-options at root, bgp & interface binding under routing-instances
	vrOut := RenderJunosPeerConfig(RenderInput{
		Customer:        cust,
		RoutingInstance: "VR-PUBLIC-01",
		AddressFamily:   4,
		NeighborIP:      "192.0.2.10",
		InterfaceName:   "ae0",
		VLANUnit:        200,
	})
	if !strings.Contains(vrOut, "set policy-options prefix-list PL-C-VR-VR-PUBLIC-01-CUST01-AS64501 192.0.2.254/32") {
		t.Fatalf("VR config should place prefix-list at root policy-options with RFC placeholder:\n%s", vrOut)
	}
	if !strings.Contains(vrOut, "set routing-instances VR-PUBLIC-01 interface ae0.200") {
		t.Fatalf("VR config missing VRF interface binding:\n%s", vrOut)
	}
	if !strings.Contains(vrOut, "set routing-instances VR-PUBLIC-01 protocols bgp group CUST01-AS64501 neighbor 192.0.2.10") {
		t.Fatalf("VR config missing routing-instances BGP group:\n%s", vrOut)
	}

	// Test dedicated IPv6 ASN (ASNV6 = 65006 != ASN = 65004)
	dualASNCust := model.Customer{CustomerCode: "DUALNET", ASN: 65004, ASNV6: 65006}
	v6Out := RenderJunosPeerConfig(RenderInput{
		Customer:      dualASNCust,
		LogicalSystem: "LS-CORE-01",
		AddressFamily: 6,
		NeighborIP:    "2001:db8:ffff::2",
		Prefixes:      []string{"2001:db8:100::/48"},
	})
	if !strings.Contains(v6Out, "prefix-list PL-C-LS-LS-CORE-01-DUALNET-AS65006-V6 2001:db8:100::/48") ||
		!strings.Contains(v6Out, "protocols bgp group DUALNET-AS65006-V6 peer-as 65006") {
		t.Fatalf("IPv6 config failed to apply dedicated ASNV6 (65006):\n%s", v6Out)
	}

	// Test Multi-ASN Customer sharing one IRRPolicy Prefix-List across Peer AS64601 and Peer AS64602
	multiCust := model.Customer{CustomerCode: "CUSTMULTI", ASN: 64601}
	sharedPeer1 := RenderJunosPeerConfig(RenderInput{
		Customer:         multiCust,
		PeerASN:          64601,
		IRRPolicyCode:    "SHARED-ALL",
		SharedPrefixList: true,
		LogicalSystem:    "LS-CORE-01",
		AddressFamily:    4,
		NeighborIP:       "192.0.2.10",
		Prefixes:         []string{"198.51.100.0/22"},
	})
	sharedPeer2 := RenderJunosPeerConfig(RenderInput{
		Customer:         multiCust,
		PeerASN:          64602,
		IRRPolicyCode:    "SHARED-ALL",
		SharedPrefixList: true,
		LogicalSystem:    "LS-CORE-01",
		AddressFamily:    4,
		NeighborIP:       "192.0.2.12",
		Prefixes:         []string{"198.51.100.0/22"},
	})
	if !strings.Contains(sharedPeer1, "protocols bgp group CUSTMULTI-AS64601 peer-as 64601") ||
		!strings.Contains(sharedPeer1, "prefix-list PL-C-LS-LS-CORE-01-CUSTMULTI-SHARED-ALL 198.51.100.0/22") {
		t.Fatalf("sharedPeer1 unexpected output:\n%s", sharedPeer1)
	}
	if !strings.Contains(sharedPeer2, "protocols bgp group CUSTMULTI-AS64602 peer-as 64602") ||
		!strings.Contains(sharedPeer2, "policy-statement RP-C-LS-LS-CORE-01-CUSTMULTI-AS64602-IN term IMPORT from prefix-list-filter PL-C-LS-LS-CORE-01-CUSTMULTI-SHARED-ALL") {
		t.Fatalf("sharedPeer2 failed to reference shared prefix-list while keeping per-ASN policy & group:\n%s", sharedPeer2)
	}
}
