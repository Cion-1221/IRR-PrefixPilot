// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package logger

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const dateLayout = "2006-01-02"

// Clock abstracts current time retrieval for deterministic testing.
type Clock func() time.Time

// DailyRotateWriter implements an io.WriteCloser that always writes active logs to
// `<baseName>.log`, rotates at midnight to `<baseName>.log.YYYY-MM-DD`, optionally
// compresses archives to `<baseName>.log.YYYY-MM-DD.gz` asynchronously, and prunes
// expired archives older than retentionDays.
type DailyRotateWriter struct {
	mu          sync.Mutex
	dir         string
	baseName    string // e.g., "peer-sync" or "system"
	activePath  string // e.g., "/var/log/irr-prefixpilot/peer-sync.log"
	currentDate string // "YYYY-MM-DD"
	file        *os.File
	clock       Clock

	retentionDays   atomic.Int32
	compressEnabled atomic.Bool
	wg              sync.WaitGroup
}

// NewDailyRotateWriter creates or opens `<dir>/<baseName>.log` for daily rotation.
func NewDailyRotateWriter(dir, baseName string, retentionDays int, compress bool, clock Clock) (*DailyRotateWriter, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log dir %s: %w", dir, err)
	}
	if clock == nil {
		clock = time.Now
	}
	if retentionDays < 1 {
		retentionDays = 30
	}

	w := &DailyRotateWriter{
		dir:        dir,
		baseName:   baseName,
		activePath: filepath.Join(dir, baseName+".log"),
		clock:      clock,
	}
	w.retentionDays.Store(int32(retentionDays))
	w.compressEnabled.Store(compress)

	now := w.clock()
	// Check if an existing active file belongs to a previous day by modtime.
	if info, err := os.Stat(w.activePath); err == nil && info.Size() > 0 {
		modDate := info.ModTime().In(now.Location()).Format(dateLayout)
		today := now.Format(dateLayout)
		if modDate != today {
			_ = w.rotateLocked(modDate)
		}
	}

	if err := w.openActiveLocked(now.Format(dateLayout)); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *DailyRotateWriter) openActiveLocked(dateStr string) error {
	f, err := os.OpenFile(w.activePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return fmt.Errorf("open active log %s: %w", w.activePath, err)
	}
	w.file = f
	w.currentDate = dateStr
	return nil
}

// Write writes bytes to `<baseName>.log`, automatically rotating when the date changes.
func (w *DailyRotateWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	today := w.clock().Format(dateLayout)
	if today != w.currentDate {
		prevDate := w.currentDate
		if err := w.rotateLocked(prevDate); err != nil {
			// Best effort reopen if rotation failed so logging does not crash the app.
			if w.file == nil {
				_ = w.openActiveLocked(today)
			}
		} else {
			if err := w.openActiveLocked(today); err != nil {
				return 0, err
			}
		}
	}

	if w.file == nil {
		if err := w.openActiveLocked(today); err != nil {
			return 0, err
		}
	}
	return w.file.Write(p)
}

// RotateForTest forces a rotation check using the current clock value.
func (w *DailyRotateWriter) RotateForTest() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	today := w.clock().Format(dateLayout)
	if today == w.currentDate {
		return nil
	}
	prevDate := w.currentDate
	if err := w.rotateLocked(prevDate); err != nil {
		return err
	}
	return w.openActiveLocked(today)
}

