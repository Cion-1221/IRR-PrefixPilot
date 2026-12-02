// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"irr-prefixpilot/internal/config"
	"irr-prefixpilot/internal/irr"
	"irr-prefixpilot/internal/model"
	"irr-prefixpilot/internal/repository"
	"irr-prefixpilot/internal/routerdriver"
	"irr-prefixpilot/internal/scheduler"
	"irr-prefixpilot/pkg/crypto"
	"irr-prefixpilot/pkg/diff"
	"irr-prefixpilot/pkg/iputil"
	"irr-prefixpilot/pkg/logger"
)

// Service orchestrates business workflows across repository, IRR engine, template engine, router drivers, and scheduler.
type Service struct {
	cfg       *config.Config
	repo      *repository.Repository
	cipher    *crypto.Cipher
	irrEngine *irr.Engine
	drivers   map[string]routerdriver.Driver
	logs      *logger.Manager
	sched     *scheduler.Scheduler
}

// New constructs the central application Service and initializes the dynamic Cron scheduler.
func New(
	cfg *config.Config,
	repo *repository.Repository,
	cipher *crypto.Cipher,
	irrEngine *irr.Engine,
	drivers []routerdriver.Driver,
	logs *logger.Manager,
) (*Service, error) {
	drvMap := make(map[string]routerdriver.Driver, len(drivers))
	for _, d := range drivers {
		drvMap[strings.ToLower(d.Vendor())] = d
	}

	s := &Service{
		cfg:       cfg,
		repo:      repo,
		cipher:    cipher,
		irrEngine: irrEngine,
		drivers:   drvMap,
		logs:      logs,
	}

	ctx := context.Background()
	settingsMap, _ := repo.GetSettingsMap(ctx)
	cronExpr := settingsMap["sync_cron_expr"]
	if cronExpr == "" {
		cronExpr = "0 */2 * * *"
	}
	tz := settingsMap["sync_timezone"]
	if tz == "" {
		tz = "Asia/Hong_Kong"
	}

	// Sync initial dynamic log retention settings into logger manager.
	retDays := repo.GetSettingInt(ctx, "log_retention_days", 30)
	compEnabled := repo.GetSettingBool(ctx, "log_compress_enabled", true)
	logs.UpdatePolicy(retDays, compEnabled)

	sched, err := scheduler.New(cronExpr, tz, s.RunFullPipeline)
	if err != nil {
		// Fallback to safe default schedule if stored DB setting was malformed.
		sched, err = scheduler.New("0 */2 * * *", "UTC", s.RunFullPipeline)
		if err != nil {
			return nil, err
		}
	}
	if prevRuns, rErr := repo.ListPipelineRuns(ctx, "", 1); rErr == nil && len(prevRuns) > 0 {
		lastTime := prevRuns[0].StartedAt
		if prevRuns[0].FinishedAt != nil {
			lastTime = *prevRuns[0].FinishedAt
		}
		sched.SeedLastRun(&lastTime, prevRuns[0].Summary)
	}
	s.sched = sched
	return s, nil
}

// Scheduler exposes the dynamic Cron scheduler instance.
func (s *Service) Scheduler() *scheduler.Scheduler {
	return s.sched
}

// Repo exposes the underlying Repository for read-heavy handlers.
func (s *Service) Repo() *repository.Repository {
	return s.repo
}

// Logs exposes the structured rotating log manager.
func (s *Service) Logs() *logger.Manager {
	return s.logs
}

func (s *Service) getDriver(vendor string) (routerdriver.Driver, error) {
	v := strings.ToLower(strings.TrimSpace(vendor))
	if v == "" {
		v = "junos"
	}
	drv, ok := s.drivers[v]
	if !ok {
		return nil, fmt.Errorf("no router driver registered for vendor %q", v)
	}
	return drv, nil
}

