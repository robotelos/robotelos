// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command migrate (robotelos-migrate) applies, inspects, repairs and creates the SQL migrations, and prepares
// the NOBYPASSRLS login roles. The engine, control and data chains are embedded, so it works from any
// directory. Run "robotelos-migrate --help" for the usage.
//
// Exit status: 0 on success, for --help and for --version; 1 when a migration or the database failed (one JSON
// line on stdout); 2 for a usage or configuration mistake (one line on stderr).
package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/robotelos/robotelos/db"
	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/runtime/app/migratecmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is main with its context, arguments, environment and streams injected; it returns the exit status. Exactly
// --version is answered here and needs no database.
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if version.HandleFlag("robotelos-migrate", args, stdout) {
		return 0
	}
	return migratecmd.Run(ctx, args, migratecmd.Env{
		Getenv: getenv, Stdout: stdout, Stderr: stderr, FS: db.Migrations, Now: time.Now,
	})
}
