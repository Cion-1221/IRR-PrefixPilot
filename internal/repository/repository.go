// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"irr-prefixpilot/internal/model"
	"irr-prefixpilot/pkg/diff"

	"gorm.io/gorm"
)

// Repository provides unified cross-database data persistence and rolling revision pruning.
type Repository struct {
	db *gorm.DB
}

// New creates a Repository wrapping a GORM DB instance.
func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// DB exposes the underlying GORM handle for transactional operations.
func (r *Repository) DB() *gorm.DB {
	return r.db
}

// --- System Settings ---

func (r *Repository) ListSettings(ctx context.Context) ([]model.SystemSetting, error) {
	var items []model.SystemSetting
	err := r.db.WithContext(ctx).Order("setting_key ASC").Find(&items).Error
	return items, err
}

func (r *Repository) GetSettingsMap(ctx context.Context) (map[string]string, error) {
	items, err := r.ListSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(items))
	for _, it := range items {
		out[it.SettingKey] = string(it.SettingValue)
	}
	return out, nil
}

func (r *Repository) GetSettingInt(ctx context.Context, key string, fallback int) int {
	var s model.SystemSetting
	if err := r.db.WithContext(ctx).Where("setting_key = ?", key).First(&s).Error; err != nil {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(s.SettingValue)))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func (r *Repository) GetSettingBool(ctx context.Context, key string, fallback bool) bool {
	var s model.SystemSetting
	if err := r.db.WithContext(ctx).Where("setting_key = ?", key).First(&s).Error; err != nil {
		return fallback
	}
	val := strings.ToLower(strings.TrimSpace(string(s.SettingValue)))
	if val == "true" || val == "1" {
		return true
	}
	if val == "false" || val == "0" {
		return false
	}
	return fallback
}

func (r *Repository) UpdateSettings(ctx context.Context, updates map[string]string) error {
	now := time.Now()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for k, v := range updates {
			var existing model.SystemSetting
			err := tx.Where("setting_key = ?", k).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if err := tx.Create(&model.SystemSetting{
					SettingKey:   k,
					SettingValue: model.LongText(v),
					UpdatedAt:    now,
				}).Error; err != nil {
					return err
				}
			} else if err != nil {
				return err
			} else {
				if err := tx.Model(&model.SystemSetting{}).
					Where("setting_key = ?", k).
					Updates(map[string]any{
						"setting_value": model.LongText(v),
						"updated_at":    now,
					}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// --- Routers ---

func (r *Repository) ListRouters(ctx context.Context) ([]model.Router, error) {
	var list []model.Router
	if err := r.db.WithContext(ctx).Order("site_code ASC, name ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	for i := range list {
		list[i].HasCredential = list[i].EncryptedCredential != ""
	}
	return list, nil
}

func (r *Repository) GetRouter(ctx context.Context, id uint64) (*model.Router, error) {
	var item model.Router
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		return nil, err
	}
	item.HasCredential = item.EncryptedCredential != ""
	return &item, nil
}

func (r *Repository) CreateRouter(ctx context.Context, item *model.Router) error {
	if item.AvailableLSYSJSON == "" {
		item.AvailableLSYSJSON = "[]"
	}
	if item.AvailableVRsJSON == "" {
		item.AvailableVRsJSON = "[]"
	}
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *Repository) UpdateRouter(ctx context.Context, item *model.Router) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *Repository) DeleteRouter(ctx context.Context, id uint64) error {
	var peerCount int64
	if err := r.db.WithContext(ctx).Model(&model.Peer{}).Where("router_id = ?", id).Count(&peerCount).Error; err != nil {
		return err
	}
	if peerCount > 0 {
		return errors.New("cannot delete router while active BGP peers are still bound to it")
	}
	return r.db.WithContext(ctx).Delete(&model.Router{}, id).Error
}

func (r *Repository) UpdateRouterHealth(ctx context.Context, id uint64, seenAt *time.Time, lastErr string) error {
	updates := map[string]any{
		"last_error": lastErr,
		"updated_at": time.Now(),
	}
	if seenAt != nil {
		updates["last_seen_at"] = seenAt
	}
	return r.db.WithContext(ctx).Model(&model.Router{}).Where("id = ?", id).Updates(updates).Error
}

// --- Logical Systems & Routing Instances Dictionaries ---

func (r *Repository) ListLogicalSystems(ctx context.Context) ([]model.LogicalSystem, error) {
	var list []model.LogicalSystem
	err := r.db.WithContext(ctx).Order("sort_order ASC, name ASC").Find(&list).Error
	return list, err
}

func (r *Repository) CreateLogicalSystem(ctx context.Context, item *model.LogicalSystem) error {
	item.Name = strings.TrimSpace(item.Name)
	if item.RouterIDsJSON == "" {
		item.RouterIDsJSON = "[]"
	}
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *Repository) UpdateLogicalSystem(ctx context.Context, item *model.LogicalSystem) error {
	item.Name = strings.TrimSpace(item.Name)
	if item.RouterIDsJSON == "" {
		item.RouterIDsJSON = "[]"
	}
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *Repository) DeleteLogicalSystem(ctx context.Context, id uint64) error {
	var ls model.LogicalSystem
	if err := r.db.WithContext(ctx).First(&ls, id).Error; err != nil {
		return err
	}
	var peerCount int64
	if err := r.db.WithContext(ctx).Model(&model.Peer{}).Where("logical_system = ?", ls.Name).Count(&peerCount).Error; err != nil {
		return err
	}
	if peerCount > 0 {
		return errors.New("cannot delete logical-system while active BGP peers reference it")
	}
	return r.db.WithContext(ctx).Delete(&model.LogicalSystem{}, id).Error
}

func (r *Repository) UpsertLogicalSystemFromRouter(ctx context.Context, name string, routerID uint64, desc string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return false, nil
	}
	var existing model.LogicalSystem
	err := r.db.WithContext(ctx).Where("name = ?", name).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		item := model.LogicalSystem{
			Name:          name,
			RouterIDsJSON: model.LongText(appendRouterIDJSON("[]", routerID)),
			Description:   desc,
			SortOrder:     100,
			Enabled:       true,
		}
		return true, r.db.WithContext(ctx).Create(&item).Error
	}
	if err != nil {
		return false, err
	}
	// If existing entry already has [] (All Routers), keep it global; otherwise merge routerID.
	if strings.TrimSpace(string(existing.RouterIDsJSON)) != "[]" && strings.TrimSpace(string(existing.RouterIDsJSON)) != "" {
		existing.RouterIDsJSON = model.LongText(appendRouterIDJSON(string(existing.RouterIDsJSON), routerID))
		return false, r.db.WithContext(ctx).Save(&existing).Error
	}
	return false, nil
}

func (r *Repository) ListRoutingInstances(ctx context.Context) ([]model.RoutingInstance, error) {
	var list []model.RoutingInstance
	err := r.db.WithContext(ctx).Order("sort_order ASC, parent_logical_system ASC, name ASC").Find(&list).Error
	return list, err
}

