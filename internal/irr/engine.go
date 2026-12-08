// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package irr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"irr-prefixpilot/internal/model"
	"irr-prefixpilot/pkg/iputil"
)

var (
	targetFormatRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_-]{0,126}$`)
	hostFormatRe   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,110}[A-Za-z0-9])?$`)

	publicIRRDomains = []string{
		"rr.ntt.net",
		"whois.radb.net",
		"radb.net",
		"rr.level3.net",
		"whois.altdb.net",
		"altdb.net",
		"rr.arin.net",
		"whois.arin.net",
		"whois.ripe.net",
		"rr.apnic.net",
		"whois.apnic.net",
		"rr.lacnic.net",
		"rr.afrinic.net",
		"irr.bboi.net",
		"whois.bgpmon.net",
		"tc.net",
	}
)

// CommandRunner abstracts subprocess execution so unit tests can mock bgpq4 deterministically.
type CommandRunner interface {
	Run(ctx context.Context, bin string, args ...string) ([]byte, []byte, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, bin string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

// Engine manages concurrent bgpq4 execution, query deduplication, canonical prefix merging, and triple safety guards.
type Engine struct {
	bgpq4Path string
	runner    CommandRunner
}

// NewEngine creates a new IRR Engine using the system bgpq4 binary path (or a custom CommandRunner if non-nil).
func NewEngine(bgpq4Path string, runner CommandRunner) *Engine {
	if strings.TrimSpace(bgpq4Path) == "" {
		bgpq4Path = "/usr/bin/bgpq4"
	}
	if runner == nil {
		runner = execRunner{}
	}
	return &Engine{
		bgpq4Path: bgpq4Path,
		runner:    runner,
	}
}

// Options holds runtime IRR query parameters loaded from dynamic system_settings.
type Options struct {
	DefaultServer      string // Optional global IRRd server host[:port] passed to bgpq4 -h ("" = bgpq4 default rr.ntt.net:43)
	DefaultMaxMaskV4   int    // Default IPv4 -m mask length (1-32; fallback 24)
	DefaultMaxMaskV6   int    // Default IPv6 -m mask length (1-128; fallback 48)
	Concurrency        int    // Max concurrent bgpq4 workers per public IRRd server (default 6)
	PrivateConcurrency int    // Max concurrent bgpq4 workers per self-hosted/private IRRd server (fallback to Concurrency if <= 0)
	TimeoutSec         int    // Per-command timeout in seconds (default 60)
	MaxRetries         int    // Automatic retries on transient bgpq4 execution/network failures (0 = single attempt)
}

// BatchStats reports job and deduplicated query execution counts for a FetchStream batch.
type BatchStats struct {
	TotalJobs     int
	UniqueQueries int
}

// FetchOutcome represents the evaluated result of a single customer/policy + address family IRR lookup.
type FetchOutcome struct {
	CustomerID         uint64
	PolicyID           uint64
	PolicyCode         string
	CustomerCode       string
	AddressFamily      int
	QueryTarget        string
	EffectiveServer    string
	EffectiveMaxMask   int
	PrefixCount        int
	CanonicalText      string `json:"-"`
	SHA256             string
	Status             string // ok | empty_blocked | exceed_limit_blocked | drop_guard_blocked | cmd_error
	BlockedOverwrite   bool   // true for empty_blocked, exceed_limit_blocked, cmd_error
	DropGuardTriggered bool   // true when drop ratio exceeds DropGuardPct (forces manual approval)
	DurationMs         int64
	ErrorMessage       string
}

// IsPublicIRRServer returns true when the target IRRd endpoint is a shared public registry
// (such as rr.ntt.net, whois.radb.net, RIPE, ARIN, APNIC, etc.) that requires conservative TCP concurrency,
// and false for private IP addresses or custom self-hosted IRRd instances.
func IsPublicIRRServer(rawHost string) bool {
	s := strings.TrimSpace(rawHost)
	if s == "" {
		return true // Empty uses bgpq4 built-in default rr.ntt.net:43
	}
	host := s
	if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" || host == "localhost" {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			return false
		}
		return false
	}
	for _, pub := range publicIRRDomains {
		if host == pub || strings.HasSuffix(host, "."+pub) {
			return true
		}
	}
	return false
}

