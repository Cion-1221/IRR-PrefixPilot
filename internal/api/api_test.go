// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"irr-prefixpilot/internal/config"
	"irr-prefixpilot/internal/irr"
	"irr-prefixpilot/internal/repository"
	"irr-prefixpilot/internal/routerdriver"
	"irr-prefixpilot/internal/service"
	"irr-prefixpilot/pkg/crypto"
	"irr-prefixpilot/pkg/logger"
)

type fakeIRRRunner struct{}

func (fakeIRRRunner) Run(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
	if slices.Contains(args, "-S") {
		return nil, []byte("unexpected -S argument"), errors.New("unexpected -S argument")
	}
	if !slices.Contains(args, "-h") || !slices.Contains(args, "10.20.1.50:8043") {
		return nil, []byte("expected -h 10.20.1.50:8043"), errors.New("missing expected -h argument")
	}
	if slices.Contains(args, "-6") {
		if !slices.Contains(args, "56") {
			return nil, []byte("expected -6 -m 56 from global setting"), errors.New("missing -m 56")
		}
		return []byte(`{"ipp_prefixes":[{"prefix":"2001:db8:100::/48","exact":true},{"prefix":"2001:db8:200::/56","exact":true}]}`), nil, nil
	}
	if !slices.Contains(args, "28") {
		return nil, []byte("expected -4 -m 28 from customer override"), errors.New("missing -m 28")
	}
	if slices.Contains(args, "AS-EXAMPLE-ALT") {
		return []byte(`{"ipp_prefixes":[{"prefix":"192.0.2.0/24","exact":true}]}`), nil, nil
	}
	return []byte(`{"ipp_prefixes":[{"prefix":"203.0.113.0/24","exact":true},{"prefix":"198.51.100.0/22","exact":true}]}`), nil, nil
}

type fakeRouterDriver struct {
	lists        []routerdriver.CollectedPrefixList
	lastSourceIP string
}

func (f *fakeRouterDriver) Vendor() string { return "junos" }
func (f *fakeRouterDriver) TestConnection(_ context.Context, spec routerdriver.ConnectionSpec) (string, error) {
	f.lastSourceIP = spec.EffectiveSourceIP
	return "Connected Junos Router from " + spec.EffectiveSourceIP, nil
}
func (f *fakeRouterDriver) DiscoverMetadata(_ context.Context, spec routerdriver.ConnectionSpec) (*routerdriver.DiscoveredMetadata, error) {
	f.lastSourceIP = spec.EffectiveSourceIP
	return &routerdriver.DiscoveredMetadata{
		LogicalSystems:   []string{"LS-CORE-01"},
		RoutingInstances: []string{"VR-PUBLIC-01"},
		Communities: []routerdriver.DiscoveredCommunity{
			{PolicyName: "COMM-TEST-ADVERT", CommunityValue: "65000:9999"},
		},
	}, nil
}
func (f *fakeRouterDriver) CollectPrefixLists(_ context.Context, spec routerdriver.ConnectionSpec) ([]routerdriver.CollectedPrefixList, error) {
	f.lastSourceIP = spec.EffectiveSourceIP
	return f.lists, nil
}
func (f *fakeRouterDriver) PushPrefixListBatch(_ context.Context, spec routerdriver.ConnectionSpec, items []routerdriver.PrefixListUpdateItem, _ int, _ string) (*routerdriver.PushReceipt, error) {
	f.lastSourceIP = spec.EffectiveSourceIP
	return &routerdriver.PushReceipt{BatchesCommitted: 1, TotalLinesPushed: len(items), DurationMs: 42, CommitLog: "OK"}, nil
}