func (r *Repository) CreateRoutingInstance(ctx context.Context, item *model.RoutingInstance) error {
	item.Name = strings.TrimSpace(item.Name)
	item.ParentLogicalSystem = strings.TrimSpace(item.ParentLogicalSystem)
	if item.InstanceType == "" {
		item.InstanceType = "virtual-router"
	}
	if item.RouterIDsJSON == "" {
		item.RouterIDsJSON = "[]"
	}
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *Repository) UpdateRoutingInstance(ctx context.Context, item *model.RoutingInstance) error {
	item.Name = strings.TrimSpace(item.Name)
	item.ParentLogicalSystem = strings.TrimSpace(item.ParentLogicalSystem)
	if item.InstanceType == "" {
		item.InstanceType = "virtual-router"
	}
	if item.RouterIDsJSON == "" {
		item.RouterIDsJSON = "[]"
	}
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *Repository) DeleteRoutingInstance(ctx context.Context, id uint64) error {
	var ri model.RoutingInstance
	if err := r.db.WithContext(ctx).First(&ri, id).Error; err != nil {
		return err
	}
	var peerCount int64
	if err := r.db.WithContext(ctx).Model(&model.Peer{}).Where("routing_instance = ?", ri.Name).Count(&peerCount).Error; err != nil {
		return err
	}
	if peerCount > 0 {
		return errors.New("cannot delete routing-instance while active BGP peers reference it")
	}
	return r.db.WithContext(ctx).Delete(&model.RoutingInstance{}, id).Error
}

func (r *Repository) UpsertRoutingInstanceFromRouter(ctx context.Context, name, parentLS, instType string, routerID uint64, desc string) (bool, error) {
	name = strings.TrimSpace(name)
	parentLS = strings.TrimSpace(parentLS)
	if name == "" {
		return false, nil
	}
	if instType == "" {
		instType = "virtual-router"
	}
	var existing model.RoutingInstance
	err := r.db.WithContext(ctx).Where("parent_logical_system = ? AND name = ?", parentLS, name).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		item := model.RoutingInstance{
			Name:                name,
			ParentLogicalSystem: parentLS,
			InstanceType:        instType,
			RouterIDsJSON:       model.LongText(appendRouterIDJSON("[]", routerID)),
			Description:         desc,
			SortOrder:           100,
			Enabled:             true,
		}
		return true, r.db.WithContext(ctx).Create(&item).Error
	}
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(string(existing.RouterIDsJSON)) != "[]" && strings.TrimSpace(string(existing.RouterIDsJSON)) != "" {
		existing.RouterIDsJSON = model.LongText(appendRouterIDJSON(string(existing.RouterIDsJSON), routerID))
		return false, r.db.WithContext(ctx).Save(&existing).Error
	}
	return false, nil
}

func appendRouterIDJSON(rawJSON string, routerID uint64) string {
	trimmed := strings.TrimSpace(strings.Trim(rawJSON, "[]"))
	idStr := strconv.FormatUint(routerID, 10)
	if trimmed == "" {
		return "[" + idStr + "]"
	}
	parts := strings.Split(trimmed, ",")
	for _, p := range parts {
		if strings.TrimSpace(p) == idStr {
			return "[" + trimmed + "]"
		}
	}
	return "[" + trimmed + "," + idStr + "]"
}

// --- BGP Communities ---

func (r *Repository) ListCommunities(ctx context.Context) ([]model.BGPCommunity, error) {
	var list []model.BGPCommunity
	err := r.db.WithContext(ctx).Order("sort_order ASC, policy_name ASC").Find(&list).Error
	return list, err
}

func (r *Repository) GetCommunitiesByIDs(ctx context.Context, ids []uint64) ([]model.BGPCommunity, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var list []model.BGPCommunity
	err := r.db.WithContext(ctx).Where("id IN ?", ids).Order("sort_order ASC, policy_name ASC").Find(&list).Error
	return list, err
}

func (r *Repository) UpsertCommunityByName(ctx context.Context, comm *model.BGPCommunity) (bool, error) {
	var existing model.BGPCommunity
	err := r.db.WithContext(ctx).Where("policy_name = ?", comm.PolicyName).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true, r.db.WithContext(ctx).Create(comm).Error
	}
	if err != nil {
		return false, err
	}
	if comm.CommunityValue != "" && existing.CommunityValue == "" {
		existing.CommunityValue = comm.CommunityValue
		return false, r.db.WithContext(ctx).Save(&existing).Error
	}
	return false, nil
}

func (r *Repository) CreateCommunity(ctx context.Context, item *model.BGPCommunity) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *Repository) UpdateCommunity(ctx context.Context, item *model.BGPCommunity) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *Repository) DeleteCommunity(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&model.BGPCommunity{}, id).Error
}

// --- Product Profiles ---

func (r *Repository) ListProductProfiles(ctx context.Context) ([]model.ProductProfile, error) {
	var list []model.ProductProfile
	err := r.db.WithContext(ctx).Order("code ASC").Find(&list).Error
	return list, err
}

func (r *Repository) GetProductProfile(ctx context.Context, id uint64) (*model.ProductProfile, error) {
	var item model.ProductProfile
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *Repository) CreateProductProfile(ctx context.Context, item *model.ProductProfile) error {
	if item.DefaultCommunityIDsJSON == "" {
		item.DefaultCommunityIDsJSON = "[]"
	}
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *Repository) UpdateProductProfile(ctx context.Context, item *model.ProductProfile) error {
	if item.DefaultCommunityIDsJSON == "" {
		item.DefaultCommunityIDsJSON = "[]"
	}
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *Repository) DeleteProductProfile(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&model.ProductProfile{}, id).Error
}

// --- Customers & IRR Policy Pool ---

func normalizeCustomerASNs(item *model.Customer) {
	seen := make(map[uint32]bool)
	var clean []model.CustomerASNItem

	source := item.ASNs
	if len(source) == 0 && strings.TrimSpace(string(item.ASNsJSON)) != "" && strings.TrimSpace(string(item.ASNsJSON)) != "[]" {
		_ = json.Unmarshal([]byte(item.ASNsJSON), &source)
	}
	for _, entry := range source {
		if entry.ASN == 0 || seen[entry.ASN] {
			continue
		}
		seen[entry.ASN] = true
		clean = append(clean, model.CustomerASNItem{
			ASN:   entry.ASN,
			ASNV6: entry.ASNV6,
			Label: strings.TrimSpace(entry.Label),
		})
	}
	if len(clean) == 0 && item.ASN > 0 {
		clean = []model.CustomerASNItem{{ASN: item.ASN, ASNV6: item.ASNV6}}
	}
	if len(clean) > 0 {
		item.ASN = clean[0].ASN
		item.ASNV6 = clean[0].ASNV6
	}
	item.ASNs = clean
	rawBytes, _ := json.Marshal(clean)
	item.ASNsJSON = model.LongText(rawBytes)
}

func (r *Repository) ListCustomers(ctx context.Context) ([]model.Customer, error) {
	var list []model.Customer
	if err := r.db.WithContext(ctx).Order("customer_code ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	for i := range list {
		list[i].ASNs = list[i].ASNList()
	}
	return list, nil
}

func (r *Repository) GetCustomer(ctx context.Context, id uint64) (*model.Customer, error) {
	var item model.Customer
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		return nil, err
	}
	item.ASNs = item.ASNList()
	return &item, nil
}

func (r *Repository) CreateCustomer(ctx context.Context, item *model.Customer) error {
	if item.ExtraPrefixesV4JSON == "" {
		item.ExtraPrefixesV4JSON = "[]"
	}
	if item.ExtraPrefixesV6JSON == "" {
		item.ExtraPrefixesV6JSON = "[]"
	}
	normalizeCustomerASNs(item)

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		maxV4 := item.MaxPrefixesV4
		if maxV4 < 0 {
			maxV4 = 100000
		}
		maxV6 := item.MaxPrefixesV6
		if maxV6 < 0 {
			maxV6 = 100000
		}
		dropPct := item.DropGuardPct
		if dropPct <= 0 {
			dropPct = 80
		}
		defPol := model.IRRPolicy{
			CustomerID:          item.ID,
			PolicyCode:          "DEFAULT",
			DisplayName:         "Default Customer IRR Policy",
			BoundASNsJSON:       "[]",
			OriginASN:           item.ASN,
			OriginASNV6:         item.ASNV6,
			AsSetV4:             item.AsSetV4,
			AsSetV6:             item.AsSetV6,
			IRRServer:           item.IRRServer,
			AggregateEnabled:    item.AggregateEnabled,
			MaxMaskV4:           item.MaxMaskV4,
			MaxMaskV6:           item.MaxMaskV6,
			MaxPrefixesV4:       maxV4,
			MaxPrefixesV6:       maxV6,
			DropGuardPct:        dropPct,
			ExtraPrefixesV4JSON: item.ExtraPrefixesV4JSON,
			ExtraPrefixesV6JSON: item.ExtraPrefixesV6JSON,
			SharedPrefixList:    false,
			IsDefault:           true,
			Enabled:             item.Enabled,
		}
		return tx.Create(&defPol).Error
	})
}

