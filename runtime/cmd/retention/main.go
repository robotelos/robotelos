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
//
//	retention erase --account ACCOUNT --owner PRINCIPAL
//
// erases the things of one person (ADR 0066 decision 5). It asks the person's open work to stop and exits with status 1 while some is
// still open; run it again until it succeeds. It erases things only, not the Operation ledger and not the journal.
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
	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/retention"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	os.Exit(clikit.Run(ctx, command(logger, os.Getenv), os.Args[1:], os.Stdout, os.Stderr))
}

// command runs the passes, or the erasure of one person's things.
func command(logger *slog.Logger, getenv func(string) string) *cobra.Command {
	root := clikit.New("retention", "Delete what is past its retention period")
	root.Args = clikit.NoArgs
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		if err := run(cmd.Context(), logger, getenv); err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	}
	var account, owner string
	erase := &cobra.Command{
		Use: "erase", Short: "Erase the things of one person", Args: clikit.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if account == "" || owner == "" {
				return clikit.Usagef("--account and --owner are both required")
			}
			p, closeDB, err := open(cmd.Context(), logger, getenv)
			if err != nil {
				return err
			}
			defer closeDB()
			res, err := p.Erase(cmd.Context(), account, owner)
			// Counts only: what was erased is not repeated in a log.
			logger.Info("erasure", "account", account, "asked_to_stop", res.Asked, "open_runs", res.OpenRuns,
				"standing_goals", res.Standing, "things_erased", res.Things)
			return err
		},
	}
	erase.Flags().StringVar(&account, "account", "", "account of the person")
	erase.Flags().StringVar(&owner, "owner", "", "principal of the person")
	root.AddCommand(erase)
	return root
}

func run(ctx context.Context, logger *slog.Logger, getenv func(string) string) error {
	p, closeDB, err := open(ctx, logger, getenv)
	if err != nil {
		return err
	}
	defer closeDB()
	logger.Info("retention started")
	return p.Run(ctx)
}

// open reads the settings and connects; the caller closes.
func open(ctx context.Context, logger *slog.Logger, getenv func(string) string) (*retention.Purger, func(), error) {
	url := getenv("ROBOTELOS_RETENTION_DATABASE_URL")
	if url == "" {
		return nil, nil, errors.New("ROBOTELOS_RETENTION_DATABASE_URL is required")
	}
	url, err := pgdsn.DSNFromEnv(getenv, url)
	if err != nil {
		return nil, nil, err
	}
	var cfg retention.Config
	if cfg.Interval, err = duration(getenv, "ROBOTELOS_RETENTION_INTERVAL"); err != nil {
		return nil, nil, err
	}
	if cfg.ReceiptTTL, err = duration(getenv, "ROBOTELOS_RETENTION_RECEIPT_TTL"); err != nil {
		return nil, nil, err
	}
	if cfg.TurnTTL, err = duration(getenv, "ROBOTELOS_RETENTION_TURN_TTL"); err != nil {
		return nil, nil, err
	}
	if cfg.UsageRetention, err = duration(getenv, "ROBOTELOS_RETENTION_USAGE_RETENTION"); err != nil {
		return nil, nil, err
	}
	if cfg.ThingRetention, err = duration(getenv, "ROBOTELOS_THINGS_RETENTION"); err != nil {
		return nil, nil, err
	}
	if v := getenv("ROBOTELOS_RETENTION_BATCH_SIZE"); v != "" {
		if cfg.BatchSize, err = strconv.Atoi(v); err != nil || cfg.BatchSize <= 0 {
			return nil, nil, fmt.Errorf("ROBOTELOS_RETENTION_BATCH_SIZE must be a positive number, got %q", v)
		}
	}
	db := obs.OpenSQL(url, obs.Providers{})
	closeDB := func() { _ = db.Close() }
	db.SetMaxOpenConns(4)
	if err := db.PingContext(ctx); err != nil {
		closeDB()
		return nil, nil, fmt.Errorf("ping database: %w", err)
	}
	p, err := retention.New(db, cfg, logger)
	if err != nil {
		closeDB()
		return nil, nil, err
	}
	return p, closeDB, nil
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
