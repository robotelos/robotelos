// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestShutdownTelemetryGivesAStuckExporterADeadline(t *testing.T) {
	var sawDeadline bool
	stuck := func(ctx context.Context) error {
		_, sawDeadline = ctx.Deadline()
		<-ctx.Done()
		return ctx.Err()
	}
	start := time.Now()
	shutdownTelemetry(stuck, 50*time.Millisecond)
	if !sawDeadline {
		t.Fatal("the telemetry shutdown got a context without a deadline")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("shutdown took %v, want about the 50ms bound", elapsed)
	}
}

func TestCloseWithinReturnsAtTheBoundAndLogsAStuckClose(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	release := make(chan struct{})
	defer close(release)
	start := time.Now()
	closeWithin(logger, "pool", func() { <-release }, 50*time.Millisecond)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("close took %v, want about the 50ms bound", elapsed)
	}
	if !strings.Contains(buf.String(), "pool") {
		t.Fatalf("the timeout was not logged: %q", buf.String())
	}
}

func TestCloseWithinReturnsWhenTheCloseFinishes(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	done := false
	closeWithin(logger, "pool", func() { done = true }, time.Second)
	if !done || buf.Len() != 0 {
		t.Fatalf("done=%v log=%q", done, buf.String())
	}
}