func TestEndToEndAPIWorkflow(t *testing.T) {
	cfg := &config.Config{
		Server:   config.ServerConfig{Listen: "127.0.0.1:0"},
		Database: config.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"},
		Security: config.SecurityConfig{
			MasterKey:      "0123456789abcdef0123456789abcdef",
			JWTSecret:      "jwt-secret-key-at-least-16-chars!",
			JWTExpireHours: 24,
		},
		Runtime: config.RuntimeConfig{Bgpq4Path: "bgpq4", LogDir: t.TempDir()},
	}

	logMgr, err := logger.NewManager(cfg.Runtime.LogDir, 30, true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer logMgr.Close()

	cipher, _ := crypto.NewCipher(cfg.Security.MasterKey)
	db, err := repository.OpenDatabase(cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	irrEng := irr.NewEngine("bgpq4", fakeIRRRunner{})
	fakeDrv := &fakeRouterDriver{
		lists: []routerdriver.CollectedPrefixList{
			{LogicalSystem: "LS-CORE-01", PrefixListName: "PL-C-LS-LS-CORE-01-CUST01-AS64501", RawPrefixes: []string{"0.0.0.0/0"}},
		},
	}

	svc, err := service.New(cfg, repo, cipher, irrEng, []routerdriver.Driver{fakeDrv}, logMgr)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Scheduler().Stop()

	srv := NewServer(cfg, svc, cipher, nil)
	h := srv.Engine()

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	// 1. Login with seeded admin account
	loginResp := doReq(http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": "admin",
		"password": "Admin@2026",
	})
	if loginResp.Code != http.StatusOK {
		t.Fatalf("login failed (%d): %s", loginResp.Code, loginResp.Body.String())
	}
	var loginData struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(loginResp.Body.Bytes(), &loginData)

	// 2. Create Router with explicit Loopback Source IP (10.255.255.10/32 -> normalized to 10.255.255.10)
	rtrResp := doReq(http.MethodPost, "/api/v1/routers", loginData.Token, map[string]any{
		"name":           "edge-rtr-01",
		"site_code":      "POP1",
		"ipt_summary":    "TRANSIT-A / TRANSIT-B",
		"host":           "10.255.0.10",
		"source_ip":      "10.255.255.10/32",
		"username":       "irr-bot",
		"auth_type":      "password",
		"credential":     "secret-pass",
		"available_lsys": []string{"LS-CORE-01"},
	})
	if rtrResp.Code != http.StatusCreated || !bytes.Contains(rtrResp.Body.Bytes(), []byte(`"source_ip":"10.255.255.10"`)) {
		t.Fatalf("create router failed (%d): %s", rtrResp.Code, rtrResp.Body.String())
	}
	testConnResp := doReq(http.MethodPost, "/api/v1/routers/1/test-netconf", loginData.Token, nil)
	if testConnResp.Code != http.StatusOK || fakeDrv.lastSourceIP != "10.255.255.10" {
		t.Fatalf("expected router test-netconf to use source_ip 10.255.255.10, got (%d) src=%q body=%s",
			testConnResp.Code, fakeDrv.lastSourceIP, testConnResp.Body.String())
	}

	// 2b. Define custom Logical-System, Routing-Instance, and BGP Community via Web APIs
	lsResp := doReq(http.MethodPost, "/api/v1/logical-systems", loginData.Token, map[string]any{
		"name":        "LS-CORE-01",
		"router_ids":  []uint64{1},
		"description": "Custom Logical System defined in Web UI",
	})
	if lsResp.Code != http.StatusCreated {
		t.Fatalf("create logical-system failed (%d): %s", lsResp.Code, lsResp.Body.String())
	}

	riResp := doReq(http.MethodPost, "/api/v1/routing-instances", loginData.Token, map[string]any{
		"name":          "VR-TRANSIT-CORE",
		"instance_type": "virtual-router",
		"router_ids":    []uint64{1},
		"description":   "Custom Routing Instance defined in Web UI",
	})
	if riResp.Code != http.StatusCreated {
		t.Fatalf("create routing-instance failed (%d): %s", riResp.Code, riResp.Body.String())
	}

	commResp := doReq(http.MethodPost, "/api/v1/communities", loginData.Token, map[string]any{
		"policy_name":     "COMM-UPSTREAM-ADVERT",
		"community_value": "65000:100",
		"category":        "ipt_advert",
	})
	if commResp.Code != http.StatusCreated {
		t.Fatalf("create community failed (%d): %s", commResp.Code, commResp.Body.String())
	}

	// 3. Configure custom self-hosted IRRd server + default -m masks + numeric concurrency in Web Settings and Create Customer
	setIRRdResp := doReq(http.MethodPut, "/api/v1/settings", loginData.Token, map[string]any{
		"irr_server_host":                "10.20.1.50:8043",
		"irr_max_mask_v4":                24,
		"irr_max_mask_v6":                56,
		"irr_worker_concurrency":         6,
		"irr_private_worker_concurrency": 24,
		"sync_timezone":                  "Asia/Tokyo",
	})
	if setIRRdResp.Code != http.StatusOK {
		t.Fatalf("update irr_server_host failed (%d): %s", setIRRdResp.Code, setIRRdResp.Body.String())
	}

	custResp := doReq(http.MethodPost, "/api/v1/customers", loginData.Token, map[string]any{
		"customer_code": "CUST01",
		"customer_name": "Example Customer Corp.",
		"asn":           64501,
		"asn_v6":        64502,
		"as_set_v4":     "AS-EXAMPLE",
		"as_set_v6":     "AS-EXAMPLE",
		"max_mask_v4":   28,
	})
	if custResp.Code != http.StatusCreated {
		t.Fatalf("create customer failed (%d): %s", custResp.Code, custResp.Body.String())
	}

	// 4. Create Dual-Stack Peers (IPv4 + IPv6) with RefreshIRRFirst + manual_approve mode
	peerResp := doReq(http.MethodPost, "/api/v1/peers", loginData.Token, map[string]any{
		"customer_id":       1,
		"router_ids":        []uint64{1},
		"logical_system":    "LS-CORE-01",
		"dual_stack":        true,
		"neighbor_ip":       "192.0.2.2",
		"local_ip_cidr":     "192.0.2.1/31",
		"neighbor_ip_v6":    "2001:db8:ffff::2",
		"local_ip_cidr_v6":  "2001:db8:ffff::1/127",
		"interface_name":    "ae0",
		"vlan_unit":         100,
		"community_ids":     []uint64{2, 3},
		"sync_mode":         "manual_approve",
		"refresh_irr_first": true,
	})
	if peerResp.Code != http.StatusCreated {
		t.Fatalf("create peer failed (%d): %s", peerResp.Code, peerResp.Body.String())
	}
	if !bytes.Contains(peerResp.Body.Bytes(), []byte("PL-C-LS-LS-CORE-01-CUST01-AS64502-V6")) {
		t.Fatalf("expected dual-stack IPv6 peer PL-C-LS-LS-CORE-01-CUST01-AS64502-V6 using asn_v6 in response: %s", peerResp.Body.String())
	}

	// Verify customer list returns both IPv4 (af=4) and IPv6 (af=6) snapshots populated from shared AS-EXAMPLE
	custListResp := doReq(http.MethodGet, "/api/v1/customers", loginData.Token, nil)
	if custListResp.Code != http.StatusOK || !bytes.Contains(custListResp.Body.Bytes(), []byte(`"address_family":6`)) {
		t.Fatalf("expected customer snapshots to include IPv6 from unified AS-SET, got: %s", custListResp.Body.String())
	}

	// 5. Run full pipeline -> should collect 0.0.0.0/0 from router and create pending approval ticket!
	if _, err := svc.RunFullPipeline(context.Background(), "test"); err != nil {
		t.Fatalf("RunFullPipeline: %v", err)
	}

	tasksResp := doReq(http.MethodGet, "/api/v1/tasks/pending", loginData.Token, nil)
	if tasksResp.Code != http.StatusOK || !bytes.Contains(tasksResp.Body.Bytes(), []byte("PL-C-LS-LS-CORE-01-CUST01-AS64501")) {
		t.Fatalf("expected pending task, got (%d): %s", tasksResp.Code, tasksResp.Body.String())
	}

	// 6. Approve both pending tickets (#1 IPv6 and #2 IPv4) -> pushes via fakeRouterDriver and marks both Peers in_sync!
	for _, taskID := range []string{"1", "2"} {
		appResp := doReq(http.MethodPost, "/api/v1/tasks/"+taskID+"/approve", loginData.Token, nil)
		if appResp.Code != http.StatusOK {
			t.Fatalf("approve task %s failed (%d): %s", taskID, appResp.Code, appResp.Body.String())
		}
	}

	for _, peerID := range []string{"1", "2"} {
		diffResp := doReq(http.MethodGet, "/api/v1/peers/"+peerID+"/live-diff", loginData.Token, nil)
		if diffResp.Code != http.StatusOK || bytes.Contains(diffResp.Body.Bytes(), []byte(`"has_changes":true`)) {
			t.Fatalf("expected zero live diff for peer %s after approval, got: %s", peerID, diffResp.Body.String())
		}
	}

	// 7. Verify pure Web template-only BGP Peer creation (no router selected, never pushed to router)
	tplPeerResp := doReq(http.MethodPost, "/api/v1/peers", loginData.Token, map[string]any{
		"customer_id":      1,
		"router_ids":       []uint64{},
		"logical_system":   "LS-CORE-01",
		"routing_instance": "VR-TRANSIT-CORE",
		"address_family":   4,
		"neighbor_ip":      "198.51.100.2",
		"local_ip_cidr":    "198.51.100.1/31",
		"interface_name":   "ae0",
		"vlan_unit":        200,
		"sync_mode":        "observe_only",
	})
	if tplPeerResp.Code != http.StatusCreated || !bytes.Contains(tplPeerResp.Body.Bytes(), []byte(`"router_name":"Template Only"`)) {
		t.Fatalf("expected routerless template-only peer creation to succeed, got (%d): %s", tplPeerResp.Code, tplPeerResp.Body.String())
	}

	// 8. Verify IRR-only customer creation with ?auto_query=1 (no BGP peers created) populates v4+v6 immediately
	irrOnlyResp := doReq(http.MethodPost, "/api/v1/customers?auto_query=1", loginData.Token, map[string]any{
		"customer_code": "CUST02",
		"customer_name": "IRR Only Downstream Ltd.",
		"asn":           64510,
		"as_set_v4":     "AS-EXAMPLE",
		"as_set_v6":     "AS-EXAMPLE",
		"max_mask_v4":   28,
		"enabled":       true,
	})
	if irrOnlyResp.Code != http.StatusCreated || !bytes.Contains(irrOnlyResp.Body.Bytes(), []byte(`"outcomes"`)) {
		t.Fatalf("expected auto_query=1 customer creation to return live bgpq4 outcomes immediately, got (%d): %s",
			irrOnlyResp.Code, irrOnlyResp.Body.String())
	}

	// 9. Verify persisted pipeline execution history (/api/v1/scheduler/runs)
	runsResp := doReq(http.MethodGet, "/api/v1/scheduler/runs", loginData.Token, nil)
	if runsResp.Code != http.StatusOK || !bytes.Contains(runsResp.Body.Bytes(), []byte(`"trigger_type":"test"`)) {
		t.Fatalf("expected /api/v1/scheduler/runs to return persisted pipeline run history, got (%d): %s",
			runsResp.Code, runsResp.Body.String())
	}

	// 10. Multi-ASN Customer + Shared & ASN-Dedicated IRR Policies (Hybrid Real-World Scenario):
	//     - Customer CUSTMULTI owns 3 ASNs: 64601, 64602, and 64603.
	//     - Policy #1 (DEFAULT -> updated to SHARED-ALL, shared_prefix_list: true, AS-EXAMPLE) shared by 64601 & 64602.
	//     - Policy #2 (AS64603-POL, bound_asns: [64603], shared_prefix_list: false, AS-EXAMPLE-ALT) dedicated to 64603.
	multiCustResp := doReq(http.MethodPost, "/api/v1/customers", loginData.Token, map[string]any{
		"customer_code": "CUSTMULTI",
		"customer_name": "Multi-ASN Carrier Group",
		"asns": []map[string]any{
			{"asn": 64601, "label": "APAC Transit"},
			{"asn": 64602, "label": "EU Transit"},
			{"asn": 64603, "label": "Dedicated IXP"},
		},
		"as_set_v4":   "AS-EXAMPLE",
		"max_mask_v4": 28,
		"enabled":     true,
	})
	if multiCustResp.Code != http.StatusCreated {
		t.Fatalf("create multi-ASN customer failed (%d): %s", multiCustResp.Code, multiCustResp.Body.String())
	}
	var multiCust struct {
		ID uint64 `json:"id"`
	}
	_ = json.Unmarshal(multiCustResp.Body.Bytes(), &multiCust)

	multiCustIDStr := strconv.FormatUint(multiCust.ID, 10)
	polListResp := doReq(http.MethodGet, "/api/v1/irr-policies?customer_id="+multiCustIDStr, loginData.Token, nil)
	if polListResp.Code != http.StatusOK {
		t.Fatalf("list customer policies failed (%d): %s", polListResp.Code, polListResp.Body.String())
	}
	var initPols []struct {
		ID uint64 `json:"id"`
	}
	_ = json.Unmarshal(polListResp.Body.Bytes(), &initPols)
	if len(initPols) != 1 {
		t.Fatalf("expected 1 auto-created default policy for CUSTMULTI, got %d", len(initPols))
	}
	sharedPolID := initPols[0].ID
	sharedPolIDStr := strconv.FormatUint(sharedPolID, 10)

	// Configure Policy #1 as SHARED-ALL with shared_prefix_list=true and auto_query=1
	updSharedPol := doReq(http.MethodPut, "/api/v1/irr-policies/"+sharedPolIDStr+"?auto_query=1", loginData.Token, map[string]any{
		"policy_code":        "SHARED-ALL",
		"display_name":       "Shared Transit AS-SET",
		"bound_asns":         []uint32{},
		"as_set_v4":          "AS-EXAMPLE",
		"max_mask_v4":        28,
		"shared_prefix_list": true,
		"is_default":         true,
		"enabled":            true,
	})
	if updSharedPol.Code != http.StatusOK || !bytes.Contains(updSharedPol.Body.Bytes(), []byte(`"PrefixCount":2`)) {
		t.Fatalf("update shared IRR policy failed (%d): %s", updSharedPol.Code, updSharedPol.Body.String())
	}

	// Create Policy #2 bound specifically to AS64603 with AS-EXAMPLE-ALT and auto_query=1
	dedPolResp := doReq(http.MethodPost, "/api/v1/irr-policies?auto_query=1", loginData.Token, map[string]any{
		"customer_id":        multiCust.ID,
		"policy_code":        "AS64603-POL",
		"display_name":       "AS64603 Dedicated AS-SET",
		"bound_asns":         []uint32{64603},
		"as_set_v4":          "AS-EXAMPLE-ALT",
		"max_mask_v4":        28,
		"shared_prefix_list": false,
		"enabled":            true,
	})
	if dedPolResp.Code != http.StatusCreated || !bytes.Contains(dedPolResp.Body.Bytes(), []byte(`"PrefixCount":1`)) {
		t.Fatalf("create dedicated IRR policy failed (%d): %s", dedPolResp.Code, dedPolResp.Body.String())
	}

	// Verify profile_only=1 customer edit preserves custom IRR policies intact
	profEditResp := doReq(http.MethodPut, "/api/v1/customers/"+multiCustIDStr+"?profile_only=1", loginData.Token, map[string]any{
		"customer_code": "CUSTMULTI",
		"customer_name": "Multi-ASN Carrier Group Updated",
		"asns": []map[string]any{
			{"asn": 64601, "label": "APAC Transit"},
			{"asn": 64602, "label": "EU Transit"},
			{"asn": 64603, "label": "Dedicated IXP"},
		},
		"enabled": true,
	})
	if profEditResp.Code != http.StatusOK {
		t.Fatalf("profile_only customer update failed (%d): %s", profEditResp.Code, profEditResp.Body.String())
	}

	// Reject unregistered peer_asn
	badPeerResp := doReq(http.MethodPost, "/api/v1/peers", loginData.Token, map[string]any{
		"customer_id":    multiCust.ID,
		"peer_asn":       64999,
		"address_family": 4,
		"neighbor_ip":    "192.0.2.99",
	})
	if badPeerResp.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when peer_asn is not bound to customer, got %d: %s", badPeerResp.Code, badPeerResp.Body.String())
	}

	// Provision Peer for AS64601 & Peer for AS64602 sharing SHARED-ALL policy -> distinct peer-as & group, SAME shared PL!
	p1Resp := doReq(http.MethodPost, "/api/v1/peers", loginData.Token, map[string]any{
		"customer_id":    multiCust.ID,
		"peer_asn":       64601,
		"irr_policy_id":  sharedPolID,
		"router_ids":     []uint64{1},
		"logical_system": "LS-CORE-01",
		"address_family": 4,
		"neighbor_ip":    "192.0.2.10",
		"sync_mode":      "observe_only",
	})
	p2Resp := doReq(http.MethodPost, "/api/v1/peers", loginData.Token, map[string]any{
		"customer_id":    multiCust.ID,
		"peer_asn":       64602,
		"irr_policy_id":  sharedPolID,
		"router_ids":     []uint64{1},
		"logical_system": "LS-CORE-01",
		"address_family": 4,
		"neighbor_ip":    "192.0.2.12",
		"sync_mode":      "observe_only",
	})
	if p1Resp.Code != http.StatusCreated || p2Resp.Code != http.StatusCreated {
		t.Fatalf("shared policy peer creation failed: p1=%d (%s) p2=%d (%s)",
			p1Resp.Code, p1Resp.Body.String(), p2Resp.Code, p2Resp.Body.String())
	}
	if !bytes.Contains(p1Resp.Body.Bytes(), []byte("PL-C-LS-LS-CORE-01-CUSTMULTI-SHARED-ALL")) ||
		!bytes.Contains(p2Resp.Body.Bytes(), []byte("PL-C-LS-LS-CORE-01-CUSTMULTI-SHARED-ALL")) ||
		!bytes.Contains(p2Resp.Body.Bytes(), []byte("CUSTMULTI-AS64602")) {
		t.Fatalf("expected both AS64601 & AS64602 peers to share PL-C-LS-LS-CORE-01-CUSTMULTI-SHARED-ALL:\np1=%s\np2=%s",
			p1Resp.Body.String(), p2Resp.Body.String())
	}

	// Provision Peer for AS64603 (irr_policy_id=0 auto-matches AS64603-POL bound to 64603!)
	p3Resp := doReq(http.MethodPost, "/api/v1/peers", loginData.Token, map[string]any{
		"customer_id":    multiCust.ID,
		"peer_asn":       64603,
		"router_ids":     []uint64{1},
		"logical_system": "LS-CORE-01",
		"address_family": 4,
		"neighbor_ip":    "192.0.2.14",
		"sync_mode":      "observe_only",
	})
	if p3Resp.Code != http.StatusCreated ||
		!bytes.Contains(p3Resp.Body.Bytes(), []byte(`"irr_policy_code":"AS64603-POL"`)) ||
		!bytes.Contains(p3Resp.Body.Bytes(), []byte("PL-C-LS-LS-CORE-01-CUSTMULTI-AS64603")) ||
		!bytes.Contains(p3Resp.Body.Bytes(), []byte("192.0.2.0/24")) {
		t.Fatalf("expected AS64603 peer to auto-resolve AS64603-POL with dedicated PL and 192.0.2.0/24, got (%d): %s",
			p3Resp.Code, p3Resp.Body.String())
	}

	// 11. Verify IRR policy deletion rules:
	//     - Bound policy (sharedPolID has 2 peers) cannot be deleted (400).
	//     - Unbound policy (even when it is a customer's sole policy, e.g. CUST02's policy #2) CAN be deleted (200).
	delBoundPol := doReq(http.MethodDelete, "/api/v1/irr-policies/"+sharedPolIDStr, loginData.Token, nil)
	if delBoundPol.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when deleting IRR policy bound to peers, got %d: %s", delBoundPol.Code, delBoundPol.Body.String())
	}
	cust2PolsResp := doReq(http.MethodGet, "/api/v1/irr-policies?customer_id=2", loginData.Token, nil)
	var cust2Pols []struct {
		ID uint64 `json:"id"`
	}
	_ = json.Unmarshal(cust2PolsResp.Body.Bytes(), &cust2Pols)
	if len(cust2Pols) == 1 {
		delSolePol := doReq(http.MethodDelete, "/api/v1/irr-policies/"+strconv.FormatUint(cust2Pols[0].ID, 10), loginData.Token, nil)
		if delSolePol.Code != http.StatusOK {
			t.Fatalf("expected deleting customer's sole unbound IRR policy to succeed, got %d: %s", delSolePol.Code, delSolePol.Body.String())
		}
	}
}
