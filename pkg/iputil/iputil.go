// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package iputil

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// NormalizeAndSortPrefixes parses raw CIDR strings, filters/validates by addressFamily (4 or 6),
// masks host bits into canonical network prefixes, deduplicates, and sorts deterministically
// by numeric IP address ascending followed by prefix length ascending.
func NormalizeAndSortPrefixes(raw []string, addressFamily int) ([]netip.Prefix, error) {
	if addressFamily != 4 && addressFamily != 6 {
		return nil, fmt.Errorf("unsupported address family %d: must be 4 or 6", addressFamily)
	}

	seen := make(map[netip.Prefix]struct{}, len(raw))
	out := make([]netip.Prefix, 0, len(raw))

	for _, item := range raw {
		s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(item), ";"))
		if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "/*") {
			continue
		}
		pfx, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR prefix %q: %w", s, err)
		}
		pfx = pfx.Masked()
		if addressFamily == 4 && !pfx.Addr().Is4() {
			return nil, fmt.Errorf("prefix %q is not IPv4", s)
		}
		if addressFamily == 6 && !pfx.Addr().Is6() {
			return nil, fmt.Errorf("prefix %q is not IPv6", s)
		}
		if _, exists := seen[pfx]; !exists {
			seen[pfx] = struct{}{}
			out = append(out, pfx)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		cmp := out[i].Addr().Compare(out[j].Addr())
		if cmp != 0 {
			return cmp < 0
		}
		return out[i].Bits() < out[j].Bits()
	})
	return out, nil
}

// FormatCanonical converts sorted prefixes into newline-joined canonical CIDR text and its SHA-256 hex digest.
func FormatCanonical(prefixes []netip.Prefix) (canonicalText string, sha256Hex string) {
	if len(prefixes) == 0 {
		sum := sha256.Sum256(nil)
		return "", hex.EncodeToString(sum[:])
	}
	var sb strings.Builder
	sb.Grow(len(prefixes) * 20)
	for i, p := range prefixes {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(p.String())
	}
	text := sb.String()
	sum := sha256.Sum256([]byte(text))
	return text, hex.EncodeToString(sum[:])
}

// ComputeSHA256 returns the lowercase SHA-256 hex digest of canonical text.
func ComputeSHA256(canonicalText string) string {
	trimmed := strings.TrimSpace(canonicalText)
	if trimmed == "" {
		sum := sha256.Sum256(nil)
		return hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}

// SplitCanonicalLines returns clean non-empty CIDR strings from canonical text.
func SplitCanonicalLines(canonicalText string) []string {
	trimmed := strings.TrimSpace(canonicalText)
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// RenderJunosPrefixListStanza formats an Oxidized-style Junos hierarchical stanza for display/archival.
func RenderJunosPrefixListStanza(logicalSystem, prefixListName string, prefixes []string) string {
	var sb strings.Builder
	sb.Grow(len(prefixes)*28 + 128)

	if logicalSystem != "" {
		sb.WriteString("logical-systems {\n")
		sb.WriteString("    " + logicalSystem + " {\n")
		sb.WriteString("        policy-options {\n")
		sb.WriteString("            prefix-list " + prefixListName + " {\n")
		for _, p := range prefixes {
			sb.WriteString("                " + p + ";\n")
		}
		sb.WriteString("            }\n")
		sb.WriteString("        }\n")
		sb.WriteString("    }\n")
		sb.WriteString("}\n")
		return sb.String()
	}

	sb.WriteString("policy-options {\n")
	sb.WriteString("    prefix-list " + prefixListName + " {\n")
	for _, p := range prefixes {
		sb.WriteString("        " + p + ";\n")
	}
	sb.WriteString("    }\n")
	sb.WriteString("}\n")
	return sb.String()
}