// ResolveMaxMask returns the effective `bgpq4 -m` mask length for a customer and address family,
// prioritizing per-customer overrides over global settings (defaulting to 24 for IPv4 and 48 for IPv6).
func ResolveMaxMask(cust *model.Customer, af int, opts Options) int {
	if af == 6 {
		if cust != nil && cust.MaxMaskV6 >= 1 && cust.MaxMaskV6 <= 128 {
			return cust.MaxMaskV6
		}
		if opts.DefaultMaxMaskV6 >= 1 && opts.DefaultMaxMaskV6 <= 128 {
			return opts.DefaultMaxMaskV6
		}
		return 48
	}
	if cust != nil && cust.MaxMaskV4 >= 1 && cust.MaxMaskV4 <= 32 {
		return cust.MaxMaskV4
	}
	if opts.DefaultMaxMaskV4 >= 1 && opts.DefaultMaxMaskV4 <= 32 {
		return opts.DefaultMaxMaskV4
	}
	return 24
}

// ValidateIRRServerHost validates and normalizes an optional IRRd server endpoint (`host` or `host:port`) for `bgpq4 -h`.
// An empty string is valid and instructs bgpq4 to use its built-in default (`rr.ntt.net:43`).
func ValidateIRRServerHost(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if len(s) > 128 || strings.HasPrefix(s, "-") || strings.ContainsAny(s, " \t\r\n") {
		return "", fmt.Errorf("invalid IRRd server address %q", raw)
	}
	if host, portStr, err := net.SplitHostPort(s); err == nil {
		portNum, pErr := strconv.Atoi(portStr)
		if pErr != nil || portNum < 1 || portNum > 65535 {
			return "", fmt.Errorf("invalid IRRd port %q (must be 1-65535)", portStr)
		}
		if ip, ipErr := netip.ParseAddr(host); ipErr == nil {
			return net.JoinHostPort(ip.Unmap().String(), strconv.Itoa(portNum)), nil
		}
		if hostFormatRe.MatchString(host) {
			return net.JoinHostPort(host, strconv.Itoa(portNum)), nil
		}
		return "", fmt.Errorf("invalid IRRd host %q", host)
	}
	if ip, ipErr := netip.ParseAddr(s); ipErr == nil {
		return ip.Unmap().String(), nil
	}
	if hostFormatRe.MatchString(s) {
		return s, nil
	}
	return "", fmt.Errorf("invalid IRRd server address %q: expected host or host:port (e.g. rr.ntt.net, 10.20.1.50, or 10.20.1.50:8043)", raw)
}

// ProbeIRRdServer tests TCP connectivity and sends the standard IRRd `!v` version query to verify a self-hosted or public IRRd server.
func ProbeIRRdServer(ctx context.Context, rawHost string, timeout time.Duration) (string, error) {
	norm, err := ValidateIRRServerHost(rawHost)
	if err != nil {
		return "", err
	}
	dialAddr := "rr.ntt.net:43"
	if norm != "" {
		if _, _, splitErr := net.SplitHostPort(norm); splitErr == nil {
			dialAddr = norm
		} else {
			dialAddr = net.JoinHostPort(norm, "43")
		}
	}
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", dialAddr)
	if err != nil {
		return "", fmt.Errorf("connect to IRRd %s failed: %w", dialAddr, err)
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = conn.Write([]byte("!v\n"))
	buf := make([]byte, 256)
	n, _ := conn.Read(buf)
	banner := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(string(buf[:n]), "\r", " "), "\n", " "))
	if banner != "" {
		return fmt.Sprintf("Connected to IRRd %s | %s", dialAddr, truncateStr(banner, 120)), nil
	}
	return fmt.Sprintf("Connected to IRRd %s (TCP port reachable)", dialAddr), nil
}

// ResolveQueryTarget determines the IRR object to query for IPv4 (af=4) or IPv6 (af=6),
// supporting separate or identical IPv4/IPv6 AS-SETs, single dual-stack ASN, or separate IPv4 & IPv6 ASNs.
func ResolveQueryTarget(cust *model.Customer, af int) string {
	if af == 6 {
		if t := strings.TrimSpace(cust.AsSetV6); t != "" {
			return t
		}
		// If customer uses a dedicated IPv6 ASN and left AsSetV6 blank, query AS<ASNV6> directly.
		if cust.ASNV6 > 0 && cust.ASNV6 != cust.ASN {
			return fmt.Sprintf("AS%d", cust.ASNV6)
		}
		if t := strings.TrimSpace(cust.AsSetV4); t != "" {
			return t
		}
		return fmt.Sprintf("AS%d", cust.EffectiveASN(6))
	}
	if t := strings.TrimSpace(cust.AsSetV4); t != "" {
		return t
	}
	return fmt.Sprintf("AS%d", cust.EffectiveASN(4))
}

