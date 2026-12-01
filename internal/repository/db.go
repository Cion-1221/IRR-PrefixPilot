// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

package repository

import (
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

// AutoMigrateAll migrates all core entities across PostgreSQL, MySQL, MariaDB, and SQLite.
func AutoMigrateAll(db *gorm.DB) error {
	return db.AutoMigrate(
		&model.SystemSetting{},
		&model.Router{},
		&model.LogicalSystem{},
		&model.RoutingInstance{},
		&model.BGPCommunity{},
		&model.ProductProfile{},
		&model.Customer{},
		&model.Peer{},
		&model.IRRSnapshot{},
		&model.IRRRevision{},
		&model.RouterPLState{},
		&model.RouterPLRevision{},
		&model.SyncTask{},
		&model.PipelineRun{},
		&model.User{},
		&model.AuditLog{},
	)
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
