// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-e2e drives scenario specs against a deployed Robotelos the way a client does, over
// a network transport, and reports what the client saw. It is the one end-to-end suite of
// docs/architecture/test-pyramid.md.
//
//	robotelos-e2e --url ws://127.0.0.1:8788/v1/ws --transport ws --agent goal --specs runtime/internal/evalkit/e2e/testdata/specs
//	robotelos-e2e ... --profile live --k 5 --out baseline.json     # evaluate: every spec five times
//	robotelos-e2e ... --profile live --k 5 --baseline baseline.json  # exit 1 if worse than the baseline
//	robotelos-e2e ... --store reports --suite smoke --baseline-latest  # compare with the last run of the same suite, profile and channel, then keep this one
//
// The token is read from an environment variable (ROBOTELOS_E2E_TOKEN, or the one --token-env
// names) and is never an argument and never written to a report. With k=1 the run is a check:
// every spec once, a failing spec exits 1. With a larger k it is an evaluation: pass^k and the
// comparison with a baseline.
//
// Exit codes: 0 all specs passed (or no regression against the baseline), 1 a spec failed or a
// regression was found, 2 wrong usage or an error.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2ecli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(e2ecli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, e2ecli.Config{Name: "robotelos-e2e", Codes: e2ecli.LegacyCodes}))
}
