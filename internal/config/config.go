// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config represents the minimal bootstrap configuration loaded from config.yaml and IPP_* env vars.
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	Security SecurityConfig `yaml:"security"`
	Runtime  RuntimeConfig  `yaml:"runtime"`
}

// ServerConfig configures the HTTP API, reverse-proxy trust, and embedded Web listener.
type ServerConfig struct {
	Listen           string   `yaml:"listen"`
	ReadTimeoutSec   int      `yaml:"read_timeout_sec"`
	WriteTimeoutSec  int      `yaml:"write_timeout_sec"`
	TrustedProxies   []string `yaml:"trusted_proxies"`
	ServeEmbeddedWeb *bool    `yaml:"serve_embedded_web"`
}

// DatabaseConfig configures PostgreSQL, MySQL, MariaDB, or SQLite (for local dev/testing).
type DatabaseConfig struct {
	Driver       string `yaml:"driver"`
	DSN          string `yaml:"dsn"`
	MaxOpenConns int    `yaml:"max_open_conns"`
	MaxIdleConns int    `yaml:"max_idle_conns"`
}

// SecurityConfig configures AES-256-GCM master encryption and JWT signing.
type SecurityConfig struct {
	MasterKey      string `yaml:"master_key"`
	JWTSecret      string `yaml:"jwt_secret"`
	JWTExpireHours int    `yaml:"jwt_expire_hours"`
}

// RuntimeConfig configures external tools and local log directory paths.
type RuntimeConfig struct {
	Bgpq4Path  string `yaml:"bgpq4_path"`
	LogDir     string `yaml:"log_dir"`
	AlsoStdout bool   `yaml:"also_stdout"`
}

// Default returns safe baseline bootstrap defaults.
func Default() Config {
	serveEmbedded := true
	return Config{
		Server: ServerConfig{
			Listen:           "0.0.0.0:8080",
			ReadTimeoutSec:   30,
			WriteTimeoutSec:  180,
			TrustedProxies:   []string{"127.0.0.1", "::1"},
			ServeEmbeddedWeb: &serveEmbedded,
		},
		Database: DatabaseConfig{
			Driver:       "postgres",
			MaxOpenConns: 25,
			MaxIdleConns: 10,
		},
		Security: SecurityConfig{
			JWTExpireHours: 24,
		},
		Runtime: RuntimeConfig{
			Bgpq4Path:  "/usr/bin/bgpq4",
			LogDir:     "/var/log/irr-prefixpilot",
			AlsoStdout: true,
		},
	}
}

// Load reads config.yaml (if path is provided and exists), applies IPP_* environment overrides, and validates.
func Load(path string) (*Config, error) {
	cfg := Default()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("read config file %s: %w", path, err)
			}
		} else {
			if err := yaml.Unmarshal(data, &cfg); err != nil {
				return nil, fmt.Errorf("parse config yaml %s: %w", path, err)
			}
		}
	}

	applyEnvOverrides(&cfg)

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	if v := getEnv("IPP_SERVER_LISTEN"); v != "" {
		cfg.Server.Listen = v
	}
	if v, ok := getEnvInt("IPP_SERVER_READ_TIMEOUT_SEC"); ok {
		cfg.Server.ReadTimeoutSec = v
	}
	if v, ok := getEnvInt("IPP_SERVER_WRITE_TIMEOUT_SEC"); ok {
		cfg.Server.WriteTimeoutSec = v
	}
	if v := getEnv("IPP_SERVER_TRUSTED_PROXIES"); v != "" {
		parts := strings.Split(v, ",")
		proxies := make([]string, 0, len(parts))
		for _, p := range parts {
			if tp := strings.TrimSpace(p); tp != "" {
				proxies = append(proxies, tp)
			}
		}
		cfg.Server.TrustedProxies = proxies
	}
	if v := getEnv("IPP_SERVER_SERVE_EMBEDDED_WEB"); v != "" {
		b := strings.EqualFold(v, "true") || v == "1"
		cfg.Server.ServeEmbeddedWeb = &b
	}

	if v := getEnv("IPP_DATABASE_DRIVER"); v != "" {
		cfg.Database.Driver = strings.ToLower(v)
	}
	if v := getEnv("IPP_DATABASE_DSN"); v != "" {
		cfg.Database.DSN = v
	}
	if v, ok := getEnvInt("IPP_DATABASE_MAX_OPEN_CONNS"); ok {
		cfg.Database.MaxOpenConns = v
	}
	if v, ok := getEnvInt("IPP_DATABASE_MAX_IDLE_CONNS"); ok {
		cfg.Database.MaxIdleConns = v
	}

	if v := getEnv("IPP_SECURITY_MASTER_KEY", "IPP_MASTER_KEY"); v != "" {
		cfg.Security.MasterKey = v
	}
	if v := getEnv("IPP_SECURITY_JWT_SECRET", "IPP_JWT_SECRET"); v != "" {
		cfg.Security.JWTSecret = v
	}
	if v, ok := getEnvInt("IPP_SECURITY_JWT_EXPIRE_HOURS"); ok {
		cfg.Security.JWTExpireHours = v
	}

	if v := getEnv("IPP_RUNTIME_BGPQ4_PATH"); v != "" {
		cfg.Runtime.Bgpq4Path = v
	}
	if v := getEnv("IPP_RUNTIME_LOG_DIR"); v != "" {
		cfg.Runtime.LogDir = v
	}
	if v := getEnv("IPP_RUNTIME_ALSO_STDOUT"); v != "" {
		cfg.Runtime.AlsoStdout = v == "true" || v == "1"
	}
}

func getEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func getEnvInt(key string) (int, bool) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false
	}
	return n, true
}

// Validate checks required bootstrap configuration fields.
func (c *Config) Validate() error {
	driver := strings.ToLower(strings.TrimSpace(c.Database.Driver))
	switch driver {
	case "postgres", "postgresql", "mysql", "mariadb", "sqlite":
		c.Database.Driver = driver
	default:
		return fmt.Errorf("unsupported database.driver %q (expected postgres, mysql, mariadb, or sqlite)", c.Database.Driver)
	}
	if strings.TrimSpace(c.Database.DSN) == "" {
		return errors.New("database.dsn is required (set in config.yaml or IPP_DATABASE_DSN)")
	}
	if len(c.Security.MasterKey) < 16 {
		return errors.New("security.master_key must be at least 16 characters (32 bytes recommended)")
	}
	if len(c.Security.JWTSecret) < 16 {
		return errors.New("security.jwt_secret must be at least 16 characters")
	}
	return nil
}
