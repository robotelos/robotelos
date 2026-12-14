// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-load drives a load scenario against the delivery path and reports the latency
// from the intended send time to the arrival at every follower, with a check that no event was
// lost, repeated or reordered. Design: docs/architecture/measurement-design.md.
//
// Exit status: 0 when the run is clean and meets its objective; 1 when an event was lost,
// repeated or reordered, a connection failed, an objective was missed, or the run could not be
// carried out; 2 for bad arguments. A run whose generator fell behind its own schedule is
// reported as not usable for a comparison (a warning and "usable": false) but does not fail:
// its numbers are inconclusive, not wrong.
//
// With --out (and so with --suite) the run is recorded (run.json, report.md, all.txt) and the exit
// status is that of the record: 0 pass, 1 fail, 3 incomplete, 4 technical error, 5 cancelled.
// With --judge (which needs --url, --out, a Grafana and an environment) each recorded run is also
// judged by the queries of --stress-dir, asked of Prometheus through Grafana; see judge.go.
// With --accept-baseline the arguments are directories of stored runs, whose baselines are written to
// --stress-dir; no server is asked; see accept.go.
// (judge.go and accept.go are in protocol/app/loadcmd.)
//
// Every flag takes two dashes (--scenario, not -scenario); a stray positional argument is refused
// (exit 2); -h or --help prints the help and exits 0; --version prints the build stamp.
//
// It is a developer tool: it has no parity in the CLI, MCP or UI.
package main

import (
	"io"
	"os"

	"github.com/robotelos/robotelos/internal/version"
	"github.com/robotelos/robotelos/protocol/app/loadcmd"
)

func main() { os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr)) }

// execute runs one command line and returns the exit status. --version needs no run.
func execute(args []string, stdout, stderr io.Writer) int {
	if version.HandleFlag("robotelos-load", args, stdout) {
		return 0
	}
	return loadcmd.Run(args, stdout, stderr)
}
