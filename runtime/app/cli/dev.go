// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/devstack"

	"github.com/spf13/cobra"
)

const devUsage = `robotelos dev runs a complete Robotelos instance on this machine, for testing. It needs Docker for PostgreSQL (or --database-url) and the released server binaries.

Usage:
  robotelos dev up [flags]     start PostgreSQL in Docker, run robotelos-migrate, supervise robotelos-data-plane (Ctrl-C stops it)
  robotelos dev down [--volumes]  stop the processes (works from another terminal), remove the PostgreSQL container; --volumes also deletes its data
  robotelos dev status         show the container state
  robotelos dev doctor         check Docker, the ports and the config before starting; exits 1 on a failure

Flags for up:
  --postgres-port N   host port for PostgreSQL on 127.0.0.1 (default 5433)
  --http ADDR         gateway HTTP with SSE and WebSocket (default 127.0.0.1:8787)
  --grpc ADDR         gateway gRPC (default 127.0.0.1:8788; "off" disables it)
  --context-name NAME context to register and make current (default dev)
  --database-url URL  an existing PostgreSQL (owner URL) instead of the container. The value is visible in process lists:
                      prefer --database-url-file FILE, or ROBOTELOS_DEV_DATABASE_URL in the
                      environment (ROBOTELOS_DATABASE_URL is never used: other tools set it). It is never passed to a
                      child on a command line, and the data plane never receives it.
  --sandbox ADDR      devtools build only: the sandbox of the table and the taxi, a loopback address (default 127.0.0.1:8793; "off" starts none)

up writes the context into the config file and makes it current, and keeps the token in
the state directory next to the config file (~/.robotelos/dev).

up looks for robotelos-data-plane and robotelos-migrate next to this executable, then on PATH, and refuses a binary whose
--version differs from this robotelos. Missing binaries are named with the release archive to download.
Files of the stack (config/, logs/, run/, credentials/) are in the state directory. The data plane gets only the
NOBYPASSRLS login URLs, never the owner URL. This CLI links no server code.

The goal agent (ROBOTELOS_GATEWAY_AGENT=goal, with the models of ROBOTELOS_MODELS_*) and the sandbox providers it books into are
development tools: they need a binary built with "go build -tags devtools ./runtime/cmd/robotelos". A release build refuses the goal agent
and serves the mock agent only. With the goal agent, up runs the engine in the data plane and the sandbox in this process; every booking can be
read back at <sandbox>/v1/effects (robotelos-e2e --effects-url), and the gateway serves the inspection at the --http address (--inspect-url).
`

// devCommand runs "robotelos dev ..." and returns the error for the process to report.
func devCommand(cmd *cobra.Command, sub string, getenv func(string) string) commandAction {
	var o devstack.Options
	flags := cmd.Flags()
	flags.IntVar(&o.PostgresPort, "postgres-port", 5433, "host port for PostgreSQL on 127.0.0.1")
	flags.StringVar(&o.HTTPAddr, "http", "127.0.0.1:8787", "gateway HTTP address")
	flags.StringVar(&o.GRPCAddr, "grpc", "127.0.0.1:8788", "gateway gRPC address; off disables it")
	flags.StringVar(&o.ContextName, "context-name", "dev", "context to register and make current")
	flags.StringVar(&o.SandboxAddr, "sandbox", "127.0.0.1:8793", "devtools build: loopback address of the sandbox providers; off starts none")
	databaseURL := flags.String("database-url", "", "existing PostgreSQL owner URL; no container is created (the value is visible in process lists: prefer --database-url-file or ROBOTELOS_DEV_DATABASE_URL)")
	databaseURLFile := flags.String("database-url-file", "", "file holding the owner URL of an existing PostgreSQL")
	volumes := flags.Bool("volumes", false, "down: also delete the database volume")
	var format *string
	if sub == "status" {
		format = outputFlag(flags)
	}
	return func(ctx context.Context, positional []string, stdout, stderr io.Writer) error {
		if len(positional) != 0 {
			return fmt.Errorf("robotelos dev %s takes no positional arguments, got %q", sub, positional)
		}

		configPath, err := cliconfig.DefaultPath(getenv)
		if err != nil {
			return err
		}
		o.ConfigPath = configPath
		if o.DatabaseURL, err = resolveDatabaseURL(*databaseURL, *databaseURLFile, getenv); err != nil {
			return err
		}
		o.StateDir = devstack.DefaultStateDir(configPath)
		switch sub {
		case "up":
			logger := slog.New(slog.NewTextHandler(stderr, nil))
			return devstack.Up(ctx, o, logger, stdout)
		case "down":
			return devstack.Down(ctx, o, *volumes, stdout)
		case "status":
			if err := validateOutput(*format); err != nil {
				return err
			}
			if *format == "json" {
				state, err := devstack.ContainerState(ctx, o)
				if err != nil {
					return err
				}
				return writeDevStatusJSON(stdout, state, o.HTTPAddr, o.GRPCAddr, o.PostgresPort)
			}
			return devstack.Status(ctx, o, stdout)
		case "doctor":
			results := devstack.Doctor(ctx, o, devstack.DefaultProbes())
			writeDoctorText(stdout, results)
			for _, r := range results {
				if !r.OK {
					return errors.New("some checks failed; see above")
				}
			}
			return nil
		default:
			return errors.New("unknown command \"robotelos dev " + sub + "\"; run \"robotelos dev\" for usage")
		}
	}
}

// writeDoctorText prints one line per check: ok or FAIL, the name, and the detail.
func writeDoctorText(w io.Writer, results []devstack.CheckResult) {
	for _, r := range results {
		mark := "ok   "
		if !r.OK {
			mark = "FAIL "
		}
		_, _ = fmt.Fprintf(w, "%s %-20s %s\n", mark, r.Name, r.Detail)
	}
}

// resolveDatabaseURL returns the owner URL of an external PostgreSQL: the flag, a file, or ROBOTELOS_DEV_DATABASE_URL, in that order of
// precedence; the flag and the file together are refused. Empty means the PostgreSQL container.
func resolveDatabaseURL(flagValue, file string, getenv func(string) string) (string, error) {
	switch {
	case flagValue != "" && file != "":
		return "", errors.New("give --database-url or --database-url-file, not both")
	case flagValue != "":
		return flagValue, nil
	case file != "":
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read --database-url-file: %w", err)
		}
		return strings.TrimSpace(string(raw)), nil
	default:
		return getenv("ROBOTELOS_DEV_DATABASE_URL"), nil
	}
}
