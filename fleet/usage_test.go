// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type memSource struct {
	mu   sync.Mutex
	rows map[string]UsageRow
	done map[string]bool
}

func newSource(keys ...string) *memSource {
	s := &memSource{rows: map[string]UsageRow{}, done: map[string]bool{}}
	for _, k := range keys {
		s.add(k)
	}
	return s
}

func (s *memSource) add(k string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[k] = UsageRow{SourceKey: k, AccountID: "acct_1"}
}

func (s *memSource) Unreported(_ context.Context, limit int) ([]UsageRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []UsageRow
	for k, r := range s.rows {
		if !s.done[k] {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b UsageRow) int { return compareStrings(a.SourceKey, b.SourceKey) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (s *memSource) MarkReported(_ context.Context, keys []string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for _, k := range keys {
		if _, ok := s.rows[k]; ok && !s.done[k] {
			s.done[k] = true
			n++
		}
	}
	return n, nil
}

func (s *memSource) pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rows) - len(s.done)
}

type memControl struct {
	mu     sync.Mutex
	down   bool
	held   map[string]int // source key -> how many times it was committed
	refuse map[string]bool
	seqs   []int64
}

func (c *memControl) ReportUsage(_ context.Context, _ string, seq int64, rows []UsageRow) ([]string, []string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.down {
		return nil, nil, errors.New("control plane unreachable")
	}
	c.seqs = append(c.seqs, seq)
	var committed, refused []string
	for _, r := range rows {
		if c.refuse[r.SourceKey] {
			refused = append(refused, r.SourceKey)
			continue
		}
		if c.held == nil {
			c.held = map[string]int{}
		}
		c.held[r.SourceKey]++
		committed = append(committed, r.SourceKey)
	}
	return committed, refused, nil
}

func loop(s UsageSource, c UsageReporter) *UsageLoop {
	return &UsageLoop{Source: s, Reporter: c, Epoch: "e1", BatchSize: 2}
}

func TestACommittedRowIsMarkedReportedAndNotSentAgain(t *testing.T) {
	src, ctl := newSource("a", "b", "c"), &memControl{}
	l := loop(src, ctl)
	for range 3 {
		if _, err := l.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if src.pending() != 0 {
		t.Fatalf("%d rows still pending", src.pending())
	}
	for k, n := range ctl.held {
		if n != 1 {
			t.Errorf("row %s committed %d times", k, n)
		}
	}
	if !slices.Equal(ctl.seqs, []int64{1, 2}) {
		t.Errorf("batch numbers %v, want 1 and 2 (the third call found nothing)", ctl.seqs)
	}
}

// The control plane being down loses nothing: the rows stay unreported and go out when it is back.
func TestAControlPlaneThatWasDownLosesNothing(t *testing.T) {
	src, ctl := newSource("a", "b"), &memControl{down: true}
	l := loop(src, ctl)
	if _, err := l.Once(context.Background()); err == nil {
		t.Fatal("a report to a control plane that is down succeeded")
	}
	if src.pending() != 2 {
		t.Fatalf("%d pending after a failed report, want 2", src.pending())
	}
	ctl.mu.Lock()
	ctl.down = false
	ctl.mu.Unlock()
	if n, err := l.Once(context.Background()); err != nil || n != 2 {
		t.Fatalf("after the restart: %d rows, %v; want 2", n, err)
	}
	if src.pending() != 0 {
		t.Fatal("rows pending after the restart")
	}
}

// A row that commits late, after later rows were reported, is still reported: acknowledgement is per row, not a cursor.
func TestARowThatCommittedLateIsStillReported(t *testing.T) {
	src, ctl := newSource("b", "c"), &memControl{}
	l := loop(src, ctl)
	if _, err := l.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	src.add("a") // an older key, committed after the newer ones were reported
	if n, err := l.Once(context.Background()); err != nil || n != 1 {
		t.Fatalf("late row: %d, %v; want 1", n, err)
	}
	if ctl.held["a"] != 1 {
		t.Fatal("the late row was not reported")
	}
}

// Rows the control plane refuses stay unreported and the loop says so, instead of spinning on them silently.
func TestRowsTheControlPlaneRefusesAreAnErrorNotAnEndlessLoop(t *testing.T) {
	src, ctl := newSource("a"), &memControl{refuse: map[string]bool{"a": true}}
	if _, err := loop(src, ctl).Once(context.Background()); err == nil {
		t.Fatal("a batch with nothing committed was not an error")
	}
	if src.pending() != 1 {
		t.Fatal("a refused row was marked reported")
	}
}

// Rows that stay refused cannot hold back the rows behind them: after repeated refusals the agent gives up on them, even
// when they fill whole batches.
func TestRefusedRowsThatFillABatchDoNotBlockTheRowsBehindThem(t *testing.T) {
	src, ctl := newSource("a1", "a2", "b"), &memControl{refuse: map[string]bool{"a1": true, "a2": true}}
	l := loop(src, ctl) // batch size 2: the two refused rows are the whole first batch
	for i := range maxRefusals - 1 {
		if _, err := l.Once(context.Background()); err == nil {
			t.Fatalf("pass %d: a batch with nothing committed was not an error", i+1)
		}
	}
	if ctl.held["b"] != 0 {
		t.Fatal("the row behind the refused rows was reported before the agent gave up on them")
	}
	if _, err := l.Once(context.Background()); err != nil {
		t.Fatalf("the pass that gives up on the refused rows failed: %v", err)
	}
	if _, err := l.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ctl.held["b"] != 1 || src.pending() != 0 {
		t.Fatalf("the row behind the refused rows was not reported (held %d, pending %d)", ctl.held["b"], src.pending())
	}
}

func TestTheLoopRunsUntilItsContextEnds(t *testing.T) {
	src, ctl := newSource("a", "b", "c"), &memControl{}
	l := loop(src, ctl)
	l.Interval = 5 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- l.Run(ctx) }()
	deadline := time.Now().Add(500 * time.Millisecond)
	for src.pending() > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned %v", err)
	}
	if src.pending() != 0 {
		t.Fatalf("%d rows unreported", src.pending())
	}
}

func TestAnIncompleteLoopIsRefused(t *testing.T) {
	if _, err := (&UsageLoop{}).Once(context.Background()); err == nil {
		t.Fatal("a loop without a source ran")
	}
}
