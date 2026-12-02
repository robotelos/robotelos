// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command harness serves the runtime-to-harness gRPC contract on a TCP port
// and HTTP liveness and readiness probes on another. It runs as a plain
// process, in a container, or in a Kubernetes pod.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"

	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
	harness "github.com/robotelos/robotelos/harness/internal"
	"github.com/robotelos/robotelos/harness/operations"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("harness stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	grpcAddr := envOr("HARNESS_GRPC_ADDR", ":9090")
	probeAddr := envOr("HARNESS_HTTP_ADDR", ":8081")

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", grpcAddr)
	if err != nil {
		return fmt.Errorf("listen grpc %s: %w", grpcAddr, err)
	}
	grpcServer := grpc.NewServer()
	harnessv1.RegisterHarnessServer(grpcServer, harness.NewGRPCServer(harness.NewRuntime(operations.Default())))

	probes := &http.Server{Addr: probeAddr, Handler: harness.ProbeHandler(), ReadHeaderTimeout: 5 * time.Second}

	errs := make(chan error, 2)
	go func() { errs <- grpcServer.Serve(listener) }()
	go func() {
		if err := probes.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()
	logger.Info("harness started", "grpc", grpcAddr, "probes", probeAddr)

	select {
	case <-ctx.Done():
	case err := <-errs:
		if err != nil {
			return err
		}
	}

	// On SIGTERM, drain in-flight calls before exiting.
	grpcServer.GracefulStop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return probes.Shutdown(shutdownCtx)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
