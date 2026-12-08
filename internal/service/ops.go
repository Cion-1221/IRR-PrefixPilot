// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"irr-prefixpilot/internal/irr"
	"irr-prefixpilot/internal/model"
	"irr-prefixpilot/internal/repository"
	"irr-prefixpilot/internal/routerdriver"
	"irr-prefixpilot/internal/template"
	"irr-prefixpilot/pkg/diff"
	"irr-prefixpilot/pkg/iputil"
)

// TestRouterNetconf tests live SSH NETCONF connectivity and updates router health timestamps.
func (s *Service) TestRouterNetconf(ctx context.Context, routerID uint64) (string, error) {
	rtr, err := s.repo.GetRouter(ctx, routerID)
	if err != nil {
		return "", err
	}
	drv, err := s.getDriver(rtr.Vendor)
	if err != nil {
		return "", err
	}
	spec, err := s.buildConnSpec(ctx, rtr)
	if err != nil {
		return "", err
	}
	summary, err := drv.TestConnection(ctx, spec)
	now := time.Now()
	if err != nil {
		_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, nil, truncateErr(err))
		return "", err
	}
	_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, &now, "")
	return summary, nil
}

// SyncMetadataResult summarizes discovered LSYS, VRs, and imported BGP Communities from a router.
type SyncMetadataResult struct {
	LogicalSystems      []string `json:"logical_systems"`
	RoutingInstances    []string `json:"routing_instances"`
	CommunitiesScanned  int      `json:"communities_scanned"`
	CommunitiesImported int      `json:"communities_imported"`
}

// SyncRouterMetadata scans a router via read-only NETCONF to import available LSYS, VRs, and BGP Communities.
func (s *Service) SyncRouterMetadata(ctx context.Context, routerID uint64) (*SyncMetadataResult, error) {
	rtr, err := s.repo.GetRouter(ctx, routerID)
	if err != nil {
		return nil, err
	}
	drv, err := s.getDriver(rtr.Vendor)
	if err != nil {
		return nil, err
	}
	spec, err := s.buildConnSpec(ctx, rtr)
	if err != nil {
		return nil, err
	}
	meta, err := drv.DiscoverMetadata(ctx, spec)
	now := time.Now()
	if err != nil {
		_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, nil, truncateErr(err))
		return nil, err
	}
	_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, &now, "")

	mergedLS := mergeStringJSON(string(rtr.AvailableLSYSJSON), meta.LogicalSystems)
	mergedVR := mergeStringJSON(string(rtr.AvailableVRsJSON), meta.RoutingInstances)
	lsBytes, _ := json.Marshal(mergedLS)
	vrBytes, _ := json.Marshal(mergedVR)
	rtr.AvailableLSYSJSON = model.LongText(lsBytes)
	rtr.AvailableVRsJSON = model.LongText(vrBytes)
	if err := s.repo.UpdateRouter(ctx, rtr); err != nil {
		return nil, err
	}

	// Sync discovered Logical Systems and Routing Instances into Web dictionaries automatically.
	for _, lsName := range meta.LogicalSystems {
		_, _ = s.repo.UpsertLogicalSystemFromRouter(ctx, lsName, rtr.ID, fmt.Sprintf("Discovered from %s", rtr.Name))
	}
	if len(meta.DetailedRoutingInstances) > 0 {
		for _, dri := range meta.DetailedRoutingInstances {
			_, _ = s.repo.UpsertRoutingInstanceFromRouter(ctx, dri.Name, dri.ParentLogicalSystem, dri.InstanceType, rtr.ID, fmt.Sprintf("Discovered from %s", rtr.Name))
		}
	} else {
		for _, vrName := range meta.RoutingInstances {
			_, _ = s.repo.UpsertRoutingInstanceFromRouter(ctx, vrName, "", "virtual-router", rtr.ID, fmt.Sprintf("Discovered from %s", rtr.Name))
		}
	}

	imported := 0
	for idx, dc := range meta.Communities {
		cat := classifyCommunityName(dc.PolicyName)
		created, err := s.repo.UpsertCommunityByName(ctx, &model.BGPCommunity{
			PolicyName:     dc.PolicyName,
			CommunityValue: dc.CommunityValue,
			Category:       cat,
			Description:    fmt.Sprintf("Imported from %s", rtr.Name),
			SortOrder:      100 + idx*10,
			Enabled:        true,
		})
		if err == nil && created {
			imported++
		}
	}

	return &SyncMetadataResult{
		LogicalSystems:      mergedLS,
		RoutingInstances:    mergedVR,
		CommunitiesScanned:  len(meta.Communities),
		CommunitiesImported: imported,
	}, nil
}

func classifyCommunityName(name string) string {
	u := strings.ToUpper(name)
	switch {
	case strings.Contains(u, "RTBH") || strings.Contains(u, "BLACKHOLE"):
		return model.CommunityCatRTBH
	case strings.Contains(u, "ADVERT") || strings.Contains(u, "EXPORT"):
		return model.CommunityCatIPTAdvert
	case strings.Contains(u, "CUST") || strings.Contains(u, "PREF"):
		return model.CommunityCatCustomerTag
	default:
		return model.CommunityCatOther
	}
}

func mergeStringJSON(existingJSON string, incoming []string) []string {
	var cur []string
	_ = json.Unmarshal([]byte(existingJSON), &cur)
	seen := make(map[string]struct{})
	var out []string
	for _, s := range append(cur, incoming...) {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			out = append(out, v)
		}
	}
	sort.Strings(out)
	if out == nil {
		return []string{}
	}
	return out
}

