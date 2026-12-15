// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

// The shutdown settings of the engine role (issue #216). The two bounds are Go durations of at least 100ms and may be set
// in the engine's configuration file; the grace period is the pod's terminationGracePeriodSeconds, which the chart sets.
const (
	// envEngineShutdownProgress bounds the wait for the progress lines in flight; then they are cancelled.
	envEngineShutdownProgress = "ROBOTELOS_ENGINE_SHUTDOWN_PROGRESS_TIMEOUT"
	// envEngineShutdownClose is the one deadline of all closes: the bus, the store and the providers, then the pools.
	envEngineShutdownClose = "ROBOTELOS_ENGINE_SHUTDOWN_CLOSE_TIMEOUT"
	// envTerminationGrace is the pod's terminationGracePeriodSeconds in whole seconds; the budget is checked against it.
	envTerminationGrace = "ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
)

const (
	defaultEngineShutdownProgress = 10 * time.Second
	defaultEngineShutdownClose    = 10 * time.Second
	defaultEngineGracePeriod      = 60 * time.Second
	minEngineShutdownBound        = 100 * time.Millisecond

	// The fixed steps of the stop, which are constants of their packages and not settings. The run's exit is the engine's
	// shutdownGrace plus its releaseTimeout (5s each), the health listener's Shutdown, the profiler's close and the
	// telemetry flush of the command 5s each; the margin is the reserve before SIGKILL.
	engineRunExitBound   = 10 * time.Second
	engineHealthBound    = 5 * time.Second
	engineDiagBound      = 5 * time.Second
	engineTelemetryBound = 5 * time.Second
	engineShutdownMargin = 10 * time.Second
)

// loadEngineShutdown reads the shutdown settings into cfg and checks that the whole stop fits the grace period. Every
// problem is appended to problems.
func loadEngineShutdown(getenv func(string) string, cfg *EngineConfig, problems []string) []string {
	bound := func(key string, def time.Duration) time.Duration {
		raw := strings.TrimSpace(getenv(key))
		if raw == "" {
			return def
		}
		d, err := time.ParseDuration(raw)
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("%s: %q is not a duration such as 10s", key, raw))
		case d < minEngineShutdownBound:
			problems = append(problems, fmt.Sprintf("%s: %s is below the minimum of %s", key, d, minEngineShutdownBound))
		default:
			return d
		}
		return def
	}
	cfg.ShutdownProgress = bound(envEngineShutdownProgress, defaultEngineShutdownProgress)
	cfg.ShutdownClose = bound(envEngineShutdownClose, defaultEngineShutdownClose)
	cfg.GracePeriod = defaultEngineGracePeriod
	graceOK := true
	if raw := strings.TrimSpace(getenv(envTerminationGrace)); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			problems = append(problems, fmt.Sprintf("%s: %q is not a positive whole number of seconds", envTerminationGrace, raw))
			graceOK = false
		} else {
			cfg.GracePeriod = time.Duration(n) * time.Second
		}
	}
	if !graceOK {
		return problems
	}
	need := engineRunExitBound + engineHealthBound + cfg.ShutdownProgress + cfg.ShutdownClose + engineDiagBound + engineTelemetryBound + engineShutdownMargin
	if need > cfg.GracePeriod {
		problems = append(problems, fmt.Sprintf("the shutdown bounds need %s (run exit %s, health %s, progress %s, close %s, profiler %s, telemetry %s, margin %s), more than the grace period of %s (%s); lower the bounds or raise the grace period",
			need, engineRunExitBound, engineHealthBound, cfg.ShutdownProgress, cfg.ShutdownClose, engineDiagBound, engineTelemetryBound, engineShutdownMargin, cfg.GracePeriod, envTerminationGrace))
	}
	return problems
}

// engineStop is the close sequence of the engine role after its work loop has ended. It is a value so that a test can
// give it steps that hang.
type engineStop struct {
	progress, close time.Duration
	// stopProgress refuses new progress lines and waits up to its bound; false means lines were cancelled.
	stopProgress func(time.Duration) bool
	// services close first and together: the bus, the conversation store, the providers.
	services []shutdown.Step
	// pools close after the services: the bus drains through the engine pool.
	pools []shutdown.Step
}

// newEngineStop builds the stop of a configuration; zero bounds select the defaults.
func newEngineStop(cfg EngineConfig, stopProgress func(time.Duration) bool, services, pools []shutdown.Step) engineStop {
	s := engineStop{progress: cfg.ShutdownProgress, close: cfg.ShutdownClose, stopProgress: stopProgress, services: services, pools: pools}
	if s.progress <= 0 {
		s.progress = defaultEngineShutdownProgress
	}
	if s.close <= 0 {
		s.close = defaultEngineShutdownClose
	}
	return s
}

// run stops the progress lines, then closes the services and then the pools, all closes under the one deadline of the
// close bound. The services may use the bound up to a reserve that is kept for the pools. A progress wait that expires is
// logged and is not an error: a last live line may be lost. A close that does not end in time is logged by name, left
// behind and returned as an error.
func (s engineStop) run(logger *slog.Logger) error {
	if s.stopProgress != nil && !s.stopProgress(s.progress) {
		logger.Warn("a shutdown step did not end within its bound; the lines still in flight were cancelled",
			"step", "progress lines", "bound", s.progress.String())
	}
	start := time.Now()
	reserve := s.close / 4
	servicesCtx, cancelServices := context.WithDeadline(context.Background(), start.Add(s.close-reserve))
	defer cancelServices()
	errServices := shutdown.CloseAll(servicesCtx, logger, s.services...)
	poolsCtx, cancelPools := context.WithDeadline(context.Background(), start.Add(s.close))
	defer cancelPools()
	errPools := shutdown.CloseAll(poolsCtx, logger, s.pools...)
	return errors.Join(errServices, errPools)
}
