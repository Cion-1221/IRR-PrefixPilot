// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package template

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"irr-prefixpilot/internal/model"
)

// RenderInput encapsulates all parameters required to assemble a hardened Junos BGP Peer configuration.
type RenderInput struct {
	Customer            model.Customer
	PeerASN             uint32 // Explicit customer ASN selected for this BGP session (0 = Customer.EffectiveASN(AddressFamily))
	IRRPolicyCode       string // Optional IRRPolicy code when SharedPrefixList is enabled
	SharedPrefixList    bool   // When true, suggests a shared customer/policy prefix-list name across multiple Peer ASNs
	RouterName          string
	LogicalSystem       string // "" for root/global
	RoutingInstance     string // "" for main table
	AddressFamily       int    // 4 or 6
	DestTag             string // e.g., "TRANSIT"
	BGPGroupName        string
	NeighborIP          string
	LocalIPCIDR         string
	InterfaceName       string
	VLANUnit            int
	PrefixListName      string
	PolicyInName        string
	PolicyOutName       string
	ExportRouteMode     string // full | default_only | full_and_default
	BGPPrefixLimit      int
	MD5Plaintext        string
	RTBHCommunityName   string
	SelectedCommunities []model.SelectedCommunityItem
	IllegalRFLName      string
	LocalPrefImport     int
	LocalPrefRTBH       int
	AllowLenMin         int
	AllowLenMax         int
	ExportAllowLenMax   int      // Optional separate outbound max mask (defaults to AllowLenMax if <= 0)
	Prefixes            []string // canonical prefixes from bgpq4 (uses safe RFC placeholder if empty)
}

// NamingSuggestions returns standard Junos object names derived from LSYS, VR, CustomerCode, ASN, and AddressFamily.
type NamingSuggestions struct {
	BGPGroupName   string `json:"bgp_group_name"`
	PrefixListName string `json:"prefix_list_name"`
	PolicyInName   string `json:"policy_in_name"`
	PolicyOutName  string `json:"policy_out_name"`
}

// SuggestNames builds standardized Junos object names matching carrier conventions.
func SuggestNames(customerCode string, asn uint32, logicalSystem, routingInstance string, af int) NamingSuggestions {
	return SuggestNamesWithPolicy(customerCode, asn, "", false, logicalSystem, routingInstance, af)
}

// SuggestNamesWithPolicy builds standardized Junos object names, supporting either per-ASN prefix-lists
// (`PL-C-<SCOPE>-<CUST>-AS<ASN>[-V6]`) or policy-shared prefix-lists (`PL-C-<SCOPE>-<CUST>-<POLICY>[-V6]`)
// when multiple ASNs of the same customer share one AS-SET on the same router.
func SuggestNamesWithPolicy(customerCode string, asn uint32, policyCode string, sharedPL bool, logicalSystem, routingInstance string, af int) NamingSuggestions {
	cust := sanitizeIdentifier(strings.ToUpper(strings.TrimSpace(customerCode)))
	ls := sanitizeIdentifier(strings.ToUpper(strings.TrimSpace(logicalSystem)))
	vr := sanitizeIdentifier(strings.ToUpper(strings.TrimSpace(routingInstance)))

	scopeParts := []string{}
	if ls != "" {
		scopeParts = append(scopeParts, "LS-"+ls)
	}
	if vr != "" {
		scopeParts = append(scopeParts, "VR-"+vr)
	}
	scope := "GLOBAL"
	if len(scopeParts) > 0 {
		scope = strings.Join(scopeParts, "-")
	}

	afSuffix := ""
	if af == 6 {
		afSuffix = "-V6"
	}

	group := fmt.Sprintf("%s-AS%d%s", cust, asn, afSuffix)
	var pl string
	if sharedPL {
		polTag := sanitizeIdentifier(strings.ToUpper(strings.TrimSpace(policyCode)))
		if polTag == "" || polTag == "DEFAULT" {
			polTag = "SHARED"
		}
		pl = fmt.Sprintf("PL-C-%s-%s-%s%s", scope, cust, polTag, afSuffix)
	} else {
		pl = fmt.Sprintf("PL-C-%s-%s-AS%d%s", scope, cust, asn, afSuffix)
	}
	polIn := fmt.Sprintf("RP-C-%s-%s-AS%d%s-IN", scope, cust, asn, afSuffix)
	polOut := fmt.Sprintf("RP-C-%s-%s-AS%d%s-OUT", scope, cust, asn, afSuffix)

	return NamingSuggestions{
		BGPGroupName:   group,
		PrefixListName: pl,
		PolicyInName:   polIn,
		PolicyOutName:  polOut,
	}
}

