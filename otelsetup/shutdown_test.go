// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package otelsetup

import (
	"context"
	"errors"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// hangingProcessor ignores the context of its Shutdown, as a custom processor or exporter may.
type hangingProcessor struct{ release chan struct{} }

func (hangingProcessor) OnStart(context.Context, sdktrace.ReadWriteSpan) {}
func (hangingProcessor) OnEnd(sdktrace.ReadOnlySpan)                     {}
func (p hangingProcessor) Shutdown(context.Context) error                { <-p.release; return nil }
func (hangingProcessor) ForceFlush(context.Context) error                { return nil }

// The flush returns when the caller's context ends, even if a processor ignores it, and says that it was cut.
func TestShutdownReturnsAtTheDeadlineEvenIfAProcessorIgnoresIt(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	t.Setenv("OTEL_TRACES_EXPORTER", "console")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	t.Setenv("OTEL_LOGS_EXPORTER", "console")
	release := make(chan struct{})
	defer close(release)
	tel, err := Setup(t.Context(), Config{ServiceName: "test", Stdout: discard{}, SpanProcessors: []sdktrace.SpanProcessor{hangingProcessor{release}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = tel.Shutdown(ctx)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Shutdown took %v with a processor that ignores its context, want about the 200ms deadline", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown = %v, want the deadline error", err)
	}
}

// A Setup that fails after a provider was installed flushes it under its own bound and still returns.
func TestASetupFailureFlushIsBounded(t *testing.T) {
	restore(t)
	clearOTelEnv(t)
	t.Setenv("OTEL_TRACES_EXPORTER", "console")
	t.Setenv("OTEL_METRICS_EXPORTER", "no-such-exporter")
	prev := setupFailureFlush
	setupFailureFlush = 100 * time.Millisecond
	t.Cleanup(func() { setupFailureFlush = prev })
	release := make(chan struct{})
	defer close(release)
	start := time.Now()
	_, err := Setup(t.Context(), Config{ServiceName: "test", Stdout: discard{}, SpanProcessors: []sdktrace.SpanProcessor{hangingProcessor{release}}})
	if err == nil {
		t.Fatal("Setup with an unknown metrics exporter must fail")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("the failed Setup took %v to flush, want about its 100ms bound", elapsed)
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// Results already delivered when the deadline passes are kept, and the flush is reported as cut only when a result is
// really missing.
func TestCollectKeepsTheResultsThatArrivedBeforeTheDeadline(t *testing.T) {
	boom := errors.New("export failed")
	done, cancel := context.WithCancel(t.Context())
	cancel()
	for range 50 { // the select is random; repeat so a wrong order would show
		errs := make(chan error, 2)
		errs <- boom
		errs <- nil
		if err := collect(done, errs, 2); !errors.Is(err, boom) || errors.Is(err, context.Canceled) {
			t.Fatalf("collect with all results in = %v, want only the provider's error", err)
		}
		errs = make(chan error, 2)
		errs <- boom
		if err := collect(done, errs, 2); !errors.Is(err, boom) || !errors.Is(err, context.Canceled) {
			t.Fatalf("collect with one result missing = %v, want the provider's error and the cut", err)
		}
	}
}

// The providers shut down at once: each step here ends only after the other has started.
func TestShutdownAllRunsTheProvidersConcurrently(t *testing.T) {
	a, b := make(chan struct{}), make(chan struct{})
	boom := errors.New("export failed")
	steps := []func(context.Context) error{
		func(context.Context) error { close(a); <-b; return boom },
		func(context.Context) error { close(b); <-a; return nil },
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := shutdownAll(ctx, steps); !errors.Is(err, boom) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdownAll = %v, want only the provider's error", err)
	}
}