func (r *Repository) UpdateCustomer(ctx context.Context, item *model.Customer) error {
	return r.UpdateCustomerWithPolicySync(ctx, item, true)
}

func (r *Repository) UpdateCustomerWithPolicySync(ctx context.Context, item *model.Customer, syncDefaultPolicy bool) error {
	if item.ExtraPrefixesV4JSON == "" {
		item.ExtraPrefixesV4JSON = "[]"
	}
	if item.ExtraPrefixesV6JSON == "" {
		item.ExtraPrefixesV6JSON = "[]"
	}
	normalizeCustomerASNs(item)

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(item).Error; err != nil {
			return err
		}
		if syncDefaultPolicy {
			var defPol model.IRRPolicy
			err := tx.Where("customer_id = ? AND is_default = ?", item.ID, true).First(&defPol).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				err = tx.Where("customer_id = ?", item.ID).Order("id ASC").First(&defPol).Error
			}
			if err == nil {
				defPol.OriginASN = item.ASN
				defPol.OriginASNV6 = item.ASNV6
				defPol.AsSetV4 = item.AsSetV4
				defPol.AsSetV6 = item.AsSetV6
				defPol.IRRServer = item.IRRServer
				defPol.AggregateEnabled = item.AggregateEnabled
				defPol.MaxMaskV4 = item.MaxMaskV4
				defPol.MaxMaskV6 = item.MaxMaskV6
				defPol.MaxPrefixesV4 = item.MaxPrefixesV4
				defPol.MaxPrefixesV6 = item.MaxPrefixesV6
				defPol.DropGuardPct = item.DropGuardPct
				defPol.ExtraPrefixesV4JSON = item.ExtraPrefixesV4JSON
				defPol.ExtraPrefixesV6JSON = item.ExtraPrefixesV6JSON
				defPol.Enabled = item.Enabled
				if err := tx.Save(&defPol).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (r *Repository) DeleteCustomer(ctx context.Context, id uint64) error {
	var peerCount int64
	if err := r.db.WithContext(ctx).Model(&model.Peer{}).Where("customer_id = ?", id).Count(&peerCount).Error; err != nil {
		return err
	}
	if peerCount > 0 {
		return errors.New("cannot delete customer while active BGP peers exist")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_ = tx.Where("customer_id = ?", id).Delete(&model.IRRRevision{}).Error
		_ = tx.Where("customer_id = ?", id).Delete(&model.IRRSnapshot{}).Error
		_ = tx.Where("customer_id = ?", id).Delete(&model.IRRPolicy{}).Error
		return tx.Delete(&model.Customer{}, id).Error
	})
}

func normalizeIRRPolicy(pol *model.IRRPolicy) {
	pol.PolicyCode = strings.ToUpper(strings.TrimSpace(pol.PolicyCode))
	if pol.PolicyCode == "" {
		pol.PolicyCode = "DEFAULT"
	}
	pol.DisplayName = strings.TrimSpace(pol.DisplayName)
	if pol.ExtraPrefixesV4JSON == "" {
		pol.ExtraPrefixesV4JSON = "[]"
	}
	if pol.ExtraPrefixesV6JSON == "" {
		pol.ExtraPrefixesV6JSON = "[]"
	}
	bound := pol.BoundASNs
	if bound == nil {
		bound = pol.BoundASNList()
	}
	seen := make(map[uint32]bool)
	cleanBound := make([]uint32, 0, len(bound))
	for _, asn := range bound {
		if asn > 0 && !seen[asn] {
			seen[asn] = true
			cleanBound = append(cleanBound, asn)
		}
	}
	pol.BoundASNs = cleanBound
	bBytes, _ := json.Marshal(cleanBound)
	pol.BoundASNsJSON = model.LongText(bBytes)
	if pol.OriginASN == 0 && len(cleanBound) > 0 {
		pol.OriginASN = cleanBound[0]
	}
}

func (r *Repository) ListIRRPolicies(ctx context.Context, customerID uint64) ([]model.IRRPolicy, error) {
	q := r.db.WithContext(ctx).Model(&model.IRRPolicy{})
	if customerID > 0 {
		q = q.Where("customer_id = ?", customerID)
	}
	var policies []model.IRRPolicy
	if err := q.Order("customer_id ASC, is_default DESC, id ASC").Find(&policies).Error; err != nil {
		return nil, err
	}
	return r.enrichIRRPolicies(ctx, policies)
}

func (r *Repository) enrichIRRPolicies(ctx context.Context, policies []model.IRRPolicy) ([]model.IRRPolicy, error) {
	if len(policies) == 0 {
		return policies, nil
	}
	var customers []model.Customer
	_ = r.db.WithContext(ctx).Find(&customers)
	custMap := make(map[uint64]model.Customer, len(customers))
	for _, c := range customers {
		c.ASNs = c.ASNList()
		custMap[c.ID] = c
	}

	polIDs := make([]uint64, len(policies))
	for i := range policies {
		polIDs[i] = policies[i].ID
	}
	var snaps []model.IRRSnapshot
	_ = r.db.WithContext(ctx).
		Omit("canonical_prefixes_text").
		Where("policy_id IN ?", polIDs).
		Order("address_family ASC").
		Find(&snaps)
	snapByPol := make(map[uint64][]model.IRRSnapshot, len(policies))
	for _, s := range snaps {
		snapByPol[s.PolicyID] = append(snapByPol[s.PolicyID], s)
	}

	for i := range policies {
		policies[i].BoundASNs = policies[i].BoundASNList()
		policies[i].Snapshots = snapByPol[policies[i].ID]
		if policies[i].Snapshots == nil {
			policies[i].Snapshots = []model.IRRSnapshot{}
		}
		if c, ok := custMap[policies[i].CustomerID]; ok {
			policies[i].CustomerCode = c.CustomerCode
			policies[i].CustomerName = c.CustomerName
			policies[i].CustomerASNs = c.ASNs
		}
	}
	return policies, nil
}

func (r *Repository) GetIRRPolicy(ctx context.Context, id uint64) (*model.IRRPolicy, error) {
	var pol model.IRRPolicy
	if err := r.db.WithContext(ctx).First(&pol, id).Error; err != nil {
		return nil, err
	}
	enriched, err := r.enrichIRRPolicies(ctx, []model.IRRPolicy{pol})
	if err != nil {
		return nil, err
	}
	return &enriched[0], nil
}

func (r *Repository) GetDefaultIRRPolicyForCustomer(ctx context.Context, customerID uint64) (*model.IRRPolicy, error) {
	var pol model.IRRPolicy
	err := r.db.WithContext(ctx).Where("customer_id = ? AND is_default = ?", customerID, true).First(&pol).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = r.db.WithContext(ctx).Where("customer_id = ?", customerID).Order("id ASC").First(&pol).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cust, cErr := r.GetCustomer(ctx, customerID)
		if cErr != nil {
			return nil, cErr
		}
		pol = model.IRRPolicy{
			CustomerID:          cust.ID,
			PolicyCode:          "DEFAULT",
			DisplayName:         "Default Customer IRR Policy",
			BoundASNsJSON:       "[]",
			OriginASN:           cust.ASN,
			OriginASNV6:         cust.ASNV6,
			AsSetV4:             cust.AsSetV4,
			AsSetV6:             cust.AsSetV6,
			IRRServer:           cust.IRRServer,
			AggregateEnabled:    cust.AggregateEnabled,
			MaxMaskV4:           cust.MaxMaskV4,
			MaxMaskV6:           cust.MaxMaskV6,
			MaxPrefixesV4:       cust.MaxPrefixesV4,
			MaxPrefixesV6:       cust.MaxPrefixesV6,
			DropGuardPct:        cust.DropGuardPct,
			ExtraPrefixesV4JSON: cust.ExtraPrefixesV4JSON,
			ExtraPrefixesV6JSON: cust.ExtraPrefixesV6JSON,
			IsDefault:           true,
			Enabled:             cust.Enabled,
		}
		normalizeIRRPolicy(&pol)
		if createErr := r.db.WithContext(ctx).Create(&pol).Error; createErr != nil {
			return nil, createErr
		}
		return r.GetIRRPolicy(ctx, pol.ID)
	}
	if err != nil {
		return nil, err
	}
	return r.GetIRRPolicy(ctx, pol.ID)
}