type rawQueryKey struct {
	serverHost       string
	effectiveServer  string
	af               int
	target           string
	maxMask          int
	aggregateEnabled bool
}

type rawQueryResult struct {
	irrPrefixes []string
	durationMs  int64
	errMsg      string
	// Lazily shared canonicalization when customers have no extra static prefixes
	sharedOnce          sync.Once
	sharedNormalized    []netip.Prefix
	sharedCanonicalText string
	sharedSHA256        string
	sharedNormErr       error
}

func (e *Engine) executeRawQuery(ctx context.Context, q rawQueryKey, opts Options) rawQueryResult {
	timeout := opts.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}
	retries := opts.MaxRetries
	if retries < 0 {
		retries = 0
	}
	if retries > 3 {
		retries = 3
	}

	var args []string
	if q.serverHost != "" {
		args = append(args, "-h", q.serverHost)
	}
	if q.af == 6 {
		args = append(args, "-6", "-m", strconv.Itoa(q.maxMask))
	} else {
		args = append(args, "-4", "-m", strconv.Itoa(q.maxMask))
	}
	if q.aggregateEnabled {
		args = append(args, "-A")
	}
	args = append(args, "-j", "-l", "ipp_prefixes", q.target)

	start := time.Now()
	var stdout, stderr []byte
	var runErr error

	for attempt := 0; attempt <= retries; attempt++ {
		if ctx.Err() != nil {
			return rawQueryResult{
				durationMs: time.Since(start).Milliseconds(),
				errMsg:     ctx.Err().Error(),
			}
		}
		if attempt > 0 {
			backoff := time.Duration(attempt*400) * time.Millisecond
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return rawQueryResult{
					durationMs: time.Since(start).Milliseconds(),
					errMsg:     ctx.Err().Error(),
				}
			case <-timer.C:
			}
		}

		cmdCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
		stdout, stderr, runErr = e.runner.Run(cmdCtx, e.bgpq4Path, args...)
		cancel()
		if runErr == nil {
			break
		}
	}

	durationMs := time.Since(start).Milliseconds()
	if runErr != nil {
		errDetail := strings.TrimSpace(string(stderr))
		if errDetail == "" {
			errDetail = runErr.Error()
		}
		return rawQueryResult{
			durationMs: durationMs,
			errMsg:     fmt.Sprintf("bgpq4 execution failed: %s", truncateStr(errDetail, 400)),
		}
	}

	irrPrefixes, parseErr := parseBgpq4JSON(stdout)
	if parseErr != nil {
		return rawQueryResult{
			durationMs: durationMs,
			errMsg:     fmt.Sprintf("parse bgpq4 JSON output failed: %v", parseErr),
		}
	}
	return rawQueryResult{
		irrPrefixes: irrPrefixes,
		durationMs:  durationMs,
	}
}

