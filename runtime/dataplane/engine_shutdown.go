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

	"github.com/robotelos/robotelos/runtime/dataplane/gateway"
	"github.com/robotelos/robotelos/runtime/internal/platform/shutdown"
)

// The shutdown settings of the engine role (issue #216). Every bound is a Go duration of at least 100ms. The engine's own
// bounds below may be set in the engine's configuration file; the grace period is the pod's terminationGracePeriodSeconds,
// which the chart sets. The telemetry flush is the one data-plane setting gateway.EnvTelemetryFlush; set it in the
// environment only, because the command's flush reads it from the environment (runtime/dataplane/app), not from a file.
const (
	// envEngineShutdownRun bounds the in-flight pass after the stop signal, answer recording included. An answer that
	// arrived is still recorded for half of it after the signal (engine.Config.AnswerGrace).
	envEngineShutdownRun = "ROBOTELOS_ENGINE_SHUTDOWN_RUN_TIMEOUT"
	// envEngineShutdownRelease bounds giving the claim back at the end of that pass (engine.Config.ReleaseTimeout).
	envEngineShutdownRelease = "ROBOTELOS_ENGINE_SHUTDOWN_RELEASE_TIMEOUT"
	// envEngineShutdownHealth bounds the Shutdown of the health listener.
	envEngineShutdownHealth = "ROBOTELOS_ENGINE_SHUTDOWN_HEALTH_TIMEOUT"
	// envEngineShutdownProgress bounds the wait for the progress lines in flight; then they are cancelled.
	envEngineShutdownProgress = "ROBOTELOS_ENGINE_SHUTDOWN_PROGRESS_TIMEOUT"
	// envEngineShutdownClose is the one deadline of all closes: the profiler, the bus, the store and the providers, then
	// the pools.
	envEngineShutdownClose = "ROBOTELOS_ENGINE_SHUTDOWN_CLOSE_TIMEOUT"
	// envTerminationGrace is the pod's terminationGracePeriodSeconds in whole seconds; the budget is checked against it.
	envTerminationGrace = "ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"
)

const (
	defaultEngineShutdownRun      = 10 * time.Second
	defaultEngineShutdownRelease  = 5 * time.Second
	defaultEngineShutdownHealth   = 5 * time.Second
	defaultEngineShutdownProgress = 20 * time.Second
	defaultEngineShutdownClose    = 5 * time.Second
	defaultEngineGracePeriod      = 60 * time.Second
	minEngineShutdownBound        = 100 * time.Millisecond
	// engineShutdownMargin is the fixed reserve before SIGKILL; it is not a setting.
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
	cfg.ShutdownRun = bound(envEngineShutdownRun, defaultEngineShutdownRun)
	cfg.ShutdownRelease = bound(envEngineShutdownRelease, defaultEngineShutdownRelease)
	cfg.ShutdownHealth = bound(envEngineShutdownHealth, defaultEngineShutdownHealth)
	cfg.ShutdownProgress = bound(envEngineShutdownProgress, defaultEngineShutdownProgress)
	cfg.ShutdownClose = bound(envEngineShutdownClose, defaultEngineShutdownClose)
	telemetry, err := gateway.TelemetryFlush(getenv)
	if err != nil {
		problems = append(problems, err.Error())
	}
	cfg.ShutdownTelemetry = telemetry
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
	need := cfg.ShutdownRun + cfg.ShutdownRelease + cfg.ShutdownHealth + cfg.ShutdownProgress + cfg.ShutdownClose + cfg.ShutdownTelemetry + engineShutdownMargin
	if need > cfg.GracePeriod {
		problems = append(problems, fmt.Sprintf("the shutdown bounds need %s (%s %s, %s %s, %s %s, %s %s, %s %s, %s %s, margin %s), more than the grace period of %s (%s); lower the bounds or raise the grace period",
			need, envEngineShutdownRun, cfg.ShutdownRun, envEngineShutdownRelease, cfg.ShutdownRelease, envEngineShutdownHealth, cfg.ShutdownHealth,
			envEngineShutdownProgress, cfg.ShutdownProgress, envEngineShutdownClose, cfg.ShutdownClose, gateway.EnvTelemetryFlush, cfg.ShutdownTelemetry,
			engineShutdownMargin, cfg.GracePeriod, envTerminationGrace))
	}
	return problems
}

// answerGrace is how long an answer that arrived may still be recorded after the stop signal: half the run bound, so the
// claim release and the end of the pass fit the rest of it.
func answerGrace(run time.Duration) time.Duration {
	if run <= 0 {
		run = defaultEngineShutdownRun
	}
	return run / 2
}

// waitRun waits for the work loop's result on done. While ctx has not ended it waits without a bound; once it has, it waits
// at most bound more. hung reports that the bound expired: the pass still runs, it is logged by name, and the caller must
// not close what the pass may still use.
func waitRun(ctx context.Context, done <-chan error, bound time.Duration, logger *slog.Logger) (hung bool, err error) {
	select {
	case err := <-done:
		return false, err
	case <-ctx.Done():
	}
	timer := time.NewTimer(bound)
	defer timer.Stop()
	select {
	case err := <-done:
		return false, err
	case <-timer.C:
		logger.Error("a shutdown step did not end within its bound; the databases, bus, store and providers are left open for it and the process exits",
			"step", "engine run", "bound", bound.String())
		return true, nil
	}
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
	// servicePools close with the pools only when every service closed in time: a hung service (a tool call) may still
	// hold one of their connections, and closing a pgx pool waits for them. Then they are left to the process exit.
	servicePools []shutdown.Step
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
	pools := s.pools
	if errServices == nil {
		pools = append(append([]shutdown.Step(nil), s.servicePools...), pools...)
	} else if len(s.servicePools) > 0 {
		logger.Warn("a service did not close; the pools it may still use are left to the process exit", "pools", len(s.servicePools))
	}
	errPools := shutdown.CloseAll(poolsCtx, logger, pools...)
	return errors.Join(errServices, errPools)
}

// nonZero is d, or def when d is not above zero: a configuration built without LoadEngineConfig gets the defaults.
func nonZero(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}