// RefreshIRRPolicy triggers an immediate concurrent bgpq4 lookup (-4 and -6) for a single IRRPolicy,
// persisting policy-scoped snapshots/revisions and updating sync_status for bound BGP Peers.
func (s *Service) RefreshIRRPolicy(ctx context.Context, policyID uint64) ([]irr.FetchOutcome, error) {
	pol, err := s.repo.GetIRRPolicy(ctx, policyID)
	if err != nil {
		return nil, err
	}
	cust, err := s.repo.GetCustomer(ctx, pol.CustomerID)
	if err != nil {
		return nil, err
	}
	settings, _ := s.repo.GetSettingsMap(ctx)
	keep := parsePositiveInt(settings["irr_keep_revisions"], 30)
	opts := irr.Options{
		DefaultServer:      settings["irr_server_host"],
		DefaultMaxMaskV4:   parsePositiveInt(settings["irr_max_mask_v4"], 24),
		DefaultMaxMaskV6:   parsePositiveInt(settings["irr_max_mask_v6"], 48),
		Concurrency:        2,
		PrivateConcurrency: 4,
		TimeoutSec:         parsePositiveInt(settings["irr_cmd_timeout_sec"], 60),
		MaxRetries:         1,
	}

	effCust := pol.ToCustomerConfig(*cust)
	var jobs []irr.JobSpec
	for _, af := range []int{4, 6} {
		prevCount := 0
		if snap, _ := s.repo.GetPolicyIRRSnapshot(ctx, cust.ID, pol.ID, af); snap != nil {
			prevCount = snap.PrefixCount
		}
		jobs = append(jobs, irr.JobSpec{
			Customer:        effCust,
			PolicyID:        pol.ID,
			PolicyCode:      pol.PolicyCode,
			AddressFamily:   af,
			PrevPrefixCount: prevCount,
		})
	}

	results := s.irrEngine.FetchBatch(ctx, jobs, opts)
	var saveErrors []string
	for _, oc := range results {
		if oc.BlockedOverwrite {
			if bErr := s.repo.SaveBlockedPolicyIRRSnapshot(ctx, cust.ID, pol.ID, oc.AddressFamily, oc.QueryTarget, oc.Status, oc.ErrorMessage); bErr != nil {
				saveErrors = append(saveErrors, fmt.Sprintf("IPv%d: %v", oc.AddressFamily, bErr))
			}
		} else {
			if _, _, _, sErr := s.repo.SaveValidPolicyIRRSnapshot(
				ctx, cust.ID, pol.ID, oc.AddressFamily, oc.QueryTarget, oc.PrefixCount, oc.CanonicalText, oc.SHA256, oc.Status, oc.ErrorMessage, keep,
			); sErr != nil {
				saveErrors = append(saveErrors, fmt.Sprintf("IPv%d: %v", oc.AddressFamily, sErr))
			}
		}
	}
	if len(saveErrors) > 0 {
		return results, fmt.Errorf("persist IRR policy snapshot failed: %s", strings.Join(saveErrors, "; "))
	}

	peers, _ := s.repo.ListPeers(ctx, repository.PeerFilter{CustomerID: cust.ID, IRRPolicyID: pol.ID})
	for i := range peers {
		s.recomputeSinglePeerStatus(ctx, &peers[i])
	}
	return results, nil
}

// RefreshCustomerIRR triggers an immediate concurrent bgpq4 lookup for both IPv4 (-4) and IPv6 (-6)
// across all enabled IRR Policies belonging to a Customer (deduplicating shared AS-SET queries).
func (s *Service) RefreshCustomerIRR(ctx context.Context, customerID uint64) ([]irr.FetchOutcome, error) {
	cust, err := s.repo.GetCustomer(ctx, customerID)
	if err != nil {
		return nil, err
	}
	policies, _ := s.repo.ListIRRPolicies(ctx, cust.ID)
	if len(policies) == 0 {
		if defPol, dErr := s.repo.GetDefaultIRRPolicyForCustomer(ctx, cust.ID); dErr == nil && defPol != nil {
			policies = []model.IRRPolicy{*defPol}
		}
	}

	settings, _ := s.repo.GetSettingsMap(ctx)
	keep := parsePositiveInt(settings["irr_keep_revisions"], 30)
	opts := irr.Options{
		DefaultServer:      settings["irr_server_host"],
		DefaultMaxMaskV4:   parsePositiveInt(settings["irr_max_mask_v4"], 24),
		DefaultMaxMaskV6:   parsePositiveInt(settings["irr_max_mask_v6"], 48),
		Concurrency:        4,
		PrivateConcurrency: 8,
		TimeoutSec:         parsePositiveInt(settings["irr_cmd_timeout_sec"], 60),
		MaxRetries:         1,
	}

	var jobs []irr.JobSpec
	for _, pol := range policies {
		if !pol.Enabled && len(policies) > 1 {
			continue
		}
		effCust := pol.ToCustomerConfig(*cust)
		for _, af := range []int{4, 6} {
			prevCount := 0
			if snap, _ := s.repo.GetPolicyIRRSnapshot(ctx, cust.ID, pol.ID, af); snap != nil {
				prevCount = snap.PrefixCount
			}
			jobs = append(jobs, irr.JobSpec{
				Customer:        effCust,
				PolicyID:        pol.ID,
				PolicyCode:      pol.PolicyCode,
				AddressFamily:   af,
				PrevPrefixCount: prevCount,
			})
		}
	}

	results := s.irrEngine.FetchBatch(ctx, jobs, opts)
	var saveErrors []string
	for _, oc := range results {
		if oc.BlockedOverwrite {
			if bErr := s.repo.SaveBlockedPolicyIRRSnapshot(ctx, cust.ID, oc.PolicyID, oc.AddressFamily, oc.QueryTarget, oc.Status, oc.ErrorMessage); bErr != nil {
				saveErrors = append(saveErrors, fmt.Sprintf("%s IPv%d: %v", oc.PolicyCode, oc.AddressFamily, bErr))
			}
		} else {
			if _, _, _, sErr := s.repo.SaveValidPolicyIRRSnapshot(
				ctx, cust.ID, oc.PolicyID, oc.AddressFamily, oc.QueryTarget, oc.PrefixCount, oc.CanonicalText, oc.SHA256, oc.Status, oc.ErrorMessage, keep,
			); sErr != nil {
				saveErrors = append(saveErrors, fmt.Sprintf("%s IPv%d: %v", oc.PolicyCode, oc.AddressFamily, sErr))
			}
		}
	}
	if len(saveErrors) > 0 {
		return results, fmt.Errorf("persist IRR snapshot failed: %s", strings.Join(saveErrors, "; "))
	}

	peers, _ := s.repo.ListPeers(ctx, repository.PeerFilter{CustomerID: cust.ID})
	for i := range peers {
		s.recomputeSinglePeerStatus(ctx, &peers[i])
	}
	return results, nil
}

