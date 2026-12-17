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

	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

func TestShutdownSettingsDefaultsAndBounds(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ShutdownTimeout != 30*time.Second || cfg.ShutdownServer != 5*time.Second || cfg.ShutdownClose != 5*time.Second || cfg.ShutdownTelemetry != 5*time.Second || cfg.GracePeriod != 60*time.Second {
		t.Fatalf("drain %v server %v close %v telemetry %v grace %v, want the defaults 30s 5s 5s 5s 60s", cfg.ShutdownTimeout, cfg.ShutdownServer, cfg.ShutdownClose, cfg.ShutdownTelemetry, cfg.GracePeriod)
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
		// 31s + 5s + 5s + 5s + 15s = 61s > 60s.
		"drain above the budget":   {"ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "31s", "1m1s"},
		"server above the budget":  {"ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT", "6s", "ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT"},
		"server zero":              {"ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT", "0s", "ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT"},
		"close negative":           {"ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT", "-1s", "ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT"},
		"drain zero":               {"ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "0s", "ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"},
		"drain bare zero":          {"ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "0", "ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"},
		"drain 1ms":                {"ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "1ms", "ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"},
		"drain 50ms":               {"ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "50ms", "ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"},
		"drain 99ms":               {"ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "99ms", "ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"},
		"telemetry zero":           {EnvTelemetryFlush, "0s", EnvTelemetryFlush},
		"grace below the defaults": {"ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS", "59", "1m0s"},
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

// The defaults fit a grace period of 60s exactly.
func TestTheDefaultsFitSixtySecondsExactly(t *testing.T) {
	m := valid()
	m["ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"] = "60"
	if _, err := LoadConfig(env(m)); err != nil {
		t.Fatalf("LoadConfig = %v, want the defaults to fit 60s", err)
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
	s := gatewayStop{phases: []closePhase{
		{until: time.Second, steps: []shutdown.Step{step("diag"), step("listener")}},
		{until: time.Second, steps: []shutdown.Step{step("server")}},
		{until: 1500 * time.Millisecond, steps: []shutdown.Step{step("bus"), step("store")}},
		{until: 2 * time.Second, steps: []shutdown.Step{step("notifier"), step("pools")}},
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
	s := gatewayStop{phases: []closePhase{
		{until: 200 * time.Millisecond, steps: []shutdown.Step{{Name: "listener", Run: func() { <-release }}}},
		{until: 300 * time.Millisecond, steps: []shutdown.Step{{Name: "store", Run: later.Done}}},
		{until: 400 * time.Millisecond, steps: []shutdown.Step{{Name: "pools", Run: later.Done}}},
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
	s := gatewayStop{phases: closePhases(800*time.Millisecond, 800*time.Millisecond,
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

// The listeners and the protocol server close within the server bound, the bus, store, notifier and pools within the
// close bound after it.
func TestClosePhasesSplitTheServerAndTheCloseBound(t *testing.T) {
	one := []shutdown.Step{{Name: "x", Run: func() {}}}
	got := closePhases(4*time.Second, 6*time.Second, one, one, one, one)
	want := []time.Duration{2 * time.Second, 4 * time.Second, 7 * time.Second, 10 * time.Second}
	for i, p := range got {
		if p.until != want[i] {
			t.Errorf("phase %d ends at %s, want %s", i, p.until, want[i])
		}
	}
}

func TestTheTelemetryFlushSetting(t *testing.T) {
	if d, err := TelemetryFlush(env(map[string]string{})); err != nil || d != 5*time.Second {
		t.Errorf("unset = %s, %v; want 5s", d, err)
	}
	if d, err := TelemetryFlush(env(map[string]string{EnvTelemetryFlush: "3s"})); err != nil || d != 3*time.Second {
		t.Errorf("3s = %s, %v", d, err)
	}
	for _, bad := range []string{"0s", "-1s", "soon", "50ms"} {
		if d, err := TelemetryFlush(env(map[string]string{EnvTelemetryFlush: bad})); err == nil || !strings.Contains(err.Error(), EnvTelemetryFlush) || d != 5*time.Second {
			t.Errorf("%q = %s, %v; want the default and an error naming the setting", bad, d, err)
		}
	}
}
