// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// LongText maps to LONGTEXT on MySQL/MariaDB (up to 4GB, preventing 64KB truncation on 10K+ prefixes)
// and unlimited TEXT on PostgreSQL and SQLite.
type LongText string

// GormDataType returns the generic GORM data type name.
func (LongText) GormDataType() string {
	return "longtext"
}

// GormDBDataType returns dialect-specific SQL column types for cross-database compatibility.
func (LongText) GormDBDataType(db *gorm.DB, _ *schema.Field) string {
	switch db.Dialector.Name() {
	case "mysql":
		return "LONGTEXT"
	case "postgres", "sqlite":
		return "TEXT"
	default:
		return "TEXT"
	}
}

// Value implements driver.Valuer so LongText serializes cleanly as a standard SQL string.
func (lt LongText) Value() (driver.Value, error) {
	return string(lt), nil
}

// Scan implements sql.Scanner for reading TEXT/LONGTEXT columns across drivers.
func (lt *LongText) Scan(value any) error {
	if value == nil {
		*lt = ""
		return nil
	}
	switch v := value.(type) {
	case string:
		*lt = LongText(v)
	case []byte:
		*lt = LongText(string(v))
	default:
		*lt = LongText(fmt.Sprintf("%v", v))
	}
	return nil
}

// Domain enumerations
const (
	SyncModeObserveOnly   = "observe_only"
	SyncModeManualApprove = "manual_approve"
	SyncModeAutoApply     = "auto_apply"

	SyncStatusUnknown         = "unknown"
	SyncStatusInSync          = "in_sync"
	SyncStatusDrifted         = "drifted"
	SyncStatusPendingApproval = "pending_approval"
	SyncStatusError           = "error"

	FetchStatusOK                 = "ok"
	FetchStatusEmptyBlocked       = "empty_blocked"
	FetchStatusExceedLimitBlocked = "exceed_limit_blocked"
	FetchStatusDropGuardBlocked   = "drop_guard_blocked"
	FetchStatusCmdError           = "cmd_error"

	CommunityCatIPTAdvert   = "ipt_advert"
	CommunityCatCustomerTag = "customer_tag"
	CommunityCatRTBH        = "rtbh"
	CommunityCatOther       = "other"

	ChangeSourceAutoApply        = "auto_apply"
	ChangeSourceManualApprove    = "manual_approve"
	ChangeSourceRollback         = "rollback"
	ChangeSourceExternalCLIDrift = "external_cli_drift"

	TaskStatusPendingApproval = "pending_approval"
	TaskStatusRunning         = "running"
	TaskStatusSucceeded       = "succeeded"
	TaskStatusFailed          = "failed"
	TaskStatusSuperseded      = "superseded"
	TaskStatusRejected        = "rejected"

	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
)

// SystemSetting stores hot-reloadable system parameters managed via the Web UI.
type SystemSetting struct {
	SettingKey   string    `gorm:"column:setting_key;size:64;primaryKey" json:"setting_key"`
	SettingValue LongText  `gorm:"column:setting_value;not null" json:"setting_value"`
	Description  string    `gorm:"column:description;size:256;not null;default:''" json:"description"`
	UpdatedAt    time.Time `gorm:"column:updated_at;not null" json:"updated_at"`
}

func (SystemSetting) TableName() string { return "system_settings" }

// Router defines border router assets managed dynamically via the Web UI.
type Router struct {
	ID                  uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Name                string     `gorm:"size:128;uniqueIndex;not null" json:"name"`
	SiteCode            string     `gorm:"size:64;not null;default:''" json:"site_code"`
	IPTSummary          string     `gorm:"size:256;not null;default:''" json:"ipt_summary"`
	Vendor              string     `gorm:"size:32;not null;default:'junos'" json:"vendor"`
	Host                string     `gorm:"size:128;not null" json:"host"`
	NetconfPort         int        `gorm:"not null;default:830" json:"netconf_port"`
	SourceIP            string     `gorm:"column:source_ip;size:64;not null;default:''" json:"source_ip"` // Optional local Loopback/Management source IP
	Username            string     `gorm:"size:64;not null" json:"username"`
	AuthType            string     `gorm:"size:16;not null;default:'ssh_key'" json:"auth_type"` // ssh_key | password
	EncryptedCredential LongText   `gorm:"not null" json:"-"`
	HasCredential       bool       `gorm:"-" json:"has_credential"`
	AvailableLSYSJSON   LongText   `gorm:"column:available_lsys_json;not null" json:"available_lsys_json"`
	AvailableVRsJSON    LongText   `gorm:"column:available_vrs_json;not null" json:"available_vrs_json"`
	CommitSync          bool       `gorm:"not null;default:true" json:"commit_sync"`
	CommitTimeoutSec    int        `gorm:"not null;default:150" json:"commit_timeout_sec"`
	Enabled             bool       `gorm:"not null;default:true" json:"enabled"`
	LastSeenAt          *time.Time `gorm:"index" json:"last_seen_at"`
	LastError           string     `gorm:"size:512;not null;default:''" json:"last_error"`
	CreatedAt           time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt           time.Time  `gorm:"not null" json:"updated_at"`
}

