// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package repository

import (
	"context"
	"fmt"
	"testing"

	"irr-prefixpilot/internal/config"
)

func TestRepositorySeedAndRevisionPruning(t *testing.T) {
	db, err := OpenDatabase(config.DatabaseConfig{
		Driver: "sqlite",
		DSN:    ":memory:",
	})
	if err != nil {
		t.Fatalf("OpenDatabase sqlite: %v", err)
	}
	repo := New(db)
	ctx := context.Background()

	comms, err := repo.ListCommunities(ctx)
	if err != nil || len(comms) < 2 {
		t.Fatalf("expected seeded BGP communities, got %d (err=%v)", len(comms), err)
	}

	// Verify custom LogicalSystem & RoutingInstance dictionary CRUD.
	_, err = repo.UpsertLogicalSystemFromRouter(ctx, "LS-CUSTOM-A", 1, "Custom Logical System")
	if err != nil {
		t.Fatalf("UpsertLogicalSystemFromRouter: %v", err)
	}
	_, err = repo.UpsertRoutingInstanceFromRouter(ctx, "VR-CUSTOM-TRANSIT", "LS-CUSTOM-A", "virtual-router", 1, "Custom VR")
	if err != nil {
		t.Fatalf("UpsertRoutingInstanceFromRouter: %v", err)
	}
	lsList, _ := repo.ListLogicalSystems(ctx)
	riList, _ := repo.ListRoutingInstances(ctx)
	if len(lsList) != 1 || len(riList) != 1 {
		t.Fatalf("expected 1 LS and 1 RI, got ls=%d ri=%d", len(lsList), len(riList))
	}

	// Verify IRR revision rolling pruning (keep 3).
	for i := 1; i <= 5; i++ {
		pfx := fmt.Sprintf("203.0.%d.0/24", i)
		sha := fmt.Sprintf("sha-%d", i)
		_, _, changed, err := repo.SaveValidIRRSnapshot(ctx, 1, 4, "AS64501", 1, pfx, sha, "ok", "", 3)
		if err != nil || !changed {
			t.Fatalf("SaveValidIRRSnapshot #%d: changed=%v err=%v", i, changed, err)
		}
	}
	revs, err := repo.ListIRRRevisions(ctx, 1, 4)
	if err != nil {
		t.Fatalf("ListIRRRevisions: %v", err)
	}
	if len(revs) != 3 {
		t.Fatalf("expected 3 retained IRR revisions, got %d", len(revs))
	}
	if revs[0].VersionNo != 5 || revs[2].VersionNo != 3 {
		t.Fatalf("unexpected version numbers: got %d..%d", revs[0].VersionNo, revs[2].VersionNo)
	}
}
