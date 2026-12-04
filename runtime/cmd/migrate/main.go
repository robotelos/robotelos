// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command migrate (robotelos-migrate) applies, inspects, repairs and creates the SQL migrations, and prepares
// the NOBYPASSRLS login roles. The engine, control and data chains are embedded, so it works from any
// directory. Run "robotelos-migrate help" for the usage.
package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/internal/migratecmd"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if _, err := execute(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
}

// execute runs one command line. handled is true when the line was --version, which needs no database.
func execute(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer) (handled bool, err error) {
	if version.HandleFlag("robotelos-migrate", args, stdout) {
		return true, nil
	}
	return false, migratecmd.Run(ctx, args, migratecmd.Env{
		Getenv: getenv, Stdout: stdout, Stderr: os.Stderr, FS: db.Migrations, Now: time.Now,
	})
}
