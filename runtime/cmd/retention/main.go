// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command retention closes idle conversations and deletes expired ones (ADR 0004), and deletes things past their period (ADR 0066).
// It connects as a login role that is a member of robotelos_retention.
//
//	ROBOTELOS_RETENTION_DATABASE_URL   required, e.g. postgres://svc_retention:...@host/db
//	ROBOTELOS_RETENTION_INTERVAL       time between passes, default 1m
//	ROBOTELOS_RETENTION_BATCH_SIZE     conversations per pass, default 100
//	ROBOTELOS_RETENTION_RECEIPT_TTL    command receipt lifetime, default 720h
//	ROBOTELOS_RETENTION_TURN_TTL       finished agent turn lifetime, default 744h (not below the receipt TTL)
//	ROBOTELOS_THINGS_RETENTION         how long a thing is kept after it is over, e.g. 2160h (ADR 0066); unset deletes none
//
// It is safe to run several copies: a conversation is claimed with SKIP LOCKED.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/retention"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(ctx, logger, os.Getenv); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("retention stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, getenv func(string) string) error {
	url := getenv("ROBOTELOS_RETENTION_DATABASE_URL")
	if url == "" {
		return errors.New("ROBOTELOS_RETENTION_DATABASE_URL is required")
	}
	url, err := pgdsn.DSNFromEnv(getenv, url)
	if err != nil {
		return err
	}
	var cfg retention.Config
	if cfg.Interval, err = duration(getenv, "ROBOTELOS_RETENTION_INTERVAL"); err != nil {
		return err
	}
	if cfg.ReceiptTTL, err = duration(getenv, "ROBOTELOS_RETENTION_RECEIPT_TTL"); err != nil {
		return err
	}
	if cfg.TurnTTL, err = duration(getenv, "ROBOTELOS_RETENTION_TURN_TTL"); err != nil {
		return err
	}
	if cfg.UsageRetention, err = duration(getenv, "ROBOTELOS_RETENTION_USAGE_RETENTION"); err != nil {
		return err
	}
	if cfg.ThingRetention, err = duration(getenv, "ROBOTELOS_THINGS_RETENTION"); err != nil {
		return err
	}
	if v := getenv("ROBOTELOS_RETENTION_BATCH_SIZE"); v != "" {
		if cfg.BatchSize, err = strconv.Atoi(v); err != nil || cfg.BatchSize <= 0 {
			return fmt.Errorf("ROBOTELOS_RETENTION_BATCH_SIZE must be a positive number, got %q", v)
		}
	}
	db := obs.OpenSQL(url, obs.Providers{})
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(4)
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	p, err := retention.New(db, cfg, logger)
	if err != nil {
		return err
	}
	logger.Info("retention started")
	return p.Run(ctx)
}

func duration(getenv func(string) string, name string) (time.Duration, error) {
	v := getenv(name)
	if v == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as 30m, got %q", name, v)
	}
	return d, nil
}
