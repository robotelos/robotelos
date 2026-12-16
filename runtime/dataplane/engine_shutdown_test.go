// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

func TestTheEngineShutdownBoundsHaveTheApprovedDefaults(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ShutdownProgress != 10*time.Second || cfg.ShutdownClose != 10*time.Second || cfg.GracePeriod != 60*time.Second {
		t.Errorf("bounds = progress %s close %s grace %s, want 10s 10s 60s", cfg.ShutdownProgress, cfg.ShutdownClose, cfg.GracePeriod)
	}
}

func TestTheEngineShutdownBoundsAreReadFromTheEnvironmentAndTheConfigFile(t *testing.T) {
	e := engineEnv()
	e[envEngineShutdownProgress] = "3s"
	e[envEngineShutdownClose] = "4s"
	e[envTerminationGrace] = "90"
	cfg, err := LoadEngineConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ShutdownProgress != 3*time.Second || cfg.ShutdownClose != 4*time.Second || cfg.GracePeriod != 90*time.Second {
		t.Errorf("from the environment = %s %s %s", cfg.ShutdownProgress, cfg.ShutdownClose, cfg.GracePeriod)
	}

	file := filepath.Join(t.TempDir(), "engine.yaml")
	if err := os.WriteFile(file, []byte(envEngineShutdownProgress+": 2s\n"+envEngineShutdownClose+": 7s\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e = engineEnv()
	e["ROBOTELOS_ENGINE_CONFIG_FILE"] = file
	cfg, err = LoadEngineConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ShutdownProgress != 2*time.Second || cfg.ShutdownClose != 7*time.Second {
		t.Errorf("from the config file = %s %s, want 2s 7s", cfg.ShutdownProgress, cfg.ShutdownClose)
	}
}

func TestBadEngineShutdownBoundsAreConfigurationErrors(t *testing.T) {
	for name, c := range map[string]struct{ k, v, want string }{
		"progress below the minimum": {envEngineShutdownProgress, "50ms", envEngineShutdownProgress},
		"close not a duration":       {envEngineShutdownClose, "soon", envEngineShutdownClose},
		"grace not a number":         {envTerminationGrace, "1m", envTerminationGrace},
		"grace too short for budget": {envTerminationGrace, "54", "55s"},
		"bounds too long for grace":  {envEngineShutdownClose, "16s", "1m1s"},
	} {
		t.Run(name, func(t *testing.T) {
			e := engineEnv()
			e[c.k] = c.v
			_, err := build(env(e), quiet())
			if _, ok := errors.AsType[*ConfigError](err); !ok {
				t.Fatalf("err = %v, want a configuration error", err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to name %q", err, c.want)
			}
		})
	}
	e := engineEnv()
	e[envTerminationGrace] = "55"
	if _, err := LoadEngineConfig(env(e)); err != nil {
		t.Errorf("the defaults fit a grace period of 55s exactly: %v", err)
	}
}

func TestReadyzTurnsRedAsSoonAsTheEngineIsStopping(t *testing.T) {
	h := healthyEngine()
	stopping := make(chan struct{})
	h.stopping = stopping
	if code, body := probe(t, h, http.MethodGet, "/readyz"); code != http.StatusOK {
		t.Fatalf("running = %d %q, want 200", code, body)
	}
	close(stopping)
	if code, body := probe(t, h, http.MethodGet, "/readyz"); code != http.StatusServiceUnavailable {
		t.Errorf("stopping = %d %q, want 503", code, body)
	}
	if code, _ := probe(t, h, http.MethodGet, "/healthz"); code != http.StatusOK {
		t.Errorf("/healthz while stopping = %d, want 200: the process is not broken", code)
	}
}

type recorder struct {
	mu    sync.Mutex
	steps []string
}

func (r *recorder) step(name string) shutdown.Step {
	return shutdown.Step{Name: name, Run: func() { r.mu.Lock(); r.steps = append(r.steps, name); r.mu.Unlock() }}
}

func (r *recorder) got() string { r.mu.Lock(); defer r.mu.Unlock(); return strings.Join(r.steps, ",") }

func logTo(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

// The progress lines stop first, then the services close, and the database pools last: the bus drains through the engine pool.
func TestTheEngineClosesInDependencyOrder(t *testing.T) {
	r := &recorder{}
	s := engineStop{
		progress: time.Second, close: time.Second,
		stopProgress: func(time.Duration) bool { r.step("progress").Run(); return true },
		services:     []shutdown.Step{r.step("bus")},
		pools:        []shutdown.Step{r.step("engine database")},
	}
	if err := s.run(quiet()); err != nil {
		t.Fatal(err)
	}
	if got := r.got(); got != "progress,bus,engine database" {
		t.Errorf("order = %s", got)
	}
}

// A progress line that does not end in time is logged and costs only itself: the stop goes on and is not an error.
func TestAnExpiredProgressWaitIsLoggedAndNotAnError(t *testing.T) {
	var buf bytes.Buffer
	r := &recorder{}
	s := engineStop{
		progress: time.Second, close: time.Second,
		stopProgress: func(time.Duration) bool { return false },
		services:     []shutdown.Step{r.step("bus")},
		pools:        []shutdown.Step{r.step("engine database")},
	}
	if err := s.run(logTo(&buf)); err != nil {
		t.Errorf("an expired progress wait = %v, want no error", err)
	}
	if !strings.Contains(buf.String(), "progress lines") {
		t.Errorf("the log does not name the progress lines: %s", buf.String())
	}
	if r.got() != "bus,engine database" {
		t.Errorf("the closes after an expired progress wait = %s", r.got())
	}
}

// A close that hangs is abandoned at the deadline, logged by name and returned as an error; the pools still get their reserve.
func TestAHangingCloseIsAbandonedByNameAndThePoolsStillClose(t *testing.T) {
	var buf bytes.Buffer
	r := &recorder{}
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	s := engineStop{
		progress: time.Second, close: 400 * time.Millisecond,
		stopProgress: func(time.Duration) bool { return true },
		services:     []shutdown.Step{{Name: "bus", Run: func() { <-hang }}, r.step("store")},
		pools:        []shutdown.Step{r.step("engine database")},
	}
	start := time.Now()
	err := s.run(logTo(&buf))
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the stop took %s with a close bound of 400ms", took)
	}
	if err == nil || !strings.Contains(err.Error(), "bus") {
		t.Errorf("err = %v, want it to name the bus", err)
	}
	if !strings.Contains(buf.String(), "step=bus") {
		t.Errorf("the log does not name the bus: %s", buf.String())
	}
	if got := r.got(); !strings.Contains(got, "engine database") {
		t.Errorf("the pools were not closed after the abandoned close: %s", got)
	}
}

func TestZeroEngineShutdownBoundsMeanTheDefaults(t *testing.T) {
	s := newEngineStop(EngineConfig{}, nil, nil, nil)
	if s.progress != defaultEngineShutdownProgress || s.close != defaultEngineShutdownClose {
		t.Errorf("zero bounds = %s %s, want the defaults", s.progress, s.close)
	}
}

// closeAssembled releases what assemble created, after the progress lines in flight have ended.
func closeAssembled(built *compose.Built, services []shutdown.Step) func() {
	return func() {
		built.Wait()
		for _, s := range services {
			s.Run()
		}
	}
}

// The engine's usage step stops the gate before it closes the usage pool: the gate's loader reads through that pool.
// The pool connects lazily to an address nobody listens on, so an acquire tells an open pool (a refused connection)
// from a closed one (puddle's "closed pool").
func TestTheEngineUsageStepStopsTheGateBeforeItClosesThePool(t *testing.T) {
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
	step := usageStep(func() { stops++; closedAtStop = poolClosed() }, pool)
	step.Run()
	if stops != 1 || closedAtStop {
		t.Errorf("gate stopped %d times, pool closed at the stop %v; want once, before the pool closes", stops, closedAtStop)
	}
	if !poolClosed() {
		t.Error("the usage step left the pool open")
	}
}
