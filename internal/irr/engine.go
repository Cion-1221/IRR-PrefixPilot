// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>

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

// Engine manages concurrent bgpq4 execution, canonical prefix merging, and triple safety guards.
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
	DefaultServer    string // Optional global IRRd server host[:port] passed to bgpq4 -h ("" = bgpq4 default rr.ntt.net:43)
	DefaultMaxMaskV4 int    // Default IPv4 -m mask length (1-32; fallback 24)
	DefaultMaxMaskV6 int    // Default IPv6 -m mask length (1-128; fallback 48)
	Concurrency      int
	TimeoutSec       int
}

// FetchOutcome represents the evaluated result of a single customer + address family IRR lookup.
type FetchOutcome struct {
	CustomerID         uint64
	CustomerCode       string
	AddressFamily      int
	QueryTarget        string
	EffectiveServer    string
	EffectiveMaxMask   int
	PrefixCount        int
	CanonicalText      string
	SHA256             string
	Status             string // ok | empty_blocked | exceed_limit_blocked | drop_guard_blocked | cmd_error
	BlockedOverwrite   bool   // true for empty_blocked, exceed_limit_blocked, cmd_error
	DropGuardTriggered bool   // true when drop ratio exceeds DropGuardPct (forces manual approval)
	DurationMs         int64
	ErrorMessage       string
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

// FetchCustomer executes bgpq4 for one customer and address family, merges extra static prefixes,
// normalizes/sorts CIDRs, and enforces empty, max-prefix, and drop-ratio safeguards.
func (e *Engine) FetchCustomer(
	ctx context.Context,
	cust *model.Customer,
	af int,
	prevPrefixCount int,
	opts Options,
) FetchOutcome {
	start := time.Now()
	target := ResolveQueryTarget(cust, af)
	out := FetchOutcome{
		CustomerID:    cust.ID,
		CustomerCode:  cust.CustomerCode,
		AddressFamily: af,
		QueryTarget:   target,
	}

	if !targetFormatRe.MatchString(target) {
		out.Status = model.FetchStatusCmdError
		out.BlockedOverwrite = true
		out.ErrorMessage = fmt.Sprintf("invalid IRR query target format %q", target)
		return out
	}

	rawServer := strings.TrimSpace(cust.IRRServer)
	if rawServer == "" {
		rawServer = strings.TrimSpace(opts.DefaultServer)
	}
	serverHost, srvErr := ValidateIRRServerHost(rawServer)
	if srvErr != nil {
		out.Status = model.FetchStatusCmdError
		out.BlockedOverwrite = true
		out.ErrorMessage = srvErr.Error()
		return out
	}
	if serverHost != "" {
		out.EffectiveServer = serverHost
	} else {
		out.EffectiveServer = "rr.ntt.net:43"
	}

	timeout := opts.TimeoutSec
	if timeout <= 0 {
		timeout = 45
	}
	cmdCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	maxMask := ResolveMaxMask(cust, af, opts)
	out.EffectiveMaxMask = maxMask

	var args []string
	if serverHost != "" {
		args = append(args, "-h", serverHost)
	}
	if af == 6 {
		args = append(args, "-6", "-m", strconv.Itoa(maxMask))
	} else {
		args = append(args, "-4", "-m", strconv.Itoa(maxMask))
	}
	if cust.AggregateEnabled {
		args = append(args, "-A")
	}
	args = append(args, "-j", "-l", "ipp_prefixes", target)

	stdout, stderr, runErr := e.runner.Run(cmdCtx, e.bgpq4Path, args...)
	out.DurationMs = time.Since(start).Milliseconds()

	if runErr != nil {
		errDetail := strings.TrimSpace(string(stderr))
		if errDetail == "" {
			errDetail = runErr.Error()
		}
		out.Status = model.FetchStatusCmdError
		out.BlockedOverwrite = true
		out.ErrorMessage = fmt.Sprintf("bgpq4 execution failed: %s", truncateStr(errDetail, 400))
		return out
	}

	irrPrefixes, parseErr := parseBgpq4JSON(stdout)
	if parseErr != nil {
		out.Status = model.FetchStatusCmdError
		out.BlockedOverwrite = true
		out.ErrorMessage = fmt.Sprintf("parse bgpq4 JSON output failed: %v", parseErr)
		return out
	}

	extraPrefixes := parseExtraPrefixesJSON(cust, af)
	combined := make([]string, 0, len(irrPrefixes)+len(extraPrefixes))
	combined = append(combined, irrPrefixes...)
	combined = append(combined, extraPrefixes...)

	normalized, normErr := iputil.NormalizeAndSortPrefixes(combined, af)
	if normErr != nil {
		out.Status = model.FetchStatusCmdError
		out.BlockedOverwrite = true
		out.ErrorMessage = fmt.Sprintf("prefix normalization failed: %v", normErr)
		return out
	}

	// Safeguard 1: Empty result interception
	if len(normalized) == 0 {
		out.Status = model.FetchStatusEmptyBlocked
		out.BlockedOverwrite = true
		out.ErrorMessage = fmt.Sprintf("zero valid prefixes returned for %s (empty safeguard triggered)", target)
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

	canonicalText, sha := iputil.FormatCanonical(normalized)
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

// JobSpec describes one customer + address family lookup job for bounded batch execution.
type JobSpec struct {
	Customer        model.Customer
	AddressFamily   int
	PrevPrefixCount int
}

// FetchBatch executes multiple IRR lookup jobs concurrently using a bounded worker pool.
func (e *Engine) FetchBatch(ctx context.Context, jobs []JobSpec, opts Options) []FetchOutcome {
	if len(jobs) == 0 {
		return nil
	}
	workers := opts.Concurrency
	if workers <= 0 {
		workers = 6
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}

	results := make([]FetchOutcome, len(jobs))
	jobCh := make(chan int, len(jobs))
	for i := range jobs {
		jobCh <- i
	}
	close(jobCh)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range jobCh {
				if ctx.Err() != nil {
					results[idx] = FetchOutcome{
						CustomerID:       jobs[idx].Customer.ID,
						CustomerCode:     jobs[idx].Customer.CustomerCode,
						AddressFamily:    jobs[idx].AddressFamily,
						Status:           model.FetchStatusCmdError,
						BlockedOverwrite: true,
						ErrorMessage:     ctx.Err().Error(),
					}
					continue
				}
				job := jobs[idx]
				results[idx] = e.FetchCustomer(ctx, &job.Customer, job.AddressFamily, job.PrevPrefixCount, opts)
			}
		}()
	}
	wg.Wait()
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