func (w *DailyRotateWriter) rotateLocked(archiveDate string) error {
	if w.file != nil {
		_ = w.file.Sync()
		_ = w.file.Close()
		w.file = nil
	}

	info, err := os.Stat(w.activePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Size() == 0 {
		return nil
	}

	rotatedPath := fmt.Sprintf("%s.%s", w.activePath, archiveDate)
	// Avoid clobbering if an archive for the same date already exists.
	if _, err := os.Stat(rotatedPath); err == nil {
		rotatedPath = fmt.Sprintf("%s.%s.%d", w.activePath, archiveDate, time.Now().UnixNano())
	} else if _, errGz := os.Stat(rotatedPath + ".gz"); errGz == nil {
		rotatedPath = fmt.Sprintf("%s.%s.%d", w.activePath, archiveDate, time.Now().UnixNano())
	}

	if err := os.Rename(w.activePath, rotatedPath); err != nil {
		return fmt.Errorf("rename %s to %s: %w", w.activePath, rotatedPath, err)
	}

	compress := w.compressEnabled.Load()
	w.wg.Add(1)
	go func(src string, doCompress bool) {
		defer w.wg.Done()
		if doCompress {
			_ = compressLogFile(src)
		}
		w.PruneExpired()
	}(rotatedPath, compress)

	return nil
}

func compressLogFile(srcPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}

	dstPath := srcPath + ".gz"
	tmpPath := dstPath + ".tmp"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		_ = in.Close()
		return err
	}

	gzWriter, err := gzip.NewWriterLevel(out, gzip.BestSpeed)
	if err != nil {
		_ = out.Close()
		_ = in.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	gzWriter.Name = filepath.Base(srcPath)
	gzWriter.ModTime = time.Now()

	_, copyErr := io.Copy(gzWriter, in)
	closeGzErr := gzWriter.Close()
	syncErr := out.Sync()
	closeOutErr := out.Close()
	_ = in.Close()

	if copyErr != nil || closeGzErr != nil || syncErr != nil || closeOutErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("compress %s failed", srcPath)
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Remove(srcPath)
}

// UpdatePolicy hot-updates log retention days and compression flag, immediately pruning expired files.
func (w *DailyRotateWriter) UpdatePolicy(retentionDays int, compressEnabled bool) {
	if retentionDays >= 1 {
		w.retentionDays.Store(int32(retentionDays))
	}
	w.compressEnabled.Store(compressEnabled)
	w.PruneExpired()
}

// PruneExpired deletes archived files matching `<baseName>.log.YYYY-MM-DD*` older than retentionDays.
func (w *DailyRotateWriter) PruneExpired() {
	days := int(w.retentionDays.Load())
	if days < 1 {
		return
	}
	now := w.clock()
	cutoffDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -days)

	prefix := w.baseName + ".log."
	dateRe := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `(\d{4}-\d{2}-\d{2})(?:\.\d+)?(?:\.gz)?$`)

	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		m := dateRe.FindStringSubmatch(name)
		if len(m) < 2 {
			continue
		}
		fileDate, err := time.ParseInLocation(dateLayout, m[1], now.Location())
		if err != nil {
			continue
		}
		if fileDate.Before(cutoffDay) {
			_ = os.Remove(filepath.Join(w.dir, name))
		}
	}
}

// WaitBackground waits for pending asynchronous compression/pruning tasks to finish.
func (w *DailyRotateWriter) WaitBackground() {
	w.wg.Wait()
}

// Close flushes and closes the active file after waiting for background compression tasks.
func (w *DailyRotateWriter) Close() error {
	w.wg.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		err := w.file.Close()
		w.file = nil
		return err
	}
	return nil
}

// Manager holds both structured system and per-peer sync loggers.
type Manager struct {
	dir        string
	sysWriter  *DailyRotateWriter
	peerWriter *DailyRotateWriter
	System     *slog.Logger
	PeerSync   *slog.Logger
}