func (s *Service) buildConnSpec(ctx context.Context, rtr *model.Router) (routerdriver.ConnectionSpec, error) {
	sec, err := s.cipher.Decrypt(string(rtr.EncryptedCredential))
	if err != nil {
		return routerdriver.ConnectionSpec{}, err
	}
	srcIP := strings.TrimSpace(rtr.SourceIP)
	if srcIP == "" {
		if settings, sErr := s.repo.GetSettingsMap(ctx); sErr == nil {
			srcIP = strings.TrimSpace(settings["router_default_source_ip"])
		}
	}
	return routerdriver.ConnectionSpec{
		Router:              *rtr,
		DecryptedCredential: sec,
		EffectiveSourceIP:   srcIP,
	}, nil
}

// RunFullPipeline executes the 4-stage synchronization workflow across all enabled routers, customers, and BGP peers,
// streaming IRR snapshot persistence so 1,000-2,000 AS-SETs with 50K+ prefixes run in bounded constant memory.
func (s *Service) RunFullPipeline(ctx context.Context, trigger string) (retSummary string, retErr error) {
	runTraceID := newTraceID()
	start := time.Now()
	s.logs.System.Info("starting synchronization pipeline", "trace_id", runTraceID, "trigger", trigger)

	runRec := &model.PipelineRun{
		TraceID:     runTraceID,
		TriggerType: trigger,
		Status:      model.PipelineStatusRunning,
		StartedAt:   start,
	}
	_ = s.repo.CreatePipelineRun(ctx, runRec)
	defer func() {
		fin := time.Now()
		runRec.FinishedAt = &fin
		runRec.DurationMs = fin.Sub(start).Milliseconds()
		if retErr != nil {
			runRec.Status = model.PipelineStatusFailed
			runRec.Summary = fmt.Sprintf("Failed (%s): %v", trigger, retErr)
		} else {
			runRec.Status = model.PipelineStatusSucceeded
			runRec.Summary = retSummary
		}
		_ = s.repo.FinishPipelineRun(context.Background(), runRec, 200)
	}()

	settings, err := s.repo.GetSettingsMap(ctx)
	if err != nil {
		return "", err
	}
	irrKeep := parsePositiveInt(settings["irr_keep_revisions"], 30)
	rtrKeep := parsePositiveInt(settings["router_keep_revisions"], 30)
	maxLinesPerCommit := parsePositiveInt(settings["router_max_lines_per_commit"], 20000)
	globalAutoApply := strings.EqualFold(strings.TrimSpace(settings["global_auto_apply_enabled"]), "true")
	webhookURL := strings.TrimSpace(settings["webhook_notify_url"])

	irrOpts := irr.Options{
		DefaultServer:      settings["irr_server_host"],
		DefaultMaxMaskV4:   parsePositiveInt(settings["irr_max_mask_v4"], 24),
		DefaultMaxMaskV6:   parsePositiveInt(settings["irr_max_mask_v6"], 48),
		Concurrency:        parsePositiveInt(settings["irr_worker_concurrency"], 6),
		PrivateConcurrency: parsePositiveInt(settings["irr_private_worker_concurrency"], 24),
		TimeoutSec:         parsePositiveInt(settings["irr_cmd_timeout_sec"], 60),
		MaxRetries:         1,
	}

	// === Step 1: Collect live prefix-lists concurrently from all enabled routers ===
	routers, err := s.repo.ListRouters(ctx)
	if err != nil {
		return "", err
	}
	var rtrWG sync.WaitGroup
	for _, rtr := range routers {
		if !rtr.Enabled {
			continue
		}
		rtrCopy := rtr
		rtrWG.Add(1)
		go func() {
			defer rtrWG.Done()
			rtrCtx, rtrCancel := context.WithTimeout(ctx, 90*time.Second)
			defer rtrCancel()
			if _, collectErr := s.CollectRouterPrefixLists(rtrCtx, rtrCopy.ID, "system", rtrKeep); collectErr != nil {
				s.logs.System.Warn("router prefix-list collection failed",
					"trace_id", runTraceID, "router", rtrCopy.Name, "error", collectErr.Error())
			}
		}()
	}
	rtrWG.Wait()

	// === Step 2: Stream concurrent bgpq4 lookups for all enabled IRR Policies & persist snapshots immediately ===
	customers, err := s.repo.ListCustomers(ctx)
	if err != nil {
		return "", err
	}
	policies, err := s.repo.ListIRRPolicies(ctx, 0)
	if err != nil {
		return "", err
	}
	peers, err := s.repo.ListPeers(ctx, repository.PeerFilter{})
	if err != nil {
		return "", err
	}

	type polAFKey struct {
		policyID uint64
		af       int
	}
	type lightOutcome struct {
		BlockedOverwrite   bool
		DropGuardTriggered bool
		Status             string
		ErrorMessage       string
	}

	custEnabled := make(map[uint64]model.Customer, len(customers))
	for _, c := range customers {
		if c.Enabled {
			custEnabled[c.ID] = c
		}
	}
	enabledCustomersCount := len(custEnabled)

	// Ensure every enabled customer has at least its default IRRPolicy initialized.
	hasPolByCust := make(map[uint64]bool, len(customers))
	for _, pol := range policies {
		hasPolByCust[pol.CustomerID] = true
	}
	for custID := range custEnabled {
		if !hasPolByCust[custID] {
			if defPol, dErr := s.repo.GetDefaultIRRPolicyForCustomer(ctx, custID); dErr == nil && defPol != nil {
				policies = append(policies, *defPol)
			}
		}
	}

	// Query both IPv4 (-4) and IPv6 (-6) for every enabled IRRPolicy (even if 0 BGP Peers exist yet)
	// so IRR-only deployments and unified Dual-Stack AS-SETs stay continuously refreshed on Cron ticks.
	activePeerAF := make(map[polAFKey]bool)
	for _, p := range peers {
		if p.Enabled && p.IRRPolicyID > 0 {
			activePeerAF[polAFKey{policyID: p.IRRPolicyID, af: p.AddressFamily}] = true
		}
	}

	prevCountMap := make(map[polAFKey]int)
	var jobs []irr.JobSpec
	for _, pol := range policies {
		if !pol.Enabled {
			continue
		}
		cust, ok := custEnabled[pol.CustomerID]
		if !ok {
			continue
		}
		effCust := pol.ToCustomerConfig(cust)
		for _, af := range []int{4, 6} {
			prevCount := 0
			if snap, _ := s.repo.GetPolicyIRRSnapshot(ctx, cust.ID, pol.ID, af); snap != nil {
				prevCount = snap.PrefixCount
			}
			prevCountMap[polAFKey{policyID: pol.ID, af: af}] = prevCount
			jobs = append(jobs, irr.JobSpec{
				Customer:        effCust,
				PolicyID:        pol.ID,
				PolicyCode:      pol.PolicyCode,
				AddressFamily:   af,
				PrevPrefixCount: prevCount,
			})
		}
	}

	outcomeMap := make(map[polAFKey]lightOutcome, len(jobs))
	blockedCount, snapshotsChanged, snapshotsUnchanged := 0, 0, 0

	batchStats := s.irrEngine.FetchStream(ctx, jobs, irrOpts, func(_ int, oc irr.FetchOutcome) {
		key := polAFKey{policyID: oc.PolicyID, af: oc.AddressFamily}
		outcomeMap[key] = lightOutcome{
			BlockedOverwrite:   oc.BlockedOverwrite,
			DropGuardTriggered: oc.DropGuardTriggered,
			Status:             oc.Status,
			ErrorMessage:       oc.ErrorMessage,
		}
		if oc.BlockedOverwrite {
			_ = s.repo.SaveBlockedPolicyIRRSnapshot(ctx, oc.CustomerID, oc.PolicyID, oc.AddressFamily, oc.QueryTarget, oc.Status, oc.ErrorMessage)
			// Suppress false-positive alerts when an unused address family (no active Peer and no prior prefixes)
			// simply has 0 registered routes in a single-stack policy's AS-SET.
			if oc.Status == model.FetchStatusEmptyBlocked && !activePeerAF[key] && prevCountMap[key] == 0 {
				return
			}
			blockedCount++
			s.logs.PeerSync.Warn("customer IRR policy fetch blocked by safeguard",
				"trace_id", runTraceID,
				"cust", oc.CustomerCode,
				"policy", oc.PolicyCode,
				"af", oc.AddressFamily,
				"target", oc.QueryTarget,
				"status", oc.Status,
				"duration_ms", oc.DurationMs,
				"error", oc.ErrorMessage,
			)
			s.sendWebhookAsync(webhookURL, fmt.Sprintf("[IRR PrefixPilot] Safeguard blocked %s/%s (IPv%d %s): %s",
				oc.CustomerCode, oc.PolicyCode, oc.AddressFamily, oc.QueryTarget, oc.ErrorMessage))
			return
		}

		_, _, changed, saveErr := s.repo.SaveValidPolicyIRRSnapshot(
			ctx, oc.CustomerID, oc.PolicyID, oc.AddressFamily, oc.QueryTarget,
			oc.PrefixCount, oc.CanonicalText, oc.SHA256, oc.Status, oc.ErrorMessage, irrKeep,
		)
		if saveErr != nil {
			s.logs.System.Error("save IRR snapshot failed", "cust", oc.CustomerCode, "policy", oc.PolicyCode, "error", saveErr.Error())
			return
		}
		if changed {
			snapshotsChanged++
		} else {
			snapshotsUnchanged++
		}
	})

	// === Step 3: Evaluate every enabled Peer (bgpq4 SHA256 vs Router actual SHA256) ===
	type routerBatchItem struct {
		peer       model.Peer
		snap       *model.IRRSnapshot
		oldRtrText string
	}
	autoPushQueue := make(map[uint64][]routerBatchItem)
	inSyncCount, driftedCount, pendingCount, autoAppliedCount := 0, 0, 0, 0

	rtrMap := make(map[uint64]model.Router, len(routers))
	for _, rtr := range routers {
		rtrMap[rtr.ID] = rtr
	}

	for _, peer := range peers {
		if !peer.Enabled {
			continue
		}
		cust, ok := custEnabled[peer.CustomerID]
		if !ok {
			continue
		}
		rtr, rtrOK := rtrMap[peer.RouterID]
		if !rtrOK || !rtr.Enabled {
			continue
		}

		peerTraceID := runTraceID + "-" + strconv.FormatUint(peer.ID, 10)
		oc, hasOC := outcomeMap[polAFKey{policyID: peer.IRRPolicyID, af: peer.AddressFamily}]
		if hasOC && oc.BlockedOverwrite {
			_ = s.repo.UpdatePeerSyncStatus(ctx, peer.ID, model.SyncStatusError)
			s.logPeerEvent(peerTraceID, peer, cust, rtr, "irr_blocked", oc.ErrorMessage)
			continue
		}

		snap, err := s.repo.GetPolicyIRRSnapshot(ctx, peer.CustomerID, peer.IRRPolicyID, peer.AddressFamily)
		if err != nil || snap == nil || snap.PrefixCount == 0 {
			_ = s.repo.UpdatePeerSyncStatus(ctx, peer.ID, model.SyncStatusUnknown)
			continue
		}

		rtrState, _ := s.repo.GetRouterPLState(ctx, peer.RouterID, peer.LogicalSystem, peer.PrefixListName)
		rtrExists := rtrState != nil && rtrState.ExistsOnRouter
		rtrSHA := ""
		rtrCanonical := ""
		if rtrExists {
			rtrSHA = rtrState.ContentSHA256
			rtrCanonical = string(rtrState.CanonicalPrefixesText)
		}

		if rtrExists && rtrSHA == snap.ContentSHA256 {
			inSyncCount++
			_ = s.repo.UpdatePeerSyncStatus(ctx, peer.ID, model.SyncStatusInSync)
			s.logPeerEvent(peerTraceID, peer, cust, rtr, "in_sync",
				fmt.Sprintf("SHA256 match (%d prefixes)", snap.PrefixCount))
			continue
		}

		// Diff exists! Branch by peer.SyncMode & drop-guard / global kill-switch.
		d := diff.ComputeUnified("router/"+peer.PrefixListName, "irr/"+peer.PrefixListName, rtrCanonical, string(snap.CanonicalPrefixesText))
		effectiveMode := peer.SyncMode
		if hasOC && oc.DropGuardTriggered && effectiveMode == model.SyncModeAutoApply {
			effectiveMode = model.SyncModeManualApprove
		}
		if effectiveMode == model.SyncModeAutoApply && !globalAutoApply {
			effectiveMode = model.SyncModeObserveOnly
		}

		switch effectiveMode {
		case model.SyncModeObserveOnly:
			driftedCount++
			_ = s.repo.UpdatePeerSyncStatus(ctx, peer.ID, model.SyncStatusDrifted)
			s.logPeerEvent(peerTraceID, peer, cust, rtr, "drifted_observe_only",
				fmt.Sprintf("diff +%d/-%d lines (observe_only)", d.AddedCount, d.RemovedCount))

		case model.SyncModeManualApprove:
			pendingCount++
			_ = s.repo.UpdatePeerSyncStatus(ctx, peer.ID, model.SyncStatusPendingApproval)
			var revID *uint64
			if rev, revErr := s.repo.GetPolicyIRRRevisionByVersion(ctx, cust.ID, peer.IRRPolicyID, peer.AddressFamily, snap.LatestVersionNo); revErr == nil && rev != nil {
				revID = &rev.ID
			}
			task := &model.SyncTask{
				PeerID:              peer.ID,
				CustomerID:          cust.ID,
				RouterID:            rtr.ID,
				LogicalSystem:       peer.LogicalSystem,
				PrefixListName:      peer.PrefixListName,
				AddressFamily:       peer.AddressFamily,
				TriggerType:         trigger,
				SyncMode:            model.SyncModeManualApprove,
				Status:              model.TaskStatusPendingApproval,
				TargetIRRRevisionID: revID,
				TargetPrefixesText:  snap.CanonicalPrefixesText,
				TargetSHA256:        snap.ContentSHA256,
				ExpectedDiffText:    model.LongText(d.Unified),
				AddedCount:          d.AddedCount,
				RemovedCount:        d.RemovedCount,
			}
			_ = s.repo.UpsertPendingSyncTask(ctx, task)
			s.logPeerEvent(peerTraceID, peer, cust, rtr, "pending_approval",
				fmt.Sprintf("created/updated manual approval ticket (+%d/-%d)", d.AddedCount, d.RemovedCount))
			s.sendWebhookAsync(webhookURL, fmt.Sprintf("[IRR PrefixPilot] Pending approval for %s on %s (%s): +%d / -%d prefixes",
				cust.CustomerCode, rtr.Name, peer.PrefixListName, d.AddedCount, d.RemovedCount))

		case model.SyncModeAutoApply:
			autoPushQueue[rtr.ID] = append(autoPushQueue[rtr.ID], routerBatchItem{
				peer:       peer,
				snap:       snap,
				oldRtrText: rtrCanonical,
			})
		}
	}

	// === Step 4: Push deduplicated batches per router via NETCONF replace + commit synchronize ===
	for rtrID, batch := range autoPushQueue {
		rtr := rtrMap[rtrID]
		drv, drvErr := s.getDriver(rtr.Vendor)
		if drvErr != nil {
			continue
		}
		spec, specErr := s.buildConnSpec(ctx, &rtr)
		if specErr != nil {
			for _, item := range batch {
				_ = s.repo.UpdatePeerSyncStatus(ctx, item.peer.ID, model.SyncStatusError)
			}
			continue
		}

		updateItems := make([]routerdriver.PrefixListUpdateItem, 0, len(batch))
		for _, item := range batch {
			updateItems = append(updateItems, routerdriver.PrefixListUpdateItem{
				LogicalSystem:  item.peer.LogicalSystem,
				PrefixListName: item.peer.PrefixListName,
				Prefixes:       iputil.SplitCanonicalLines(string(item.snap.CanonicalPrefixesText)),
			})
		}

		receipt, pushErr := drv.PushPrefixListBatch(ctx, spec, updateItems, maxLinesPerCommit, "irr-prefixpilot auto_apply")
		for _, item := range batch {
			cust := custEnabled[item.peer.CustomerID]
			peerTraceID := runTraceID + "-" + strconv.FormatUint(item.peer.ID, 10)
			d := diff.ComputeUnified("router/"+item.peer.PrefixListName, "irr/"+item.peer.PrefixListName,
				item.oldRtrText, string(item.snap.CanonicalPrefixesText))

			execTask := &model.SyncTask{
				PeerID:             item.peer.ID,
				CustomerID:         item.peer.CustomerID,
				RouterID:           rtr.ID,
				LogicalSystem:      item.peer.LogicalSystem,
				PrefixListName:     item.peer.PrefixListName,
				AddressFamily:      item.peer.AddressFamily,
				TriggerType:        trigger,
				SyncMode:           model.SyncModeAutoApply,
				TargetPrefixesText: item.snap.CanonicalPrefixesText,
				TargetSHA256:       item.snap.ContentSHA256,
				ExpectedDiffText:   model.LongText(d.Unified),
				AddedCount:         d.AddedCount,
				RemovedCount:       d.RemovedCount,
			}

			if pushErr != nil {
				execTask.Status = model.TaskStatusFailed
				execTask.ErrorMessage = truncateErr(pushErr)
				_ = s.repo.CreateSyncTask(ctx, execTask)
				_ = s.repo.UpdatePeerSyncStatus(ctx, item.peer.ID, model.SyncStatusError)
				s.logPeerEvent(peerTraceID, item.peer, cust, rtr, "auto_apply_failed", pushErr.Error())
				continue
			}

			autoAppliedCount++
			now := time.Now()
			_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, &now, "")
			execTask.Status = model.TaskStatusSucceeded
			execTask.CommitDurationMs = receipt.DurationMs
			execTask.CommitReceipt = model.LongText(receipt.CommitLog)
			_ = s.repo.CreateSyncTask(ctx, execTask)

			pfxs := iputil.SplitCanonicalLines(string(item.snap.CanonicalPrefixesText))
			stanza := iputil.RenderJunosPrefixListStanza(item.peer.LogicalSystem, item.peer.PrefixListName, pfxs)
			_, _, _, _ = s.repo.SaveRouterPLState(
				ctx, rtr.ID, item.peer.LogicalSystem, item.peer.PrefixListName,
				true, len(pfxs), string(item.snap.CanonicalPrefixesText), stanza, item.snap.ContentSHA256,
				model.ChangeSourceAutoApply, "system", rtrKeep,
			)
			_ = s.repo.UpdatePeerSyncStatus(ctx, item.peer.ID, model.SyncStatusInSync)
			s.logPeerEvent(peerTraceID, item.peer, cust, rtr, "auto_apply_succeeded",
				fmt.Sprintf("committed +%d/-%d prefixes in %d ms", d.AddedCount, d.RemovedCount, receipt.DurationMs))
		}
	}

	runRec.CustomersTotal = enabledCustomersCount
	runRec.JobsTotal = batchStats.TotalJobs
	runRec.UniqueQueries = batchStats.UniqueQueries
	runRec.SnapshotsChanged = snapshotsChanged
	runRec.SnapshotsUnchanged = snapshotsUnchanged
	runRec.SnapshotsBlocked = blockedCount
	runRec.PeersInSync = inSyncCount
	runRec.PeersAutoApplied = autoAppliedCount
	runRec.PeersPending = pendingCount
	runRec.PeersDrifted = driftedCount

	summary := fmt.Sprintf(
		"Completed (%s) in %s: IRR %d customers (%d changed, %d unchanged, %d blocked) | Peers: %d in-sync, %d auto-applied, %d pending, %d drifted",
		trigger, time.Since(start).Round(time.Millisecond),
		enabledCustomersCount, snapshotsChanged, snapshotsUnchanged, blockedCount,
		inSyncCount, autoAppliedCount, pendingCount, driftedCount,
	)
	s.logs.System.Info("synchronization pipeline finished", "trace_id", runTraceID, "summary", summary)
	return summary, nil
}