// PeerSpecRequest represents the payload for previewing, creating (including multi-router & dual-stack batch), or updating a BGP Peer.
type PeerSpecRequest struct {
	CustomerID        uint64   `json:"customer_id"`
	PeerASN           uint32   `json:"peer_asn"`           // Specific customer ASN for this session (0 = customer primary ASN)
	PeerASNV6         uint32   `json:"peer_asn_v6"`        // Optional dedicated IPv6 ASN override for Dual-Stack provisioning
	IRRPolicyID       uint64   `json:"irr_policy_id"`      // Bound IRRPolicy ID (0 = auto-match by PeerASN or customer default)
	SharedPrefixList  *bool    `json:"shared_prefix_list"` // Optional override for IRRPolicy.SharedPrefixList
	RouterID          uint64   `json:"router_id"`
	RouterIDs         []uint64 `json:"router_ids"` // Supports multi-router dual-homing batch provisioning
	ProductProfileID  *uint64  `json:"product_profile_id"`
	LogicalSystem     string   `json:"logical_system"`
	RoutingInstance   string   `json:"routing_instance"`
	AddressFamily     int      `json:"address_family"`
	DualStack         bool     `json:"dual_stack"` // Provision both IPv4 (inet) and IPv6 (inet6) Peers in one submission
	DestTag           string   `json:"dest_tag"`
	BGPGroupName      string   `json:"bgp_group_name"`
	BGPGroupNameV6    string   `json:"bgp_group_name_v6"`
	NeighborIP        string   `json:"neighbor_ip"`
	LocalIPCIDR       string   `json:"local_ip_cidr"`
	NeighborIPV6      string   `json:"neighbor_ip_v6"`
	LocalIPCIDRV6     string   `json:"local_ip_cidr_v6"`
	InterfaceName     string   `json:"interface_name"`
	VLANUnit          int      `json:"vlan_unit"`
	PrefixListName    string   `json:"prefix_list_name"`
	PrefixListNameV6  string   `json:"prefix_list_name_v6"`
	PolicyInName      string   `json:"policy_in_name"`
	PolicyOutName     string   `json:"policy_out_name"`
	ExportRouteMode   string   `json:"export_route_mode"`
	BGPPrefixLimit    int      `json:"bgp_prefix_limit"`
	BGPPrefixLimitV6  int      `json:"bgp_prefix_limit_v6"`
	MD5Key            string   `json:"md5_key"`
	RTBHCommunityName string   `json:"rtbh_community_name"`
	CommunityIDs      []uint64 `json:"community_ids"`
	SyncMode          string   `json:"sync_mode"`
	Enabled           *bool    `json:"enabled"`
	RefreshIRRFirst   bool     `json:"refresh_irr_first"`
	CustomConfigText  string   `json:"custom_config_text"` // Optional manual override if edited directly
}

// PeerPreviewResponse returns rendered Junos turn-up config, naming suggestions, and prefix recommendations.
type PeerPreviewResponse struct {
	PeerASN                  uint32                        `json:"peer_asn"`
	PeerASNV6                uint32                        `json:"peer_asn_v6,omitempty"`
	IRRPolicyID              uint64                        `json:"irr_policy_id"`
	IRRPolicyCode            string                        `json:"irr_policy_code"`
	SharedPrefixList         bool                          `json:"shared_prefix_list"`
	Naming                   template.NamingSuggestions    `json:"naming"`
	NamingV6                 *template.NamingSuggestions   `json:"naming_v6,omitempty"`
	RecommendedPrefixLimit   int                           `json:"recommended_prefix_limit"`
	IRRPrefixCount           int                           `json:"irr_prefix_count"`
	RecommendedPrefixLimitV6 int                           `json:"recommended_prefix_limit_v6,omitempty"`
	IRRPrefixCountV6         int                           `json:"irr_prefix_count_v6,omitempty"`
	RenderedConfigText       string                        `json:"rendered_config_text"`
	SelectedCommunities      []model.SelectedCommunityItem `json:"selected_communities"`
}

func (s *Service) resolvePeerASNAndPolicy(ctx context.Context, cust *model.Customer, req PeerSpecRequest, af int) (uint32, *model.IRRPolicy, bool, error) {
	var peerASN uint32
	if req.PeerASN > 0 {
		if !cust.HasASN(req.PeerASN) {
			return 0, nil, false, fmt.Errorf("peer_asn %d is not registered under customer %s", req.PeerASN, cust.CustomerCode)
		}
		peerASN = cust.EffectiveASNForBase(req.PeerASN, af)
	} else {
		peerASN = cust.EffectiveASN(af)
	}

	var pol *model.IRRPolicy
	var err error
	if req.IRRPolicyID > 0 {
		pol, err = s.repo.ResolveIRRPolicyForPeer(ctx, cust.ID, req.IRRPolicyID, peerASN)
	} else {
		// Try matching policy bound to peerASN first, then base req.PeerASN (e.g. when af=6 uses paired ASNV6).
		pol, err = s.repo.ResolveIRRPolicyForPeer(ctx, cust.ID, 0, peerASN)
		if err == nil && pol != nil && len(pol.BoundASNList()) == 0 && req.PeerASN > 0 && req.PeerASN != peerASN {
			if altPol, altErr := s.repo.ResolveIRRPolicyForPeer(ctx, cust.ID, 0, req.PeerASN); altErr == nil && altPol != nil && len(altPol.BoundASNList()) > 0 {
				pol = altPol
			}
		}
	}
	if err != nil {
		return 0, nil, false, err
	}

	sharedPL := pol.SharedPrefixList
	if req.SharedPrefixList != nil {
		sharedPL = *req.SharedPrefixList
	}
	return peerASN, pol, sharedPL, nil
}