// ResolveIRRPolicyForPeer selects an explicit policyID if > 0, or matches a policy bound to peerASN,
// falling back to the Customer's shared/default IRRPolicy.
func (r *Repository) ResolveIRRPolicyForPeer(ctx context.Context, customerID, policyID uint64, peerASN uint32) (*model.IRRPolicy, error) {
	if policyID > 0 {
		pol, err := r.GetIRRPolicy(ctx, policyID)
		if err != nil {
			return nil, err
		}
		if pol.CustomerID != customerID {
			return nil, fmt.Errorf("IRR policy %d does not belong to customer %d", policyID, customerID)
		}
		return pol, nil
	}
	policies, err := r.ListIRRPolicies(ctx, customerID)
	if err == nil && len(policies) > 0 {
		if peerASN > 0 {
			for i := range policies {
				for _, b := range policies[i].BoundASNList() {
					if b == peerASN {
						return &policies[i], nil
					}
				}
			}
		}
		for i := range policies {
			if len(policies[i].BoundASNList()) == 0 && policies[i].IsDefault {
				return &policies[i], nil
			}
		}
		for i := range policies {
			if len(policies[i].BoundASNList()) == 0 {
				return &policies[i], nil
			}
		}
		return &policies[0], nil
	}
	return r.GetDefaultIRRPolicyForCustomer(ctx, customerID)
}

func (r *Repository) CreateIRRPolicy(ctx context.Context, pol *model.IRRPolicy) error {
	normalizeIRRPolicy(pol)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existingCount int64
		_ = tx.Model(&model.IRRPolicy{}).Where("customer_id = ?", pol.CustomerID).Count(&existingCount).Error
		if existingCount == 0 {
			pol.IsDefault = true
		} else if pol.IsDefault {
			_ = tx.Model(&model.IRRPolicy{}).Where("customer_id = ?", pol.CustomerID).Update("is_default", false).Error
		}
		if err := tx.Create(pol).Error; err != nil {
			return err
		}
		if pol.IsDefault {
			return syncPolicyToCustomerSummaryTx(tx, pol)
		}
		return nil
	})
}

func (r *Repository) UpdateIRRPolicy(ctx context.Context, pol *model.IRRPolicy) error {
	normalizeIRRPolicy(pol)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if pol.IsDefault {
			_ = tx.Model(&model.IRRPolicy{}).
				Where("customer_id = ? AND id <> ?", pol.CustomerID, pol.ID).
				Update("is_default", false).Error
		}
		if err := tx.Save(pol).Error; err != nil {
			return err
		}
		if pol.IsDefault {
			return syncPolicyToCustomerSummaryTx(tx, pol)
		}
		return nil
	})
}

func syncPolicyToCustomerSummaryTx(tx *gorm.DB, pol *model.IRRPolicy) error {
	return tx.Model(&model.Customer{}).Where("id = ?", pol.CustomerID).Updates(map[string]any{
		"as_set_v4":              pol.AsSetV4,
		"as_set_v6":              pol.AsSetV6,
		"irr_server":             pol.IRRServer,
		"aggregate_enabled":      pol.AggregateEnabled,
		"max_mask_v4":            pol.MaxMaskV4,
		"max_mask_v6":            pol.MaxMaskV6,
		"max_prefixes_v4":        pol.MaxPrefixesV4,
		"max_prefixes_v6":        pol.MaxPrefixesV6,
		"drop_guard_pct":         pol.DropGuardPct,
		"extra_prefixes_v4_json": pol.ExtraPrefixesV4JSON,
		"extra_prefixes_v6_json": pol.ExtraPrefixesV6JSON,
	}).Error
}

func (r *Repository) DeleteIRRPolicy(ctx context.Context, id uint64) error {
	pol, err := r.GetIRRPolicy(ctx, id)
	if err != nil {
		return err
	}
	var peerRefs int64
	if err := r.db.WithContext(ctx).Model(&model.Peer{}).Where("irr_policy_id = ?", id).Count(&peerRefs).Error; err != nil {
		return err
	}
	if peerRefs > 0 {
		return fmt.Errorf("cannot delete IRR policy while %d BGP peer template(s) are bound to it", peerRefs)
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_ = tx.Where("policy_id = ?", id).Delete(&model.IRRRevision{}).Error
		_ = tx.Where("policy_id = ?", id).Delete(&model.IRRSnapshot{}).Error
		if err := tx.Delete(&model.IRRPolicy{}, id).Error; err != nil {
			return err
		}
		var nextDefault model.IRRPolicy
		if err := tx.Where("customer_id = ?", pol.CustomerID).Order("is_default DESC, id ASC").First(&nextDefault).Error; err == nil {
			if !nextDefault.IsDefault {
				nextDefault.IsDefault = true
				_ = tx.Save(&nextDefault).Error
			}
			_ = syncPolicyToCustomerSummaryTx(tx, &nextDefault)
		} else {
			_ = tx.Model(&model.Customer{}).Where("id = ?", pol.CustomerID).Updates(map[string]any{
				"as_set_v4": "",
				"as_set_v6": "",
			}).Error
		}
		return nil
	})
}

// --- Peers ---

type PeerFilter struct {
	RouterID        uint64
	CustomerID      uint64
	IRRPolicyID     uint64
	LogicalSystem   *string
	RoutingInstance *string
	SyncMode        string
	SyncStatus      string
}

func (r *Repository) ListPeers(ctx context.Context, f PeerFilter) ([]model.Peer, error) {
	q := r.db.WithContext(ctx).Model(&model.Peer{})
	if f.RouterID > 0 {
		q = q.Where("router_id = ?", f.RouterID)
	}
	if f.CustomerID > 0 {
		q = q.Where("customer_id = ?", f.CustomerID)
	}
	if f.IRRPolicyID > 0 {
		q = q.Where("irr_policy_id = ?", f.IRRPolicyID)
	}
	if f.LogicalSystem != nil {
		q = q.Where("logical_system = ?", *f.LogicalSystem)
	}
	if f.RoutingInstance != nil {
		q = q.Where("routing_instance = ?", *f.RoutingInstance)
	}
	if f.SyncMode != "" {
		q = q.Where("sync_mode = ?", f.SyncMode)
	}
	if f.SyncStatus != "" {
		q = q.Where("sync_status = ?", f.SyncStatus)
	}

	var peers []model.Peer
	if err := q.Order("id DESC").Find(&peers).Error; err != nil {
		return nil, err
	}
	return r.enrichPeers(ctx, peers)
}