func (s *Service) logPeerEvent(traceID string, peer model.Peer, cust model.Customer, rtr model.Router, event, detail string) {
	s.logs.PeerSync.Info(event,
		"trace_id", traceID,
		"peer_id", peer.ID,
		"cust", cust.CustomerCode,
		"router", rtr.Name,
		"lsys", peer.LogicalSystem,
		"vr", peer.RoutingInstance,
		"pl_name", peer.PrefixListName,
		"detail", detail,
	)
}

func (s *Service) sendWebhookAsync(webhookURL, text string) {
	if strings.TrimSpace(webhookURL) == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		body, _ := json.Marshal(map[string]any{
			"text":    text,
			"content": text,
			"msgtype": "text",
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}()
}

// CollectRouterPrefixLists connects to a router via NETCONF, updates router_pl_states, and records external_cli_drift revisions.
func (s *Service) CollectRouterPrefixLists(ctx context.Context, routerID uint64, operator string, keepRevisions int) (int, error) {
	rtr, err := s.repo.GetRouter(ctx, routerID)
	if err != nil {
		return 0, err
	}
	drv, err := s.getDriver(rtr.Vendor)
	if err != nil {
		return 0, err
	}
	spec, err := s.buildConnSpec(ctx, rtr)
	if err != nil {
		return 0, err
	}

	collected, err := drv.CollectPrefixLists(ctx, spec)
	now := time.Now()
	if err != nil {
		_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, nil, truncateErr(err))
		return 0, err
	}
	_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, &now, "")

	if keepRevisions <= 0 {
		keepRevisions = s.repo.GetSettingInt(ctx, "router_keep_revisions", 30)
	}

	for _, item := range collected {
		af := detectListAF(item.PrefixListName, item.RawPrefixes)
		pfxs, normErr := iputil.NormalizeAndSortPrefixes(item.RawPrefixes, af)
		var canonicalText, sha string
		var strList []string
		if normErr == nil {
			canonicalText, sha = iputil.FormatCanonical(pfxs)
			strList = iputil.SplitCanonicalLines(canonicalText)
		} else {
			// Preserve raw lines sorted lexically if router contains non-standard entries
			strList = append([]string(nil), item.RawPrefixes...)
			sort.Strings(strList)
			canonicalText = strings.Join(strList, "\n")
			sha = iputil.ComputeSHA256(canonicalText)
		}
		stanza := iputil.RenderJunosPrefixListStanza(item.LogicalSystem, item.PrefixListName, strList)
		_, _, _, _ = s.repo.SaveRouterPLState(
			ctx, rtr.ID, item.LogicalSystem, item.PrefixListName,
			true, len(strList), canonicalText, stanza, sha,
			model.ChangeSourceExternalCLIDrift, operator, keepRevisions,
		)
	}

	// Refresh sync_status for peers bound to this router.
	peers, _ := s.repo.ListPeers(ctx, repository.PeerFilter{RouterID: rtr.ID})
	for _, p := range peers {
		s.recomputeSinglePeerStatus(ctx, &p)
	}

	return len(collected), nil
}

