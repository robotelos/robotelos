// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleetagent runs next to a fleet. It dials the control plane's fleet coordinator with
// the fleet's credential, activates the releases the fleet must serve into a directory the data
// plane reads, and projects the fleet's shared runtime pools as AgentRuntimePool resources that
// the runtime operator reconciles. It never listens for the control plane, and with the control
// plane unreachable it keeps serving the last snapshot it accepted.
//
// ROBOTELOS_FLEET_DIAG_ADDR, a loopback address such as 127.0.0.1:6060, serves the Go profiler (pprof) there; empty
// switches it off, and another than a loopback address is a configuration error.
//
// Exit status (ADR 0045): 0 when a signal stopped the agent; 2 for a configuration error, found before anything
// listens or dials; 1 for a failure after that, such as the diagnostics listener, the TLS files, the data database
// or Kubernetes. A telemetry set-up failure also exits 2.
package fleetagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/fleetlink"
	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/operator/api/v1alpha1"
	"github.com/robotelos/robotelos/operator/projector"
	"github.com/robotelos/robotelos/otelsetup"
	"github.com/robotelos/robotelos/protocol/server/diag"
	"github.com/robotelos/robotelos/releasestore"
)

// Execute runs the agent and returns the exit status, so that the telemetry is flushed before the
// process exits (os.Exit skips deferred calls).
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Logs, traces and metrics follow the standard OTEL_* environment. With none set, logs go to
	// standard error as JSON and nothing else leaves the process.
	tel, err := otelsetup.Setup(ctx, otelsetup.Config{ServiceName: "robotelos-fleet-agent", ServiceVersion: version.Get().Version, Stdout: os.Stderr})
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("telemetry cannot start", "error", err)
		return 2
	}
	defer shutdownTelemetry(tel.Shutdown, shutdownBound)
	return exitStatus(ctx, tel.Logger, run(ctx, tel.Logger))
}

// configError is a configuration problem found before the agent started its work. The agent exits with 2 for it,
// even when a signal already ended ctx, and with 1 for a failure while it runs (ADR 0045).
type configError struct{ err error }

func (e *configError) Error() string { return e.err.Error() }
func (e *configError) Unwrap() error { return e.err }

// exitStatus maps what run returned to the exit status and logs a failure once. An error after a signal ended ctx
// is the shutdown, not a failure.
func exitStatus(ctx context.Context, logger *slog.Logger, err error) int {
	var cfgErr *configError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &cfgErr):
		logger.Error("fleet-agent stopped", "error", err)
		return 2
	case ctx.Err() != nil:
		return 0
	default:
		logger.Error("fleet-agent stopped", "error", err)
		return 1
	}
}

// newRuntime activates releases in a data database when one is configured (ADR 0013), else in a
// directory. With a data database the writer also reads the revision marks (ADR 0049); a directory has none. The
// returned function releases what the runtime holds.
func newRuntime(ctx context.Context, cfg config) (fleet.Runtime, fleet.RevisionMarks, func(), error) {
	if cfg.dataDatabaseURL == "" {
		rt, err := fleet.NewDirRuntime(cfg.releaseDir)
		return rt, nil, func() {}, err
	}
	pool, err := pgxpool.New(ctx, cfg.dataDatabaseURL)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("configure the data database pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, nil, nil, fmt.Errorf("connect to the data database: %w", err)
	}
	w, err := releasestore.NewWriter(pool)
	if err != nil {
		pool.Close()
		return nil, nil, nil, err
	}
	return w, w, pool.Close, nil
}

func run(ctx context.Context, logger *slog.Logger) error {
	logger.Info("fleet-agent starting", version.Attrs()...)
	cfg, err := loadConfig(os.Getenv, os.ReadFile)
	if err != nil {
		return &configError{err}
	}
	if cfg.diagAddr != "" {
		l, err := diag.Start(cfg.diagAddr)
		if err != nil {
			return fmt.Errorf("start diagnostics: %w", err)
		}
		defer func() {
			if err := l.Close(); err != nil {
				logger.Warn("the diagnostics listener did not close cleanly", "error", err)
			}
		}()
		logger.Info("diagnostics listening", "address", l.Addr())
	}
	opts := fleetlink.Options{
		Transport: cfg.transport, GRPCAddress: cfg.address, URL: cfg.url, Credential: cfg.credential,
		OnSwitch: func(from, to string, cause error) {
			logger.Warn("the coordinator is now reached over another transport", "from", from, "to", to, "cause", cause.Error())
		},
	}
	if !cfg.insecure {
		tlsConfig, err := fleet.ClientTLS(fleet.TLSFiles{CAFile: cfg.caFile, CertFile: cfg.certFile, KeyFile: cfg.keyFile})
		if err != nil {
			return fmt.Errorf("configure TLS: %w", err)
		}
		opts.TLS = tlsConfig
	}
	control, err := fleetlink.Dial(opts)
	if err != nil {
		return fmt.Errorf("prepare the connection to the coordinator: %w", err)
	}
	defer closeWithin(logger, "coordinator connection", func() { _ = control.Close() }, shutdownBound)
	runtimeAdapter, marks, closeRuntime, err := newRuntime(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeWithin(logger, "data database pool", closeRuntime, shutdownBound)
	cache, err := fleet.NewFileCache(cfg.cacheDir)
	if err != nil {
		return err
	}
	var infra fleet.Infra
	if !cfg.skipPools {
		scheme := runtime.NewScheme()
		if err := clientgoscheme.AddToScheme(scheme); err != nil {
			return fmt.Errorf("register Kubernetes types: %w", err)
		}
		if err := v1alpha1.AddToScheme(scheme); err != nil {
			return err
		}
		kubeConfig, err := ctrl.GetConfig()
		if err != nil {
			return fmt.Errorf("load Kubernetes config: %w", err)
		}
		kube, err := client.New(kubeConfig, client.Options{Scheme: scheme})
		if err != nil {
			return fmt.Errorf("create Kubernetes client: %w", err)
		}
		if infra, err = projector.New(kube, cfg.namespace); err != nil {
			return err
		}
	}
	revoker, closeRevoker, err := newRevoker(ctx, cfg.revokerDatabaseURL)
	if err != nil {
		return err
	}
	defer closeRevoker()
	agent, err := fleet.New(control, runtimeAdapter, infra, cache, fleet.Options{Logger: logger, SecretRevoker: revoker, Marks: marks})
	if err != nil {
		return err
	}
	logger.Info("fleet-agent running", "coordinator", cfg.address, "url", cfg.url, "transports", control.Transports(), "pools", infra != nil,
		"secret_revocations", revoker != nil)
	return agent.Run(ctx)
}