func (r *Repository) enrichPeers(ctx context.Context, peers []model.Peer) ([]model.Peer, error) {
	if len(peers) == 0 {
		return peers, nil
	}
	var customers []model.Customer
	_ = r.db.WithContext(ctx).Find(&customers)
	custMap := make(map[uint64]model.Customer, len(customers))
	for _, c := range customers {
		c.ASNs = c.ASNList()
		custMap[c.ID] = c
	}

	var policies []model.IRRPolicy
	_ = r.db.WithContext(ctx).Find(&policies)
	polMap := make(map[uint64]model.IRRPolicy, len(policies))
	defPolByCust := make(map[uint64]model.IRRPolicy, len(customers))
	for _, p := range policies {
		polMap[p.ID] = p
		if p.IsDefault {
			defPolByCust[p.CustomerID] = p
		} else if _, exists := defPolByCust[p.CustomerID]; !exists {
			defPolByCust[p.CustomerID] = p
		}
	}

	var routers []model.Router
	_ = r.db.WithContext(ctx).Find(&routers)
	rtrMap := make(map[uint64]model.Router, len(routers))
	for _, rt := range routers {
		rtrMap[rt.ID] = rt
	}

	for i := range peers {
		peers[i].HasMD5Key = peers[i].MD5KeyEncrypted != ""
		if c, ok := custMap[peers[i].CustomerID]; ok {
			peers[i].CustomerCode = c.CustomerCode
			peers[i].CustomerName = c.CustomerName
			if peers[i].PeerASN > 0 {
				peers[i].CustomerASN = peers[i].PeerASN
			} else {
				peers[i].CustomerASN = c.EffectiveASN(peers[i].AddressFamily)
			}
		} else if peers[i].PeerASN > 0 {
			peers[i].CustomerASN = peers[i].PeerASN
		}

		var boundPol model.IRRPolicy
		var hasPol bool
		if peers[i].IRRPolicyID > 0 {
			boundPol, hasPol = polMap[peers[i].IRRPolicyID]
		}
		if !hasPol {
			boundPol, hasPol = defPolByCust[peers[i].CustomerID]
			if hasPol && peers[i].IRRPolicyID == 0 {
				peers[i].IRRPolicyID = boundPol.ID
			}
		}
		if hasPol {
			peers[i].IRRPolicyCode = boundPol.PolicyCode
			if peers[i].AddressFamily == 6 && strings.TrimSpace(boundPol.AsSetV6) != "" {
				peers[i].IRRQueryTarget = strings.TrimSpace(boundPol.AsSetV6)
			} else if strings.TrimSpace(boundPol.AsSetV4) != "" {
				peers[i].IRRQueryTarget = strings.TrimSpace(boundPol.AsSetV4)
			} else if peers[i].CustomerASN > 0 {
				peers[i].IRRQueryTarget = fmt.Sprintf("AS%d", peers[i].CustomerASN)
			}
		}

		if rt, ok := rtrMap[peers[i].RouterID]; ok {
			peers[i].RouterName = rt.Name
			peers[i].SiteCode = rt.SiteCode
		} else if peers[i].RouterID == 0 {
			peers[i].RouterName = "Template Only"
		}
	}
	return peers, nil
}

func (r *Repository) GetPeer(ctx context.Context, id uint64) (*model.Peer, error) {
	var p model.Peer
	if err := r.db.WithContext(ctx).First(&p, id).Error; err != nil {
		return nil, err
	}
	enriched, err := r.enrichPeers(ctx, []model.Peer{p})
	if err != nil {
		return nil, err
	}
	return &enriched[0], nil
}

func (r *Repository) CreatePeer(ctx context.Context, item *model.Peer) error {
	item.LogicalSystem = strings.TrimSpace(item.LogicalSystem)
	item.RoutingInstance = strings.TrimSpace(item.RoutingInstance)
	if item.SelectedCommunitiesJSON == "" {
		item.SelectedCommunitiesJSON = "[]"
	}
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *Repository) UpdatePeer(ctx context.Context, item *model.Peer) error {
	item.LogicalSystem = strings.TrimSpace(item.LogicalSystem)
	item.RoutingInstance = strings.TrimSpace(item.RoutingInstance)
	if item.SelectedCommunitiesJSON == "" {
		item.SelectedCommunitiesJSON = "[]"
	}
	return r.db.WithContext(ctx).Save(item).Error
}

func (r *Repository) UpdatePeerSyncStatus(ctx context.Context, id uint64, status string) error {
	return r.db.WithContext(ctx).Model(&model.Peer{}).Where("id = ?", id).
		Updates(map[string]any{"sync_status": status, "updated_at": time.Now()}).Error
}

func (r *Repository) DeletePeer(ctx context.Context, id uint64) error {
	return r.db.WithContext(ctx).Delete(&model.Peer{}, id).Error
}

// --- IRR Snapshots & Revisions (Track 1 — Policy-Scoped + Customer Default Compatible) ---

func (r *Repository) resolveEffectivePolicyID(ctx context.Context, customerID, policyID uint64) uint64 {
	if policyID > 0 {
		return policyID
	}
	if customerID == 0 {
		return 0
	}
	if defPol, err := r.GetDefaultIRRPolicyForCustomer(ctx, customerID); err == nil && defPol != nil {
		return defPol.ID
	}
	return 0
}

