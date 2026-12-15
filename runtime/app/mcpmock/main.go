// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpmock is the released mock MCP server: it stands in for the MCP server of a customer in tests. It serves
// the server of runtime/internal/mcpmock (the six built-in tools on /mcp, /sse and /health) behind the authentication
// of a customer's server (none, api_key or basic), over TLS off loopback, with extra tools and answers from a fixture
// file. The environment configures it (docs/architecture/mcp-mock-server.md); the secret comes from a file. It has
// no database mode: that stays in the test build runtime/cmd/mcpmock. It is test tooling, not a production server.
//
// Exit status (ADR 0045): 0 when a signal stopped the server; 2 for a configuration error, found before anything
// listens; 1 for a failure after that, such as an occupied address.
package mcpmock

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

	"github.com/robotelos/robotelos/internal/version"
	mock "github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// Execute runs the server the environment configures and returns its exit status.
func Execute() int {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return exitStatus(logger, run(ctx, logger, os.Getenv, nil))
}

// NewHandler returns the handler of the server the settings describe (the variables Execute reads, through getenv),
// for a test that serves it itself. It applies every check Execute applies, the loopback and TLS rules included.
func NewHandler(getenv func(string) string, logger *slog.Logger) (http.Handler, error) {
	cfg, err := loadConfig(getenv)
	if err != nil {
		return nil, err
	}
	return handler(cfg, logger)
}

// configError is a configuration problem found before the server listens. The server exits with 2 for it and with
// 1 for a failure after that (ADR 0045).
type configError struct{ err error }

func (e *configError) Error() string { return e.err.Error() }
func (e *configError) Unwrap() error { return e.err }

// exitStatus maps what run returned to the exit status and logs a failure once.
func exitStatus(logger *slog.Logger, err error) int {
	if err == nil {
		return 0
	}
	logger.Error("mock MCP server stopped", "error", err)
	if _, ok := errors.AsType[*configError](err); ok {
		return 2
	}
	return 1
}

func handler(cfg config, logger *slog.Logger) (http.Handler, error) {
	inner := mock.Handler()
	if cfg.table != nil {
		h, _, err := mock.FixtureHandlerTools(cfg.table, cfg.tools)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", envFixtures, err)
		}
		inner = h
	}
	return requireAuth(cfg, logger, inner), nil
}

// run serves until ctx ends. ready, when not nil, receives the address the server listens on.
// shutdownGrace is how long a stop waits for requests in flight before it closes the connections.
var shutdownGrace = 10 * time.Second

func run(ctx context.Context, logger *slog.Logger, getenv func(string) string, ready func(addr string)) error {
	logger.Info("mock MCP server starting", version.Attrs()...)
	cfg, err := loadConfig(getenv)
	if err != nil {
		return &configError{err}
	}
	h, err := handler(cfg, logger)
	if err != nil {
		return &configError{err}
	}
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", cfg.address)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	server := &http.Server{Handler: h, TLSConfig: cfg.tls, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	tools := make([]string, 0, len(cfg.tools))
	for _, t := range cfg.tools {
		tools = append(tools, t.Name)
	}
	logger.Info("mock MCP server listening", "address", listener.Addr().String(), "paths", "/mcp /sse /health",
		"auth", string(cfg.auth), "tls", cfg.tls != nil, "fixtureTools", tools)
	serveErr := make(chan error, 1)
	go func() {
		if cfg.tls != nil {
			serveErr <- server.ServeTLS(listener, "", "")
			return
		}
		serveErr <- server.Serve(listener)
	}()
	if ready != nil {
		ready(listener.Addr().String())
	}
	select {
	case <-ctx.Done():
		// A signal is a clean stop (exit 0). Requests in flight get the grace period; an SSE stream never ends on its
		// own, so after the grace period the remaining connections are closed.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Warn("mock MCP server closed connections still open after the grace period", "grace", shutdownGrace.String())
			_ = server.Close()
		}
		return nil
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve: %w", err)
	}
}
