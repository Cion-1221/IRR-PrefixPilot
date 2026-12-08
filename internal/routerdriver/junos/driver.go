// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package junos

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"time"

	"irr-prefixpilot/internal/routerdriver"
)

var allowedPrefixListStanzaRe = regexp.MustCompile(`^prefix-list\s+PL-[A-Za-z0-9_-]+\s*\{?$`)

// Driver implements routerdriver.Driver for Juniper Junos OS (Global, VR, and LSYS) via SSH NETCONF.
type Driver struct{}

// NewDriver constructs a Juniper Junos NETCONF driver.
func NewDriver() *Driver {
	return &Driver{}
}

func (d *Driver) Vendor() string {
	return "junos"
}

// TestConnection verifies SSH NETCONF connectivity and fetches basic device software info.
func (d *Driver) TestConnection(ctx context.Context, spec routerdriver.ConnectionSpec) (string, error) {
	sess, err := DialNetconf(ctx, spec.Router.Host, spec.Router.NetconfPort, spec.EffectiveSourceIP, spec.Router.Username,
		spec.Router.AuthType, spec.DecryptedCredential, 20*time.Second)
	if err != nil {
		return "", err
	}
	defer sess.Close()

	srcSuffix := ""
	if strings.TrimSpace(spec.EffectiveSourceIP) != "" {
		srcSuffix = " | Source IP: " + strings.TrimSpace(spec.EffectiveSourceIP)
	}

	reply, err := sess.ExecRPC(ctx, `<get-software-information/>`)
	if err != nil {
		return "NETCONF connected (software-information restricted by login class)" + srcSuffix, nil
	}
	hostName := strings.TrimSpace(extractXMLTagText(reply, "host-name"))
	modelName := strings.TrimSpace(extractXMLTagText(reply, "product-model"))
	junosVer := strings.TrimSpace(extractXMLTagText(reply, "junos-version"))
	return fmt.Sprintf("Connected via NETCONF | Host: %s | Model: %s | Junos: %s%s",
		nonEmptyStr(hostName, spec.Router.Name), nonEmptyStr(modelName, "Junos"), nonEmptyStr(junosVer, "OK"), srcSuffix), nil
}

// DiscoverMetadata scans existing logical-systems, routing-instances, and policy-options communities in read-only mode.
func (d *Driver) DiscoverMetadata(ctx context.Context, spec routerdriver.ConnectionSpec) (*routerdriver.DiscoveredMetadata, error) {
	sess, err := DialNetconf(ctx, spec.Router.Host, spec.Router.NetconfPort, spec.EffectiveSourceIP, spec.Router.Username,
		spec.Router.AuthType, spec.DecryptedCredential, 45*time.Second)
	if err != nil {
		return nil, err
	}
	defer sess.Close()

	rpc := `<get-configuration format="json"><configuration>` +
		`<logical-systems><name/><routing-instances><instance><name/><instance-type/></instance></routing-instances><policy-options><community/></policy-options></logical-systems>` +
		`<routing-instances><instance><name/><instance-type/></instance></routing-instances>` +
		`<policy-options><community/></policy-options>` +
		`</configuration></get-configuration>`

	reply, err := sess.ExecRPC(ctx, rpc)
	if err != nil {
		return nil, err
	}
	jsonPayload := extractJSONFromRPCReply(reply)
	return ParseDiscoveredMetadataJSON([]byte(jsonPayload))
}

