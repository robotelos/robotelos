// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeLimitsControl struct {
	state UsageLimits
	err   error
}

func (f *fakeLimitsControl) GetUsageLimits(context.Context) (UsageLimits, error) {
	return f.state, f.err
}

type fakeLimitsSink struct {
	mu      sync.Mutex
	written []UsageLimits
	err     error
}

func (f *fakeLimitsSink) ReplaceUsageLimits(_ context.Context, l UsageLimits) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.written = append(f.written, l)
	return nil
}

func (f *fakeLimitsSink) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.written)
}

var at = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func TestTheLimitStateIsCopiedToTheDataDatabaseAsItIs(t *testing.T) {
	c := &fakeLimitsControl{state: UsageLimits{ComputedAt: at, Limits: []UsageLimit{{AccountID: "a1", Reason: "suspended"}, {AccountID: "a2", BlockedMembers: []string{"u1"}}}}}
	s := &fakeLimitsSink{}
	if err := (&LimitsLoop{Control: c, Sink: s}).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.written) != 1 || !s.written[0].ComputedAt.Equal(at) || len(s.written[0].Limits) != 2 || s.written[0].Limits[1].BlockedMembers[0] != "u1" {
		t.Fatalf("written %+v", s.written)
	}
}

// With no state computed yet nothing is written: an empty state would read as "no limits" and look fresh.
func TestNothingIsWrittenBeforeTheControlPlaneHasAState(t *testing.T) {
	s := &fakeLimitsSink{}
	if err := (&LimitsLoop{Control: &fakeLimitsControl{}, Sink: s}).Once(context.Background()); err != nil || s.count() != 0 {
		t.Fatalf("wrote %d times, err %v", s.count(), err)
	}
}

func TestAFailureOnEitherSideIsAnErrorAndLeavesTheStateAlone(t *testing.T) {
	s := &fakeLimitsSink{}
	if err := (&LimitsLoop{Control: &fakeLimitsControl{err: errors.New("down")}, Sink: s}).Once(context.Background()); err == nil || s.count() != 0 {
		t.Fatalf("control failure: err %v, wrote %d", err, s.count())
	}
	bad := &fakeLimitsSink{err: errors.New("database down")}
	if err := (&LimitsLoop{Control: &fakeLimitsControl{state: UsageLimits{ComputedAt: at}}, Sink: bad}).Once(context.Background()); err == nil {
		t.Fatal("a sink failure must be an error")
	}
}

func TestAnIncompleteLimitsLoopIsRefused(t *testing.T) {
	if err := (&LimitsLoop{Sink: &fakeLimitsSink{}}).Once(context.Background()); err == nil {
		t.Fatal("no control accepted")
	}
	if err := (&LimitsLoop{Control: &fakeLimitsControl{}}).Once(context.Background()); err == nil {
		t.Fatal("no sink accepted")
	}
}

func TestTheLimitsLoopKeepsCopyingUntilItsContextEnds(t *testing.T) {
	s := &fakeLimitsSink{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- (&LimitsLoop{Control: &fakeLimitsControl{state: UsageLimits{ComputedAt: at}}, Sink: s, Interval: time.Millisecond}).Run(ctx)
	}()
	deadline := time.After(5 * time.Second)
	for s.count() < 3 {
		select {
		case <-deadline:
			t.Fatal("the loop did not copy repeatedly")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned %v", err)
	}
}