func (s *Service) recomputeSinglePeerStatus(ctx context.Context, p *model.Peer) {
	if p.RouterID == 0 {
		return
	}
	snap, _ := s.repo.GetPolicyIRRSnapshot(ctx, p.CustomerID, p.IRRPolicyID, p.AddressFamily)
	if snap == nil || snap.PrefixCount == 0 {
		return
	}
	st, _ := s.repo.GetRouterPLState(ctx, p.RouterID, p.LogicalSystem, p.PrefixListName)
	if st != nil && st.ExistsOnRouter && st.ContentSHA256 == snap.ContentSHA256 {
		_ = s.repo.UpdatePeerSyncStatus(ctx, p.ID, model.SyncStatusInSync)
		return
	}
	if p.SyncStatus != model.SyncStatusPendingApproval {
		_ = s.repo.UpdatePeerSyncStatus(ctx, p.ID, model.SyncStatusDrifted)
	}
}

func detectListAF(plName string, raw []string) int {
	if strings.HasSuffix(strings.ToUpper(plName), "-V6") {
		return 6
	}
	for _, r := range raw {
		if strings.Contains(r, ":") {
			return 6
		}
	}
	return 4
}

func newTraceID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func parsePositiveInt(s string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func truncateErr(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 500 {
		return msg[:500]
	}
	return msg
}

// ApproveAndPushTasks approves one or more pending SyncTasks and pushes them grouped by router via NETCONF.
func (s *Service) ApproveAndPushTasks(ctx context.Context, taskIDs []uint64, operator string) (int, error) {
	if len(taskIDs) == 0 {
		return 0, errors.New("no task IDs provided")
	}
	maxLines := s.repo.GetSettingInt(ctx, "router_max_lines_per_commit", 20000)
	rtrKeep := s.repo.GetSettingInt(ctx, "router_keep_revisions", 30)

	byRouter := make(map[uint64][]*model.SyncTask)
	for _, id := range taskIDs {
		t, err := s.repo.GetSyncTask(ctx, id)
		if err != nil {
			return 0, err
		}
		if t.Status != model.TaskStatusPendingApproval && t.Status != model.TaskStatusFailed {
			continue
		}
		byRouter[t.RouterID] = append(byRouter[t.RouterID], t)
	}

	succeeded := 0
	var firstErr error

	for rtrID, tasks := range byRouter {
		rtr, err := s.repo.GetRouter(ctx, rtrID)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		drv, err := s.getDriver(rtr.Vendor)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		spec, err := s.buildConnSpec(ctx, rtr)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		items := make([]routerdriver.PrefixListUpdateItem, 0, len(tasks))
		now := time.Now()
		for _, t := range tasks {
			t.Status = model.TaskStatusRunning
			t.ApprovedBy = operator
			t.ApprovedAt = &now
			_ = s.repo.UpdateSyncTask(ctx, t)

			items = append(items, routerdriver.PrefixListUpdateItem{
				LogicalSystem:  t.LogicalSystem,
				PrefixListName: t.PrefixListName,
				Prefixes:       iputil.SplitCanonicalLines(string(t.TargetPrefixesText)),
			})
		}

		receipt, pushErr := drv.PushPrefixListBatch(ctx, spec, items, maxLines, "irr-prefixpilot approved by "+operator)
		for _, t := range tasks {
			peer, _ := s.repo.GetPeer(ctx, t.PeerID)
			cust, _ := s.repo.GetCustomer(ctx, t.CustomerID)
			traceID := newTraceID()

			if pushErr != nil {
				t.Status = model.TaskStatusFailed
				t.ErrorMessage = truncateErr(pushErr)
				_ = s.repo.UpdateSyncTask(ctx, t)
				_ = s.repo.UpdatePeerSyncStatus(ctx, t.PeerID, model.SyncStatusError)
				if peer != nil && cust != nil {
					s.logPeerEvent(traceID, *peer, *cust, *rtr, "manual_approve_failed", pushErr.Error())
				}
				if firstErr == nil {
					firstErr = pushErr
				}
				continue
			}

			succeeded++
			_ = s.repo.UpdateRouterHealth(ctx, rtr.ID, &now, "")
			t.Status = model.TaskStatusSucceeded
			t.CommitDurationMs = receipt.DurationMs
			t.CommitReceipt = model.LongText(receipt.CommitLog)
			t.ErrorMessage = ""
			_ = s.repo.UpdateSyncTask(ctx, t)

			pfxs := iputil.SplitCanonicalLines(string(t.TargetPrefixesText))
			stanza := iputil.RenderJunosPrefixListStanza(t.LogicalSystem, t.PrefixListName, pfxs)
			_, _, _, _ = s.repo.SaveRouterPLState(
				ctx, rtr.ID, t.LogicalSystem, t.PrefixListName,
				true, len(pfxs), string(t.TargetPrefixesText), stanza, t.TargetSHA256,
				model.ChangeSourceManualApprove, operator, rtrKeep,
			)
			_ = s.repo.UpdatePeerSyncStatus(ctx, t.PeerID, model.SyncStatusInSync)
			if peer != nil && cust != nil {
				s.logPeerEvent(traceID, *peer, *cust, *rtr, "manual_approve_succeeded",
					fmt.Sprintf("approved by %s; committed %d prefixes in %d ms", operator, len(pfxs), receipt.DurationMs))
			}
		}
	}

	return succeeded, firstErr
}