// CollectPrefixLists uses a targeted NETCONF JSON subtree filter to fetch all global and logical-systems prefix-lists
// without pulling multi-megabyte full router configs or stressing RPD.
func (d *Driver) CollectPrefixLists(ctx context.Context, spec routerdriver.ConnectionSpec) ([]routerdriver.CollectedPrefixList, error) {
	sess, err := DialNetconf(ctx, spec.Router.Host, spec.Router.NetconfPort, spec.EffectiveSourceIP, spec.Router.Username,
		spec.Router.AuthType, spec.DecryptedCredential, 60*time.Second)
	if err != nil {
		return nil, err
	}
	defer sess.Close()

	rpc := `<get-configuration format="json"><configuration>` +
		`<policy-options><prefix-list/></policy-options>` +
		`<logical-systems><policy-options><prefix-list/></policy-options></logical-systems>` +
		`</configuration></get-configuration>`

	reply, err := sess.ExecRPC(ctx, rpc)
	if err != nil {
		return nil, err
	}
	jsonPayload := extractJSONFromRPCReply(reply)
	return ParseCollectedPrefixListsJSON([]byte(jsonPayload))
}

// PushPrefixListBatch atomically pushes deduplicated prefix-lists using exclusive lock, replace: stanzas,
// rollback diff scope assertion, commit check, and dual-RE commit synchronize, chunked by maxLinesPerCommit.
func (d *Driver) PushPrefixListBatch(
	ctx context.Context,
	spec routerdriver.ConnectionSpec,
	items []routerdriver.PrefixListUpdateItem,
	maxLinesPerCommit int,
	comment string,
) (*routerdriver.PushReceipt, error) {
	deduped := deduplicateUpdateItems(items)
	if len(deduped) == 0 {
		return &routerdriver.PushReceipt{}, nil
	}
	if maxLinesPerCommit <= 0 {
		maxLinesPerCommit = 20000
	}

	chunks := chunkUpdateItems(deduped, maxLinesPerCommit)
	commitTimeout := time.Duration(spec.Router.CommitTimeoutSec) * time.Second
	if commitTimeout < 60*time.Second {
		commitTimeout = 150 * time.Second
	}

	start := time.Now()
	receipt := &routerdriver.PushReceipt{}
	var diffCollector strings.Builder

	for idx, chunk := range chunks {
		chunkCtx, cancel := context.WithTimeout(ctx, commitTimeout)
		diffTxt, linesPushed, err := d.pushSingleChunk(chunkCtx, spec, chunk, fmt.Sprintf("%s (batch %d/%d)", comment, idx+1, len(chunks)))
		cancel()
		if err != nil {
			return receipt, err
		}
		receipt.BatchesCommitted++
		receipt.TotalLinesPushed += linesPushed
		if diffTxt != "" {
			diffCollector.WriteString(diffTxt)
			diffCollector.WriteByte('\n')
		}
	}

	receipt.DurationMs = time.Since(start).Milliseconds()
	receipt.DiffPreview = strings.TrimSpace(diffCollector.String())
	receipt.CommitLog = fmt.Sprintf("Committed %d batch(es), %d total prefix line(s) in %d ms",
		receipt.BatchesCommitted, receipt.TotalLinesPushed, receipt.DurationMs)
	return receipt, nil
}