func evaluateJobOutcome(cust *model.Customer, af int, prevPrefixCount int, q rawQueryKey, raw *rawQueryResult) FetchOutcome {
	out := FetchOutcome{
		CustomerID:       cust.ID,
		CustomerCode:     cust.CustomerCode,
		AddressFamily:    af,
		QueryTarget:      q.target,
		EffectiveServer:  q.effectiveServer,
		EffectiveMaxMask: q.maxMask,
		DurationMs:       raw.durationMs,
	}

	if raw.errMsg != "" {
		out.Status = model.FetchStatusCmdError
		out.BlockedOverwrite = true
		out.ErrorMessage = raw.errMsg
		return out
	}

	extraPrefixes := parseExtraPrefixesJSON(cust, af)
	var normalized []netip.Prefix
	var canonicalText, sha string

	if len(extraPrefixes) == 0 {
		raw.sharedOnce.Do(func() {
			raw.sharedNormalized, raw.sharedNormErr = iputil.NormalizeAndSortPrefixes(raw.irrPrefixes, af)
			if raw.sharedNormErr == nil && len(raw.sharedNormalized) > 0 {
				raw.sharedCanonicalText, raw.sharedSHA256 = iputil.FormatCanonical(raw.sharedNormalized)
			}
		})
		if raw.sharedNormErr != nil {
			out.Status = model.FetchStatusCmdError
			out.BlockedOverwrite = true
			out.ErrorMessage = fmt.Sprintf("prefix normalization failed: %v", raw.sharedNormErr)
			return out
		}
		normalized = raw.sharedNormalized
		canonicalText = raw.sharedCanonicalText
		sha = raw.sharedSHA256
	} else {
		combined := make([]string, 0, len(raw.irrPrefixes)+len(extraPrefixes))
		combined = append(combined, raw.irrPrefixes...)
		combined = append(combined, extraPrefixes...)
		var normErr error
		normalized, normErr = iputil.NormalizeAndSortPrefixes(combined, af)
		if normErr != nil {
			out.Status = model.FetchStatusCmdError
			out.BlockedOverwrite = true
			out.ErrorMessage = fmt.Sprintf("prefix normalization failed: %v", normErr)
			return out
		}
		if len(normalized) > 0 {
			canonicalText, sha = iputil.FormatCanonical(normalized)
		}
	}

	// Safeguard 1: Empty result interception
	if len(normalized) == 0 {
		out.Status = model.FetchStatusEmptyBlocked
		out.BlockedOverwrite = true
		out.ErrorMessage = fmt.Sprintf("zero valid prefixes returned for %s (empty safeguard triggered)", q.target)
		return out
	}

	// Safeguard 2: Per-customer ceiling interception
	maxLimit := cust.MaxPrefixesV4
	if af == 6 {
		maxLimit = cust.MaxPrefixesV6
	}
	if maxLimit > 0 && len(normalized) > maxLimit {
		out.PrefixCount = len(normalized)
		out.Status = model.FetchStatusExceedLimitBlocked
		out.BlockedOverwrite = true
		out.ErrorMessage = fmt.Sprintf("prefix count %d exceeds customer ceiling %d", len(normalized), maxLimit)
		return out
	}

	out.PrefixCount = len(normalized)
	out.CanonicalText = canonicalText
	out.SHA256 = sha
	out.Status = model.FetchStatusOK

	// Safeguard 3: Drop-ratio guard (intercepts auto_apply -> forces manual approval if drop >= DropGuardPct)
	if prevPrefixCount >= 100 && cust.DropGuardPct > 0 && len(normalized) < prevPrefixCount {
		dropRatio := float64(prevPrefixCount-len(normalized)) * 100.0 / float64(prevPrefixCount)
		if dropRatio >= float64(cust.DropGuardPct) {
			out.Status = model.FetchStatusDropGuardBlocked
			out.DropGuardTriggered = true
			out.ErrorMessage = fmt.Sprintf(
				"sudden prefix drop %.1f%% (%d -> %d) exceeds drop guard %d%%; auto-apply intercepted for manual review",
				math.Round(dropRatio*10)/10, prevPrefixCount, len(normalized), cust.DropGuardPct,
			)
		}
	}

	return out
}

func buildJobQueryKey(cust *model.Customer, af int, opts Options) (rawQueryKey, *FetchOutcome) {
	target := ResolveQueryTarget(cust, af)
	if !targetFormatRe.MatchString(target) {
		return rawQueryKey{}, &FetchOutcome{
			CustomerID:       cust.ID,
			CustomerCode:     cust.CustomerCode,
			AddressFamily:    af,
			QueryTarget:      target,
			Status:           model.FetchStatusCmdError,
			BlockedOverwrite: true,
			ErrorMessage:     fmt.Sprintf("invalid IRR query target format %q", target),
		}
	}

	rawServer := strings.TrimSpace(cust.IRRServer)
	if rawServer == "" {
		rawServer = strings.TrimSpace(opts.DefaultServer)
	}
	serverHost, srvErr := ValidateIRRServerHost(rawServer)
	if srvErr != nil {
		return rawQueryKey{}, &FetchOutcome{
			CustomerID:       cust.ID,
			CustomerCode:     cust.CustomerCode,
			AddressFamily:    af,
			QueryTarget:      target,
			Status:           model.FetchStatusCmdError,
			BlockedOverwrite: true,
			ErrorMessage:     srvErr.Error(),
		}
	}
	effectiveServer := "rr.ntt.net:43"
	if serverHost != "" {
		effectiveServer = serverHost
	}
	maxMask := ResolveMaxMask(cust, af, opts)

	return rawQueryKey{
		serverHost:       serverHost,
		effectiveServer:  effectiveServer,
		af:               af,
		target:           target,
		maxMask:          maxMask,
		aggregateEnabled: cust.AggregateEnabled,
	}, nil
}