// BuildPeerConfig renders a standardized Junos BGP Peer configuration (single-stack or combined dual-stack)
// from Web selections and live/cached IRR policy prefixes.
func (s *Service) BuildPeerConfig(ctx context.Context, req PeerSpecRequest, routerName string, existingMD5Plain string) (*PeerPreviewResponse, error) {
	if req.DualStack {
		if req.RefreshIRRFirst {
			if req.IRRPolicyID > 0 {
				_, _ = s.RefreshIRRPolicy(ctx, req.IRRPolicyID)
			} else {
				_, _ = s.RefreshCustomerIRR(ctx, req.CustomerID)
			}
		}
		v4Req := req
		v4Req.DualStack = false
		v4Req.AddressFamily = 4
		v4Req.RefreshIRRFirst = false
		v4Preview, err := s.BuildPeerConfig(ctx, v4Req, routerName, existingMD5Plain)
		if err != nil {
			return nil, err
		}

		v6Req := req
		v6Req.DualStack = false
		v6Req.AddressFamily = 6
		v6Req.RefreshIRRFirst = false
		if req.PeerASNV6 > 0 {
			v6Req.PeerASN = req.PeerASNV6
		}
		v6Req.NeighborIP = req.NeighborIPV6
		v6Req.LocalIPCIDR = req.LocalIPCIDRV6
		v6Req.BGPPrefixLimit = req.BGPPrefixLimitV6
		v6Req.PrefixListName = req.PrefixListNameV6
		v6Req.BGPGroupName = req.BGPGroupNameV6
		v6Req.PolicyInName = ""
		v6Req.PolicyOutName = ""
		v6Preview, err := s.BuildPeerConfig(ctx, v6Req, routerName, existingMD5Plain)
		if err != nil {
			return nil, err
		}

		combined := fmt.Sprintf(
			"/* ==================== [1/2] IPv4 Unicast (inet) Session ==================== */\n%s\n/* ==================== [2/2] IPv6 Unicast (inet6) Session ==================== */\n%s",
			v4Preview.RenderedConfigText, v6Preview.RenderedConfigText,
		)
		return &PeerPreviewResponse{
			PeerASN:                  v4Preview.PeerASN,
			PeerASNV6:                v6Preview.PeerASN,
			IRRPolicyID:              v4Preview.IRRPolicyID,
			IRRPolicyCode:            v4Preview.IRRPolicyCode,
			SharedPrefixList:         v4Preview.SharedPrefixList,
			Naming:                   v4Preview.Naming,
			NamingV6:                 &v6Preview.Naming,
			RecommendedPrefixLimit:   v4Preview.RecommendedPrefixLimit,
			IRRPrefixCount:           v4Preview.IRRPrefixCount,
			RecommendedPrefixLimitV6: v6Preview.RecommendedPrefixLimit,
			IRRPrefixCountV6:         v6Preview.IRRPrefixCount,
			RenderedConfigText:       combined,
			SelectedCommunities:      v4Preview.SelectedCommunities,
		}, nil
	}

	cust, err := s.repo.GetCustomer(ctx, req.CustomerID)
	if err != nil {
		return nil, fmt.Errorf("customer not found: %w", err)
	}
	af := req.AddressFamily
	if af != 6 {
		af = 4
	}

	peerASN, pol, sharedPL, err := s.resolvePeerASNAndPolicy(ctx, cust, req, af)
	if err != nil {
		return nil, err
	}

	if req.RefreshIRRFirst {
		_, _ = s.RefreshIRRPolicy(ctx, pol.ID)
	}

	effCust := pol.ToCustomerConfig(*cust)

	var prof *model.ProductProfile
	if req.ProductProfileID != nil && *req.ProductProfileID > 0 {
		prof, _ = s.repo.GetProductProfile(ctx, *req.ProductProfileID)
	}

	settings, _ := s.repo.GetSettingsMap(ctx)
	effectiveIRRMask := irr.ResolveMaxMask(&effCust, af, irr.Options{
		DefaultMaxMaskV4: parsePositiveInt(settings["irr_max_mask_v4"], 24),
		DefaultMaxMaskV6: parsePositiveInt(settings["irr_max_mask_v6"], 48),
	})

	ls := strings.TrimSpace(req.LogicalSystem)
	vr := strings.TrimSpace(req.RoutingInstance)
	destTag := strings.TrimSpace(req.DestTag)
	illegalRFL := "ILLEGAL-ROUTE"
	lpImport, lpRTBH := 500, 600
	minLen, maxLen, exportMaxLen := 8, effectiveIRRMask, 24
	if af == 6 {
		minLen, maxLen, exportMaxLen = 16, effectiveIRRMask, 48
	}

	if prof != nil {
		if destTag == "" {
			destTag = prof.DestTag
		}
		if prof.IllegalRFLName != "" {
			illegalRFL = prof.IllegalRFLName
		}
		if prof.LocalPrefImport > 0 {
			lpImport = prof.LocalPrefImport
		}
		if prof.LocalPrefRTBH > 0 {
			lpRTBH = prof.LocalPrefRTBH
		}
		if af == 4 {
			minLen, maxLen, exportMaxLen = prof.AllowLenV4Min, prof.AllowLenV4Max, prof.AllowLenV4Max
			if effCust.MaxMaskV4 > 0 && effCust.MaxMaskV4 > maxLen {
				maxLen = effCust.MaxMaskV4
			}
		} else {
			minLen, maxLen, exportMaxLen = prof.AllowLenV6Min, prof.AllowLenV6Max, prof.AllowLenV6Max
			if effCust.MaxMaskV6 > 0 && effCust.MaxMaskV6 > maxLen {
				maxLen = effCust.MaxMaskV6
			}
		}
	}
	if minLen > maxLen {
		minLen = maxLen
	}

	comms, _ := s.repo.GetCommunitiesByIDs(ctx, req.CommunityIDs)
	selectedItems := make([]model.SelectedCommunityItem, 0, len(comms))
	for _, c := range comms {
		selectedItems = append(selectedItems, model.SelectedCommunityItem{
			ID:             c.ID,
			PolicyName:     c.PolicyName,
			CommunityValue: c.CommunityValue,
			Category:       c.Category,
			SortOrder:      c.SortOrder,
		})
	}

	var prefixes []string
	if snap, _ := s.repo.GetPolicyIRRSnapshot(ctx, cust.ID, pol.ID, af); snap != nil && snap.PrefixCount > 0 {
		prefixes = iputil.SplitCanonicalLines(string(snap.CanonicalPrefixesText))
	}

	naming := template.SuggestNamesWithPolicy(cust.CustomerCode, peerASN, pol.PolicyCode, sharedPL, ls, vr, af)
	recLimit := template.RecommendedPrefixLimit(len(prefixes))
	limit := req.BGPPrefixLimit
	if limit <= 0 {
		limit = recLimit
	}

	md5Plain := strings.TrimSpace(req.MD5Key)
	if md5Plain == "" {
		md5Plain = existingMD5Plain
	}

	rendered := template.RenderJunosPeerConfig(template.RenderInput{
		Customer:            effCust,
		PeerASN:             peerASN,
		IRRPolicyCode:       pol.PolicyCode,
		SharedPrefixList:    sharedPL,
		RouterName:          routerName,
		LogicalSystem:       ls,
		RoutingInstance:     vr,
		AddressFamily:       af,
		DestTag:             destTag,
		BGPGroupName:        req.BGPGroupName,
		NeighborIP:          req.NeighborIP,
		LocalIPCIDR:         req.LocalIPCIDR,
		InterfaceName:       req.InterfaceName,
		VLANUnit:            req.VLANUnit,
		PrefixListName:      req.PrefixListName,
		PolicyInName:        req.PolicyInName,
		PolicyOutName:       req.PolicyOutName,
		ExportRouteMode:     nonEmptyVal(req.ExportRouteMode, "full"),
		BGPPrefixLimit:      limit,
		MD5Plaintext:        md5Plain,
		RTBHCommunityName:   nonEmptyVal(req.RTBHCommunityName, "COMM-RTBH-ALL"),
		SelectedCommunities: selectedItems,
		IllegalRFLName:      illegalRFL,
		LocalPrefImport:     lpImport,
		LocalPrefRTBH:       lpRTBH,
		AllowLenMin:         minLen,
		AllowLenMax:         maxLen,
		ExportAllowLenMax:   exportMaxLen,
		Prefixes:            prefixes,
	})

	return &PeerPreviewResponse{
		PeerASN:                peerASN,
		IRRPolicyID:            pol.ID,
		IRRPolicyCode:          pol.PolicyCode,
		SharedPrefixList:       sharedPL,
		Naming:                 naming,
		RecommendedPrefixLimit: recLimit,
		IRRPrefixCount:         len(prefixes),
		RenderedConfigText:     rendered,
		SelectedCommunities:    selectedItems,
	}, nil
}