func (d *Driver) pushSingleChunk(
	ctx context.Context,
	spec routerdriver.ConnectionSpec,
	chunk []routerdriver.PrefixListUpdateItem,
	commitComment string,
) (string, int, error) {
	sess, err := DialNetconf(ctx, spec.Router.Host, spec.Router.NetconfPort, spec.EffectiveSourceIP, spec.Router.Username,
		spec.Router.AuthType, spec.DecryptedCredential, 30*time.Second)
	if err != nil {
		return "", 0, err
	}
	defer sess.Close()

	// Step 1: Request exclusive lock on candidate configuration database.
	if _, lockErr := sess.ExecRPC(ctx, `<lock-configuration/>`); lockErr != nil {
		return "", 0, fmt.Errorf("%w: %v", routerdriver.ErrConfigurationLocked, lockErr)
	}
	unlocked := false
	defer func() {
		if !unlocked {
			bgCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_, _ = sess.ExecRPC(bgCtx, `<discard-changes/>`)
			_, _ = sess.ExecRPC(bgCtx, `<unlock-configuration/>`)
			cancel()
		}
	}()

	// Step 2: Render Junos configuration text containing ONLY `replace: prefix-list PL-...` blocks.
	cfgText, lineCount, renderErr := BuildJunosReplacePayload(chunk)
	if renderErr != nil {
		return "", 0, renderErr
	}

	loadRPC := fmt.Sprintf(`<load-configuration action="replace" format="text"><configuration-text>%s</configuration-text></load-configuration>`,
		escapeXMLText(cfgText))
	if _, err := sess.ExecRPC(ctx, loadRPC); err != nil {
		return "", 0, fmt.Errorf("load-configuration replace failed: %w", err)
	}

	// Step 3: Fetch candidate rollback diff and assert 100% of changes lie strictly inside prefix-list stanzas!
	diffReply, err := sess.ExecRPC(ctx, `<get-configuration compare="rollback" rollback="0" format="text"/>`)
	if err != nil {
		return "", 0, fmt.Errorf("fetch rollback compare diff failed: %w", err)
	}
	candidateDiff := html.UnescapeString(extractXMLTagText(diffReply, "configuration-output"))
	if err := AssertDiffStrictlyPrefixListOnly(candidateDiff); err != nil {
		return "", 0, fmt.Errorf("safety scope assertion aborted commit: %w", err)
	}

	// Step 4: Execute <commit-configuration><check/></commit-configuration>
	if _, err := sess.ExecRPC(ctx, `<commit-configuration><check/></commit-configuration>`); err != nil {
		return "", 0, fmt.Errorf("junos commit check failed: %w", err)
	}

	// Step 5: Commit (with <synchronize/> for dual-RE MX routers when CommitSync is enabled)
	var commitXML strings.Builder
	commitXML.WriteString("<commit-configuration>")
	if spec.Router.CommitSync {
		commitXML.WriteString("<synchronize/>")
	}
	if strings.TrimSpace(commitComment) != "" {
		commitXML.WriteString("<log>" + escapeXMLText(commitComment) + "</log>")
	}
	commitXML.WriteString("</commit-configuration>")

	if _, err := sess.ExecRPC(ctx, commitXML.String()); err != nil {
		return "", 0, fmt.Errorf("junos commit failed: %w", err)
	}

	_, _ = sess.ExecRPC(ctx, `<unlock-configuration/>`)
	unlocked = true
	return strings.TrimSpace(candidateDiff), lineCount, nil
}

// BuildJunosReplacePayload generates a Junos hierarchical text payload using `replace: prefix-list PL-...`.
func BuildJunosReplacePayload(items []routerdriver.PrefixListUpdateItem) (string, int, error) {
	byLS := make(map[string][]routerdriver.PrefixListUpdateItem)
	lsOrder := []string{}
	totalLines := 0

	for _, it := range items {
		plName := strings.TrimSpace(it.PrefixListName)
		if !strings.HasPrefix(plName, "PL-") {
			return "", 0, fmt.Errorf("refusing to push prefix-list %q: name must start with PL-", plName)
		}
		if len(it.Prefixes) == 0 {
			return "", 0, fmt.Errorf("refusing to push empty prefix-list %q", plName)
		}
		ls := strings.TrimSpace(it.LogicalSystem)
		if _, seen := byLS[ls]; !seen {
			lsOrder = append(lsOrder, ls)
		}
		byLS[ls] = append(byLS[ls], it)
		totalLines += len(it.Prefixes)
	}
	sort.Strings(lsOrder)

	var sb strings.Builder
	for _, ls := range lsOrder {
		group := byLS[ls]
		if ls == "" {
			sb.WriteString("policy-options {\n")
			for _, pl := range group {
				sb.WriteString("    replace:\n")
				sb.WriteString("    prefix-list " + strings.TrimSpace(pl.PrefixListName) + " {\n")
				for _, p := range pl.Prefixes {
					sb.WriteString("        " + strings.TrimSpace(p) + ";\n")
				}
				sb.WriteString("    }\n")
			}
			sb.WriteString("}\n")
		} else {
			sb.WriteString("logical-systems {\n")
			sb.WriteString("    " + ls + " {\n")
			sb.WriteString("        policy-options {\n")
			for _, pl := range group {
				sb.WriteString("            replace:\n")
				sb.WriteString("            prefix-list " + strings.TrimSpace(pl.PrefixListName) + " {\n")
				for _, p := range pl.Prefixes {
					sb.WriteString("                " + strings.TrimSpace(p) + ";\n")
				}
				sb.WriteString("            }\n")
			}
			sb.WriteString("        }\n")
			sb.WriteString("    }\n")
			sb.WriteString("}\n")
		}
	}
	return sb.String(), totalLines, nil
}