// NewManager initializes `system.log` and `peer-sync.log` structured JSON loggers.
func NewManager(dir string, retentionDays int, compress bool, alsoStdout bool) (*Manager, error) {
	sysW, err := NewDailyRotateWriter(dir, "system", retentionDays, compress, time.Now)
	if err != nil {
		return nil, err
	}
	peerW, err := NewDailyRotateWriter(dir, "peer-sync", retentionDays, compress, time.Now)
	if err != nil {
		_ = sysW.Close()
		return nil, err
	}

	var sysOut io.Writer = sysW
	var peerOut io.Writer = peerW
	if alsoStdout {
		sysOut = io.MultiWriter(sysW, os.Stdout)
	}

	sysLogger := slog.New(slog.NewJSONHandler(sysOut, &slog.HandlerOptions{Level: slog.LevelInfo}))
	peerLogger := slog.New(slog.NewJSONHandler(peerOut, &slog.HandlerOptions{Level: slog.LevelInfo}))

	return &Manager{
		dir:        dir,
		sysWriter:  sysW,
		peerWriter: peerW,
		System:     sysLogger,
		PeerSync:   peerLogger,
	}, nil
}

// UpdatePolicy dynamically updates retention days and gzip compression settings on both writers.
func (m *Manager) UpdatePolicy(retentionDays int, compressEnabled bool) {
	m.sysWriter.UpdatePolicy(retentionDays, compressEnabled)
	m.peerWriter.UpdatePolicy(retentionDays, compressEnabled)
}

// Close cleanly shuts down all rotating log writers.
func (m *Manager) Close() error {
	err1 := m.peerWriter.Close()
	err2 := m.sysWriter.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

// LogEntry represents a parsed JSON log line for Web UI querying.
type LogEntry map[string]any

// QueryLogs reads recent structured JSON log entries from `<logType>.log` (and recent archives if needed),
// optionally filtering by peerID or multi-token keywords, returning newest entries first.
func (m *Manager) QueryLogs(logType string, peerID uint64, keyword string, limit int) ([]LogEntry, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 5000 {
		limit = 5000
	}
	baseName := "peer-sync"
	if logType == "system" {
		baseName = "system"
	}

	files := m.collectLogFilesNewestFirst(baseName)
	tokens := strings.Fields(strings.ToLower(strings.TrimSpace(keyword)))
	var results []LogEntry

	for _, filePath := range files {
		entries, err := readMatchingEntriesFromFile(filePath, peerID, tokens)
		if err != nil {
			continue
		}
		// Reverse entries within the file so newest lines come first.
		for i := len(entries) - 1; i >= 0; i-- {
			results = append(results, entries[i])
			if len(results) >= limit {
				return results, nil
			}
		}
	}
	return results, nil
}

func (m *Manager) collectLogFilesNewestFirst(baseName string) []string {
	active := filepath.Join(m.dir, baseName+".log")
	var archives []string
	entries, err := os.ReadDir(m.dir)
	if err == nil {
		prefix := baseName + ".log."
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) && !strings.HasSuffix(e.Name(), ".tmp") {
				archives = append(archives, filepath.Join(m.dir, e.Name()))
			}
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(archives)))
	out := make([]string, 0, 1+len(archives))
	if _, err := os.Stat(active); err == nil {
		out = append(out, active)
	}
	// Inspect up to 5 most recent archive files to keep Web queries snappy.
	if len(archives) > 5 {
		archives = archives[:5]
	}
	out = append(out, archives...)
	return out
}

func readMatchingEntriesFromFile(path string, peerID uint64, tokens []string) ([]LogEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var reader io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		reader = gz
	}

	var matched []LogEntry
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(tokens) > 0 {
			lineLower := strings.ToLower(line)
			allMatch := true
			for _, tok := range tokens {
				if !strings.Contains(lineLower, tok) {
					allMatch = false
					break
				}
			}
			if !allMatch {
				continue
			}
		}
		var entry LogEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if peerID > 0 {
			rawID, ok := entry["peer_id"]
			if !ok {
				continue
			}
			switch v := rawID.(type) {
			case float64:
				if uint64(v) != peerID {
					continue
				}
			default:
				if fmt.Sprintf("%v", v) != fmt.Sprintf("%d", peerID) {
					continue
				}
			}
		}
		matched = append(matched, entry)
	}
	return matched, nil
}