func (Router) TableName() string { return "routers" }

// LogicalSystem defines Web-managed Junos logical-systems selectable across Routers, Profiles, and Peers.
type LogicalSystem struct {
	ID            uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Name          string    `gorm:"size:128;uniqueIndex;not null" json:"name"`
	RouterIDsJSON LongText  `gorm:"column:router_ids_json;not null" json:"router_ids_json"` // [] = All Routers
	Description   string    `gorm:"size:256;not null;default:''" json:"description"`
	SortOrder     int       `gorm:"not null;default:100" json:"sort_order"`
	Enabled       bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt     time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt     time.Time `gorm:"not null" json:"updated_at"`
}

func (LogicalSystem) TableName() string { return "logical_systems" }

// RoutingInstance defines Web-managed Junos routing-instances (VR / VRF) selectable across Routers, Profiles, and Peers.
type RoutingInstance struct {
	ID                  uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Name                string    `gorm:"size:128;uniqueIndex:uk_ri_lsys_name,priority:2;not null" json:"name"`
	ParentLogicalSystem string    `gorm:"size:128;not null;default:'';uniqueIndex:uk_ri_lsys_name,priority:1" json:"parent_logical_system"` // "" = Global
	InstanceType        string    `gorm:"size:32;not null;default:'virtual-router'" json:"instance_type"`                                   // virtual-router | vrf | forwarding
	RouterIDsJSON       LongText  `gorm:"column:router_ids_json;not null" json:"router_ids_json"`                                           // [] = All Routers
	Description         string    `gorm:"size:256;not null;default:''" json:"description"`
	SortOrder           int       `gorm:"not null;default:100" json:"sort_order"`
	Enabled             bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt           time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt           time.Time `gorm:"not null" json:"updated_at"`
}

func (RoutingInstance) TableName() string { return "routing_instances" }

// BGPCommunity defines Web-managed BGP communities for point-and-click Peer template assembly.
type BGPCommunity struct {
	ID              uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	PolicyName      string    `gorm:"size:128;uniqueIndex;not null" json:"policy_name"`
	CommunityValue  string    `gorm:"size:128;not null;default:''" json:"community_value"`
	Category        string    `gorm:"size:32;index;not null;default:'ipt_advert'" json:"category"`
	ApplicableScope string    `gorm:"size:128;not null;default:''" json:"applicable_scope"`
	Description     string    `gorm:"size:256;not null;default:''" json:"description"`
	SortOrder       int       `gorm:"not null;default:100" json:"sort_order"`
	Enabled         bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt       time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt       time.Time `gorm:"not null" json:"updated_at"`
}

func (BGPCommunity) TableName() string { return "bgp_communities" }

// ProductProfile defines router-agnostic IPT product line presets reusable across routers.
type ProductProfile struct {
	ID                      uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Code                    string    `gorm:"size:64;uniqueIndex;not null" json:"code"`
	DisplayName             string    `gorm:"size:128;not null" json:"display_name"`
	DefaultLogicalSystem    string    `gorm:"size:128;not null;default:''" json:"default_logical_system"`
	DefaultRoutingInstance  string    `gorm:"size:128;not null;default:''" json:"default_routing_instance"`
	DestTag                 string    `gorm:"size:64;not null;default:''" json:"dest_tag"`
	DefaultCommunityIDsJSON LongText  `gorm:"column:default_community_ids_json;not null" json:"default_community_ids_json"`
	RTBHCommunityID         *uint64   `gorm:"column:rtbh_community_id" json:"rtbh_community_id"`
	IllegalRFLName          string    `gorm:"size:64;not null;default:'ILLEGAL-ROUTE'" json:"illegal_rfl_name"`
	LocalPrefImport         int       `gorm:"not null;default:500" json:"local_pref_import"`
	LocalPrefRTBH           int       `gorm:"not null;default:600" json:"local_pref_rtbh"`
	AllowLenV4Min           int       `gorm:"not null;default:8" json:"allow_len_v4_min"`
	AllowLenV4Max           int       `gorm:"not null;default:24" json:"allow_len_v4_max"`
	AllowLenV6Min           int       `gorm:"not null;default:16" json:"allow_len_v6_min"`
	AllowLenV6Max           int       `gorm:"not null;default:48" json:"allow_len_v6_max"`
	CreatedAt               time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt               time.Time `gorm:"not null" json:"updated_at"`
}