// AssertDiffStrictlyPrefixListOnly parses Junos `show | compare` text output and guarantees
// that 100% of modified lines and edit contexts reside exclusively within `policy-options prefix-list PL-*`.
func AssertDiffStrictlyPrefixListOnly(diffText string) error {
	lines := strings.Split(strings.ReplaceAll(diffText, "\r\n", "\n"), "\n")
	inPrefixListContext := false

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		// Junos context headers look like:
		// [edit policy-options]
		// [edit policy-options prefix-list PL-C-VR-...]
		// [edit logical-systems LS-CORE-01 policy-options]
		// [edit logical-systems LS-CORE-01 policy-options prefix-list PL-C-LS-...]
		if strings.HasPrefix(line, "[edit") && strings.HasSuffix(line, "]") {
			ctxPath := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "[edit"), "]"))
			if err := validateEditContextPath(ctxPath, &inPrefixListContext); err != nil {
				return err
			}
			continue
		}

		// Modified lines start with '+' or '-' or '!'
		if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") || strings.HasPrefix(line, "!") {
			body := strings.TrimSpace(line[1:])
			if body == "}" || body == "" {
				continue
			}
			if allowedPrefixListStanzaRe.MatchString(body) {
				inPrefixListContext = true
				continue
			}
			if !inPrefixListContext {
				return fmt.Errorf("unauthorized diff modification outside prefix-list: %q", line)
			}
			// Inside a prefix-list stanza, only CIDR lines ending with ';' or comments are allowed.
			if !strings.HasSuffix(body, ";") && !strings.HasPrefix(body, "/*") {
				return fmt.Errorf("unexpected statement inside prefix-list diff: %q", line)
			}
		}
	}
	return nil
}

func validateEditContextPath(ctxPath string, inPrefixList *bool) error {
	fields := strings.Fields(ctxPath)
	// Allowed shapes:
	// 1. policy-options
	// 2. policy-options prefix-list PL-...
	// 3. logical-systems <LS> policy-options
	// 4. logical-systems <LS> policy-options prefix-list PL-...
	if len(fields) == 1 && fields[0] == "policy-options" {
		*inPrefixList = false
		return nil
	}
	if len(fields) == 3 && fields[0] == "policy-options" && fields[1] == "prefix-list" && strings.HasPrefix(fields[2], "PL-") {
		*inPrefixList = true
		return nil
	}
	if len(fields) == 3 && fields[0] == "logical-systems" && fields[2] == "policy-options" {
		*inPrefixList = false
		return nil
	}
	if len(fields) == 5 && fields[0] == "logical-systems" && fields[2] == "policy-options" &&
		fields[3] == "prefix-list" && strings.HasPrefix(fields[4], "PL-") {
		*inPrefixList = true
		return nil
	}
	return fmt.Errorf("unauthorized Junos edit hierarchy in candidate diff: [edit %s]", ctxPath)
}

