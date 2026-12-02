// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/devstack"

	"github.com/spf13/cobra"
)

const devUsage = `robotelos dev runs a complete Robotelos instance on this machine, for testing. It needs Docker.

Usage:
  robotelos dev up [flags]     start PostgreSQL in Docker, apply the migrations, run the gateway (Ctrl-C stops the gateway)
  robotelos dev down [--volumes]  stop and remove the PostgreSQL container; --volumes also deletes its data
  robotelos dev status         show the container state
  robotelos dev doctor         check Docker, the ports and the config before starting; exits 1 on a failure

Flags for up:
  --postgres-port N   host port for PostgreSQL on 127.0.0.1 (default 5433)
  --http ADDR         gateway HTTP with SSE and WebSocket (default 127.0.0.1:8787)
  --grpc ADDR         gateway gRPC (default 127.0.0.1:8788; "off" disables it)
  --context-name NAME context to register and make current (default dev)
  --sandbox ADDR      the sandbox of the table and the taxi, a loopback address (default 127.0.0.1:8793; "off" starts none)

up writes the context into the config file and makes it current, and keeps the token in
the state directory next to the config file (~/.robotelos/dev).

The goal agent and the sandbox are development tools: they need a binary built with "go build -tags devtools ./runtime/cmd/robotelos".
A release build refuses ROBOTELOS_GATEWAY_AGENT=goal and serves the mock agent only.

With ROBOTELOS_GATEWAY_AGENT=goal (and the models of ROBOTELOS_MODELS_*), up also runs the engine that does the work and the sandbox
providers it books into. Every booking is an effect that can be read back at <sandbox>/v1/effects, which robotelos-e2e takes as
--effects-url. The gateway also serves the inspection (counts of what a conversation set in motion) that robotelos-e2e takes
as --inspect-url (the --http address of this command), to judge the criteria about the state of the system. Without the goal agent the gateway answers with the mock agent and nothing else runs.
`

// devCommand runs "robotelos dev ..." and returns the error for the process to report.
func devCommand(cmd *cobra.Command, sub string, getenv func(string) string) commandAction {
	var o devstack.Options
	flags := cmd.Flags()
	flags.IntVar(&o.PostgresPort, "postgres-port", 5433, "host port for PostgreSQL on 127.0.0.1")
	flags.StringVar(&o.HTTPAddr, "http", "127.0.0.1:8787", "gateway HTTP address")
	flags.StringVar(&o.GRPCAddr, "grpc", "127.0.0.1:8788", "gateway gRPC address; off disables it")
	flags.StringVar(&o.ContextName, "context-name", "dev", "context to register and make current")
	flags.StringVar(&o.SandboxAddr, "sandbox", "127.0.0.1:8793", "loopback address of the sandbox providers; off starts none")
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
