// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package dataplaneapp is the Robotelos data plane server. It runs the roles named in
// ROBOTELOS_DATAPLANE_ROLES, comma separated:
//
//	engine   advances durable conversation runs and their operations;
//	         configured by ROBOTELOS_ENGINE_*
//	dispatch polls the execution dispatch outbox and runs assignments (the default)
//	gateway  serves the conversation protocol over HTTP with SSE, WebSocket and gRPC on PostgreSQL;
//	         configured by ROBOTELOS_GATEWAY_*, see deploy/gateway/README.md
//
// The engine role has two optional listeners, both off when their variable is empty. ROBOTELOS_ENGINE_DIAG_ADDR, a loopback
// address such as 127.0.0.1:6060, serves the Go profiler (pprof) there. ROBOTELOS_ENGINE_HTTP_ADDR serves GET /healthz (503 when
// the work loop has stopped or one pass has run longer than ROBOTELOS_ENGINE_PASS_LIMIT) and GET /readyz (503 as soon as the
// engine is asked to stop, or when a database does not answer or the schema is too old); the model is not checked.
//
// The engine's stop is bounded by ROBOTELOS_ENGINE_SHUTDOWN_RUN_TIMEOUT (default 10s, the pass in flight),
// ROBOTELOS_ENGINE_SHUTDOWN_RELEASE_TIMEOUT (5s, the claim release), ROBOTELOS_ENGINE_SHUTDOWN_HEALTH_TIMEOUT (5s, the health
// listener), ROBOTELOS_ENGINE_SHUTDOWN_PROGRESS_TIMEOUT (20s, the live progress lines, which are then cancelled: logged, not
// an error) and ROBOTELOS_ENGINE_SHUTDOWN_CLOSE_TIMEOUT (5s, all closes); a close that does not end in time is logged by name
// and makes the exit status 1. The gateway's stop is bounded by ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT (30s, the drain),
// ROBOTELOS_GATEWAY_SHUTDOWN_SERVER_TIMEOUT (5s) and ROBOTELOS_GATEWAY_SHUTDOWN_CLOSE_TIMEOUT (5s). The telemetry flush is
// ROBOTELOS_DATAPLANE_SHUTDOWN_TELEMETRY_TIMEOUT (5s, environment only). Every bound is at least 100ms. A role refuses to
// start when its whole stop and its fixed margin (engine 10s, gateway 15s) do not fit
// ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS (default 60).
//
// Telemetry is configured by the standard OTEL_* variables. Decision: docs/adr/0011.
//
// Exit status: 0 after a clean stop, 1 when a role failed, 2 for a configuration problem.
package dataplaneapp

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/otelsetup"
	"github.com/robotelos/robotelos/runtime/dataplane"
	"github.com/robotelos/robotelos/runtime/dataplane/gateway"
)

// Execute runs the application and returns its exit status.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := otelsetup.Setup(ctx, otelsetup.Config{ServiceName: "robotelos-dataplane", ServiceVersion: version.Get().Version})
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("telemetry cannot start", "error", err)
		return 2
	}
	code := run(ctx, tel.Logger)
	// Flush last, so the final spans and logs of the shutdown are delivered. A wrong bound refused the start in Run and
	// flushes with the default here; the bound counts in the shutdown budgets of the engine and the gateway.
	flush, _ := gateway.TelemetryFlush(os.Getenv)
	fctx, cancel := context.WithTimeout(context.Background(), flush)
	defer cancel()
	_ = tel.Shutdown(fctx)
	return code
}

func run(ctx context.Context, logger *slog.Logger) int {
	logger.Info("data plane starting", version.Attrs()...)
	err := dataplane.Run(ctx, os.Getenv, logger)
	var ce *dataplane.ConfigError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ce):
		logger.Error("data plane cannot start", "error", err)
		return 2
	default:
		logger.Error("data plane stopped", "error", err)
		return 1
	}
}
