// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

package irr

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"irr-prefixpilot/internal/model"
)

type mockRunner struct {
	outputs map[string]string
}

func (m mockRunner) Run(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
	target := args[len(args)-1]
	out, ok := m.outputs[target]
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

	eng := NewEngine("/usr/bin/bgpq4", mockRunner{
		outputs: map[string]string{
			"AS-ALLCLOUD": `{"ipp_prefixes":[{"prefix":"203.0.113.0/24","exact":true},{"prefix":"198.51.100.0/22","exact":true}]}`,
			"AS-EMPTY":    `{"ipp_prefixes":[]}`,
			"AS-HUGE":     `{"ipp_prefixes":[` + strings.Join(largeEntries, ",") + `]}`,
		},
	})

	// 1. Normal lookup + extra prefix merge + deterministic sort
	cust := &model.Customer{
		ID:                  1,
		CustomerCode:        "ALLCLOUD",
		ASN:                 136038,
		AsSetV4:             "AS-ALLCLOUD",
		MaxPrefixesV4:       100,
		DropGuardPct:        80,
		ExtraPrefixesV4JSON: `["192.0.2.0/24"]`,
	}
	res := eng.FetchCustomer(context.Background(), cust, 4, 0, Options{DefaultSources: "APNIC,RADB"})
	if res.Status != model.FetchStatusOK || res.PrefixCount != 3 {
		t.Fatalf("expected 3 ok prefixes, got status=%s count=%d err=%s", res.Status, res.PrefixCount, res.ErrorMessage)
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
}