// ParseCollectedPrefixListsJSON parses Junos `<get-configuration format="json">` output
// across both array-wrapped and direct object Junos JSON representations.
func ParseCollectedPrefixListsJSON(rawJSON []byte) ([]routerdriver.CollectedPrefixList, error) {
	trimmed := strings.TrimSpace(string(rawJSON))
	if trimmed == "" {
		return nil, errors.New("empty Junos configuration JSON payload")
	}

	var root map[string]any
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return nil, fmt.Errorf("unmarshal Junos JSON: %w", err)
	}

	cfgObj := unwrapMap(root["configuration"])
	if cfgObj == nil {
		cfgObj = root
	}

	var out []routerdriver.CollectedPrefixList

	// 1. Global policy-options -> prefix-list
	if po := unwrapMap(cfgObj["policy-options"]); po != nil {
		out = append(out, extractPrefixListsFromPolicyOptions("", po)...)
	}

	// 2. logical-systems -> [ { name, policy-options: { prefix-list } } ]
	for _, lsMap := range unwrapMapSlice(cfgObj["logical-systems"]) {
		lsName := extractScalarString(lsMap["name"])
		if lsName == "" {
			continue
		}
		if po := unwrapMap(lsMap["policy-options"]); po != nil {
			out = append(out, extractPrefixListsFromPolicyOptions(lsName, po)...)
		}
	}

	return out, nil
}

// ParseDiscoveredMetadataJSON extracts LSYS names, VR names (both global and nested under LSYS), and BGP communities from Junos JSON config.
func ParseDiscoveredMetadataJSON(rawJSON []byte) (*routerdriver.DiscoveredMetadata, error) {
	meta := &routerdriver.DiscoveredMetadata{
		LogicalSystems:           []string{},
		RoutingInstances:         []string{},
		DetailedRoutingInstances: []routerdriver.DiscoveredRoutingInstance{},
		Communities:              []routerdriver.DiscoveredCommunity{},
	}
	trimmed := strings.TrimSpace(string(rawJSON))
	if trimmed == "" {
		return meta, nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return nil, err
	}
	cfgObj := unwrapMap(root["configuration"])
	if cfgObj == nil {
		cfgObj = root
	}

	riSeen := make(map[string]struct{})

	for _, lsMap := range unwrapMapSlice(cfgObj["logical-systems"]) {
		lsName := extractScalarString(lsMap["name"])
		if lsName == "" {
			continue
		}
		meta.LogicalSystems = append(meta.LogicalSystems, lsName)

		if riRoot := unwrapMap(lsMap["routing-instances"]); riRoot != nil {
			for _, instMap := range unwrapMapSlice(riRoot["instance"]) {
				if name := extractScalarString(instMap["name"]); name != "" {
					instType := extractScalarString(instMap["instance-type"])
					if instType == "" {
						instType = "virtual-router"
					}
					meta.DetailedRoutingInstances = append(meta.DetailedRoutingInstances, routerdriver.DiscoveredRoutingInstance{
						Name:                name,
						ParentLogicalSystem: lsName,
						InstanceType:        instType,
					})
					if _, ok := riSeen[name]; !ok {
						riSeen[name] = struct{}{}
						meta.RoutingInstances = append(meta.RoutingInstances, name)
					}
				}
			}
		}

		if po := unwrapMap(lsMap["policy-options"]); po != nil {
			for _, cMap := range unwrapMapSlice(po["community"]) {
				pName := extractScalarString(cMap["name"])
				if pName == "" {
					continue
				}
				members := extractStringList(cMap["members"])
				meta.Communities = append(meta.Communities, routerdriver.DiscoveredCommunity{
					PolicyName:     pName,
					CommunityValue: strings.Join(members, " "),
				})
			}
		}
	}

	if riRoot := unwrapMap(cfgObj["routing-instances"]); riRoot != nil {
		for _, instMap := range unwrapMapSlice(riRoot["instance"]) {
			if name := extractScalarString(instMap["name"]); name != "" {
				instType := extractScalarString(instMap["instance-type"])
				if instType == "" {
					instType = "virtual-router"
				}
				meta.DetailedRoutingInstances = append(meta.DetailedRoutingInstances, routerdriver.DiscoveredRoutingInstance{
					Name:                name,
					ParentLogicalSystem: "",
					InstanceType:        instType,
				})
				if _, ok := riSeen[name]; !ok {
					riSeen[name] = struct{}{}
					meta.RoutingInstances = append(meta.RoutingInstances, name)
				}
			}
		}
	}

	if po := unwrapMap(cfgObj["policy-options"]); po != nil {
		for _, cMap := range unwrapMapSlice(po["community"]) {
			pName := extractScalarString(cMap["name"])
			if pName == "" {
				continue
			}
			members := extractStringList(cMap["members"])
			meta.Communities = append(meta.Communities, routerdriver.DiscoveredCommunity{
				PolicyName:     pName,
				CommunityValue: strings.Join(members, " "),
			})
		}
	}

	sort.Strings(meta.LogicalSystems)
	sort.Strings(meta.RoutingInstances)
	return meta, nil
}

