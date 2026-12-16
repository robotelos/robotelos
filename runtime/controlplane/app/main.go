// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package controlplaneapp is the Robotelos control plane server. It runs the roles named in
// ROBOTELOS_CONTROLPLANE_ROLES, comma separated:
//
//	accounts    serves the Control API (REST under /api/v1/), the OIDC browser login with session cookies and the
//	            conversation tokens; configured by ROBOTELOS_WEB_*, its own database role (robotelos_web)
//	executions  serves the Runtime gRPC command and query API for executions and the liveness endpoint;
//	            configured by ROBOTELOS_DATABASE_URL, ROBOTELOS_HTTP_ADDR and ROBOTELOS_RUNTIME_GRPC_ADDR (the default)
//
// "robotelos-control-plane rotate-epoch --yes" (RotateEpoch) is the one subcommand: after the control database was
// restored it starts a new epoch, and it reads ROBOTELOS_CONTROL_DATABASE_URL (the robotelos_control login), not
// ROBOTELOS_DATABASE_URL. Its exit status is 0, 1 for a failure and 2 for usage or configuration.
//
// ROBOTELOS_CONTROLPLANE_DIAG_ADDR, a loopback address such as 127.0.0.1:6060, serves the Go profiler (pprof) there;
// empty switches it off, and another than a loopback address is a configuration problem.
//
// Telemetry is configured by the standard OTEL_* variables. Decision: docs/adr/0011.
//
// Exit status: 0 after a clean stop, 1 when a role failed, 2 for a configuration problem.
package controlplaneapp

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/otelsetup"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/server"
)

// Execute runs the application and returns its exit status.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := otelsetup.Setup(ctx, otelsetup.Config{ServiceName: "robotelos-controlplane", ServiceVersion: version.Get().Version})
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("telemetry cannot start", "error", err)
		return 2
	}
	code, flush := run(ctx, tel.Logger)
	// Flush last, so the final spans and logs of the shutdown are delivered, within ROBOTELOS_SHUTDOWN_TELEMETRY_TIMEOUT.
	fctx, cancel := context.WithTimeout(context.Background(), flush)
	defer cancel()
	_ = tel.Shutdown(fctx)
	return code
}

// run returns the exit status and the bound of the telemetry flush that follows.
func run(ctx context.Context, logger *slog.Logger) (int, time.Duration) {
	logger.Info("control plane starting", version.Attrs()...)
	flush, err := server.Run(ctx, os.Getenv, logger)
	var ce *server.ConfigError
	switch {
	case err == nil:
		return 0, flush
	case errors.As(err, &ce):
		logger.Error("control plane cannot start", "error", err)
		return 2, flush
	default:
		logger.Error("control plane stopped", "error", err)
		return 1, flush
	}
}
