// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package controlplaneapp

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// rotateEpochTimeout bounds the whole command.
const rotateEpochTimeout = 2 * time.Minute

const rotateEpochUsage = "usage: robotelos-control-plane rotate-epoch --yes"

// RotateEpoch is "robotelos-control-plane rotate-epoch --yes". Revisions and generations are compared only within
// an epoch, and a fleet refuses a lower revision for ever. After the control database was restored to an earlier
// point its numbers are lower than what the fleets accepted; rotating the epoch is what makes them take it.
//
// It reads ROBOTELOS_CONTROL_DATABASE_URL, the control database as the robotelos_control role. That is not
// ROBOTELOS_DATABASE_URL, which this binary uses for the executions role. It returns 0 after a rotation, 1 when the
// rotation failed and 2 for a usage or configuration problem; nothing is connected before the arguments and the
// variable are checked. It never prints the URL.
func RotateEpoch(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rotate-epoch", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	confirmed := fs.Bool("yes", false, "")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		if err == nil {
			err = fmt.Errorf("unexpected argument %q", fs.Arg(0))
		}
		_, _ = fmt.Fprintf(stderr, "%v\n%s\n", err, rotateEpochUsage)
		return 2
	}
	if !*confirmed {
		_, _ = fmt.Fprintf(stderr, "rotating the epoch makes every fleet take the snapshot it is given next, whatever its revision: do it after restoring the control database, and re-run with --yes to confirm\n%s\n", rotateEpochUsage)
		return 2
	}
	url := getenv("ROBOTELOS_CONTROL_DATABASE_URL")
	if url == "" {
		_, _ = fmt.Fprintln(stderr, "ROBOTELOS_CONTROL_DATABASE_URL is required: the control database as the robotelos_control role")
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, rotateEpochTimeout)
	defer cancel()
	conn, err := obs.Connect(ctx, url, obs.Providers{})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "connect to the control database: %v\n", err)
		return 1
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	epoch, err := fleetsync.RotateEpoch(ctx, conn)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "rotated the control epoch:", epoch)
	return 0
}
