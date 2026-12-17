// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

// The shutdown settings of the gateway role (issue #216). Every bound is a Go duration of at least 100ms. The drain, server
// and close bounds may be set in the configuration file like the other gateway settings; the telemetry flush
// (EnvTelemetryFlush) is environment only, because the command's flush reads it from the environment. The grace period is
// the pod's terminationGracePeriodSeconds, which the chart sets. The drain is ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT (config.go);
// unset it is 30s.
const (
	// envGatewayShutdownServer bounds the close of the profiler and protocol listeners and of the protocol server, which
	// waits for its turn workers and unregisters the presence.
	envGatewayShutdownServer = "ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT"
	// envGatewayShutdownClose is the one deadline of the closes after the server: the bus, the store, the notifier and
	// the database pools.
	envGatewayShutdownClose = "ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT"
	// envGatewayShutdownDrain is the drain of HTTP and gRPC, the 2s gRPC grace included.
	envGatewayShutdownDrain = "ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"
	// envTerminationGrace is the pod's terminationGracePeriodSeconds in whole seconds; the budget is checked against it.
	envTerminationGrace = "ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
	// EnvTelemetryFlush bounds the telemetry flush of the data-plane command (runtime/dataplane/app). It is one setting
	// of the process: the flush reads it, and the budgets of the engine and the gateway count it.
	EnvTelemetryFlush = "ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT"
	// DefaultTelemetryFlush is the telemetry flush bound when EnvTelemetryFlush is unset or wrong.
	DefaultTelemetryFlush = 5 * time.Second
)

const (
	defaultShutdownDrain  = 30 * time.Second
	defaultShutdownServer = 5 * time.Second
	defaultShutdownClose  = 5 * time.Second
	defaultGracePeriod    = 60 * time.Second
	minShutdownBound      = 100 * time.Millisecond
	// gatewayShutdownMargin is the fixed reserve before SIGKILL; it is not a setting.
	gatewayShutdownMargin = 15 * time.Second
)

// effectiveDrain is the drain bound Run uses: zero, possible only for a Config built in code, selects the default.
func effectiveDrain(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultShutdownDrain
	}
	return d
}

// TelemetryFlush reads EnvTelemetryFlush. A value that is not a duration of at least 100ms is an error naming the setting;
// the default is returned with it, so the flush still has a bound.
func TelemetryFlush(getenv func(string) string) (time.Duration, error) {
	return readBound(getenv, EnvTelemetryFlush, DefaultTelemetryFlush)
}

// readBound reads one shutdown bound; unset selects def.
func readBound(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(getenv(key))
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	switch {
	case err != nil:
		return def, fmt.Errorf("%s: %q is not a duration such as 10s", key, raw)
	case d < minShutdownBound:
		return def, fmt.Errorf("%s: %s is below the minimum of %s", key, d, minShutdownBound)
	}
	return d, nil
}

// loadShutdown reads the server, close and telemetry bounds and the grace period into cfg and checks that drain, server,
// close, telemetry flush and margin fit the grace period. Every problem is appended to problems.
func loadShutdown(getenv func(string) string, cfg *Config, problems []string) []string {
	if strings.TrimSpace(getenv(envGatewayShutdownDrain)) != "" && cfg.ShutdownTimeout < minShutdownBound {
		problems = append(problems, fmt.Sprintf("%s: %s is below the minimum of %s", envGatewayShutdownDrain, cfg.ShutdownTimeout, minShutdownBound))
	}
	var err error
	for _, b := range []struct {
		key  string
		into *time.Duration
		def  time.Duration
	}{
		{envGatewayShutdownServer, &cfg.ShutdownServer, defaultShutdownServer},
		{envGatewayShutdownClose, &cfg.ShutdownClose, defaultShutdownClose},
		{EnvTelemetryFlush, &cfg.ShutdownTelemetry, DefaultTelemetryFlush},
	} {
		if *b.into, err = readBound(getenv, b.key, b.def); err != nil {
			problems = append(problems, err.Error())
		}
	}
	cfg.GracePeriod = defaultGracePeriod
	if raw := strings.TrimSpace(getenv(envTerminationGrace)); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return append(problems, fmt.Sprintf("%s: %q is not a positive whole number of seconds", envTerminationGrace, raw))
		}
		cfg.GracePeriod = time.Duration(n) * time.Second
	}
	drain := effectiveDrain(cfg.ShutdownTimeout)
	if need := drain + cfg.ShutdownServer + cfg.ShutdownClose + cfg.ShutdownTelemetry + gatewayShutdownMargin; need > cfg.GracePeriod {
		problems = append(problems, fmt.Sprintf("the shutdown bounds need %s (%s %s, %s %s, %s %s, %s %s, margin %s), more than the grace period of %s (%s); lower the bounds or raise the grace period",
			need, envGatewayShutdownDrain, drain, envGatewayShutdownServer, cfg.ShutdownServer, envGatewayShutdownClose, cfg.ShutdownClose,
			EnvTelemetryFlush, cfg.ShutdownTelemetry, gatewayShutdownMargin, cfg.GracePeriod, envTerminationGrace))
	}
	return problems
}

// closePhase is a set of independent closes that run at once. until is its deadline, counted from the anchor: the start
// of the stop, or the moment the first phase with restart set was reached (the end of the server phases), whichever
// came last.
type closePhase struct {
	until time.Duration
	// restart moves the anchor to the moment this phase is reached, so this phase and the later ones are counted
	// from the actual end of the phases before it, not from the start of the stop.
	restart bool
	steps   []shutdown.Step
}

