// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package routerdriver

import (
	"context"
	"errors"

	"irr-prefixpilot/internal/model"
)

// ErrConfigurationLocked indicates a human operator currently holds a CLI lock or has uncommitted candidate changes.
var ErrConfigurationLocked = errors.New("router candidate configuration is locked or has uncommitted changes")

// ConnectionSpec contains decrypted connection details and resolved outbound source IP needed by a vendor router driver.
type ConnectionSpec struct {
	Router              model.Router
	DecryptedCredential string
	EffectiveSourceIP   string // Per-router SourceIP if configured, otherwise global router_default_source_ip
}

// CollectedPrefixList represents a single prefix-list extracted from a live router.
type CollectedPrefixList struct {
	LogicalSystem  string // "" for root/global
	PrefixListName string
	RawPrefixes    []string
}

// DiscoveredCommunity represents a BGP community extracted from a live router configuration.
type DiscoveredCommunity struct {
	PolicyName     string `json:"policy_name"`
	CommunityValue string `json:"community_value"`
}

// DiscoveredRoutingInstance represents a routing-instance discovered at root or under a logical-system.
type DiscoveredRoutingInstance struct {
	Name                string `json:"name"`
	ParentLogicalSystem string `json:"parent_logical_system"`
	InstanceType        string `json:"instance_type"`
}

// DiscoveredMetadata holds router-level LSYS, VR, and BGP Community dictionaries scanned via read-only NETCONF.
type DiscoveredMetadata struct {
	LogicalSystems           []string                    `json:"logical_systems"`
	RoutingInstances         []string                    `json:"routing_instances"`
	DetailedRoutingInstances []DiscoveredRoutingInstance `json:"detailed_routing_instances"`
	Communities              []DiscoveredCommunity       `json:"communities"`
}

// PrefixListUpdateItem describes a single target prefix-list replacement on a router.
type PrefixListUpdateItem struct {
	LogicalSystem  string // "" for root/global
	PrefixListName string
	Prefixes       []string
}

// PushReceipt summarizes an atomic NETCONF batch push execution.
type PushReceipt struct {
	BatchesCommitted int    `json:"batches_committed"`
	TotalLinesPushed int    `json:"total_lines_pushed"`
	DurationMs       int64  `json:"duration_ms"`
	DiffPreview      string `json:"diff_preview"`
	CommitLog        string `json:"commit_log"`
}

// Driver abstracts multi-vendor router collection and atomic prefix-list deployment (Junos, future IOS-XR/Arista/VRP).
type Driver interface {
	Vendor() string
	TestConnection(ctx context.Context, spec ConnectionSpec) (serverSummary string, err error)
	DiscoverMetadata(ctx context.Context, spec ConnectionSpec) (*DiscoveredMetadata, error)
	CollectPrefixLists(ctx context.Context, spec ConnectionSpec) ([]CollectedPrefixList, error)
	PushPrefixListBatch(ctx context.Context, spec ConnectionSpec, items []PrefixListUpdateItem, maxLinesPerCommit int, comment string) (*PushReceipt, error)
}