func (ProductProfile) TableName() string { return "product_profiles" }

// CustomerASNItem represents one ASN entry (single Dual-Stack ASN or IPv4+IPv6 pair) bound to a Customer.
type CustomerASNItem struct {
	ASN   uint32 `json:"asn"`              // Primary / IPv4 ASN (covers IPv4+IPv6 when ASNV6 == 0)
	ASNV6 uint32 `json:"asn_v6,omitempty"` // Optional dedicated IPv6 ASN (0 = same as ASN)
	Label string `json:"label,omitempty"`  // Optional operational note, e.g. "APAC Transit"
}

// Customer defines downstream BGP customer identity, multiple bound ASNs, and default IRR query attributes.
type Customer struct {
	ID                  uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	CustomerCode        string    `gorm:"size:64;uniqueIndex;not null" json:"customer_code"`
	CustomerName        string    `gorm:"size:128;not null" json:"customer_name"`
	ASN                 uint32    `gorm:"index;not null" json:"asn"`                      // Primary / default IPv4 ASN
	ASNV6               uint32    `gorm:"column:asn_v6;not null;default:0" json:"asn_v6"` // Optional dedicated IPv6 ASN for primary ASN
	ASNsJSON            LongText  `gorm:"column:asns_json;not null" json:"asns_json"`     // JSON []CustomerASNItem supporting 1-to-many ASNs per customer
	AsSetV4             string    `gorm:"size:128;not null;default:''" json:"as_set_v4"`  // Mirrors default IRRPolicy for backward compatibility
	AsSetV6             string    `gorm:"size:128;not null;default:''" json:"as_set_v6"`
	IRRServer           string    `gorm:"column:irr_server;size:128;not null;default:''" json:"irr_server"`
	AggregateEnabled    bool      `gorm:"not null;default:false" json:"aggregate_enabled"`
	MaxMaskV4           int       `gorm:"column:max_mask_v4;not null;default:0" json:"max_mask_v4"`
	MaxMaskV6           int       `gorm:"column:max_mask_v6;not null;default:0" json:"max_mask_v6"`
	MaxPrefixesV4       int       `gorm:"not null;default:100000" json:"max_prefixes_v4"`
	MaxPrefixesV6       int       `gorm:"not null;default:100000" json:"max_prefixes_v6"`
	DropGuardPct        int       `gorm:"not null;default:80" json:"drop_guard_pct"`
	ExtraPrefixesV4JSON LongText  `gorm:"column:extra_prefixes_v4_json;not null" json:"extra_prefixes_v4_json"`
	ExtraPrefixesV6JSON LongText  `gorm:"column:extra_prefixes_v6_json;not null" json:"extra_prefixes_v6_json"`
	Enabled             bool      `gorm:"not null;default:true" json:"enabled"`
	Remark              string    `gorm:"size:512;not null;default:''" json:"remark"`
	CreatedAt           time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt           time.Time `gorm:"not null" json:"updated_at"`

	// Non-persisted decoded ASN list for API payloads
	ASNs []CustomerASNItem `gorm:"-" json:"asns,omitempty"`
}

// ASNList decodes ASNsJSON or falls back to the primary (ASN, ASNV6) pair.
func (c Customer) ASNList() []CustomerASNItem {
	if len(c.ASNs) > 0 {
		return c.ASNs
	}
	raw := strings.TrimSpace(string(c.ASNsJSON))
	if raw != "" && raw != "[]" {
		var list []CustomerASNItem
		if err := json.Unmarshal([]byte(raw), &list); err == nil {
			var valid []CustomerASNItem
			for _, item := range list {
				if item.ASN > 0 {
					valid = append(valid, item)
				}
			}
			if len(valid) > 0 {
				return valid
			}
		}
	}
	if c.ASN > 0 {
		return []CustomerASNItem{{ASN: c.ASN, ASNV6: c.ASNV6}}
	}
	return nil
}

