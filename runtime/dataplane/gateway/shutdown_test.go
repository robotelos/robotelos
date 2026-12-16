// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

func TestShutdownSettingsDefaultsAndBounds(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ShutdownClose != 10*time.Second || cfg.GracePeriod != 60*time.Second {
		t.Fatalf("close %v grace %v, want the defaults 10s and 60s", cfg.ShutdownClose, cfg.GracePeriod)
	}
	m := valid()
	m["ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT"] = "3s"
	m["ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"] = "90"
	m["ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"] = "60s"
	if cfg, err = LoadConfig(env(m)); err != nil || cfg.ShutdownClose != 3*time.Second || cfg.GracePeriod != 90*time.Second {
		t.Fatalf("LoadConfig = %+v, %v; want close 3s, grace 90s", cfg.ShutdownClose, err)
	}
	for name, tc := range map[string]struct{ key, value, want string }{
		"close below the minimum": {"ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT", "50ms", "ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT"},
		"close not a duration":    {"ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT", "ten", "ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT"},
		"grace not a number":      {"ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS", "1m", "ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"},
		// 36s + 10s + 5s + 10s = 61s > 60s.
		"drain above the budget": {"ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "36s", "grace period"},
	} {
		t.Run(name, func(t *testing.T) {
			m := valid()
			m[tc.key] = tc.value
			if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadConfig = %v, want an error naming %q", err, tc.want)
			}
		})
	}
}

// A drain of 0 means the 30s default in Run, so the budget counts 30s for it too: at a grace of 54s it does not fit.
func TestTheBudgetCountsTheEffectiveDrain(t *testing.T) {
	m := valid()
	m["ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"] = "0s"
	m["ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"] = "54"
	if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "grace period") {
		t.Fatalf("LoadConfig = %v, want the budget refused for the 30s effective drain", err)
	}
	if got := effectiveDrain(0); got != 30*time.Second {
		t.Fatalf("effectiveDrain(0) = %v, want 30s", got)
	}
}

// The close groups run in order: a later group starts only when the earlier one has ended.
func TestCloseRunsTheGroupsInOrder(t *testing.T) {
	var mu sync.Mutex
	var order []string
	step := func(name string) shutdown.Step {
		return shutdown.Step{Name: name, Run: func() {
			time.Sleep(10 * time.Millisecond)
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
		}}
	}
	s := gatewayStop{close: 2 * time.Second, phases: []closePhase{
		{until: 2, steps: []shutdown.Step{step("diag"), step("listener")}},
		{until: 2, steps: []shutdown.Step{step("server")}},
		{until: 3, steps: []shutdown.Step{step("bus"), step("store")}},
		{until: 4, steps: []shutdown.Step{step("notifier"), step("pools")}},
	}}
	if err := s.run(slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for i, n := range order {
		pos[n] = i
	}
	before := func(a, b string) {
		if pos[a] >= pos[b] {
			t.Errorf("%s closed after %s: %v", a, b, order)
		}
	}
	for _, a := range []string{"diag", "listener"} {
		before(a, "server")
	}
	for _, b := range []string{"bus", "store"} {
		before("server", b)
		before(b, "notifier")
		before(b, "pools")
	}
	if len(order) != 7 {
		t.Fatalf("closed %v, want all seven steps", order)
	}
}

// A step that hangs is abandoned at its group's deadline, logged and returned by name; the later groups still run and
// the whole stop ends within the close bound.
func TestCloseAbandonsAHungStepAndGoesOn(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	var later sync.WaitGroup
	later.Add(2)
	var logs bytes.Buffer
	s := gatewayStop{close: 400 * time.Millisecond, phases: []closePhase{
		{until: 2, steps: []shutdown.Step{{Name: "listener", Run: func() { <-release }}}},
		{until: 3, steps: []shutdown.Step{{Name: "store", Run: later.Done}}},
		{until: 4, steps: []shutdown.Step{{Name: "pools", Run: later.Done}}},
	}}
	start := time.Now()
	err := s.run(slog.New(slog.NewTextHandler(&logs, nil)))
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("the stop took %v, want about its 400ms bound", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "listener") {
		t.Fatalf("run = %v, want a deadline error naming the listener", err)
	}
	if !strings.Contains(logs.String(), "listener") {
		t.Errorf("log %q, want the abandoned step named", logs.String())
	}
	later.Wait() // the later groups ran
}

// A protocol-listeners close that hangs must not use up the deadline of the protocol server's close: the server step
// (turn workers, presence) is still waited for and is not reported as cut.
func TestAHungListenerCloseLeavesTheServerCloseItsOwnTime(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	serverDone := make(chan struct{})
	s := gatewayStop{close: 800 * time.Millisecond, phases: closePhases(
		[]shutdown.Step{{Name: "protocol listeners", Run: func() { <-release }}},
		[]shutdown.Step{{Name: "protocol server", Run: func() { time.Sleep(50 * time.Millisecond); close(serverDone) }}},
		nil, nil,
	)}
	err := s.run(slog.New(slog.DiscardHandler))
	select {
	case <-serverDone:
	default:
		t.Fatal("the stop returned before the protocol server's close ended")
	}
	if err == nil || !strings.Contains(err.Error(), "protocol listeners") || strings.Contains(err.Error(), "protocol server") {
		t.Fatalf("run = %v, want only the listeners named as cut", err)
	}
}

// Close works on a gateway whose parts were never built.
func TestCloseWithNilParts(t *testing.T) {
	if err := (&Gateway{logger: slog.New(slog.DiscardHandler)}).Close(); err != nil {
		t.Fatalf("Close = %v, want nil", err)
	}
	if err := (&Gateway{}).Close(); err != nil {
		t.Fatalf("Close without a logger = %v, want nil", err)
	}
}

// The usage gate stops before the usage pool closes, and both go in the last phase, after the protocol server has
// stopped the turn workers that write usage. The pool connects lazily to an address nobody listens on, so an acquire
// tells an open pool (a refused connection) from a closed one (puddle's "closed pool").
func TestCloseStopsTheUsageGateBeforeTheUsagePoolInTheLastPhase(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	poolClosed := func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err := pool.Acquire(ctx)
		return err != nil && strings.Contains(err.Error(), "closed pool")
	}
	stops, closedAtStop := 0, false
	g := &Gateway{logger: slog.New(slog.DiscardHandler), usagePool: pool, stopGate: func() {
		stops++
		closedAtStop = poolClosed()
	}}
	s, _ := g.stop()
	last := s.phases[len(s.phases)-1]
	found := false
	for _, step := range last.steps {
		found = found || strings.Contains(step.Name, "usage")
	}
	if !found {
		t.Fatalf("the last phase %+v has no usage step", last.steps)
	}
	for _, p := range s.phases[:len(s.phases)-1] {
		for _, step := range p.steps {
			if strings.Contains(step.Name, "usage") {
				t.Fatalf("usage step %q runs before the last phase", step.Name)
			}
		}
	}
	if err := g.Close(); err != nil {
		t.Fatalf("Close = %v, want nil", err)
	}
	if stops != 1 {
		t.Fatalf("the gate was stopped %d times, want once", stops)
	}
	if closedAtStop {
		t.Error("the usage pool was closed before the gate stopped")
	}
	if !poolClosed() {
		t.Error("Close left the usage pool open")
	}
}
