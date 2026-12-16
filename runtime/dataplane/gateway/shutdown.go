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

// The shutdown settings of the gateway role (issue #216). The close bound is a Go duration of at least 100ms and may be
// set in the configuration file like every gateway setting; the grace period is the pod's terminationGracePeriodSeconds,
// which the chart sets.
const (
	// envGatewayShutdownClose is the one deadline of all closes after the drain.
	envGatewayShutdownClose = "ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT"
	// envTerminationGrace is the pod's terminationGracePeriodSeconds in whole seconds; the budget is checked against it.
	envTerminationGrace = "ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
)

const (
	defaultShutdownDrain = 30 * time.Second
	defaultShutdownClose = 10 * time.Second
	defaultGracePeriod   = 60 * time.Second
	minShutdownClose     = 100 * time.Millisecond
	// The telemetry flush of the command (runtime/dataplane/app) and the reserve before SIGKILL.
	gatewayTelemetryBound = 5 * time.Second
	gatewayShutdownMargin = 10 * time.Second
)

// effectiveDrain is the drain bound Run uses: zero selects the default. The budget check uses the same function.
func effectiveDrain(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultShutdownDrain
	}
	return d
}

// loadShutdown reads the close bound and the grace period into cfg and checks that drain, close, telemetry flush and
// margin fit the grace period. Every problem is appended to problems.
func loadShutdown(getenv func(string) string, cfg *Config, problems []string) []string {
	cfg.ShutdownClose = defaultShutdownClose
	if raw := strings.TrimSpace(getenv(envGatewayShutdownClose)); raw != "" {
		d, err := time.ParseDuration(raw)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %q is not a duration such as 10s", envGatewayShutdownClose, raw))
		case d < minShutdownClose:
			problems = append(problems, fmt.Sprintf("%s: %s is below the minimum of %s", envGatewayShutdownClose, d, minShutdownClose))
		default:
			cfg.ShutdownClose = d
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
	if need := drain + cfg.ShutdownClose + gatewayTelemetryBound + gatewayShutdownMargin; need > cfg.GracePeriod {
		problems = append(problems, fmt.Sprintf("the shutdown bounds need %s (drain %s, close %s, telemetry %s, margin %s), more than the grace period of %s (%s); lower ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT or %s, or raise the grace period",
			need, drain, cfg.ShutdownClose, gatewayTelemetryBound, gatewayShutdownMargin, cfg.GracePeriod, envTerminationGrace, envGatewayShutdownClose))
	}
	return problems
}

// closePhase is a set of independent closes that run at once; until is its deadline in quarters of the close bound.
type closePhase struct {
	until int
	steps []shutdown.Step
}

// gatewayStop is the close sequence after the drain. It is a value so that a test can give it steps that hang.
type gatewayStop struct {
	close  time.Duration
	phases []closePhase
}

// run closes the phases in order under the one deadline of the close bound; an earlier phase may use the bound only up
// to its own deadline, so the reserve stays for the later ones. A close that does not end in time is logged by name,
// left behind and returned as an error; the later phases still run.
func (s gatewayStop) run(logger *slog.Logger) error {
	start := time.Now()
	var errs []error
	for _, p := range s.phases {
		if len(p.steps) == 0 {
			continue
		}
		ctx, cancel := context.WithDeadline(context.Background(), start.Add(s.close*time.Duration(p.until)/4))
		errs = append(errs, shutdown.CloseAll(ctx, logger, p.steps...))
		cancel()
	}
	return errors.Join(errs...)
}

// stop builds the close sequence of the gateway from the parts it has; a part that was never built is skipped.
//
//  1. (a quarter of the bound) the profiler and the listeners; then (half the bound) the protocol server, which stops
//     the turn workers and unregisters the presence;
//  2. (three quarters) the live-frame bus and the conversation store, which both use the notifier;
//  3. (the whole bound) the notifier, the database pools, and the usage gate followed by the usage pool.
func (g *Gateway) stop() (gatewayStop, *closeErrors) {
	s := gatewayStop{close: g.shutdownClose}
	if s.close <= 0 {
		s.close = defaultShutdownClose
	}
	closeErrs := &closeErrors{}
	record := closeErrs.add
	var listeners, server, services, last []shutdown.Step
	if g.diag != nil {
		listeners = append(listeners, shutdown.Step{Name: "profiler listener", Run: func() { record(g.diag.Close()) }})
	}
	if g.listener != nil {
		listeners = append(listeners, shutdown.Step{Name: "protocol listeners", Run: func() { record(g.listener.Close()) }})
	}
	if g.server != nil {
		server = append(server, shutdown.Step{Name: "protocol server", Run: g.server.Close})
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
	s.phases = closePhases(listeners, server, services, last)
	return s, closeErrs
}

// closePhases lays the gateway's close groups out over the close bound. The listeners and the protocol server have
// deadlines of their own, so a listener close that hangs cannot use up the time the server's close is waited for.
func closePhases(listeners, server, services, last []shutdown.Step) []closePhase {
	return []closePhase{{until: 1, steps: listeners}, {until: 2, steps: server}, {until: 3, steps: services}, {until: 4, steps: last}}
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