// EffectiveASNForBase returns the dedicated IPv6 ASN paired with baseASN when af == 6 (if configured),
// or baseASN itself when af == 4 or no dedicated IPv6 ASN is paired.
func (c Customer) EffectiveASNForBase(baseASN uint32, af int) uint32 {
	if baseASN == 0 {
		return c.EffectiveASN(af)
	}
	if af == 6 {
		for _, item := range c.ASNList() {
			if item.ASN == baseASN && item.ASNV6 > 0 {
				return item.ASNV6
			}
			if item.ASNV6 == baseASN {
				return item.ASNV6
			}
		}
	}
	return baseASN
}

// HasASN checks whether asn matches any primary IPv4 ASN or dedicated IPv6 ASN registered on this customer.
func (c Customer) HasASN(asn uint32) bool {
	if asn == 0 {
		return false
	}
	for _, item := range c.ASNList() {
		if item.ASN == asn || (item.ASNV6 > 0 && item.ASNV6 == asn) {
			return true
		}
	}
	return c.ASN == asn || (c.ASNV6 > 0 && c.ASNV6 == asn)
}

// EffectiveASN returns ASNV6 when af == 6 and a dedicated IPv6 ASN is configured; otherwise returns ASN.
func (c Customer) EffectiveASN(af int) uint32 {
	if af == 6 && c.ASNV6 > 0 {
		return c.ASNV6
	}
	return c.ASN
}

func (Customer) TableName() string { return "customers" }

// IRRPolicy defines a reusable (shared across multiple customer ASNs) or ASN-dedicated bgpq4 policy under a Customer.
type IRRPolicy struct {
	ID                  uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	CustomerID          uint64    `gorm:"index;not null;uniqueIndex:uk_irr_pol_cust_code,priority:1" json:"customer_id"`
	PolicyCode          string    `gorm:"size:64;not null;uniqueIndex:uk_irr_pol_cust_code,priority:2" json:"policy_code"`
	DisplayName         string    `gorm:"size:128;not null;default:''" json:"display_name"`
	BoundASNsJSON       LongText  `gorm:"column:bound_asns_json;not null" json:"bound_asns_json"` // JSON []uint32; empty/"[]" = shared across all customer ASNs
	OriginASN           uint32    `gorm:"not null;default:0" json:"origin_asn"`
	OriginASNV6         uint32    `gorm:"not null;default:0" json:"origin_asn_v6"`
	AsSetV4             string    `gorm:"size:128;not null;default:''" json:"as_set_v4"`
	AsSetV6             string    `gorm:"size:128;not null;default:''" json:"as_set_v6"`
	IRRServer           string    `gorm:"column:irr_server;size:128;not null;default:''" json:"irr_server"`
	AggregateEnabled    bool      `gorm:"not null;default:true" json:"aggregate_enabled"`
	MaxMaskV4           int       `gorm:"column:max_mask_v4;not null;default:0" json:"max_mask_v4"`
	MaxMaskV6           int       `gorm:"column:max_mask_v6;not null;default:0" json:"max_mask_v6"`
	MaxPrefixesV4       int       `gorm:"not null;default:100000" json:"max_prefixes_v4"`
	MaxPrefixesV6       int       `gorm:"not null;default:100000" json:"max_prefixes_v6"`
	DropGuardPct        int       `gorm:"not null;default:80" json:"drop_guard_pct"`
	ExtraPrefixesV4JSON LongText  `gorm:"column:extra_prefixes_v4_json;not null" json:"extra_prefixes_v4_json"`
	ExtraPrefixesV6JSON LongText  `gorm:"column:extra_prefixes_v6_json;not null" json:"extra_prefixes_v6_json"`
	SharedPrefixList    bool      `gorm:"not null;default:false" json:"shared_prefix_list"` // Share PL-C-<SCOPE>-<CUST>-<POLICY> across multiple Peers/ASNs
	IsDefault           bool      `gorm:"not null;default:false" json:"is_default"`
	Enabled             bool      `gorm:"not null;default:true" json:"enabled"`
	Remark              string    `gorm:"size:256;not null;default:''" json:"remark"`
	CreatedAt           time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt           time.Time `gorm:"not null" json:"updated_at"`

	// Non-persisted joined fields for API responses
	CustomerCode string            `gorm:"-" json:"customer_code,omitempty"`
	CustomerName string            `gorm:"-" json:"customer_name,omitempty"`
	CustomerASNs []CustomerASNItem `gorm:"-" json:"customer_asns,omitempty"`
	BoundASNs    []uint32          `gorm:"-" json:"bound_asns"`
	Snapshots    []IRRSnapshot     `gorm:"-" json:"snapshots"`
}

