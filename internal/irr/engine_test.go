// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package irr

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"irr-prefixpilot/internal/model"
)

type mockRunner struct {
	mu           sync.Mutex
	outputs      map[string]string
	lastArgs     []string
	callCount    atomic.Int32
	failFirstFor map[string]bool
}

func (m *mockRunner) Run(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
	m.callCount.Add(1)
	target := args[len(args)-1]

	m.mu.Lock()
	m.lastArgs = append([]string(nil), args...)
	if m.failFirstFor != nil && m.failFirstFor[target] {
		delete(m.failFirstFor, target)
		m.mu.Unlock()
		return nil, []byte("connection reset by peer"), fmt.Errorf("exit status 1")
	}
	out, ok := m.outputs[target]
	m.mu.Unlock()

	if !ok {
		return nil, []byte("irr timeout"), fmt.Errorf("exit status 1")
	}
	return []byte(out), nil, nil
}

func TestFetchCustomerAndSafeguards(t *testing.T) {
	var largeEntries []string
	for i := 0; i < 15; i++ {
		largeEntries = append(largeEntries, fmt.Sprintf(`{"prefix":"198.51.%d.0/24","exact":true}`, i))
	}

	runner := &mockRunner{
		outputs: map[string]string{
			"AS-EXAMPLE": `{"ipp_prefixes":[{"prefix":"203.0.113.0/24","exact":true},{"prefix":"198.51.100.0/22","exact":true}]}`,
			"AS-EMPTY":   `{"ipp_prefixes":[]}`,
			"AS-HUGE":    `{"ipp_prefixes":[` + strings.Join(largeEntries, ",") + `]}`,
		},
		failFirstFor: map[string]bool{
			"AS-EXAMPLE": true,
		},
	}
	eng := NewEngine("/usr/bin/bgpq4", runner)

	// 1. Normal lookup with custom self-hosted IRRd (-h 10.20.1.50:8043), custom -m 28, MaxRetries=1, and NO -S flag
	cust := &model.Customer{
		ID:                  1,
		CustomerCode:        "CUST01",
		ASN:                 64501,
		AsSetV4:             "AS-EXAMPLE",
		MaxMaskV4:           28,
		MaxPrefixesV4:       100,
		DropGuardPct:        80,
		ExtraPrefixesV4JSON: `["192.0.2.0/24"]`,
	}
	res := eng.FetchCustomer(context.Background(), cust, 4, 0, Options{
		DefaultServer:    "10.20.1.50:8043",
		DefaultMaxMaskV4: 24,
		MaxRetries:       1,
	})
	if res.Status != model.FetchStatusOK || res.PrefixCount != 3 || res.EffectiveServer != "10.20.1.50:8043" || res.EffectiveMaxMask != 28 {
		t.Fatalf("expected 3 ok prefixes via 10.20.1.50:8043 (-m 28) after retry, got status=%s count=%d srv=%s mask=%d err=%s",
			res.Status, res.PrefixCount, res.EffectiveServer, res.EffectiveMaxMask, res.ErrorMessage)
	}
	joinedArgs := strings.Join(runner.lastArgs, " ")
	if !strings.Contains(joinedArgs, "-h 10.20.1.50:8043") || !strings.Contains(joinedArgs, "-4 -m 28") || strings.Contains(joinedArgs, "-S") {
		t.Fatalf("expected -h 10.20.1.50:8043 -4 -m 28 and no -S flag, got args: %v", runner.lastArgs)
	}

	// 2. Drop guard interception (prev 200 -> now 3 = 98.5% drop >= 80%)
	resDrop := eng.FetchCustomer(context.Background(), cust, 4, 200, Options{})
	if !resDrop.DropGuardTriggered || resDrop.Status != model.FetchStatusDropGuardBlocked {
		t.Fatalf("expected drop_guard_blocked, got %+v", resDrop)
	}

	// 3. Empty block
	custEmpty := &model.Customer{ID: 2, CustomerCode: "EMPTY", ASN: 65001, AsSetV4: "AS-EMPTY", MaxPrefixesV4: 100}
	resEmpty := eng.FetchCustomer(context.Background(), custEmpty, 4, 10, Options{})
	if resEmpty.Status != model.FetchStatusEmptyBlocked || !resEmpty.BlockedOverwrite {
		t.Fatalf("expected empty_blocked, got %+v", resEmpty)
	}

	// 4. Max ceiling block
	custHuge := &model.Customer{ID: 3, CustomerCode: "HUGE", ASN: 65002, AsSetV4: "AS-HUGE", MaxPrefixesV4: 10}
	resHuge := eng.FetchCustomer(context.Background(), custHuge, 4, 0, Options{})
	if resHuge.Status != model.FetchStatusExceedLimitBlocked || !resHuge.BlockedOverwrite {
		t.Fatalf("expected exceed_limit_blocked, got %+v", resHuge)
	}

	// 5. ResolveQueryTarget matrix: single ASN (v4+v6), separate v4/v6 ASNs, shared AS-SET, and separate AS-SETs
	singleASNCust := &model.Customer{ASN: 64501}
	if got4, got6 := ResolveQueryTarget(singleASNCust, 4), ResolveQueryTarget(singleASNCust, 6); got4 != "AS64501" || got6 != "AS64501" {
		t.Fatalf("expected AS64501 for both v4 and v6 on single ASN, got %s / %s", got4, got6)
	}

	dualASNCust := &model.Customer{ASN: 65004, ASNV6: 65006}
	if got4, got6 := ResolveQueryTarget(dualASNCust, 4), ResolveQueryTarget(dualASNCust, 6); got4 != "AS65004" || got6 != "AS65006" {
		t.Fatalf("expected AS65004 / AS65006 on dual ASN without AS-SET, got %s / %s", got4, got6)
	}

	dualASNMixedCust := &model.Customer{ASN: 65004, ASNV6: 65006, AsSetV4: "AS-CUST-V4"}
	if got4, got6 := ResolveQueryTarget(dualASNMixedCust, 4), ResolveQueryTarget(dualASNMixedCust, 6); got4 != "AS-CUST-V4" || got6 != "AS65006" {
		t.Fatalf("expected AS-CUST-V4 / AS65006 when dual-ASN leaves AsSetV6 blank, got %s / %s", got4, got6)
	}

	sharedAsSetCust := &model.Customer{ASN: 64501, AsSetV4: "AS-SHARED", AsSetV6: "AS-SHARED"}
	if got4, got6 := ResolveQueryTarget(sharedAsSetCust, 4), ResolveQueryTarget(sharedAsSetCust, 6); got4 != "AS-SHARED" || got6 != "AS-SHARED" {
		t.Fatalf("expected AS-SHARED for both v4 and v6 when identical AS-SET is entered, got %s / %s", got4, got6)
	}

	separateAsSetCust := &model.Customer{ASN: 65004, ASNV6: 65006, AsSetV4: "AS-ONLY-V4", AsSetV6: "AS-ONLY-V6"}
	if got4, got6 := ResolveQueryTarget(separateAsSetCust, 4), ResolveQueryTarget(separateAsSetCust, 6); got4 != "AS-ONLY-V4" || got6 != "AS-ONLY-V6" {
		t.Fatalf("expected AS-ONLY-V4 / AS-ONLY-V6 for separate AS-SETs, got %s / %s", got4, got6)
	}

	// 6. ProbeIRRdServer against local mock IRRd listener
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, aErr := ln.Accept()
		if aErr != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 32)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte("A22\nIRRd 4.4.2 (Self-Hosted)\nC\n"))
	}()

	probeMsg, err := ProbeIRRdServer(context.Background(), ln.Addr().String(), 3*time.Second)
	if err != nil || !strings.Contains(probeMsg, "IRRd 4.4.2") {
		t.Fatalf("expected ProbeIRRdServer to read IRRd version banner, got msg=%q err=%v", probeMsg, err)
	}
}

