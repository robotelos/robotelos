// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package shutdown

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestCloseReturnsNilWhenTheStepEnds(t *testing.T) {
	var logs bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	called := false
	if err := Close(ctx, slog.New(slog.NewTextHandler(&logs, nil)), "pool", func() { called = true }); err != nil {
		t.Fatalf("Close = %v, want nil", err)
	}
	if !called {
		t.Error("the close step did not run")
	}
	if logs.Len() != 0 {
		t.Errorf("a clean close logged %q", logs.String())
	}
}

func TestCloseReturnsWithinTheDeadlineAndNamesTheStuckStep(t *testing.T) {
	var logs bytes.Buffer
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := Close(ctx, slog.New(slog.NewTextHandler(&logs, nil)), "accounts database pool", func() { <-release })
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Close took %v on a stuck step, want about the 50ms deadline", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "accounts database pool") {
		t.Fatalf("Close = %v, want a deadline error naming the step", err)
	}
	if !strings.Contains(logs.String(), "accounts database pool") || !strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("log %q, want a warning naming the timed-out step", logs.String())
	}
}

// One deadline is shared by all closes of a role: after it expired, a later step does not wait at all.
func TestCloseSharesOneDeadlineAcrossSteps(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	_ = Close(ctx, nil, "first", func() { <-release })
	start := time.Now()
	if err := Close(ctx, nil, "second", func() { <-release }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Close = %v, want the shared deadline", err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Errorf("the second step waited %v after the shared deadline had passed", elapsed)
	}
}