func (IRRPolicy) TableName() string { return "irr_policies" }

// BoundASNList decodes BoundASNsJSON (`[]uint32`). Empty slice means shared across all ASNs of the Customer.
func (p IRRPolicy) BoundASNList() []uint32 {
	if len(p.BoundASNs) > 0 {
		return p.BoundASNs
	}
	raw := strings.TrimSpace(string(p.BoundASNsJSON))
	if raw == "" || raw == "[]" {
		return []uint32{}
	}
	var out []uint32
	if err := json.Unmarshal([]byte(raw), &out); err == nil && out != nil {
		return out
	}
	return []uint32{}
}

// ToCustomerConfig projects an IRRPolicy + parent Customer into an effective Customer struct for bgpq4 evaluation.
func (p IRRPolicy) ToCustomerConfig(cust Customer) Customer {
	eff := cust
	bound := p.BoundASNList()
	baseASN := p.OriginASN
	if baseASN == 0 && len(bound) > 0 {
		baseASN = bound[0]
	}
	if baseASN == 0 {
		baseASN = cust.ASN
	}
	eff.ASN = baseASN

	if p.OriginASNV6 > 0 {
		eff.ASNV6 = p.OriginASNV6
	} else {
		eff.ASNV6 = 0
		for _, item := range cust.ASNList() {
			if item.ASN == baseASN && item.ASNV6 > 0 {
				eff.ASNV6 = item.ASNV6
				break
			}
		}
	}

	eff.AsSetV4 = p.AsSetV4
	eff.AsSetV6 = p.AsSetV6
	eff.IRRServer = p.IRRServer
	eff.AggregateEnabled = p.AggregateEnabled
	eff.MaxMaskV4 = p.MaxMaskV4
	eff.MaxMaskV6 = p.MaxMaskV6
	eff.MaxPrefixesV4 = p.MaxPrefixesV4
	eff.MaxPrefixesV6 = p.MaxPrefixesV6
	eff.DropGuardPct = p.DropGuardPct
	eff.ExtraPrefixesV4JSON = p.ExtraPrefixesV4JSON
	eff.ExtraPrefixesV6JSON = p.ExtraPrefixesV6JSON
	return eff
}

// SelectedCommunityItem represents a snapshot of a selected BGP community stored on a Peer.
type SelectedCommunityItem struct {
	ID             uint64 `json:"id"`
	PolicyName     string `json:"policy_name"`
	CommunityValue string `json:"community_value"`
	Category       string `json:"category"`
	SortOrder      int    `json:"sort_order"`
}

