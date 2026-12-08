// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package crypto

import "testing"

func TestCipherAndJWT(t *testing.T) {
	c, err := NewCipher("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	secret := "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAAB3NzaC1yc2E...\n-----END OPENSSH PRIVATE KEY-----"
	enc, err := c.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	dec, err := c.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if dec != secret {
		t.Fatalf("decrypted mismatch")
	}

	hash, err := HashPassword("AdminPass!2026")
	if err != nil || !CheckPassword(hash, "AdminPass!2026") {
		t.Fatalf("bcrypt check failed")
	}

	tok, _, err := GenerateJWT("super-secret-jwt-signing-key-2026", 24, 1, "admin", "admin")
	if err != nil {
		t.Fatalf("GenerateJWT: %v", err)
	}
	claims, err := ParseJWT("super-secret-jwt-signing-key-2026", tok)
	if err != nil || claims.Username != "admin" || claims.Role != "admin" {
		t.Fatalf("ParseJWT failed: %v, %+v", err, claims)
	}
}
