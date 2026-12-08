// Copyright (c) 2026 Alan <alan.xiao@cionsiu.com>
// SPDX-License-Identifier: AGPL-3.0-only

package diff

import (
	"fmt"
	"strings"
)

// Result holds Unified Diff text and line-level addition/deletion statistics.
type Result struct {
	Unified      string `json:"unified"`
	AddedCount   int    `json:"added_count"`
	RemovedCount int    `json:"removed_count"`
	HasChanges   bool   `json:"has_changes"`
}

type opKind uint8

const (
	opEqual opKind = iota
	opDelete
	opInsert
)

type editOp struct {
	kind opKind
	line string
}

// ComputeUnified computes a standard Unified Diff (`--- fromLabel`, `+++ toLabel`)
// with 3 context lines and exact +Added / -Removed counts using Myers O(ND) diff.
func ComputeUnified(fromLabel, toLabel, oldText, newText string) Result {
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)

	ops := myersDiff(oldLines, newLines)

	added := 0
	removed := 0
	for _, op := range ops {
		switch op.kind {
		case opInsert:
			added++
		case opDelete:
			removed++
		}
	}

	if added == 0 && removed == 0 {
		return Result{
			Unified:      "",
			AddedCount:   0,
			RemovedCount: 0,
			HasChanges:   false,
		}
	}

	unified := formatUnifiedHunks(fromLabel, toLabel, ops, 3)
	return Result{
		Unified:      unified,
		AddedCount:   added,
		RemovedCount: removed,
		HasChanges:   true,
	}
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// myersDiff computes minimal edit script between a and b with common prefix/suffix trimming.
func myersDiff(a, b []string) []editOp {
	n, m := len(a), len(b)
	prefixLen := 0
	for prefixLen < n && prefixLen < m && a[prefixLen] == b[prefixLen] {
		prefixLen++
	}
	suffixLen := 0
	for suffixLen < (n-prefixLen) && suffixLen < (m-prefixLen) && a[n-1-suffixLen] == b[m-1-suffixLen] {
		suffixLen++
	}

	midA := a[prefixLen : n-suffixLen]
	midB := b[prefixLen : m-suffixLen]

	var midOps []editOp
	if len(midA) == 0 && len(midB) == 0 {
		midOps = nil
	} else if len(midA) == 0 {
		midOps = make([]editOp, len(midB))
		for i, l := range midB {
			midOps[i] = editOp{kind: opInsert, line: l}
		}
	} else if len(midB) == 0 {
		midOps = make([]editOp, len(midA))
		for i, l := range midA {
			midOps[i] = editOp{kind: opDelete, line: l}
		}
	} else {
		midOps = myersCore(midA, midB)
	}

	out := make([]editOp, 0, prefixLen+len(midOps)+suffixLen)
	for i := 0; i < prefixLen; i++ {
		out = append(out, editOp{kind: opEqual, line: a[i]})
	}
	out = append(out, midOps...)
	for i := n - suffixLen; i < n; i++ {
		out = append(out, editOp{kind: opEqual, line: a[i]})
	}
	return out
}