// FetchCustomer executes bgpq4 for one customer and address family, merges extra static prefixes,
// normalizes/sorts CIDRs, and enforces empty, max-prefix, and drop-ratio safeguards.
func (e *Engine) FetchCustomer(
	ctx context.Context,
	cust *model.Customer,
	af int,
	prevPrefixCount int,
	opts Options,
) FetchOutcome {
	qKey, invalidOut := buildJobQueryKey(cust, af, opts)
	if invalidOut != nil {
		return *invalidOut
	}
	raw := e.executeRawQuery(ctx, qKey, opts)
	return evaluateJobOutcome(cust, af, prevPrefixCount, qKey, &raw)
}

// JobSpec describes one customer/policy + address family lookup job for bounded batch execution.
type JobSpec struct {
	Customer        model.Customer
	PolicyID        uint64
	PolicyCode      string
	AddressFamily   int
	PrevPrefixCount int
}

type indexedJob struct {
	index int
	spec  JobSpec
}

type queryGroup struct {
	key  rawQueryKey
	jobs []indexedJob
}

// FetchStream executes IRR lookup jobs with:
//  1. In-batch raw bgpq4 query deduplication across identical (IRRd server, AF, target, -m, -A) tuples.
//  2. Dual-tier per-host concurrency semaphores separating Public IRRd servers (opts.Concurrency, default 6)
//     from Self-Hosted / Private IRRd servers (opts.PrivateConcurrency, fallback opts.Concurrency).
//  3. Streaming per-job delivery via `onResult(idx, outcome)` so callers can persist 50K-prefix snapshots
//     immediately and discard `CanonicalText` without holding gigabytes in RAM.
func (e *Engine) FetchStream(
	ctx context.Context,
	jobs []JobSpec,
	opts Options,
	onResult func(jobIndex int, outcome FetchOutcome),
) BatchStats {
	stats := BatchStats{TotalJobs: len(jobs)}
	if len(jobs) == 0 {
		return stats
	}

	publicWorkers := opts.Concurrency
	if publicWorkers <= 0 {
		publicWorkers = 6
	}
	if publicWorkers > 64 {
		publicWorkers = 64
	}
	privateWorkers := opts.PrivateConcurrency
	if privateWorkers <= 0 {
		privateWorkers = publicWorkers
	}
	if privateWorkers > 128 {
		privateWorkers = 128
	}

	var cbMu sync.Mutex
	emit := func(idx int, oc FetchOutcome) {
		if onResult == nil {
			return
		}
		cbMu.Lock()
		onResult(idx, oc)
		cbMu.Unlock()
	}

	groupIndex := make(map[rawQueryKey]int)
	var groups []queryGroup
	hostSems := make(map[string]chan struct{})

	for i, job := range jobs {
		qKey, invalidOut := buildJobQueryKey(&job.Customer, job.AddressFamily, opts)
		if invalidOut != nil {
			invalidOut.PolicyID = job.PolicyID
			invalidOut.PolicyCode = job.PolicyCode
			emit(i, *invalidOut)
			continue
		}
		gIdx, exists := groupIndex[qKey]
		if !exists {
			gIdx = len(groups)
			groupIndex[qKey] = gIdx
			groups = append(groups, queryGroup{key: qKey})
			if _, hasSem := hostSems[qKey.effectiveServer]; !hasSem {
				limit := privateWorkers
				if IsPublicIRRServer(qKey.effectiveServer) {
					limit = publicWorkers
				}
				hostSems[qKey.effectiveServer] = make(chan struct{}, limit)
			}
		}
		groups[gIdx].jobs = append(groups[gIdx].jobs, indexedJob{index: i, spec: job})
	}

	stats.UniqueQueries = len(groups)
	if len(groups) == 0 {
		return stats
	}

	maxPool := publicWorkers
	if privateWorkers > maxPool {
		maxPool = privateWorkers
	}
	if maxPool < 16 && len(hostSems) > 1 {
		// Allow distinct IRRd hosts to make independent progress up to their respective per-host semaphores.
		sumCap := 0
		for _, sem := range hostSems {
			sumCap += cap(sem)
		}
		if sumCap > maxPool {
			maxPool = sumCap
		}
	}
	if maxPool > 128 {
		maxPool = 128
	}
	if maxPool > len(groups) {
		maxPool = len(groups)
	}

	grpCh := make(chan int, len(groups))
	for gIdx := range groups {
		grpCh <- gIdx
	}
	close(grpCh)

	var wg sync.WaitGroup
	wg.Add(maxPool)
	for w := 0; w < maxPool; w++ {
		go func() {
			defer wg.Done()
			for gIdx := range grpCh {
				grp := groups[gIdx]
				if ctx.Err() != nil {
					for _, ij := range grp.jobs {
						emit(ij.index, FetchOutcome{
							CustomerID:       ij.spec.Customer.ID,
							PolicyID:         ij.spec.PolicyID,
							PolicyCode:       ij.spec.PolicyCode,
							CustomerCode:     ij.spec.Customer.CustomerCode,
							AddressFamily:    ij.spec.AddressFamily,
							QueryTarget:      grp.key.target,
							EffectiveServer:  grp.key.effectiveServer,
							EffectiveMaxMask: grp.key.maxMask,
							Status:           model.FetchStatusCmdError,
							BlockedOverwrite: true,
							ErrorMessage:     ctx.Err().Error(),
						})
					}
					continue
				}

				sem := hostSems[grp.key.effectiveServer]
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					for _, ij := range grp.jobs {
						emit(ij.index, FetchOutcome{
							CustomerID:       ij.spec.Customer.ID,
							PolicyID:         ij.spec.PolicyID,
							PolicyCode:       ij.spec.PolicyCode,
							CustomerCode:     ij.spec.Customer.CustomerCode,
							AddressFamily:    ij.spec.AddressFamily,
							QueryTarget:      grp.key.target,
							EffectiveServer:  grp.key.effectiveServer,
							EffectiveMaxMask: grp.key.maxMask,
							Status:           model.FetchStatusCmdError,
							BlockedOverwrite: true,
							ErrorMessage:     ctx.Err().Error(),
						})
					}
					continue
				}

				raw := e.executeRawQuery(ctx, grp.key, opts)
				<-sem

				for _, ij := range grp.jobs {
					oc := evaluateJobOutcome(&ij.spec.Customer, ij.spec.AddressFamily, ij.spec.PrevPrefixCount, grp.key, &raw)
					oc.PolicyID = ij.spec.PolicyID
					oc.PolicyCode = ij.spec.PolicyCode
					emit(ij.index, oc)
				}
			}
		}()
	}
	wg.Wait()
	return stats
}

// FetchBatch executes multiple IRR lookup jobs concurrently and returns outcomes in input order.
func (e *Engine) FetchBatch(ctx context.Context, jobs []JobSpec, opts Options) []FetchOutcome {
	if len(jobs) == 0 {
		return nil
	}
	results := make([]FetchOutcome, len(jobs))
	e.FetchStream(ctx, jobs, opts, func(idx int, oc FetchOutcome) {
		results[idx] = oc
	})
	return results
}

type bgpq4Entry struct {
	Prefix string `json:"prefix"`
}

func parseBgpq4JSON(raw []byte) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty stdout from bgpq4")
	}
	var payload map[string][]bgpq4Entry
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, err
	}
	var out []string
	for _, list := range payload {
		for _, item := range list {
			if strings.TrimSpace(item.Prefix) != "" {
				out = append(out, strings.TrimSpace(item.Prefix))
			}
		}
	}
	return out, nil
}

func parseExtraPrefixesJSON(cust *model.Customer, af int) []string {
	raw := string(cust.ExtraPrefixesV4JSON)
	if af == 6 {
		raw = string(cust.ExtraPrefixesV6JSON)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil
	}
	return list
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