// Peer represents a 1-to-many customer BGP session bound to a specific Customer ASN, IRRPolicy, Router, LSYS, and VR,
// along with its permanently archived Junos BGP turn-up configuration.
type Peer struct {
	ID                      uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	CustomerID              uint64    `gorm:"index;not null" json:"customer_id"`
	PeerASN                 uint32    `gorm:"column:peer_asn;index;not null;default:0" json:"peer_asn"`
	IRRPolicyID             uint64    `gorm:"column:irr_policy_id;index;not null;default:0" json:"irr_policy_id"`
	RouterID                uint64    `gorm:"index:idx_peer_router_lsys_pl,priority:1;not null" json:"router_id"`
	ProductProfileID        *uint64   `gorm:"index" json:"product_profile_id"`
	LogicalSystem           string    `gorm:"size:128;not null;default:'';index:idx_peer_router_lsys_pl,priority:2" json:"logical_system"`
	RoutingInstance         string    `gorm:"size:128;not null;default:''" json:"routing_instance"`
	AddressFamily           int       `gorm:"not null;default:4" json:"address_family"` // 4 or 6
	BGPGroupName            string    `gorm:"size:128;not null" json:"bgp_group_name"`
	NeighborIP              string    `gorm:"size:64;not null" json:"neighbor_ip"`
	LocalIPCIDR             string    `gorm:"size:64;not null;default:''" json:"local_ip_cidr"`
	InterfaceName           string    `gorm:"size:64;not null;default:''" json:"interface_name"`
	VLANUnit                int       `gorm:"not null;default:0" json:"vlan_unit"`
	PrefixListName          string    `gorm:"size:160;not null;index:idx_peer_router_lsys_pl,priority:3" json:"prefix_list_name"`
	PolicyInName            string    `gorm:"size:160;not null" json:"policy_in_name"`
	PolicyOutName           string    `gorm:"size:160;not null" json:"policy_out_name"`
	ExportRouteMode         string    `gorm:"size:32;not null;default:'full'" json:"export_route_mode"` // full | default_only | full_and_default
	BGPPrefixLimit          int       `gorm:"not null;default:100" json:"bgp_prefix_limit"`
	MD5KeyEncrypted         string    `gorm:"size:512;not null;default:''" json:"-"`
	HasMD5Key               bool      `gorm:"-" json:"has_md5_key"`
	RTBHCommunityName       string    `gorm:"size:128;not null;default:'COMM-RTBH-ALL'" json:"rtbh_community_name"`
	SelectedCommunitiesJSON LongText  `gorm:"column:selected_communities_json;not null" json:"selected_communities_json"`
	SavedBGPConfigText      LongText  `gorm:"column:saved_bgp_config_text;not null" json:"saved_bgp_config_text"`
	SyncMode                string    `gorm:"size:32;not null;default:'observe_only'" json:"sync_mode"`
	SyncStatus              string    `gorm:"size:32;not null;default:'unknown'" json:"sync_status"`
	Enabled                 bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt               time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt               time.Time `gorm:"not null" json:"updated_at"`

	// Joined display helpers (non-persisted)
	CustomerCode   string `gorm:"-" json:"customer_code,omitempty"`
	CustomerName   string `gorm:"-" json:"customer_name,omitempty"`
	CustomerASN    uint32 `gorm:"-" json:"customer_asn,omitempty"`
	IRRPolicyCode  string `gorm:"-" json:"irr_policy_code,omitempty"`
	IRRQueryTarget string `gorm:"-" json:"irr_query_target,omitempty"`
	RouterName     string `gorm:"-" json:"router_name,omitempty"`
	SiteCode       string `gorm:"-" json:"site_code,omitempty"`
}

func (Peer) TableName() string { return "peers" }

// IRRSnapshot stores the latest bgpq4 prefix set per IRRPolicy and address family.
type IRRSnapshot struct {
	ID                    uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	CustomerID            uint64     `gorm:"uniqueIndex:uk_irr_snap_cust_pol_af,priority:1;index;not null" json:"customer_id"`
	PolicyID              uint64     `gorm:"column:policy_id;uniqueIndex:uk_irr_snap_cust_pol_af,priority:2;index;not null;default:0" json:"policy_id"`
	AddressFamily         int        `gorm:"uniqueIndex:uk_irr_snap_cust_pol_af,priority:3;not null" json:"address_family"`
	QueryTarget           string     `gorm:"size:128;not null;default:''" json:"query_target"`
	PrefixCount           int        `gorm:"not null;default:0" json:"prefix_count"`
	CanonicalPrefixesText LongText   `gorm:"not null" json:"canonical_prefixes_text"`
	ContentSHA256         string     `gorm:"size:64;not null;default:''" json:"content_sha256"`
	LatestVersionNo       int        `gorm:"not null;default:0" json:"latest_version_no"`
	FetchStatus           string     `gorm:"size:32;not null;default:'ok'" json:"fetch_status"`
	ErrorMessage          string     `gorm:"size:512;not null;default:''" json:"error_message"`
	LastFetchedAt         *time.Time `json:"last_fetched_at"`
	CreatedAt             time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt             time.Time  `gorm:"not null" json:"updated_at"`
}

func (IRRSnapshot) TableName() string { return "irr_snapshots" }

// IRRRevision archives historical bgpq4 generation snapshots per IRRPolicy and address family.
type IRRRevision struct {
	ID                    uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	CustomerID            uint64    `gorm:"index:idx_irr_rev_cust_pol_af_ver,priority:1;not null" json:"customer_id"`
	PolicyID              uint64    `gorm:"column:policy_id;index:idx_irr_rev_cust_pol_af_ver,priority:2;index;not null;default:0" json:"policy_id"`
	AddressFamily         int       `gorm:"index:idx_irr_rev_cust_pol_af_ver,priority:3;not null" json:"address_family"`
	VersionNo             int       `gorm:"index:idx_irr_rev_cust_pol_af_ver,priority:4;not null" json:"version_no"`
	QueryTarget           string    `gorm:"size:128;not null;default:''" json:"query_target"`
	PrefixCount           int       `gorm:"not null;default:0" json:"prefix_count"`
	AddedCount            int       `gorm:"not null;default:0" json:"added_count"`
	RemovedCount          int       `gorm:"not null;default:0" json:"removed_count"`
	CanonicalPrefixesText LongText  `gorm:"not null" json:"canonical_prefixes_text"`
	DiffFromPrev          LongText  `gorm:"not null" json:"diff_from_prev"`
	ContentSHA256         string    `gorm:"size:64;not null;default:''" json:"content_sha256"`
	CreatedAt             time.Time `gorm:"not null" json:"created_at"`
}

