// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadWithEnvOverrides(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "config.yaml")
	yamlContent := `
server:
  listen: "127.0.0.1:8080"
database:
  driver: "postgres"
  dsn: "host=127.0.0.1 dbname=test"
security:
  master_key: "12345678901234567890123456789012"
  jwt_secret: "abcdef1234567890abcdef1234567890"
`
	if err := os.WriteFile(tmp, []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IPP_SERVER_LISTEN", "0.0.0.0:9090")
	cfg, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Server.Listen != "0.0.0.0:9090" {
		t.Fatalf("expected env override 0.0.0.0:9090, got %s", cfg.Server.Listen)
	}
}
