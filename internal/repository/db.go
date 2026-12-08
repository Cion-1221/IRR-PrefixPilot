// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package repository

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"irr-prefixpilot/internal/config"
	"irr-prefixpilot/internal/model"
	"irr-prefixpilot/pkg/crypto"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// OpenDatabase connects to PostgreSQL, MySQL/MariaDB, or SQLite, migrates all tables, and seeds initial defaults.
func OpenDatabase(cfg config.DatabaseConfig) (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch strings.ToLower(strings.TrimSpace(cfg.Driver)) {
	case "postgres", "postgresql":
		dialector = postgres.Open(cfg.DSN)
	case "mysql", "mariadb":
		dialector = mysql.Open(cfg.DSN)
	case "sqlite":
		dialector = sqlite.Open(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver: %s", cfg.Driver)
	}

	db, err := gorm.Open(dialector, &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("open database (%s): %w", cfg.Driver, err)
	}

	if strings.ToLower(cfg.Driver) != "sqlite" {
		sqlDB, err := db.DB()
		if err != nil {
			return nil, fmt.Errorf("get sql.DB: %w", err)
		}
		if cfg.MaxOpenConns > 0 {
			sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
		}
		if cfg.MaxIdleConns > 0 {
			sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
		}
		sqlDB.SetConnMaxLifetime(55 * time.Minute)
		sqlDB.SetConnMaxIdleTime(10 * time.Minute)
	}

	if err := AutoMigrateAll(db); err != nil {
		return nil, err
	}
	if err := SeedDefaults(db); err != nil {
		return nil, err
	}
	return db, nil
}

// AutoMigrateAll migrates all core entities across PostgreSQL, MySQL, MariaDB, and SQLite,
// and seamlessly upgrades legacy single-ASN customers/snapshots into the multi-ASN + IRRPolicy pool model.
func AutoMigrateAll(db *gorm.DB) error {
	// Drop legacy v1.0-v1.3 (customer_id, address_family) unique index so one Customer can own multiple IRRPolicies.
	if db.Migrator().HasTable(&model.IRRSnapshot{}) && db.Migrator().HasIndex(&model.IRRSnapshot{}, "uk_irr_snap_cust_af") {
		_ = db.Migrator().DropIndex(&model.IRRSnapshot{}, "uk_irr_snap_cust_af")
	}

	if err := db.AutoMigrate(
		&model.SystemSetting{},
		&model.Router{},
		&model.LogicalSystem{},
		&model.RoutingInstance{},
		&model.BGPCommunity{},
		&model.ProductProfile{},
		&model.Customer{},
		&model.IRRPolicy{},
		&model.Peer{},
		&model.IRRSnapshot{},
		&model.IRRRevision{},
		&model.RouterPLState{},
		&model.RouterPLRevision{},
		&model.SyncTask{},
		&model.PipelineRun{},
		&model.User{},
		&model.AuditLog{},
	); err != nil {
		return err
	}

	return MigrateMultiASNAndPolicies(db)
}

// MigrateMultiASNAndPolicies idempotently backfills Customer.ASNsJSON, creates a default IRRPolicy
// for any upgraded Customer without policies, and links legacy IRRSnapshot/IRRRevision/Peer rows.
func MigrateMultiASNAndPolicies(db *gorm.DB) error {
	var customers []model.Customer
	if err := db.Find(&customers).Error; err != nil {
		return err
	}

	for _, cust := range customers {
		if strings.TrimSpace(string(cust.ASNsJSON)) == "" || strings.TrimSpace(string(cust.ASNsJSON)) == "[]" {
			asnBytes, _ := json.Marshal([]model.CustomerASNItem{{ASN: cust.ASN, ASNV6: cust.ASNV6}})
			_ = db.Model(&model.Customer{}).Where("id = ?", cust.ID).Update("asns_json", model.LongText(asnBytes)).Error
		}

		var policies []model.IRRPolicy
		if err := db.Where("customer_id = ?", cust.ID).Order("id ASC").Find(&policies).Error; err != nil {
			return err
		}

		var defPol model.IRRPolicy
		if len(policies) == 0 {
			extraV4 := cust.ExtraPrefixesV4JSON
			if strings.TrimSpace(string(extraV4)) == "" {
				extraV4 = "[]"
			}
			extraV6 := cust.ExtraPrefixesV6JSON
			if strings.TrimSpace(string(extraV6)) == "" {
				extraV6 = "[]"
			}
			maxV4 := cust.MaxPrefixesV4
			if maxV4 < 0 {
				maxV4 = 100000
			}
			maxV6 := cust.MaxPrefixesV6
			if maxV6 < 0 {
				maxV6 = 100000
			}
			dropPct := cust.DropGuardPct
			if dropPct <= 0 {
				dropPct = 80
			}
			defPol = model.IRRPolicy{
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
				MaxPrefixesV4:       maxV4,
				MaxPrefixesV6:       maxV6,
				DropGuardPct:        dropPct,
				ExtraPrefixesV4JSON: extraV4,
				ExtraPrefixesV6JSON: extraV6,
				SharedPrefixList:    false,
				IsDefault:           true,
				Enabled:             cust.Enabled,
			}
			if err := db.Create(&defPol).Error; err != nil {
				return err
			}
		} else {
			defPol = policies[0]
			for _, p := range policies {
				if p.IsDefault {
					defPol = p
					break
				}
			}
		}

		// Link any legacy snapshots & revisions (policy_id = 0) to defPol.ID
		_ = db.Model(&model.IRRSnapshot{}).
			Where("customer_id = ? AND policy_id = 0", cust.ID).
			Update("policy_id", defPol.ID).Error
		_ = db.Model(&model.IRRRevision{}).
			Where("customer_id = ? AND policy_id = 0", cust.ID).
			Update("policy_id", defPol.ID).Error

		// Backfill legacy Peers missing peer_asn or irr_policy_id
		var custPeers []model.Peer
		if err := db.Where("customer_id = ? AND (peer_asn = 0 OR irr_policy_id = 0)", cust.ID).Find(&custPeers).Error; err == nil {
			for _, peer := range custPeers {
				updates := map[string]any{}
				if peer.PeerASN == 0 {
					updates["peer_asn"] = cust.EffectiveASN(peer.AddressFamily)
				}
				if peer.IRRPolicyID == 0 {
					updates["irr_policy_id"] = defPol.ID
				}
				if len(updates) > 0 {
					_ = db.Model(&model.Peer{}).Where("id = ?", peer.ID).Updates(updates).Error
				}
			}
		}
	}

	return nil
}

// DefaultSettingsMap returns all canonical dynamic settings keys with default values and English descriptions.
func DefaultSettingsMap() []model.SystemSetting {
	now := time.Now()
	return []model.SystemSetting{
		{SettingKey: "sync_cron_expr", SettingValue: "0 */2 * * *", Description: "Cron schedule expression for periodic IRR and router sync pipeline", UpdatedAt: now},
		{SettingKey: "sync_timezone", SettingValue: "Asia/Hong_Kong", Description: "IANA timezone for scheduled Cron execution", UpdatedAt: now},
		{SettingKey: "global_auto_apply_enabled", SettingValue: "true", Description: "Master kill-switch for automatic NETCONF deployments during maintenance windows", UpdatedAt: now},
		{SettingKey: "irr_server_host", SettingValue: "", Description: "Custom IRRd server address passed to bgpq4 -h (host or host:port); blank uses bgpq4 default rr.ntt.net:43", UpdatedAt: now},
		{SettingKey: "irr_max_mask_v4", SettingValue: "24", Description: "Default maximum IPv4 prefix mask length passed to bgpq4 -4 -m (1-32)", UpdatedAt: now},
		{SettingKey: "irr_max_mask_v6", SettingValue: "48", Description: "Default maximum IPv6 prefix mask length passed to bgpq4 -6 -m (1-128)", UpdatedAt: now},
		{SettingKey: "irr_worker_concurrency", SettingValue: "6", Description: "Maximum concurrent bgpq4 workers per public IRRd server (e.g. rr.ntt.net, whois.radb.net)", UpdatedAt: now},
		{SettingKey: "irr_private_worker_concurrency", SettingValue: "24", Description: "Maximum concurrent bgpq4 workers per self-hosted or private IRRd server", UpdatedAt: now},
		{SettingKey: "irr_cmd_timeout_sec", SettingValue: "60", Description: "Timeout in seconds for a single bgpq4 command execution", UpdatedAt: now},
		{SettingKey: "irr_keep_revisions", SettingValue: "30", Description: "Number of historical bgpq4 revisions retained per customer and address family", UpdatedAt: now},
		{SettingKey: "router_keep_revisions", SettingValue: "30", Description: "Number of historical router prefix-list revisions retained per peer", UpdatedAt: now},
		{SettingKey: "router_max_lines_per_commit", SettingValue: "20000", Description: "Maximum changed prefix lines per single NETCONF commit batch on a router", UpdatedAt: now},
		{SettingKey: "router_default_source_ip", SettingValue: "", Description: "Default local outbound source IP (e.g. Loopback IP) bound when connecting to routers via SSH NETCONF", UpdatedAt: now},
		{SettingKey: "log_retention_days", SettingValue: "30", Description: "Retention days for rotated .log.YYYY-MM-DD(.gz) archive files", UpdatedAt: now},
		{SettingKey: "log_compress_enabled", SettingValue: "true", Description: "Automatically Gzip compress rotated daily log files into .log.YYYY-MM-DD.gz", UpdatedAt: now},
		{SettingKey: "webhook_notify_url", SettingValue: "", Description: "Webhook URL for pending manual approval tickets and sync anomaly alerts", UpdatedAt: now},
	}
}

// SeedDefaults populates missing system settings, default admin user, and baseline BGP Community / Product Profile dictionaries.
func SeedDefaults(db *gorm.DB) error {
	// Clean up deprecated irr_default_sources setting if upgrading from an earlier release.
	_ = db.Where("setting_key = ?", "irr_default_sources").Delete(&model.SystemSetting{}).Error

	for _, s := range DefaultSettingsMap() {
		var count int64
		if err := db.Model(&model.SystemSetting{}).Where("setting_key = ?", s.SettingKey).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			if err := db.Create(&s).Error; err != nil {
				return err
			}
		}
	}

	// Seed default admin account if no users exist yet (admin / Admin@2026).
	var userCount int64
	if err := db.Model(&model.User{}).Count(&userCount).Error; err != nil {
		return err
	}
	if userCount == 0 {
		hash, err := crypto.HashPassword("Admin@2026")
		if err != nil {
			return err
		}
		admin := model.User{
			Username:     "admin",
			PasswordHash: hash,
			Role:         model.RoleAdmin,
			Enabled:      true,
		}
		if err := db.Create(&admin).Error; err != nil {
			return err
		}
	}

	// Seed universal RFC 7999 RTBH community if bgp_communities table is empty.
	// Note: Logical-systems, routing-instances, upstream IPT communities, and product profiles
	// are left clean so every operator can freely define or scan-import their own environment names via the Web UI.
	var commCount int64
	if err := db.Model(&model.BGPCommunity{}).Count(&commCount).Error; err != nil {
		return err
	}
	if commCount == 0 {
		defaults := []model.BGPCommunity{
			{
				PolicyName:      "COMM-RTBH-ALL",
				CommunityValue:  "65535:666",
				Category:        model.CommunityCatRTBH,
				ApplicableScope: "",
				Description:     "Standard RFC 7999 Remote Triggered Black Hole (RTBH) discard community",
				SortOrder:       10,
				Enabled:         true,
			},
			{
				PolicyName:      "COMM-PREF-CUSTOMER",
				CommunityValue:  "",
				Category:        model.CommunityCatCustomerTag,
				ApplicableScope: "",
				Description:     "Generic downstream customer route classification tag",
				SortOrder:       20,
				Enabled:         true,
			},
		}
		if err := db.Create(&defaults).Error; err != nil {
			return err
		}
	}

	return nil
}