func (IRRRevision) TableName() string { return "irr_revisions" }

// RouterPLState stores the live collected prefix-list state on a target router.
// Note: LogicalSystem uses NOT NULL DEFAULT ” (never NULL) to guarantee cross-DB unique index integrity.
type RouterPLState struct {
	ID                    uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	RouterID              uint64     `gorm:"uniqueIndex:uk_rtr_pl_state,priority:1;not null" json:"router_id"`
	LogicalSystem         string     `gorm:"size:128;not null;default:'';uniqueIndex:uk_rtr_pl_state,priority:2" json:"logical_system"`
	PrefixListName        string     `gorm:"size:160;not null;uniqueIndex:uk_rtr_pl_state,priority:3" json:"prefix_list_name"`
	ExistsOnRouter        bool       `gorm:"not null;default:false" json:"exists_on_router"`
	PrefixCount           int        `gorm:"not null;default:0" json:"prefix_count"`
	CanonicalPrefixesText LongText   `gorm:"not null" json:"canonical_prefixes_text"`
	RawJunosStanza        LongText   `gorm:"not null" json:"raw_junos_stanza"`
	ContentSHA256         string     `gorm:"size:64;not null;default:''" json:"content_sha256"`
	LatestVersionNo       int        `gorm:"not null;default:0" json:"latest_version_no"`
	LastCollectedAt       *time.Time `json:"last_collected_at"`
	CreatedAt             time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt             time.Time  `gorm:"not null" json:"updated_at"`
}

func (RouterPLState) TableName() string { return "router_pl_states" }

// RouterPLRevision archives Oxidized-style historical router prefix-list configurations.
type RouterPLRevision struct {
	ID                    uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	RouterID              uint64    `gorm:"index:idx_rtr_pl_rev,priority:1;not null" json:"router_id"`
	LogicalSystem         string    `gorm:"size:128;not null;default:'';index:idx_rtr_pl_rev,priority:2" json:"logical_system"`
	PrefixListName        string    `gorm:"size:160;not null;index:idx_rtr_pl_rev,priority:3" json:"prefix_list_name"`
	VersionNo             int       `gorm:"index:idx_rtr_pl_rev,priority:4;not null" json:"version_no"`
	PrefixCount           int       `gorm:"not null;default:0" json:"prefix_count"`
	AddedCount            int       `gorm:"not null;default:0" json:"added_count"`
	RemovedCount          int       `gorm:"not null;default:0" json:"removed_count"`
	RawJunosStanza        LongText  `gorm:"not null" json:"raw_junos_stanza"`
	CanonicalPrefixesText LongText  `gorm:"not null" json:"canonical_prefixes_text"`
	ContentSHA256         string    `gorm:"size:64;not null;default:''" json:"content_sha256"`
	DiffFromPrev          LongText  `gorm:"not null" json:"diff_from_prev"`
	ChangeSource          string    `gorm:"size:32;not null;default:'external_cli_drift'" json:"change_source"`
	Operator              string    `gorm:"size:64;not null;default:'system'" json:"operator"`
	CreatedAt             time.Time `gorm:"not null" json:"created_at"`
}

func (RouterPLRevision) TableName() string { return "router_pl_revisions" }

