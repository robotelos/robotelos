// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command migrate applies the Runtime-owned SQL migrations to PostgreSQL.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/internal/persistence/postgres"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
)

func main() {
	if version.HandleFlag("robotelos-migrate", os.Args[1:], os.Stdout) {
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.DatabaseURL == "" {
		return errors.New("ROBOTELOS_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	store, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	dir := os.Getenv("ROBOTELOS_MIGRATIONS_DIR")
	if dir == "" {
		dir = "db/migrations" + string(os.PathListSeparator) + "db/control/migrations"
	}
	return store.Migrate(ctx, dir)
}