func extractPrefixListsFromPolicyOptions(lsName string, po map[string]any) []routerdriver.CollectedPrefixList {
	var res []routerdriver.CollectedPrefixList
	for _, plMap := range unwrapMapSlice(po["prefix-list"]) {
		plName := extractScalarString(plMap["name"])
		if plName == "" {
			continue
		}
		var pfxs []string
		for _, itemMap := range unwrapMapSlice(plMap["prefix-list-item"]) {
			if cidr := extractScalarString(itemMap["name"]); cidr != "" {
				pfxs = append(pfxs, cidr)
			}
		}
		res = append(res, routerdriver.CollectedPrefixList{
			LogicalSystem:  lsName,
			PrefixListName: plName,
			RawPrefixes:    pfxs,
		})
	}
	return res
}

func unwrapMap(v any) map[string]any {
	switch val := v.(type) {
	case map[string]any:
		return val
	case []any:
		if len(val) > 0 {
			if m, ok := val[0].(map[string]any); ok {
				return m
			}
		}
	}
	return nil
}

func unwrapMapSlice(v any) []map[string]any {
	switch val := v.(type) {
	case []any:
		out := make([]map[string]any, 0, len(val))
		for _, elem := range val {
			if m, ok := elem.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	case map[string]any:
		return []map[string]any{val}
	}
	return nil
}

func extractScalarString(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case map[string]any:
		if d, ok := val["data"].(string); ok {
			return strings.TrimSpace(d)
		}
	case []any:
		if len(val) > 0 {
			return extractScalarString(val[0])
		}
	}
	return ""
}

func extractStringList(v any) []string {
	switch val := v.(type) {
	case string:
		return []string{strings.TrimSpace(val)}
	case []any:
		var out []string
		for _, elem := range val {
			if s := extractScalarString(elem); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func extractJSONFromRPCReply(reply string) string {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start >= 0 && end > start {
		return reply[start : end+1]
	}
	return ""
}

func deduplicateUpdateItems(items []routerdriver.PrefixListUpdateItem) []routerdriver.PrefixListUpdateItem {
	type key struct {
		ls string
		pl string
	}
	seen := make(map[key]int, len(items))
	var out []routerdriver.PrefixListUpdateItem
	for _, it := range items {
		k := key{ls: strings.TrimSpace(it.LogicalSystem), pl: strings.TrimSpace(it.PrefixListName)}
		if idx, exists := seen[k]; exists {
			out[idx] = it
		} else {
			seen[k] = len(out)
			out = append(out, it)
		}
	}
	return out
}

func chunkUpdateItems(items []routerdriver.PrefixListUpdateItem, maxLines int) [][]routerdriver.PrefixListUpdateItem {
	var chunks [][]routerdriver.PrefixListUpdateItem
	var cur []routerdriver.PrefixListUpdateItem
	curLines := 0

	for _, it := range items {
		if len(cur) > 0 && curLines+len(it.Prefixes) > maxLines {
			chunks = append(chunks, cur)
			cur = nil
			curLines = 0
		}
		cur = append(cur, it)
		curLines += len(it.Prefixes)
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}

func escapeXMLText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func nonEmptyStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
