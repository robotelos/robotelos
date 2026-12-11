// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command mcpmock serves a small, real MCP server with deterministic tools, for the end to end stack and for
// local development. It is not a product service: it has no authentication.
//
// Without database settings it serves the six default tools. With MCP_MOCK_DATABASE_URL (a login that is a member
// of robotelos_mcpmock, not a superuser and not BYPASSRLS) and MCP_MOCK_ACCOUNT (the account's UUID) it also serves
// that account's fixture tools from the control database (package pgfixtures); the tools are read once at start.
// Setting only one of the two is an error. The URL comes only from the environment.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock/pgfixtures"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "mcpmock:", err)
		stop()
		os.Exit(1) //nolint:gocritic // stop already ran; nothing else is deferred
	}
}

func run(ctx context.Context, getenv func(string) string) error {
	address := getenv("MCP_MOCK_ADDR")
	if address == "" {
		address = "127.0.0.1:3030"
	}
	handler, closeStore, err := handlerFromEnv(ctx, getenv)
	if err != nil {
		return err
	}
	// The store is closed only after the server finished its shutdown, so no request in flight loses its pool.
	defer closeStore()
	server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	stopped := make(chan struct{})
	serveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		defer close(stopped)
		<-serveCtx.Done()
		shutdown, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelShutdown()
		_ = server.Shutdown(shutdown)
	}()
	slog.Info("mock MCP server listening", "address", address, "paths", "/mcp /sse /health")
	serveErr := server.ListenAndServe()
	cancel()
	<-stopped
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", serveErr)
	}
	return nil
}

// handlerFromEnv returns the handler the environment asks for and the function that releases what it opened.
func handlerFromEnv(ctx context.Context, getenv func(string) string) (http.Handler, func(), error) {
	dsn, account := getenv("MCP_MOCK_DATABASE_URL"), getenv("MCP_MOCK_ACCOUNT")
	switch {
	case dsn == "" && account == "":
		return mcpmock.Handler(), func() {}, nil
	case dsn == "" || account == "":
		return nil, nil, errors.New("MCP_MOCK_DATABASE_URL and MCP_MOCK_ACCOUNT must be set together (or neither)")
	}
	cfg, err := pgfixtures.PoolConfig(dsn, account)
	if err != nil {
		return nil, nil, fmt.Errorf("database mode: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, nil, errors.New("database mode: cannot open the pool")
	}
	handler, err := fixtureHandler(ctx, pool, account)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return handler, pool.Close, nil
}

func fixtureHandler(ctx context.Context, pool *pgxpool.Pool, account string) (http.Handler, error) {
	if err := pgfixtures.CheckRole(ctx, pool); err != nil {
		return nil, fmt.Errorf("database mode: %w", err)
	}
	store, err := pgfixtures.New(ctx, pool, account)
	if err != nil {
		return nil, fmt.Errorf("database mode: %w", err)
	}
	tools, err := store.Tools(ctx)
	if err != nil {
		return nil, fmt.Errorf("database mode: %w", err)
	}
	handler, _, err := mcpmock.FixtureHandler(store, tools)
	if err != nil {
		return nil, fmt.Errorf("database mode: %w", err)
	}
	slog.Info("serving fixture tools from the database", "account", account, "tools", tools)
	return handler, nil
}