// SyncTask tracks manual approval tickets and NETCONF execution receipts per Peer.
type SyncTask struct {
	ID                  uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	PeerID              uint64     `gorm:"index;not null" json:"peer_id"`
	CustomerID          uint64     `gorm:"index;not null" json:"customer_id"`
	RouterID            uint64     `gorm:"index;not null" json:"router_id"`
	LogicalSystem       string     `gorm:"size:128;not null;default:''" json:"logical_system"`
	PrefixListName      string     `gorm:"size:160;not null" json:"prefix_list_name"`
	AddressFamily       int        `gorm:"not null;default:4" json:"address_family"`
	TriggerType         string     `gorm:"size:32;not null;default:'scheduled'" json:"trigger_type"`
	SyncMode            string     `gorm:"size:32;not null;default:'manual_approve'" json:"sync_mode"`
	Status              string     `gorm:"size:32;index;not null;default:'pending_approval'" json:"status"`
	TargetIRRRevisionID *uint64    `json:"target_irr_revision_id"`
	TargetPrefixesText  LongText   `gorm:"not null" json:"target_prefixes_text"`
	TargetSHA256        string     `gorm:"size:64;not null;default:''" json:"target_sha256"`
	ExpectedDiffText    LongText   `gorm:"not null" json:"expected_diff_text"`
	AddedCount          int        `gorm:"not null;default:0" json:"added_count"`
	RemovedCount        int        `gorm:"not null;default:0" json:"removed_count"`
	ApprovedBy          string     `gorm:"size:64;not null;default:''" json:"approved_by"`
	ApprovedAt          *time.Time `json:"approved_at"`
	CommitDurationMs    int64      `gorm:"not null;default:0" json:"commit_duration_ms"`
	CommitReceipt       LongText   `gorm:"not null" json:"commit_receipt"`
	ErrorMessage        string     `gorm:"size:512;not null;default:''" json:"error_message"`
	CreatedAt           time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt           time.Time  `gorm:"not null" json:"updated_at"`

	// Display fields
	CustomerCode string `gorm:"-" json:"customer_code,omitempty"`
	RouterName   string `gorm:"-" json:"router_name,omitempty"`
}

func (SyncTask) TableName() string { return "sync_tasks" }

// User manages RBAC login accounts (admin, operator, viewer).
type User struct {
	ID           uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Username     string     `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash string     `gorm:"size:256;not null" json:"-"`
	Role         string     `gorm:"size:32;not null;default:'operator'" json:"role"`
	Enabled      bool       `gorm:"not null;default:true" json:"enabled"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	CreatedAt    time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt    time.Time  `gorm:"not null" json:"updated_at"`
}

func (User) TableName() string { return "users" }

// AuditLog records all mutating Web API operations for security traceability.
type AuditLog struct {
	ID         uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Username   string    `gorm:"size:64;index;not null" json:"username"`
	Role       string    `gorm:"size:32;not null;default:''" json:"role"`
	Action     string    `gorm:"size:128;index;not null" json:"action"`
	TargetType string    `gorm:"size:64;not null;default:''" json:"target_type"`
	TargetID   string    `gorm:"size:128;not null;default:''" json:"target_id"`
	ClientIP   string    `gorm:"size:64;not null;default:''" json:"client_ip"`
	Detail     LongText  `gorm:"not null" json:"detail"`
	CreatedAt  time.Time `gorm:"index;not null" json:"created_at"`
}

func (AuditLog) TableName() string { return "audit_logs" }

const (
	PipelineStatusRunning   = "running"
	PipelineStatusSucceeded = "succeeded"
	PipelineStatusFailed    = "failed"
)

// PipelineRun persists execution history for scheduled Cron ticks and manual full-pipeline runs.
type PipelineRun struct {
	ID                 uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	TraceID            string     `gorm:"size:64;index;not null" json:"trace_id"`
	TriggerType        string     `gorm:"size:64;index;not null;default:'scheduled'" json:"trigger_type"`
	Status             string     `gorm:"size:32;index;not null;default:'running'" json:"status"`
	CustomersTotal     int        `gorm:"not null;default:0" json:"customers_total"`
	JobsTotal          int        `gorm:"not null;default:0" json:"jobs_total"`
	UniqueQueries      int        `gorm:"not null;default:0" json:"unique_queries"`
	SnapshotsChanged   int        `gorm:"not null;default:0" json:"snapshots_changed"`
	SnapshotsUnchanged int        `gorm:"not null;default:0" json:"snapshots_unchanged"`
	SnapshotsBlocked   int        `gorm:"not null;default:0" json:"snapshots_blocked"`
	PeersInSync        int        `gorm:"not null;default:0" json:"peers_in_sync"`
	PeersAutoApplied   int        `gorm:"not null;default:0" json:"peers_auto_applied"`
	PeersPending       int        `gorm:"not null;default:0" json:"peers_pending"`
	PeersDrifted       int        `gorm:"not null;default:0" json:"peers_drifted"`
	DurationMs         int64      `gorm:"not null;default:0" json:"duration_ms"`
	Summary            string     `gorm:"size:512;not null;default:''" json:"summary"`
	StartedAt          time.Time  `gorm:"index;not null" json:"started_at"`
	FinishedAt         *time.Time `json:"finished_at"`
}

func (PipelineRun) TableName() string { return "pipeline_runs" }
