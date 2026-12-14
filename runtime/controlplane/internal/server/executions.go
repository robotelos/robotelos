// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"

	"google.golang.org/grpc"

	runtimev1 "github.com/robotelos/robotelos/api/robotelos/runtime/v1"
	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/domain/executions"
	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
	"github.com/robotelos/robotelos/runtime/internal/platform/httpserver"
)

// runExecutions serves the Runtime gRPC command and query API and the liveness endpoint until ctx
// ends. Without a database it serves liveness only.
func runExecutions(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if cfg.DatabaseURL == "" {
		logger.Info("database is not configured; serving liveness only")
		return httpserver.New("control-plane", cfg.HTTPAddress, logger).Run(ctx)
	}
	dsn, err := pgdsn.DSNFromEnv(os.Getenv, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		return err
	}
	// The store closes without a deadline: this role does not take bounds.Close, although roleBound counts that bound
	// for it. The budget is therefore an allowance this role does not enforce for its close (issue #216).
	defer func() { _ = store.Close() }()
	service, err := executions.New(store, nil, "local-development", logger)
	if err != nil {
		return err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.RuntimeGRPCAddress)
	if err != nil {
		return fmt.Errorf("listen for the Runtime gRPC API: %w", err)
	}
	grpcServer := grpc.NewServer()
	runtimev1.RegisterRuntimeServer(grpcServer, service)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	serveErrors := make(chan error, 2)
	go func() { serveErrors <- httpserver.New("control-plane", cfg.HTTPAddress, logger).Run(runCtx) }()
	go func() {
		logger.Info("Runtime gRPC API listening", "address", cfg.RuntimeGRPCAddress)
		if err := grpcServer.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			serveErrors <- err
		}
	}()
	select {
	case <-ctx.Done():
	case err := <-serveErrors:
		if err != nil {
			cancel()
			grpcServer.GracefulStop()
			return err
		}
	}
	cancel()
	stopped := make(chan struct{})
	go func() { grpcServer.GracefulStop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(executionsGRPCBound):
		grpcServer.Stop()
	}
	return nil
}

// executionsGRPCBound is how long the executions role drains its gRPC server before it stops it hard. The shutdown
// budget counts it (ShutdownBounds.roleBound).
const executionsGRPCBound = 10 * time.Second