func myersCore(a, b []string) []editOp {
	n, m := len(a), len(b)
	maxD := n + m
	// Safeguard for massive completely disjoint inputs (>8000 edit distance):
	// if both lists are sorted/unique or exceed trace cap, fallback to linear order-preserving hash diff.
	const maxTraceD = 4096
	if maxD > maxTraceD {
		return fastLargeDiff(a, b)
	}

	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, 64)

	var finalD int
	found := false
	for d := 0; d <= maxD; d++ {
		snapshot := make([]int, 2*d+1)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			snapshot[k+d] = x
			if x >= n && y >= m {
				finalD = d
				found = true
				break
			}
		}
		trace = append(trace, snapshot)
		if found {
			break
		}
	}

	// Backtrack through trace snapshots to build exact operations.
	var rev []editOp
	x, y := n, m
	for d := finalD; d > 0; d-- {
		prev := trace[d-1]
		prevD := d - 1
		k := x - y

		var prevK int
		if k == -d || (k != d && prev[k-1+prevD] < prev[k+1+prevD]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[prevK+prevD]
		prevY := prevX - prevK

		for x > prevX && y > prevY {
			rev = append(rev, editOp{kind: opEqual, line: a[x-1]})
			x--
			y--
		}
		if d > 0 {
			if x == prevX {
				rev = append(rev, editOp{kind: opInsert, line: b[y-1]})
				y--
			} else {
				rev = append(rev, editOp{kind: opDelete, line: a[x-1]})
				x--
			}
		}
	}
	for x > 0 && y > 0 {
		rev = append(rev, editOp{kind: opEqual, line: a[x-1]})
		x--
		y--
	}

	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

type diffAnchor struct {
	ia, ib int
}

// fastLargeDiff handles 10K+ line changes in O(N log N) time using Patience-like unique anchor matching.
func fastLargeDiff(a, b []string) []editOp {
	countA := make(map[string]int, len(a))
	posA := make(map[string]int, len(a))
	for i, s := range a {
		countA[s]++
		posA[s] = i
	}
	countB := make(map[string]int, len(b))
	for _, s := range b {
		countB[s]++
	}

	var anchors []diffAnchor
	for j, s := range b {
		if countA[s] == 1 && countB[s] == 1 {
			anchors = append(anchors, diffAnchor{ia: posA[s], ib: j})
		}
	}

	// Longest Increasing Subsequence over ia so anchors stay strictly monotonic.
	anchors = lisAnchors(anchors)

	var out []editOp
	curA, curB := 0, 0
	for _, anc := range anchors {
		subA := a[curA:anc.ia]
		subB := b[curB:anc.ib]
		if len(subA)+len(subB) <= 2048 && len(subA) > 0 && len(subB) > 0 {
			out = append(out, myersCore(subA, subB)...)
		} else {
			for _, l := range subA {
				out = append(out, editOp{kind: opDelete, line: l})
			}
			for _, l := range subB {
				out = append(out, editOp{kind: opInsert, line: l})
			}
		}
		out = append(out, editOp{kind: opEqual, line: a[anc.ia]})
		curA = anc.ia + 1
		curB = anc.ib + 1
	}
	for _, l := range a[curA:] {
		out = append(out, editOp{kind: opDelete, line: l})
	}
	for _, l := range b[curB:] {
		out = append(out, editOp{kind: opInsert, line: l})
	}
	return out
}

func lisAnchors(items []diffAnchor) []diffAnchor {
	if len(items) == 0 {
		return nil
	}
	tails := make([]int, 0, len(items))
	prev := make([]int, len(items))
	for i := range prev {
		prev[i] = -1
	}

	for i := range items {
		lo, hi := 0, len(tails)
		for lo < hi {
			mid := (lo + hi) / 2
			if items[tails[mid]].ia < items[i].ia {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo > 0 {
			prev[i] = tails[lo-1]
		}
		if lo == len(tails) {
			tails = append(tails, i)
		} else {
			tails[lo] = i
		}
	}

	res := make([]diffAnchor, len(tails))
	idx := tails[len(tails)-1]
	for k := len(tails) - 1; k >= 0; k-- {
		res[k] = items[idx]
		idx = prev[idx]
	}
	return res
}

func formatUnifiedHunks(fromLabel, toLabel string, ops []editOp, contextLines int) string {
	type indexedOp struct {
		op     editOp
		oldNum int // 1-based line number prior to or at op
		newNum int
	}

	indexed := make([]indexedOp, len(ops))
	oldLine, newLine := 1, 1
	var changeIndices []int
	for i, op := range ops {
		indexed[i] = indexedOp{op: op, oldNum: oldLine, newNum: newLine}
		switch op.kind {
		case opEqual:
			oldLine++
			newLine++
		case opDelete:
			changeIndices = append(changeIndices, i)
			oldLine++
		case opInsert:
			changeIndices = append(changeIndices, i)
			newLine++
		}
	}

	if len(changeIndices) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("--- %s\n+++ %s\n", fromLabel, toLabel))

	type hunkRange struct{ start, end int }
	var hunks []hunkRange
	for _, ci := range changeIndices {
		s := ci - contextLines
		if s < 0 {
			s = 0
		}
		e := ci + contextLines
		if e >= len(indexed) {
			e = len(indexed) - 1
		}
		if len(hunks) > 0 && s <= hunks[len(hunks)-1].end+1 {
			if e > hunks[len(hunks)-1].end {
				hunks[len(hunks)-1].end = e
			}
		} else {
			hunks = append(hunks, hunkRange{start: s, end: e})
		}
	}

	for _, h := range hunks {
		oldStart := indexed[h.start].oldNum
		newStart := indexed[h.start].newNum
		oldCount, newCount := 0, 0
		for i := h.start; i <= h.end; i++ {
			switch indexed[i].op.kind {
			case opEqual:
				oldCount++
				newCount++
			case opDelete:
				oldCount++
			case opInsert:
				newCount++
			}
		}
		if oldCount == 0 {
			oldStart = 0
		}
		if newCount == 0 {
			newStart = 0
		}
		sb.WriteString(fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount))
		for i := h.start; i <= h.end; i++ {
			switch indexed[i].op.kind {
			case opEqual:
				sb.WriteByte(' ')
			case opDelete:
				sb.WriteByte('-')
			case opInsert:
				sb.WriteByte('+')
			}
			sb.WriteString(indexed[i].op.line)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}
