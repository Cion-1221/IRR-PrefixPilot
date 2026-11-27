// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

package template

import (
	"strings"
	"testing"

	"irr-prefixpilot/internal/model"
)

func TestRenderLSAndVRConfigs(t *testing.T) {
	cust := model.Customer{CustomerCode: "ALLCLOUD", ASN: 136038}

	// Test LS mode (ASLINE)
	lsOut := RenderJunosPeerConfig(RenderInput{
		Customer:          cust,
		RouterName:        "HKG4.1DHD1.D1.R10.MX10K3",
		LogicalSystem:     "ASLINE",
		AddressFamily:     4,
		DestTag:           "CIA",
		NeighborIP:        "10.1.10.151",
		LocalIPCIDR:       "10.1.10.150/31",
		InterfaceName:     "ae2",
		VLANUnit:          622,
		RTBHCommunityName: "COMM-RTBH-ALL",
		SelectedCommunities: []model.SelectedCommunityItem{
			{PolicyName: "COMM-AS18013-CUG-ADVERT", SortOrder: 100},
			{PolicyName: "COMM-AS18013-CMI-ADVERT", SortOrder: 80},
		},
		Prefixes: []string{"103.10.20.0/22"},
	})

	for _, mustContain := range []string{
		`set logical-systems ASLINE interfaces ae2 unit 622 description "CUST:ALLCLOUD (DEST=CIA LS=ASLINE)"`,
		`set logical-systems ASLINE policy-options prefix-list PL-C-LS-ASLINE-ALLCLOUD-AS136038 103.10.20.0/22`,
		`term RTBH-ALL then next-hop discard`,
		`term IMPORT then community + COMM-AS18013-CMI-ADVERT`,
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

	// Test VR mode (AS18013-DIA): policy-options at root, bgp & interface binding under routing-instances
	vrOut := RenderJunosPeerConfig(RenderInput{
		Customer:        cust,
		RoutingInstance: "AS18013-DIA",
		AddressFamily:   4,
		NeighborIP:      "10.1.10.199",
		InterfaceName:   "ae2",
		VLANUnit:        700,
	})
	if !strings.Contains(vrOut, "set policy-options prefix-list PL-C-VR-AS18013-DIA-ALLCLOUD-AS136038 192.0.2.254/32") {
		t.Fatalf("VR config should place prefix-list at root policy-options with RFC placeholder:\n%s", vrOut)
	}
	if !strings.Contains(vrOut, "set routing-instances AS18013-DIA interface ae2.700") {
		t.Fatalf("VR config missing VRF interface binding:\n%s", vrOut)
	}
	if !strings.Contains(vrOut, "set routing-instances AS18013-DIA protocols bgp group ALLCLOUD-AS136038 neighbor 10.1.10.199") {
		t.Fatalf("VR config missing routing-instances BGP group:\n%s", vrOut)
	}

	// Test dedicated IPv6 ASN (ASNV6 = 65006 != ASN = 65004)
	dualASNCust := model.Customer{CustomerCode: "DUALNET", ASN: 65004, ASNV6: 65006}
	v6Out := RenderJunosPeerConfig(RenderInput{
		Customer:      dualASNCust,
		LogicalSystem: "ASLINE",
		AddressFamily: 6,
		NeighborIP:    "2001:db8:ffff::2",
		Prefixes:      []string{"2001:db8:100::/48"},
	})
	if !strings.Contains(v6Out, "prefix-list PL-C-LS-ASLINE-DUALNET-AS65006-V6 2001:db8:100::/48") ||
		!strings.Contains(v6Out, "protocols bgp group DUALNET-AS65006-V6 peer-as 65006") {
		t.Fatalf("IPv6 config failed to apply dedicated ASNV6 (65006):\n%s", v6Out)
	}
}