func (r *Repository) GetPolicyIRRSnapshot(ctx context.Context, customerID, policyID uint64, af int) (*model.IRRSnapshot, error) {
	effPolID := r.resolveEffectivePolicyID(ctx, customerID, policyID)
	var snap model.IRRSnapshot
	var err error
	if effPolID > 0 {
		err = r.db.WithContext(ctx).Where("policy_id = ? AND address_family = ?", effPolID, af).First(&snap).Error
	} else {
		err = r.db.WithContext(ctx).Where("customer_id = ? AND policy_id = 0 AND address_family = ?", customerID, af).First(&snap).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

func (r *Repository) GetIRRSnapshot(ctx context.Context, customerID uint64, af int) (*model.IRRSnapshot, error) {
	return r.GetPolicyIRRSnapshot(ctx, customerID, 0, af)
}

func (r *Repository) ListPolicyIRRSnapshots(ctx context.Context, policyID uint64) ([]model.IRRSnapshot, error) {
	var snaps []model.IRRSnapshot
	err := r.db.WithContext(ctx).
		Omit("canonical_prefixes_text").
		Where("policy_id = ?", policyID).
		Order("address_family ASC").
		Find(&snaps).Error
	return snaps, err
}

func (r *Repository) ListCustomerIRRSnapshots(ctx context.Context, customerID uint64) ([]model.IRRSnapshot, error) {
	effPolID := r.resolveEffectivePolicyID(ctx, customerID, 0)
	if effPolID > 0 {
		return r.ListPolicyIRRSnapshots(ctx, effPolID)
	}
	var snaps []model.IRRSnapshot
	err := r.db.WithContext(ctx).
		Omit("canonical_prefixes_text").
		Where("customer_id = ?", customerID).
		Order("address_family ASC").
		Find(&snaps).Error
	return snaps, err
}

// SaveBlockedPolicyIRRSnapshot updates fetch_status & error_message WITHOUT overwriting the valid prefix list!
func (r *Repository) SaveBlockedPolicyIRRSnapshot(ctx context.Context, customerID, policyID uint64, af int, queryTarget, status, errMsg string) error {
	effPolID := r.resolveEffectivePolicyID(ctx, customerID, policyID)
	now := time.Now()
	var snap model.IRRSnapshot
	var err error
	if effPolID > 0 {
		err = r.db.WithContext(ctx).Where("policy_id = ? AND address_family = ?", effPolID, af).First(&snap).Error
	} else {
		err = r.db.WithContext(ctx).Where("customer_id = ? AND policy_id = 0 AND address_family = ?", customerID, af).First(&snap).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		snap = model.IRRSnapshot{
			CustomerID:    customerID,
			PolicyID:      effPolID,
			AddressFamily: af,
			QueryTarget:   queryTarget,
			FetchStatus:   status,
			ErrorMessage:  errMsg,
			LastFetchedAt: &now,
		}
		return r.db.WithContext(ctx).Create(&snap).Error
	}
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Model(&model.IRRSnapshot{}).Where("id = ?", snap.ID).Updates(map[string]any{
		"query_target":    queryTarget,
		"fetch_status":    status,
		"error_message":   errMsg,
		"last_fetched_at": &now,
		"updated_at":      now,
	}).Error
}

func (r *Repository) SaveBlockedIRRSnapshot(ctx context.Context, customerID uint64, af int, queryTarget, status, errMsg string) error {
	return r.SaveBlockedPolicyIRRSnapshot(ctx, customerID, 0, af, queryTarget, status, errMsg)
}

// SaveValidPolicyIRRSnapshot updates irr_snapshots and appends a new IRRRevision whenever ContentSHA256 changes,
// automatically pruning revisions beyond keepRevisions.
func (r *Repository) SaveValidPolicyIRRSnapshot(
	ctx context.Context,
	customerID uint64,
	policyID uint64,
	af int,
	queryTarget string,
	prefixCount int,
	canonicalText string,
	sha256Hex string,
	fetchStatus string,
	warnMsg string,
	keepRevisions int,
) (*model.IRRSnapshot, *model.IRRRevision, bool, error) {
	effPolID := r.resolveEffectivePolicyID(ctx, customerID, policyID)
	now := time.Now()
	var outSnap model.IRRSnapshot
	var newRev *model.IRRRevision
	changed := false

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.IRRSnapshot
		var err error
		if effPolID > 0 {
			err = tx.Where("policy_id = ? AND address_family = ?", effPolID, af).First(&existing).Error
		} else {
			err = tx.Where("customer_id = ? AND policy_id = 0 AND address_family = ?", customerID, af).First(&existing).Error
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			changed = true
			d := diff.ComputeUnified("prev/empty", "irr/v1", "", canonicalText)
			outSnap = model.IRRSnapshot{
				CustomerID:            customerID,
				PolicyID:              effPolID,
				AddressFamily:         af,
				QueryTarget:           queryTarget,
				PrefixCount:           prefixCount,
				CanonicalPrefixesText: model.LongText(canonicalText),
				ContentSHA256:         sha256Hex,
				LatestVersionNo:       1,
				FetchStatus:           fetchStatus,
				ErrorMessage:          warnMsg,
				LastFetchedAt:         &now,
			}
			if err := tx.Create(&outSnap).Error; err != nil {
				return err
			}
			rev := model.IRRRevision{
				CustomerID:            customerID,
				PolicyID:              effPolID,
				AddressFamily:         af,
				VersionNo:             1,
				QueryTarget:           queryTarget,
				PrefixCount:           prefixCount,
				AddedCount:            d.AddedCount,
				RemovedCount:          d.RemovedCount,
				CanonicalPrefixesText: model.LongText(canonicalText),
				DiffFromPrev:          model.LongText(d.Unified),
				ContentSHA256:         sha256Hex,
				CreatedAt:             now,
			}
			if err := tx.Create(&rev).Error; err != nil {
				return err
			}
			newRev = &rev
			return nil
		}
		if err != nil {
			return err
		}

		if existing.ContentSHA256 == sha256Hex && existing.LatestVersionNo > 0 {
			existing.QueryTarget = queryTarget
			existing.FetchStatus = fetchStatus
			existing.ErrorMessage = warnMsg
			existing.LastFetchedAt = &now
			existing.UpdatedAt = now
			if err := tx.Model(&model.IRRSnapshot{}).Where("id = ?", existing.ID).Updates(map[string]any{
				"query_target":    queryTarget,
				"fetch_status":    fetchStatus,
				"error_message":   warnMsg,
				"last_fetched_at": &now,
				"updated_at":      now,
			}).Error; err != nil {
				return err
			}
			outSnap = existing
			return nil
		}

		changed = true
		nextVer := existing.LatestVersionNo + 1
		d := diff.ComputeUnified(
			"irr/v"+strconv.Itoa(existing.LatestVersionNo),
			"irr/v"+strconv.Itoa(nextVer),
			string(existing.CanonicalPrefixesText),
			canonicalText,
		)

		existing.QueryTarget = queryTarget
		existing.PrefixCount = prefixCount
		existing.CanonicalPrefixesText = model.LongText(canonicalText)
		existing.ContentSHA256 = sha256Hex
		existing.LatestVersionNo = nextVer
		existing.FetchStatus = fetchStatus
		existing.ErrorMessage = warnMsg
		existing.LastFetchedAt = &now
		if err := tx.Save(&existing).Error; err != nil {
			return err
		}
		outSnap = existing

		rev := model.IRRRevision{
			CustomerID:            customerID,
			PolicyID:              effPolID,
			AddressFamily:         af,
			VersionNo:             nextVer,
			QueryTarget:           queryTarget,
			PrefixCount:           prefixCount,
			AddedCount:            d.AddedCount,
			RemovedCount:          d.RemovedCount,
			CanonicalPrefixesText: model.LongText(canonicalText),
			DiffFromPrev:          model.LongText(d.Unified),
			ContentSHA256:         sha256Hex,
			CreatedAt:             now,
		}
		if err := tx.Create(&rev).Error; err != nil {
			return err
		}
		newRev = &rev

		if keepRevisions > 0 {
			if err := pruneIRRRevisionsTx(tx, customerID, effPolID, af, keepRevisions); err != nil {
				return err
			}
		}
		return nil
	})
	return &outSnap, newRev, changed, err
}

func (r *Repository) SaveValidIRRSnapshot(
	ctx context.Context,
	customerID uint64,
	af int,
	queryTarget string,
	prefixCount int,
	canonicalText string,
	sha256Hex string,
	fetchStatus string,
	warnMsg string,
	keepRevisions int,
) (*model.IRRSnapshot, *model.IRRRevision, bool, error) {
	return r.SaveValidPolicyIRRSnapshot(ctx, customerID, 0, af, queryTarget, prefixCount, canonicalText, sha256Hex, fetchStatus, warnMsg, keepRevisions)
}

func pruneIRRRevisionsTx(tx *gorm.DB, customerID, policyID uint64, af int, keep int) error {
	var allIDs []uint64
	q := tx.Model(&model.IRRRevision{})
	if policyID > 0 {
		q = q.Where("policy_id = ? AND address_family = ?", policyID, af)
	} else {
		q = q.Where("customer_id = ? AND policy_id = 0 AND address_family = ?", customerID, af)
	}
	if err := q.Order("version_no DESC").Pluck("id", &allIDs).Error; err != nil {
		return err
	}
	if len(allIDs) <= keep {
		return nil
	}
	return tx.Where("id IN ?", allIDs[keep:]).Delete(&model.IRRRevision{}).Error
}

