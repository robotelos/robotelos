// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command mcpmock serves a small, real MCP server with deterministic tools, for the end to end stack and for
// local development. It is not a product service: it has no authentication.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mcpmock:", err)
		os.Exit(1)
	}
}

func run() error {
	address := os.Getenv("MCP_MOCK_ADDR")
	if address == "" {
		address = "127.0.0.1:3030"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	server := &http.Server{Addr: address, Handler: mcpmock.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	slog.Info("mock MCP server listening", "address", address, "paths", "/mcp /sse /health")
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