// gatewayStop is the close sequence after the drain. It is a value so that a test can give it steps that hang.
type gatewayStop struct {
	phases []closePhase
}

// run closes the phases in order, each under its own deadline from its anchor. Phases counted from the start of the stop
// give a hung earlier phase no more than its share; a phase with restart set is counted from when it is reached, so a
// server phase that ends early does not lend its unused time to the pools, and one that hangs for its whole bound still
// leaves them the full close bound. A close that does not end in time is logged by name, left behind and returned as an
// error; the later phases still run.
func (s gatewayStop) run(logger *slog.Logger) error {
	anchor := time.Now()
	var errs []error
	for _, p := range s.phases {
		if p.restart {
			// Taken even when the phase has no steps, so that the later phases keep the same anchor.
			anchor = time.Now()
		}
		if len(p.steps) == 0 {
			continue
		}
		ctx, cancel := context.WithDeadline(context.Background(), anchor.Add(p.until))
		errs = append(errs, shutdown.CloseAll(ctx, logger, p.steps...))
		cancel()
	}
	return errors.Join(errs...)
}

// stop builds the close sequence of the gateway from the parts it has; a part that was never built is skipped.
//
//  1. server bound: the profiler and the listeners (until half of it), then the protocol server, which stops the turn
//     workers, waits for its wait group and unregisters the presence (until the whole server bound);
//  2. close bound, counted from the actual end of the server phases: the live-frame bus and the conversation store,
//     which both use the notifier (until half of it), then the notifier, the database pools, and the usage gate followed by the usage pool
//     (until the whole close bound). The worst case stays server bound plus close bound.
func (g *Gateway) stop() (gatewayStop, *closeErrors) {
	server, closing := g.shutdownServer, g.shutdownClose
	if server <= 0 {
		server = defaultShutdownServer
	}
	if closing <= 0 {
		closing = defaultShutdownClose
	}
	var s gatewayStop
	closeErrs := &closeErrors{}
	record := closeErrs.add
	var listeners, serverSteps, services, last []shutdown.Step
	if g.diag != nil {
		listeners = append(listeners, shutdown.Step{Name: "profiler listener", Run: func() { record(g.diag.Close()) }})
	}
	if g.listener != nil {
		listeners = append(listeners, shutdown.Step{Name: "protocol listeners", Run: func() { record(g.listener.Close()) }})
	}
	if g.server != nil {
		serverSteps = append(serverSteps, shutdown.Step{Name: "protocol server", Run: g.server.Close})
	}
	if g.bus != nil {
		services = append(services, shutdown.Step{Name: "live-frame bus", Run: func() { _ = g.bus.Close() }})
	}
	if g.store != nil {
		services = append(services, shutdown.Step{Name: "conversation store", Run: func() { record(g.store.Close()) }})
	}
	if g.notifier != nil {
		last = append(last, shutdown.Step{Name: "notifier", Run: g.notifier.Close})
	}
	if g.appDB != nil {
		last = append(last, shutdown.Step{Name: "application database pool", Run: func() { _ = g.appDB.Close() }})
	}
	if g.workerDB != nil {
		last = append(last, shutdown.Step{Name: "worker database pool", Run: func() { _ = g.workerDB.Close() }})
	}
	if g.dataPool != nil {
		last = append(last, shutdown.Step{Name: "data database pool", Run: g.dataPool.Close})
	}
	// The usage writers are the turn workers, which the protocol server stopped in an earlier phase. The gate's loader
	// reads through the usage pool, so it stops first, in the same step, before the pool closes.
	if g.stopGate != nil || g.usagePool != nil {
		last = append(last, shutdown.Step{Name: "usage gate and usage database pool", Run: func() {
			if g.stopGate != nil {
				g.stopGate()
			}
			if g.usagePool != nil {
				g.usagePool.Close()
			}
		}})
	}
	s.phases = closePhases(server, closing, listeners, serverSteps, services, last)
	return s, closeErrs
}

// closePhases lays the gateway's close groups out over the server bound and then the close bound. The listeners and the
// protocol server have deadlines of their own, so a listener close that hangs cannot use up the time the server's close
// is waited for; likewise the bus and store against the notifier and pools. The close bound restarts when the server
// phases end, so a stuck pool is abandoned within the close bound after a fast server close, and a server close that
// hangs for its whole bound still leaves the pools the whole close bound.
func closePhases(server, closing time.Duration, listeners, serverSteps, services, last []shutdown.Step) []closePhase {
	return []closePhase{
		{until: server / 2, steps: listeners},
		{until: server, steps: serverSteps},
		{until: closing / 2, restart: true, steps: services},
		{until: closing, steps: last},
	}
}

// closeErrors collects the errors the closes themselves return, as opposed to a close that did not end in time. A
// close left behind may still add one after the stop returned, hence the lock.
type closeErrors struct {
	mu   sync.Mutex
	errs []error
}

func (c *closeErrors) add(err error) {
	if err != nil {
		c.mu.Lock()
		c.errs = append(c.errs, err)
		c.mu.Unlock()
	}
}

func (c *closeErrors) join() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errors.Join(c.errs...)
}