// CreatePeers renders and archives BGP Peer configuration templates (never pushed to routers directly;
// target routers are optional when using Web-only template mode).
func (s *Service) CreatePeers(ctx context.Context, req PeerSpecRequest) ([]model.Peer, error) {
	targetRouters := req.RouterIDs
	if len(targetRouters) == 0 && req.RouterID > 0 {
		targetRouters = []uint64{req.RouterID}
	}
	if len(targetRouters) == 0 {
		targetRouters = []uint64{0}
	}

	if req.DualStack {
		if strings.TrimSpace(req.NeighborIP) == "" {
			return nil, errors.New("neighbor_ip (IPv4) is required for dual-stack provisioning")
		}
		if strings.TrimSpace(req.NeighborIPV6) == "" {
			return nil, errors.New("neighbor_ip_v6 (IPv6) is required for dual-stack provisioning")
		}
		if req.RefreshIRRFirst {
			if req.IRRPolicyID > 0 {
				_, _ = s.RefreshIRRPolicy(ctx, req.IRRPolicyID)
			} else {
				_, _ = s.RefreshCustomerIRR(ctx, req.CustomerID)
			}
			req.RefreshIRRFirst = false
		}

		v4Req := req
		v4Req.DualStack = false
		v4Req.AddressFamily = 4
		v4Req.CustomConfigText = ""
		v4Peers, err := s.CreatePeers(ctx, v4Req)
		if err != nil {
			return nil, err
		}

		v6Req := req
		v6Req.DualStack = false
		v6Req.AddressFamily = 6
		if req.PeerASNV6 > 0 {
			v6Req.PeerASN = req.PeerASNV6
		}
		v6Req.NeighborIP = req.NeighborIPV6
		v6Req.LocalIPCIDR = req.LocalIPCIDRV6
		v6Req.BGPPrefixLimit = req.BGPPrefixLimitV6
		v6Req.PrefixListName = req.PrefixListNameV6
		v6Req.BGPGroupName = req.BGPGroupNameV6
		v6Req.PolicyInName = ""
		v6Req.PolicyOutName = ""
		v6Req.CustomConfigText = ""
		v6Peers, err := s.CreatePeers(ctx, v6Req)
		if err != nil {
			return nil, err
		}

		return append(v4Peers, v6Peers...), nil
	}

	if strings.TrimSpace(req.NeighborIP) == "" {
		return nil, errors.New("neighbor_ip is required")
	}

	if req.RefreshIRRFirst {
		if req.IRRPolicyID > 0 {
			_, _ = s.RefreshIRRPolicy(ctx, req.IRRPolicyID)
		} else {
			_, _ = s.RefreshCustomerIRR(ctx, req.CustomerID)
		}
		req.RefreshIRRFirst = false
	}

	af := req.AddressFamily
	if af != 6 {
		af = 4
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	syncMode := validateSyncMode(req.SyncMode)

	var encMD5 string
	if strings.TrimSpace(req.MD5Key) != "" {
		var err error
		encMD5, err = s.cipher.Encrypt(strings.TrimSpace(req.MD5Key))
		if err != nil {
			return nil, err
		}
	}

	var created []model.Peer
	for _, rtrID := range targetRouters {
		rtrName := "Junos-Template"
		if rtrID > 0 {
			rtr, err := s.repo.GetRouter(ctx, rtrID)
			if err != nil {
				return nil, fmt.Errorf("router %d not found: %w", rtrID, err)
			}
			rtrName = rtr.Name
		}
		preview, err := s.BuildPeerConfig(ctx, req, rtrName, "")
		if err != nil {
			return nil, err
		}

		commJSON, _ := json.Marshal(preview.SelectedCommunities)
		cfgText := preview.RenderedConfigText
		if strings.TrimSpace(req.CustomConfigText) != "" && len(targetRouters) == 1 {
			cfgText = req.CustomConfigText
		}

		limit := req.BGPPrefixLimit
		if limit <= 0 {
			limit = preview.RecommendedPrefixLimit
		}

		peer := model.Peer{
			CustomerID:              req.CustomerID,
			PeerASN:                 preview.PeerASN,
			IRRPolicyID:             preview.IRRPolicyID,
			RouterID:                rtrID,
			ProductProfileID:        req.ProductProfileID,
			LogicalSystem:           strings.TrimSpace(req.LogicalSystem),
			RoutingInstance:         strings.TrimSpace(req.RoutingInstance),
			AddressFamily:           af,
			BGPGroupName:            nonEmptyVal(req.BGPGroupName, preview.Naming.BGPGroupName),
			NeighborIP:              strings.TrimSpace(req.NeighborIP),
			LocalIPCIDR:             strings.TrimSpace(req.LocalIPCIDR),
			InterfaceName:           strings.TrimSpace(req.InterfaceName),
			VLANUnit:                req.VLANUnit,
			PrefixListName:          nonEmptyVal(req.PrefixListName, preview.Naming.PrefixListName),
			PolicyInName:            nonEmptyVal(req.PolicyInName, preview.Naming.PolicyInName),
			PolicyOutName:           nonEmptyVal(req.PolicyOutName, preview.Naming.PolicyOutName),
			ExportRouteMode:         nonEmptyVal(req.ExportRouteMode, "full"),
			BGPPrefixLimit:          limit,
			MD5KeyEncrypted:         encMD5,
			RTBHCommunityName:       nonEmptyVal(req.RTBHCommunityName, "COMM-RTBH-ALL"),
			SelectedCommunitiesJSON: model.LongText(commJSON),
			SavedBGPConfigText:      model.LongText(cfgText),
			SyncMode:                syncMode,
			SyncStatus:              model.SyncStatusUnknown,
			Enabled:                 enabled,
		}
		if err := s.repo.CreatePeer(ctx, &peer); err != nil {
			return nil, err
		}
		if rtrID > 0 {
			s.recomputeSinglePeerStatus(ctx, &peer)
		}
		fullPeer, _ := s.repo.GetPeer(ctx, peer.ID)
		if fullPeer != nil {
			created = append(created, *fullPeer)
		} else {
			created = append(created, peer)
		}
	}
	return created, nil
}

// UpdatePeer updates an existing BGP Peer and re-renders its archived Junos BGP configuration.
func (s *Service) UpdatePeer(ctx context.Context, peerID uint64, req PeerSpecRequest) (*model.Peer, error) {
	existing, err := s.repo.GetPeer(ctx, peerID)
	if err != nil {
		return nil, err
	}
	if req.RouterID == 0 {
		req.RouterID = existing.RouterID
	}
	if req.CustomerID == 0 {
		req.CustomerID = existing.CustomerID
	}
	if req.AddressFamily != 4 && req.AddressFamily != 6 {
		req.AddressFamily = existing.AddressFamily
	}
	if req.PeerASN == 0 {
		req.PeerASN = existing.PeerASN
	}
	if req.IRRPolicyID == 0 {
		req.IRRPolicyID = existing.IRRPolicyID
	}
	rtrName := "Junos-Template"
	if req.RouterID > 0 {
		rtr, err := s.repo.GetRouter(ctx, req.RouterID)
		if err != nil {
			return nil, err
		}
		rtrName = rtr.Name
	}

	existingMD5 := ""
	if existing.MD5KeyEncrypted != "" {
		existingMD5, _ = s.cipher.Decrypt(existing.MD5KeyEncrypted)
	}

	preview, err := s.BuildPeerConfig(ctx, req, rtrName, existingMD5)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(req.MD5Key) != "" {
		enc, err := s.cipher.Encrypt(strings.TrimSpace(req.MD5Key))
		if err != nil {
			return nil, err
		}
		existing.MD5KeyEncrypted = enc
	}

	commJSON, _ := json.Marshal(preview.SelectedCommunities)
	cfgText := preview.RenderedConfigText
	if strings.TrimSpace(req.CustomConfigText) != "" {
		cfgText = req.CustomConfigText
	}

	existing.CustomerID = req.CustomerID
	existing.PeerASN = preview.PeerASN
	existing.IRRPolicyID = preview.IRRPolicyID
	existing.RouterID = req.RouterID
	existing.ProductProfileID = req.ProductProfileID
	existing.LogicalSystem = strings.TrimSpace(req.LogicalSystem)
	existing.RoutingInstance = strings.TrimSpace(req.RoutingInstance)
	if req.AddressFamily == 4 || req.AddressFamily == 6 {
		existing.AddressFamily = req.AddressFamily
	}
	existing.BGPGroupName = nonEmptyVal(req.BGPGroupName, preview.Naming.BGPGroupName)
	if strings.TrimSpace(req.NeighborIP) != "" {
		existing.NeighborIP = strings.TrimSpace(req.NeighborIP)
	}
	existing.LocalIPCIDR = strings.TrimSpace(req.LocalIPCIDR)
	existing.InterfaceName = strings.TrimSpace(req.InterfaceName)
	existing.VLANUnit = req.VLANUnit
	existing.PrefixListName = nonEmptyVal(req.PrefixListName, preview.Naming.PrefixListName)
	existing.PolicyInName = nonEmptyVal(req.PolicyInName, preview.Naming.PolicyInName)
	existing.PolicyOutName = nonEmptyVal(req.PolicyOutName, preview.Naming.PolicyOutName)
	existing.ExportRouteMode = nonEmptyVal(req.ExportRouteMode, existing.ExportRouteMode)
	if req.BGPPrefixLimit > 0 {
		existing.BGPPrefixLimit = req.BGPPrefixLimit
	}
	existing.RTBHCommunityName = nonEmptyVal(req.RTBHCommunityName, existing.RTBHCommunityName)
	existing.SelectedCommunitiesJSON = model.LongText(commJSON)
	existing.SavedBGPConfigText = model.LongText(cfgText)
	if req.SyncMode != "" {
		existing.SyncMode = validateSyncMode(req.SyncMode)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}

	if err := s.repo.UpdatePeer(ctx, existing); err != nil {
		return nil, err
	}
	s.recomputeSinglePeerStatus(ctx, existing)
	return s.repo.GetPeer(ctx, existing.ID)
}

// LiveDiffPayload provides both canonical prefix text and Junos stanza text for Monaco DiffEditor.
type LiveDiffPayload struct {
	Peer                  model.Peer `json:"peer"`
	RouterExists          bool       `json:"router_exists"`
	RouterPrefixCount     int        `json:"router_prefix_count"`
	RouterSHA256          string     `json:"router_sha256"`
	RouterCanonicalText   string     `json:"router_canonical_text"`
	RouterJunosStanza     string     `json:"router_junos_stanza"`
	RouterLastCollectedAt *time.Time `json:"router_last_collected_at"`
	IRRPrefixCount        int        `json:"irr_prefix_count"`
	IRRSHA256             string     `json:"irr_sha256"`
	IRRCanonicalText      string     `json:"irr_canonical_text"`
	IRRJunosStanza        string     `json:"irr_junos_stanza"`
	IRRFetchStatus        string     `json:"irr_fetch_status"`
	IRRLastFetchedAt      *time.Time `json:"irr_last_fetched_at"`
	AddedCount            int        `json:"added_count"`
	RemovedCount          int        `json:"removed_count"`
	HasChanges            bool       `json:"has_changes"`
	UnifiedDiff           string     `json:"unified_diff"`
	PendingTaskID         *uint64    `json:"pending_task_id"`
}

// GetPeerLiveDiff computes the live side-by-side and unified diff between target Router state and latest bgpq4 IRR state.
func (s *Service) GetPeerLiveDiff(ctx context.Context, peerID uint64) (*LiveDiffPayload, error) {
	peer, err := s.repo.GetPeer(ctx, peerID)
	if err != nil {
		return nil, err
	}
	snap, _ := s.repo.GetPolicyIRRSnapshot(ctx, peer.CustomerID, peer.IRRPolicyID, peer.AddressFamily)
	rtrState, _ := s.repo.GetRouterPLState(ctx, peer.RouterID, peer.LogicalSystem, peer.PrefixListName)

	out := &LiveDiffPayload{Peer: *peer}
	if rtrState != nil {
		out.RouterExists = rtrState.ExistsOnRouter
		out.RouterPrefixCount = rtrState.PrefixCount
		out.RouterSHA256 = rtrState.ContentSHA256
		out.RouterCanonicalText = string(rtrState.CanonicalPrefixesText)
		out.RouterJunosStanza = string(rtrState.RawJunosStanza)
		out.RouterLastCollectedAt = rtrState.LastCollectedAt
	}
	if snap != nil {
		out.IRRPrefixCount = snap.PrefixCount
		out.IRRSHA256 = snap.ContentSHA256
		out.IRRCanonicalText = string(snap.CanonicalPrefixesText)
		out.IRRFetchStatus = snap.FetchStatus
		out.IRRLastFetchedAt = snap.LastFetchedAt
		irrLines := iputil.SplitCanonicalLines(out.IRRCanonicalText)
		out.IRRJunosStanza = iputil.RenderJunosPrefixListStanza(peer.LogicalSystem, peer.PrefixListName, irrLines)
	}

	d := diff.ComputeUnified("router/"+peer.PrefixListName, "irr/"+peer.PrefixListName, out.RouterCanonicalText, out.IRRCanonicalText)
	out.AddedCount = d.AddedCount
	out.RemovedCount = d.RemovedCount
	out.HasChanges = d.HasChanges
	out.UnifiedDiff = d.Unified

	pendingTasks, _ := s.repo.ListSyncTasks(ctx, model.TaskStatusPendingApproval, 200)
	for _, t := range pendingTasks {
		if t.PeerID == peer.ID {
			id := t.ID
			out.PendingTaskID = &id
			break
		}
	}
	return out, nil
}

// PushPeerNow immediately deploys the latest valid bgpq4 prefix-list for a single Peer via NETCONF.
func (s *Service) PushPeerNow(ctx context.Context, peerID uint64, operator string) (*routerdriver.PushReceipt, error) {
	peer, err := s.repo.GetPeer(ctx, peerID)
	if err != nil {
		return nil, err
	}
	snap, err := s.repo.GetPolicyIRRSnapshot(ctx, peer.CustomerID, peer.IRRPolicyID, peer.AddressFamily)
	if err != nil || snap == nil || snap.PrefixCount == 0 {
		return nil, errors.New("no valid non-empty bgpq4 IRR snapshot available for this customer policy")
	}
	return s.deploySinglePeerPrefixes(ctx, peer, string(snap.CanonicalPrefixesText), snap.ContentSHA256, model.ChangeSourceManualApprove, operator)
}

// RollbackPeerToVersion rolls a Peer's router prefix-list back to a historical RouterPLRevision version via NETCONF.
func (s *Service) RollbackPeerToVersion(ctx context.Context, peerID uint64, versionNo int, operator string) (*routerdriver.PushReceipt, error) {
	peer, err := s.repo.GetPeer(ctx, peerID)
	if err != nil {
		return nil, err
	}
	rev, err := s.repo.GetRouterPLRevisionByVersion(ctx, peer.RouterID, peer.LogicalSystem, peer.PrefixListName, versionNo)
	if err != nil {
		return nil, fmt.Errorf("historical router revision v%d not found: %w", versionNo, err)
	}
	if rev.PrefixCount == 0 {
		return nil, errors.New("cannot roll back to an empty prefix-list revision")
	}
	return s.deploySinglePeerPrefixes(ctx, peer, string(rev.CanonicalPrefixesText), rev.ContentSHA256, model.ChangeSourceRollback, operator)
}

func (s *Service) deploySinglePeerPrefixes(
	ctx context.Context,
	peer *model.Peer,
	canonicalText string,
	sha256Hex string,
	changeSource string,
	operator string,
) (*routerdriver.PushReceipt, error) {
	rtr, err := s.repo.GetRouter(ctx, peer.RouterID)
	if err != nil {
		return nil, err
	}
	cust, _ := s.repo.GetCustomer(ctx, peer.CustomerID)
	drv, err := s.getDriver(rtr.Vendor)
	if err != nil {
		return nil, err
	}
	spec, err := s.buildConnSpec(ctx, rtr)
	if err != nil {
		return nil, err
	}

	pfxs := iputil.SplitCanonicalLines(canonicalText)
	maxLines := s.repo.GetSettingInt(ctx, "router_max_lines_per_commit", 20000)
	rtrKeep := s.repo.GetSettingInt(ctx, "router_keep_revisions", 30)

	oldState, _ := s.repo.GetRouterPLState(ctx, rtr.ID, peer.LogicalSystem, peer.PrefixListName)
	oldCanonical := ""
	if oldState != nil {
		oldCanonical = string(oldState.CanonicalPrefixesText)
	}
	d := diff.ComputeUnified("router/"+peer.PrefixListName, "target/"+peer.PrefixListName, oldCanonical, canonicalText)

	receipt, pushErr := drv.PushPrefixListBatch(ctx, spec, []routerdriver.PrefixListUpdateItem{
		{LogicalSystem: peer.LogicalSystem, PrefixListName: peer.PrefixListName, Prefixes: pfxs},
	}, maxLines, fmt.Sprintf("irr-prefixpilot %s by %s", changeSource, operator))

	now := time.Now()
	task := &model.SyncTask{
		PeerID:             peer.ID,
		CustomerID:         peer.CustomerID,
		RouterID:           rtr.ID,
		LogicalSystem:      peer.LogicalSystem,
		PrefixListName:     peer.PrefixListName,
		AddressFamily:      peer.AddressFamily,
		TriggerType:        "manual",
		SyncMode:           changeSource,
		TargetPrefixesText: model.LongText(canonicalText),
		TargetSHA256:       sha256Hex,
		ExpectedDiffText:   model.LongText(d.Unified),
		AddedCount:         d.AddedCount,
		RemovedCount:       d.RemovedCount,
		ApprovedBy:         operator,
		ApprovedAt:         &now,
	}

	traceID := newTraceID()
	if pushErr != nil {
		task.Status = model.TaskStatusFailed
		task.ErrorMessage = truncateErr(pushErr)
		_ = s.repo.CreateSyncTask(ctx, task)
		_ = s.repo.UpdatePeerSyncStatus(ctx, peer.ID, model.SyncStatusError)
		if cust != nil {
			s.logPeerEvent(traceID, *peer, *cust, *rtr, changeSource+"_failed", pushErr.Error())
		}
		return nil, pushErr
	}

	_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, &now, "")
	task.Status = model.TaskStatusSucceeded
	task.CommitDurationMs = receipt.DurationMs
	task.CommitReceipt = model.LongText(receipt.CommitLog)
	_ = s.repo.CreateSyncTask(ctx, task)

	stanza := iputil.RenderJunosPrefixListStanza(peer.LogicalSystem, peer.PrefixListName, pfxs)
	_, _, _, _ = s.repo.SaveRouterPLState(
		ctx, rtr.ID, peer.LogicalSystem, peer.PrefixListName,
		true, len(pfxs), canonicalText, stanza, sha256Hex,
		changeSource, operator, rtrKeep,
	)
	s.recomputeSinglePeerStatus(ctx, peer)
	if cust != nil {
		s.logPeerEvent(traceID, *peer, *cust, *rtr, changeSource+"_succeeded",
			fmt.Sprintf("operator=%s committed %d prefixes in %d ms", operator, len(pfxs), receipt.DurationMs))
	}
	return receipt, nil
}

func validateSyncMode(m string) string {
	switch strings.TrimSpace(m) {
	case model.SyncModeManualApprove:
		return model.SyncModeManualApprove
	case model.SyncModeAutoApply:
		return model.SyncModeAutoApply
	default:
		return model.SyncModeObserveOnly
	}
}

func nonEmptyVal(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}