func (r *Repository) ListPolicyIRRRevisions(ctx context.Context, customerID, policyID uint64, af int) ([]model.IRRRevision, error) {
	effPolID := r.resolveEffectivePolicyID(ctx, customerID, policyID)
	q := r.db.WithContext(ctx).Omit("canonical_prefixes_text", "diff_from_prev")
	if effPolID > 0 {
		q = q.Where("policy_id = ?", effPolID)
	} else {
		q = q.Where("customer_id = ? AND policy_id = 0", customerID)
	}
	if af == 4 || af == 6 {
		q = q.Where("address_family = ?", af)
	}
	var list []model.IRRRevision
	err := q.Order("version_no DESC").Find(&list).Error
	return list, err
}

func (r *Repository) ListIRRRevisions(ctx context.Context, customerID uint64, af int) ([]model.IRRRevision, error) {
	return r.ListPolicyIRRRevisions(ctx, customerID, 0, af)
}

func (r *Repository) GetPolicyIRRRevisionByVersion(ctx context.Context, customerID, policyID uint64, af int, versionNo int) (*model.IRRRevision, error) {
	effPolID := r.resolveEffectivePolicyID(ctx, customerID, policyID)
	var rev model.IRRRevision
	q := r.db.WithContext(ctx)
	if effPolID > 0 {
		q = q.Where("policy_id = ? AND address_family = ? AND version_no = ?", effPolID, af, versionNo)
	} else {
		q = q.Where("customer_id = ? AND policy_id = 0 AND address_family = ? AND version_no = ?", customerID, af, versionNo)
	}
	if err := q.First(&rev).Error; err != nil {
		return nil, err
	}
	return &rev, nil
}

func (r *Repository) GetIRRRevisionByVersion(ctx context.Context, customerID uint64, af int, versionNo int) (*model.IRRRevision, error) {
	return r.GetPolicyIRRRevisionByVersion(ctx, customerID, 0, af, versionNo)
}

// --- Router Prefix-List States & Oxidized-Style Revisions (Track 2) ---

func (r *Repository) GetRouterPLState(ctx context.Context, routerID uint64, logicalSystem, plName string) (*model.RouterPLState, error) {
	logicalSystem = strings.TrimSpace(logicalSystem)
	var st model.RouterPLState
	err := r.db.WithContext(ctx).
		Where("router_id = ? AND logical_system = ? AND prefix_list_name = ?", routerID, logicalSystem, plName).
		First(&st).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// SaveRouterPLState updates router_pl_states and archives a new RouterPLRevision if ContentSHA256 changed.
func (r *Repository) SaveRouterPLState(
	ctx context.Context,
	routerID uint64,
	logicalSystem string,
	plName string,
	existsOnRouter bool,
	prefixCount int,
	canonicalText string,
	rawJunosStanza string,
	sha256Hex string,
	changeSource string,
	operator string,
	keepRevisions int,
) (*model.RouterPLState, *model.RouterPLRevision, bool, error) {
	logicalSystem = strings.TrimSpace(logicalSystem)
	now := time.Now()
	var outState model.RouterPLState
	var newRev *model.RouterPLRevision
	changed := false

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.RouterPLState
		err := tx.Where("router_id = ? AND logical_system = ? AND prefix_list_name = ?", routerID, logicalSystem, plName).
			First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			outState = model.RouterPLState{
				RouterID:              routerID,
				LogicalSystem:         logicalSystem,
				PrefixListName:        plName,
				ExistsOnRouter:        existsOnRouter,
				PrefixCount:           prefixCount,
				CanonicalPrefixesText: model.LongText(canonicalText),
				RawJunosStanza:        model.LongText(rawJunosStanza),
				ContentSHA256:         sha256Hex,
				LatestVersionNo:       0,
				LastCollectedAt:       &now,
			}
			if existsOnRouter {
				changed = true
				outState.LatestVersionNo = 1
			}
			if err := tx.Create(&outState).Error; err != nil {
				return err
			}
			if existsOnRouter {
				d := diff.ComputeUnified("router/none", "router/v1", "", canonicalText)
				rev := model.RouterPLRevision{
					RouterID:              routerID,
					LogicalSystem:         logicalSystem,
					PrefixListName:        plName,
					VersionNo:             1,
					PrefixCount:           prefixCount,
					AddedCount:            d.AddedCount,
					RemovedCount:          d.RemovedCount,
					RawJunosStanza:        model.LongText(rawJunosStanza),
					CanonicalPrefixesText: model.LongText(canonicalText),
					ContentSHA256:         sha256Hex,
					DiffFromPrev:          model.LongText(d.Unified),
					ChangeSource:          changeSource,
					Operator:              operator,
					CreatedAt:             now,
				}
				if err := tx.Create(&rev).Error; err != nil {
					return err
				}
				newRev = &rev
			}
			return nil
		}
		if err != nil {
			return err
		}

		if existing.ExistsOnRouter == existsOnRouter && existing.ContentSHA256 == sha256Hex {
			existing.LastCollectedAt = &now
			if err := tx.Save(&existing).Error; err != nil {
				return err
			}
			outState = existing
			return nil
		}

		changed = true
		nextVer := existing.LatestVersionNo + 1
		d := diff.ComputeUnified(
			"router/v"+strconv.Itoa(existing.LatestVersionNo),
			"router/v"+strconv.Itoa(nextVer),
			string(existing.CanonicalPrefixesText),
			canonicalText,
		)

		existing.ExistsOnRouter = existsOnRouter
		existing.PrefixCount = prefixCount
		existing.CanonicalPrefixesText = model.LongText(canonicalText)
		existing.RawJunosStanza = model.LongText(rawJunosStanza)
		existing.ContentSHA256 = sha256Hex
		existing.LatestVersionNo = nextVer
		existing.LastCollectedAt = &now
		if err := tx.Save(&existing).Error; err != nil {
			return err
		}
		outState = existing

		rev := model.RouterPLRevision{
			RouterID:              routerID,
			LogicalSystem:         logicalSystem,
			PrefixListName:        plName,
			VersionNo:             nextVer,
			PrefixCount:           prefixCount,
			AddedCount:            d.AddedCount,
			RemovedCount:          d.RemovedCount,
			RawJunosStanza:        model.LongText(rawJunosStanza),
			CanonicalPrefixesText: model.LongText(canonicalText),
			ContentSHA256:         sha256Hex,
			DiffFromPrev:          model.LongText(d.Unified),
			ChangeSource:          changeSource,
			Operator:              operator,
			CreatedAt:             now,
		}
		if err := tx.Create(&rev).Error; err != nil {
			return err
		}
		newRev = &rev

		if keepRevisions > 0 {
			if err := pruneRouterPLRevisionsTx(tx, routerID, logicalSystem, plName, keepRevisions); err != nil {
				return err
			}
		}
		return nil
	})
	return &outState, newRev, changed, err
}

func pruneRouterPLRevisionsTx(tx *gorm.DB, routerID uint64, logicalSystem, plName string, keep int) error {
	var allIDs []uint64
	if err := tx.Model(&model.RouterPLRevision{}).
		Where("router_id = ? AND logical_system = ? AND prefix_list_name = ?", routerID, logicalSystem, plName).
		Order("version_no DESC").
		Pluck("id", &allIDs).Error; err != nil {
		return err
	}
	if len(allIDs) <= keep {
		return nil
	}
	return tx.Where("id IN ?", allIDs[keep:]).Delete(&model.RouterPLRevision{}).Error
}

