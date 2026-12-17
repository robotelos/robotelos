// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"google.golang.org/grpc"

	runtimev1 "github.com/robotelos/robotelos/api/robotelos/runtime/v1"
	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/domain/executions"
	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
)

// runExecutions serves the Runtime gRPC command and query API and the liveness endpoint until ctx ends. Without a
// database it serves liveness only. Whatever path it returns by, one bounded stop sequence stops what it started: the
// liveness HTTP server (bounds.ExecutionsHTTP), the gRPC server (bounds.ExecutionsGRPC), then the store and the
// listeners under bounds.Close (roleStop).
func runExecutions(ctx context.Context, cfg config.Config, bounds ShutdownBounds, logger *slog.Logger) (err error) {
	stop := newRoleStop(logger, bounds.Close)
	defer func() { err = errors.Join(err, stop.run()) }()
	serveErrors := make(chan error, 2)
	if cfg.DatabaseURL == "" {
		logger.Info("database is not configured; serving liveness only")
		if err := serveExecutionsLiveness(ctx, cfg.HTTPAddress, bounds.ExecutionsHTTP, stop, serveErrors, logger); err != nil {
			return err
		}
		return awaitExecutions(ctx, serveErrors)
	}
	dsn, err := pgdsn.DSNFromEnv(os.Getenv, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		return err
	}
	stop.closeStep("runtime store", func() {
		if err := store.Close(); err != nil {
			logger.Warn("the runtime store did not close cleanly", "error", err)
		}
	})
	service, err := executions.New(store, nil, "local-development", logger)
	if err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.RuntimeGRPCAddress)
	if err != nil {
		return fmt.Errorf("listen for the Runtime gRPC API: %w", err)
	}
	stop.listener("executions gRPC listener", listener)
	grpcServer := grpc.NewServer()
	runtimev1.RegisterRuntimeServer(grpcServer, service)
	stop.grpc("executions gRPC", grpcServer, bounds.ExecutionsGRPC)
	if err := serveExecutionsLiveness(ctx, cfg.HTTPAddress, bounds.ExecutionsHTTP, stop, serveErrors, logger); err != nil {
		return err
	}
	go func() {
		logger.Info("Runtime gRPC API listening", "address", cfg.RuntimeGRPCAddress)
		if err := grpcServer.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			serveErrors <- fmt.Errorf("serve the Runtime gRPC API: %w", err)
		}
	}()
	return awaitExecutions(ctx, serveErrors)
}

// awaitExecutions returns nil when ctx ends and the first server error otherwise; the deferred stop sequence then stops
// the servers within their bounds.
func awaitExecutions(ctx context.Context, serveErrors <-chan error) error {
	select {
	case <-ctx.Done():
		return nil
	case err := <-serveErrors:
		return err
	}
}

// serveExecutionsLiveness opens the liveness listener, registers it and its server with the stop sequence, and serves
// /healthz until the sequence shuts the server down. An error of Serve other than the shutdown goes to serveErrors.
func serveExecutionsLiveness(ctx context.Context, address string, bound time.Duration, stop *roleStop, serveErrors chan<- error, logger *slog.Logger) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("listen for the executions liveness endpoint: %w", err)
	}
	stop.listener("executions HTTP listener", listener)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	stop.httpServer("executions HTTP", server, bound)
	go func() {
		logger.Info("executions liveness listening", "address", listener.Addr().String())
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			serveErrors <- fmt.Errorf("serve the executions liveness endpoint: %w", err)
		}
	}()
	return nil
}