// RecommendedPrefixLimit calculates max(100, ceil(prefixCount * 1.5)).
func RecommendedPrefixLimit(prefixCount int) int {
	calc := int(math.Ceil(float64(prefixCount) * 1.5))
	if calc < 100 {
		return 100
	}
	return calc
}

// RenderJunosPeerConfig generates a complete, hardened Junos `set` command configuration for a customer BGP Peer,
// supporting Global, Logical-System (LS), Routing-Instance (VR), and nested LS+VR hierarchies.
func RenderJunosPeerConfig(in RenderInput) string {
	ls := strings.TrimSpace(in.LogicalSystem)
	vr := strings.TrimSpace(in.RoutingInstance)
	af := in.AddressFamily
	if af != 6 {
		af = 4
	}
	peerASN := in.PeerASN
	if peerASN == 0 {
		peerASN = in.Customer.EffectiveASN(af)
	}

	names := SuggestNamesWithPolicy(in.Customer.CustomerCode, peerASN, in.IRRPolicyCode, in.SharedPrefixList, ls, vr, af)
	if strings.TrimSpace(in.BGPGroupName) == "" {
		in.BGPGroupName = names.BGPGroupName
	}
	if strings.TrimSpace(in.PrefixListName) == "" {
		in.PrefixListName = names.PrefixListName
	}
	if strings.TrimSpace(in.PolicyInName) == "" {
		in.PolicyInName = names.PolicyInName
	}
	if strings.TrimSpace(in.PolicyOutName) == "" {
		in.PolicyOutName = names.PolicyOutName
	}
	if strings.TrimSpace(in.RTBHCommunityName) == "" {
		in.RTBHCommunityName = "COMM-RTBH-ALL"
	}
	if strings.TrimSpace(in.IllegalRFLName) == "" {
		in.IllegalRFLName = "ILLEGAL-ROUTE"
	}
	if in.LocalPrefImport <= 0 {
		in.LocalPrefImport = 500
	}
	if in.LocalPrefRTBH <= 0 {
		in.LocalPrefRTBH = 600
	}
	if af == 4 {
		if in.AllowLenMin <= 0 {
			in.AllowLenMin = 8
		}
		if in.AllowLenMax <= 0 {
			in.AllowLenMax = 24
		}
	} else {
		if in.AllowLenMin <= 0 {
			in.AllowLenMin = 16
		}
		if in.AllowLenMax <= 0 {
			in.AllowLenMax = 48
		}
	}
	if in.BGPPrefixLimit <= 0 {
		in.BGPPrefixLimit = RecommendedPrefixLimit(len(in.Prefixes))
	}

	// Hierarchy prefixes:
	// - policy-options & interfaces live at root or under `logical-systems <LS>`
	// - protocols bgp lives at root/LS or under `(logical-systems <LS>) routing-instances <VR>`
	baseRoot := "set"
	if ls != "" {
		baseRoot = "set logical-systems " + ls
	}
	bgpRoot := baseRoot
	if vr != "" {
		bgpRoot = baseRoot + " routing-instances " + vr
	}

	familyKw := "inet"
	wildcardRoute := "0.0.0.0/0"
	rtbhBadRange := "/0-/31"
	maxHostBits := 32
	placeholderPrefix := "192.0.2.254/32"
	if af == 6 {
		familyKw = "inet6"
		wildcardRoute = "::/0"
		rtbhBadRange = "/0-/127"
		maxHostBits = 128
		placeholderPrefix = "2001:db8::ffff/128"
	}

	// Sort selected communities deterministically by (SortOrder ASC, PolicyName ASC)
	comms := make([]model.SelectedCommunityItem, len(in.SelectedCommunities))
	copy(comms, in.SelectedCommunities)
	sort.Slice(comms, func(i, j int) bool {
		if comms[i].SortOrder != comms[j].SortOrder {
			return comms[i].SortOrder < comms[j].SortOrder
		}
		return comms[i].PolicyName < comms[j].PolicyName
	})

	var sb strings.Builder
	sb.Grow(4096 + len(in.Prefixes)*72)

	sb.WriteString(fmt.Sprintf("/* Generated by IRR PrefixPilot | Router: %s | Customer: %s (AS%d) */\n",
		nonEmpty(in.RouterName, "N/A"), in.Customer.CustomerCode, peerASN))

	// 1. Interface & VRF binding section (rendered if InterfaceName is provided)
	if strings.TrimSpace(in.InterfaceName) != "" {
		sb.WriteString("\n/* === 1. Interface & Instance Binding === */\n")
		ifd := strings.TrimSpace(in.InterfaceName)
		unit := in.VLANUnit
		if unit > 0 {
			sb.WriteString(fmt.Sprintf("%s interfaces %s unit %d vlan-id %d\n", baseRoot, ifd, unit, unit))
		}
		descMeta := buildDescriptionMeta(in.DestTag, ls, vr)
		sb.WriteString(fmt.Sprintf("%s interfaces %s unit %d description \"CUST:%s%s\"\n",
			baseRoot, ifd, unit, strings.ToUpper(in.Customer.CustomerCode), descMeta))
		if strings.TrimSpace(in.LocalIPCIDR) != "" {
			sb.WriteString(fmt.Sprintf("%s interfaces %s unit %d family %s address %s\n",
				baseRoot, ifd, unit, familyKw, strings.TrimSpace(in.LocalIPCIDR)))
		}
		if vr != "" {
			sb.WriteString(fmt.Sprintf("%s interface %s.%d\n", bgpRoot, ifd, unit))
		}
	}

	// 2. Initial Prefix-List (populated with live bgpq4 prefixes or safe RFC placeholder — never 0.0.0.0/0)
	sb.WriteString("\n/* === 2. Initial Customer Prefix-List (Continuously Maintained by IRR PrefixPilot) === */\n")
	pfxs := in.Prefixes
	if len(pfxs) == 0 {
		pfxs = []string{placeholderPrefix}
	}
	for _, p := range pfxs {
		p = strings.TrimSpace(p)
		if p != "" {
			sb.WriteString(fmt.Sprintf("%s policy-options prefix-list %s %s\n", baseRoot, in.PrefixListName, p))
		}
	}

	// 3. Hardened Inbound Routing Policy (eliminating next-term fallthrough & enforcing RTBH discard)
	sb.WriteString("\n/* === 3. Hardened Inbound Routing Policy === */\n")
	polInPrefix := fmt.Sprintf("%s policy-options policy-statement %s", baseRoot, in.PolicyInName)

	sb.WriteString(fmt.Sprintf("%s term ILLEGAL-ROUTE from route-filter-list %s\n", polInPrefix, in.IllegalRFLName))
	sb.WriteString(fmt.Sprintf("%s term ILLEGAL-ROUTE then reject\n", polInPrefix))

	sb.WriteString(fmt.Sprintf("%s term REJECT-BAD-RTBH-LEN from community %s\n", polInPrefix, in.RTBHCommunityName))
	sb.WriteString(fmt.Sprintf("%s term REJECT-BAD-RTBH-LEN from route-filter %s prefix-length-range %s\n", polInPrefix, wildcardRoute, rtbhBadRange))
	sb.WriteString(fmt.Sprintf("%s term REJECT-BAD-RTBH-LEN then reject\n", polInPrefix))

	sb.WriteString(fmt.Sprintf("%s term RTBH-ALL from community %s\n", polInPrefix, in.RTBHCommunityName))
	sb.WriteString(fmt.Sprintf("%s term RTBH-ALL from prefix-list-filter %s orlonger\n", polInPrefix, in.PrefixListName))
	sb.WriteString(fmt.Sprintf("%s term RTBH-ALL then local-preference %d\n", polInPrefix, in.LocalPrefRTBH))
	sb.WriteString(fmt.Sprintf("%s term RTBH-ALL then community = %s\n", polInPrefix, in.RTBHCommunityName))
	sb.WriteString(fmt.Sprintf("%s term RTBH-ALL then next-hop discard\n", polInPrefix))
	sb.WriteString(fmt.Sprintf("%s term RTBH-ALL then accept\n", polInPrefix))

	sb.WriteString(fmt.Sprintf("%s term REJECT-UNAUTH-RTBH from community %s\n", polInPrefix, in.RTBHCommunityName))
	sb.WriteString(fmt.Sprintf("%s term REJECT-UNAUTH-RTBH then reject\n", polInPrefix))

	hasInvalidLenGuard := false
	if in.AllowLenMin > 0 {
		sb.WriteString(fmt.Sprintf("%s term REJECT-INVALID-LEN from route-filter %s prefix-length-range /0-/%d\n",
			polInPrefix, wildcardRoute, in.AllowLenMin-1))
		hasInvalidLenGuard = true
	}
	if in.AllowLenMax < maxHostBits {
		sb.WriteString(fmt.Sprintf("%s term REJECT-INVALID-LEN from route-filter %s prefix-length-range /%d-/%d\n",
			polInPrefix, wildcardRoute, in.AllowLenMax+1, maxHostBits))
		hasInvalidLenGuard = true
	}
	if hasInvalidLenGuard {
		sb.WriteString(fmt.Sprintf("%s term REJECT-INVALID-LEN then reject\n", polInPrefix))
	}

	sb.WriteString(fmt.Sprintf("%s term IMPORT from prefix-list-filter %s orlonger\n", polInPrefix, in.PrefixListName))
	sb.WriteString(fmt.Sprintf("%s term IMPORT then local-preference %d\n", polInPrefix, in.LocalPrefImport))
	for _, c := range comms {
		if strings.TrimSpace(c.PolicyName) == "" || c.Category == model.CommunityCatRTBH {
			continue
		}
		sb.WriteString(fmt.Sprintf("%s term IMPORT then community + %s\n", polInPrefix, strings.TrimSpace(c.PolicyName)))
	}
	sb.WriteString(fmt.Sprintf("%s term IMPORT then accept\n", polInPrefix))
	sb.WriteString(fmt.Sprintf("%s term DEF then reject\n", polInPrefix))

	// 4. Outbound Routing Policy
	sb.WriteString("\n/* === 4. Outbound Routing Policy === */\n")
	polOutPrefix := fmt.Sprintf("%s policy-options policy-statement %s", baseRoot, in.PolicyOutName)
	sb.WriteString(fmt.Sprintf("%s term ILLEGAL-ROUTE from route-filter-list %s\n", polOutPrefix, in.IllegalRFLName))
	sb.WriteString(fmt.Sprintf("%s term ILLEGAL-ROUTE then reject\n", polOutPrefix))

	mode := strings.ToLower(strings.TrimSpace(in.ExportRouteMode))
	if mode == "default_only" || mode == "full_and_default" {
		sb.WriteString(fmt.Sprintf("%s term EXPORT-DEFAULT from route-filter %s exact\n", polOutPrefix, wildcardRoute))
		sb.WriteString(fmt.Sprintf("%s term EXPORT-DEFAULT then accept\n", polOutPrefix))
	}
	if mode != "default_only" {
		exportMax := in.ExportAllowLenMax
		if exportMax <= 0 {
			exportMax = in.AllowLenMax
		}
		sb.WriteString(fmt.Sprintf("%s term EXPORT from route-filter %s prefix-length-range /%d-/%d\n",
			polOutPrefix, wildcardRoute, in.AllowLenMin, exportMax))
		sb.WriteString(fmt.Sprintf("%s term EXPORT then accept\n", polOutPrefix))
	}
	sb.WriteString(fmt.Sprintf("%s term DEF then reject\n", polOutPrefix))

	// 5. BGP Group & Neighbor Session
	sb.WriteString("\n/* === 5. BGP Group & Neighbor Configuration === */\n")
	grpPrefix := fmt.Sprintf("%s protocols bgp group %s", bgpRoot, in.BGPGroupName)
	sb.WriteString(fmt.Sprintf("%s type external\n", grpPrefix))
	sb.WriteString(fmt.Sprintf("%s peer-as %d\n", grpPrefix, peerASN))
	sb.WriteString(fmt.Sprintf("%s remove-private\n", grpPrefix))
	sb.WriteString(fmt.Sprintf("%s bmp monitor enable\n", grpPrefix))
	sb.WriteString(fmt.Sprintf("%s import %s\n", grpPrefix, in.PolicyInName))
	sb.WriteString(fmt.Sprintf("%s export %s\n", grpPrefix, in.PolicyOutName))
	sb.WriteString(fmt.Sprintf("%s family %s unicast prefix-limit maximum %d\n", grpPrefix, familyKw, in.BGPPrefixLimit))
	sb.WriteString(fmt.Sprintf("%s family %s unicast prefix-limit teardown 80 idle-timeout 30\n", grpPrefix, familyKw))
	if strings.TrimSpace(in.MD5Plaintext) != "" {
		sb.WriteString(fmt.Sprintf("%s authentication-key %q\n", grpPrefix, in.MD5Plaintext))
	}
	sb.WriteString(fmt.Sprintf("%s neighbor %s\n", grpPrefix, strings.TrimSpace(in.NeighborIP)))

	return sb.String()
}

func buildDescriptionMeta(destTag, ls, vr string) string {
	var parts []string
	if strings.TrimSpace(destTag) != "" {
		parts = append(parts, "DEST="+strings.TrimSpace(destTag))
	}
	if ls != "" {
		parts = append(parts, "LS="+ls)
	}
	if vr != "" {
		parts = append(parts, "VR="+vr)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " ") + ")"
}

func sanitizeIdentifier(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '.' {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func nonEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
