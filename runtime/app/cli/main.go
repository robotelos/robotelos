// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package cli is the operator's command line tool for the Robotelos platform.
// Commands are grouped by the resource they act on, as in the Supabase and
// Temporal CLIs: "robotelos db migrate ..." today, more groups as the platform grows.
package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"time"

	"github.com/robotelos/robotelos/otelsetup"
)

// Execute runs the command and returns the process exit status. main is the only
// place that exits; everything else returns errors.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// Telemetry follows the standard OTEL_* environment and sends nothing unless it is configured.
	// A command is short-lived, so what it recorded is flushed before it exits.
	tel, err := otelsetup.Setup(ctx, otelsetup.Config{ServiceName: "robotelos-cli", ServiceVersion: buildVersion(), Stdout: io.Discard})
	if err != nil {
		fmt.Fprintln(os.Stderr, "robotelos: telemetry:", err)
		return 2
	}
	defer func() {
		flush, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(flush)
	}()
	return exitStatus(runWithInput(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv, defaultDeps()), os.Stderr)
}

func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "devel"
}
