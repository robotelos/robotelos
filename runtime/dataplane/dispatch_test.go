// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// countingDispatcher fails the first call and reports an empty outbox after that.
type countingDispatcher struct{ calls atomic.Int64 }

func (d *countingDispatcher) DispatchOne(context.Context) (bool, error) {
	if d.calls.Add(1) == 1 {
		return false, errors.New("outbox unreachable")
	}
	return false, nil
}

// The worker polls the outbox every 250 ms, goes on after an iteration failed, says so in the
// log, and ends cleanly when its context ends. On a virtual clock the schedule is exact: calls at
// 0, 250, 500, 750 and 1000 ms are five by 1.1 s.
func TestOutboxWorkerPollsAndSurvivesAFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		d := &countingDispatcher{}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- runOutboxWorker(ctx, d, slog.New(slog.NewTextHandler(&logs, nil))) }()
		time.Sleep(1100 * time.Millisecond)
		if got := d.calls.Load(); got != 5 {
			t.Fatalf("%d polls in 1.1 s, want 5", got)
		}
		if !strings.Contains(logs.String(), "dispatch worker iteration failed") || !strings.Contains(logs.String(), "outbox unreachable") {
			t.Fatalf("the failed iteration was not logged: %q", logs.String())
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
	})
}

// Without a database the engine serves liveness only, and stops with its context.
func TestEngineServesLivenessWithoutADatabase(t *testing.T) {
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	t.Setenv("ROBOTELOS_HTTP_ADDR", addr)
	t.Setenv("ROBOTELOS_DATABASE_URL", "")

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, os.Getenv, quiet()) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/healthz", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no liveness answer")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the engine did not stop")
	}
}

// With a database the engine needs the Substrate host, and says which setting is missing before
// it connects to anything. A malformed setting is refused too.
func TestEngineRefusesWhatItCannotRun(t *testing.T) {
	t.Setenv("ROBOTELOS_DATABASE_URL", "postgres://nobody@127.0.0.1:1/none")
	t.Setenv("ROBOTELOS_SUBSTRATE_ADDRESS", "")
	if _, err := build(os.Getenv, quiet()); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_SUBSTRATE_ADDRESS") {
		t.Fatalf("got %v, want the missing Substrate address named", err)
	}
	t.Setenv("ROBOTELOS_SUBSTRATE_HARNESS_PORT", "not-a-number")
	if _, err := build(os.Getenv, quiet()); err == nil {
		t.Fatal("a malformed port was accepted")
	}
}

// On shutdown the supervisor returns only after the worker and the HTTP server have exited, so the
// deferred store and pool closes cannot run while DispatchOne is in flight.
func TestSuperviseDispatchWaitsForTheWorkerBeforeReturning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var workerExited atomic.Bool
		worker := func(ctx context.Context) error { //nolint:unparam // the supervisor takes a worker that returns an error
			<-ctx.Done()
			<-release
			workerExited.Store(true)
			return nil
		}
		server := func(ctx context.Context) error { <-ctx.Done(); return nil }
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- superviseDispatch(ctx, time.Minute, quiet(), worker, server) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("returned (%v) while the worker was still running", err)
		default:
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
		if !workerExited.Load() {
			t.Fatal("returned before the worker exited")
		}
	})
}

// A worker that never exits cannot hold the shutdown past the bound: the supervisor returns an error.
func TestSuperviseDispatchGivesUpAfterTheBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stuck := make(chan struct{})
		defer close(stuck)
		worker := func(context.Context) error { <-stuck; return nil } //nolint:unparam // the supervisor takes a worker that returns an error
		server := func(ctx context.Context) error { <-ctx.Done(); return nil }
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- superviseDispatch(ctx, 5*time.Second, quiet(), worker, server) }()
		synctest.Wait()
		cancel()
		time.Sleep(4 * time.Second)
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("returned (%v) before the bound", err)
		default:
		}
		time.Sleep(2 * time.Second)
		err := <-done
		if err == nil || !strings.Contains(err.Error(), "did not stop") {
			t.Fatalf("got %v, want a shutdown timeout error", err)
		}
	})
}

// A failing goroutine stops the other and its error is returned.
func TestSuperviseDispatchReturnsTheFirstError(t *testing.T) {
	boom := errors.New("boom")
	worker := func(ctx context.Context) error { <-ctx.Done(); return nil }
	server := func(context.Context) error { return boom }
	if err := superviseDispatch(t.Context(), time.Second, quiet(), worker, server); !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}
}