func TestIsPublicIRRServerAndFetchStreamDedup(t *testing.T) {
	if !IsPublicIRRServer("") || !IsPublicIRRServer("rr.ntt.net:43") || !IsPublicIRRServer("whois.radb.net") {
		t.Fatalf("expected empty, rr.ntt.net:43, and whois.radb.net to be classified as public IRRd")
	}
	if IsPublicIRRServer("10.20.1.50:8043") || IsPublicIRRServer("127.0.0.1:43") || IsPublicIRRServer("irrd.internal.example.net:43") {
		t.Fatalf("expected private IP and custom internal IRRd hostname to be classified as self-hosted/private")
	}

	runner := &mockRunner{
		outputs: map[string]string{
			"AS-SHARED-SET": `{"ipp_prefixes":[{"prefix":"203.0.113.0/24","exact":true},{"prefix":"198.51.100.0/24","exact":true}]}`,
			"AS-PRIVATE":    `{"ipp_prefixes":[{"prefix":"192.0.2.0/24","exact":true}]}`,
		},
	}
	eng := NewEngine("/usr/bin/bgpq4", runner)

	// 3 jobs: 2 share identical query key (AS-SHARED-SET on public default), 1 queries private IRRd (10.20.1.50:43).
	// Customer 2 has a stricter ceiling (1) so per-customer safeguards still apply independently despite query dedup!
	jobs := []JobSpec{
		{
			Customer:      model.Customer{ID: 10, CustomerCode: "C10", ASN: 65010, AsSetV4: "AS-SHARED-SET", MaxPrefixesV4: 100},
			AddressFamily: 4,
		},
		{
			Customer:      model.Customer{ID: 11, CustomerCode: "C11", ASN: 65011, AsSetV4: "AS-SHARED-SET", MaxPrefixesV4: 1},
			AddressFamily: 4,
		},
		{
			Customer:      model.Customer{ID: 12, CustomerCode: "C12", ASN: 65012, AsSetV4: "AS-PRIVATE", IRRServer: "10.20.1.50:43", MaxPrefixesV4: 100},
			AddressFamily: 4,
		},
	}

	got := make([]FetchOutcome, len(jobs))
	stats := eng.FetchStream(context.Background(), jobs, Options{
		Concurrency:        4,
		PrivateConcurrency: 16,
	}, func(idx int, oc FetchOutcome) {
		got[idx] = oc
	})

	if stats.TotalJobs != 3 || stats.UniqueQueries != 2 {
		t.Fatalf("expected 3 jobs deduplicated into 2 unique bgpq4 queries, got %+v", stats)
	}
	if runner.callCount.Load() != 2 {
		t.Fatalf("expected bgpq4 runner to be invoked 2 times, got %d", runner.callCount.Load())
	}
	if got[0].Status != model.FetchStatusOK || got[0].PrefixCount != 2 {
		t.Fatalf("expected job 0 ok with 2 prefixes, got %+v", got[0])
	}
	if got[1].Status != model.FetchStatusExceedLimitBlocked || !got[1].BlockedOverwrite {
		t.Fatalf("expected job 1 to trigger per-customer ceiling block (2 > 1), got %+v", got[1])
	}
	if got[2].Status != model.FetchStatusOK || got[2].EffectiveServer != "10.20.1.50:43" {
		t.Fatalf("expected job 2 ok via 10.20.1.50:43, got %+v", got[2])
	}
}