func (r *Repository) ListRouterPLRevisions(ctx context.Context, routerID uint64, logicalSystem, plName string) ([]model.RouterPLRevision, error) {
	logicalSystem = strings.TrimSpace(logicalSystem)
	var list []model.RouterPLRevision
	err := r.db.WithContext(ctx).
		Omit("canonical_prefixes_text", "raw_junos_stanza", "diff_from_prev").
		Where("router_id = ? AND logical_system = ? AND prefix_list_name = ?", routerID, logicalSystem, plName).
		Order("version_no DESC").
		Find(&list).Error
	return list, err
}

func (r *Repository) GetRouterPLRevisionByVersion(ctx context.Context, routerID uint64, logicalSystem, plName string, versionNo int) (*model.RouterPLRevision, error) {
	logicalSystem = strings.TrimSpace(logicalSystem)
	var rev model.RouterPLRevision
	err := r.db.WithContext(ctx).
		Where("router_id = ? AND logical_system = ? AND prefix_list_name = ? AND version_no = ?", routerID, logicalSystem, plName, versionNo).
		First(&rev).Error
	if err != nil {
		return nil, err
	}
	return &rev, nil
}

// --- Sync Tasks, Users & Audit Logs ---

func (r *Repository) UpsertPendingSyncTask(ctx context.Context, task *model.SyncTask) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing model.SyncTask
		err := tx.Where("peer_id = ? AND status = ?", task.PeerID, model.TaskStatusPendingApproval).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Create(task).Error
		}
		if err != nil {
			return err
		}
		if existing.TargetSHA256 == task.TargetSHA256 {
			existing.ExpectedDiffText = task.ExpectedDiffText
			existing.AddedCount = task.AddedCount
			existing.RemovedCount = task.RemovedCount
			return tx.Save(&existing).Error
		}
		// Supersede older pending ticket and insert fresh ticket.
		if err := tx.Model(&model.SyncTask{}).Where("id = ?", existing.ID).
			Updates(map[string]any{"status": model.TaskStatusSuperseded, "updated_at": time.Now()}).Error; err != nil {
			return err
		}
		return tx.Create(task).Error
	})
}

func (r *Repository) CreateSyncTask(ctx context.Context, task *model.SyncTask) error {
	return r.db.WithContext(ctx).Create(task).Error
}

func (r *Repository) UpdateSyncTask(ctx context.Context, task *model.SyncTask) error {
	return r.db.WithContext(ctx).Save(task).Error
}

func (r *Repository) GetSyncTask(ctx context.Context, id uint64) (*model.SyncTask, error) {
	var t model.SyncTask
	if err := r.db.WithContext(ctx).First(&t, id).Error; err != nil {
		return nil, err
	}
	enriched, err := r.enrichTasks(ctx, []model.SyncTask{t})
	if err != nil {
		return nil, err
	}
	return &enriched[0], nil
}

func (r *Repository) ListSyncTasks(ctx context.Context, status string, limit int) ([]model.SyncTask, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	q := r.db.WithContext(ctx).Model(&model.SyncTask{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var list []model.SyncTask
	if err := q.Order("id DESC").Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	for i := range list {
		list[i].ExpectedDiffText = ""
	}
	return r.enrichTasks(ctx, list)
}

func (r *Repository) enrichTasks(ctx context.Context, tasks []model.SyncTask) ([]model.SyncTask, error) {
	if len(tasks) == 0 {
		return tasks, nil
	}
	var customers []model.Customer
	_ = r.db.WithContext(ctx).Find(&customers)
	custMap := make(map[uint64]string, len(customers))
	for _, c := range customers {
		custMap[c.ID] = c.CustomerCode
	}
	var routers []model.Router
	_ = r.db.WithContext(ctx).Find(&routers)
	rtrMap := make(map[uint64]string, len(routers))
	for _, rt := range routers {
		rtrMap[rt.ID] = rt.Name
	}
	for i := range tasks {
		tasks[i].CustomerCode = custMap[tasks[i].CustomerID]
		tasks[i].RouterName = rtrMap[tasks[i].RouterID]
	}
	return tasks, nil
}

func (r *Repository) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *Repository) GetUserByID(ctx context.Context, id uint64) (*model.User, error) {
	var u model.User
	if err := r.db.WithContext(ctx).First(&u, id).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *Repository) ListUsers(ctx context.Context) ([]model.User, error) {
	var list []model.User
	err := r.db.WithContext(ctx).Order("id ASC").Find(&list).Error
	return list, err
}

func (r *Repository) CreateUser(ctx context.Context, u *model.User) error {
	return r.db.WithContext(ctx).Create(u).Error
}

func (r *Repository) UpdateUser(ctx context.Context, u *model.User) error {
	return r.db.WithContext(ctx).Save(u).Error
}

func (r *Repository) CountEnabledAdmins(ctx context.Context, excludeUserID uint64) (int64, error) {
	var cnt int64
	q := r.db.WithContext(ctx).Model(&model.User{}).Where("role = ? AND enabled = ?", model.RoleAdmin, true)
	if excludeUserID > 0 {
		q = q.Where("id <> ?", excludeUserID)
	}
	err := q.Count(&cnt).Error
	return cnt, err
}

func (r *Repository) DeleteUser(ctx context.Context, id uint64, operatorUserID uint64) error {
	if id == operatorUserID {
		return errors.New("cannot delete your own currently signed-in account")
	}
	u, err := r.GetUserByID(ctx, id)
	if err != nil {
		return err
	}
	if u.Role == model.RoleAdmin && u.Enabled {
		remainingAdmins, cErr := r.CountEnabledAdmins(ctx, id)
		if cErr != nil {
			return cErr
		}
		if remainingAdmins == 0 {
			return errors.New("cannot delete the last enabled administrator account")
		}
	}
	return r.db.WithContext(ctx).Delete(&model.User{}, id).Error
}

func (r *Repository) CreateAuditLog(ctx context.Context, entry *model.AuditLog) error {
	return r.db.WithContext(ctx).Create(entry).Error
}

func (r *Repository) ListAuditLogs(ctx context.Context, keyword string, limit int) ([]model.AuditLog, error) {
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	q := r.db.WithContext(ctx).Model(&model.AuditLog{})
	kw := strings.TrimSpace(keyword)
	if kw != "" {
		like := "%" + kw + "%"
		q = q.Where(
			"username LIKE ? OR role LIKE ? OR action LIKE ? OR client_ip LIKE ? OR detail LIKE ?",
			like, like, like, like, like,
		)
	}
	var list []model.AuditLog
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

// --- Scheduled & Manual Pipeline Execution History ---

func (r *Repository) CreatePipelineRun(ctx context.Context, run *model.PipelineRun) error {
	return r.db.WithContext(ctx).Create(run).Error
}

func (r *Repository) FinishPipelineRun(ctx context.Context, run *model.PipelineRun, keepMax int) error {
	if err := r.db.WithContext(ctx).Save(run).Error; err != nil {
		return err
	}
	if keepMax > 0 {
		var allIDs []uint64
		if err := r.db.WithContext(ctx).Model(&model.PipelineRun{}).
			Order("id DESC").
			Pluck("id", &allIDs).Error; err == nil && len(allIDs) > keepMax {
			_ = r.db.WithContext(ctx).Where("id IN ?", allIDs[keepMax:]).Delete(&model.PipelineRun{}).Error
		}
	}
	return nil
}

func (r *Repository) ListPipelineRuns(ctx context.Context, keyword string, limit int) ([]model.PipelineRun, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	q := r.db.WithContext(ctx).Model(&model.PipelineRun{})
	kw := strings.TrimSpace(keyword)
	if kw != "" {
		like := "%" + kw + "%"
		q = q.Where("trace_id LIKE ? OR trigger_type LIKE ? OR status LIKE ? OR summary LIKE ?", like, like, like, like)
	}
	var list []model.PipelineRun
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}
