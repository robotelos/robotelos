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
// Every flag is a long flag with two dashes (--url, not -url), and the command takes no positional
// arguments: the specs are --specs, or --catalog with --tier. -h or --help prints the help on
// standard output and exits 0. The help also lists flags of robotelos test run that this command
// refuses (--persona, --account, --job-dir).
//
// Exit codes: 0 every spec passed (or no regression against the baseline); 1 a spec failed, a
// regression was found, or a run could not be made against the target; 2 wrong usage, or an error
// outside the run such as an unwritable report, an unreadable baseline or a spec that does not
// load. Cancelled and incomplete runs are not told apart. A code-2 error is
// printed as "robotelos-e2e: message" on standard error, followed by a hint to run the command
// with --help.
package main

import (
	"context"
	"io"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2ecli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run is main with its arguments and streams injected; it returns the exit status.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return clikit.Run(ctx, newCommand(), args, stdout, stderr)
}

// newCommand builds the command. Build a new one for every run: clikit.Run wraps its RunE, and
// the flags hold the values of one run.
func newCommand() *cobra.Command {
	cmd := clikit.New("robotelos-e2e", "Drive scenario specs against a deployed Robotelos and report what the client saw")
	cmd.Long = `Drive scenario specs against a deployed Robotelos the way a client does, over a network
transport, and report what the client saw.

The token is read from an environment variable (ROBOTELOS_E2E_TOKEN, or the one --token-env
names) and is never an argument. With --k 1 the run is a check; with a larger k it is an
evaluation, compared with a baseline when one is given. Every flag takes two dashes, and the
command takes no positional arguments. --persona, --account and --job-dir are for
robotelos test run and are refused here.

Exit codes: 0 passed or no regression; 1 a spec failed, a regression, or a run that could not be made
against the target; 2 wrong usage, or an error outside the run (an unwritable report, an unreadable
baseline, a spec that does not load).`
	cmd.Example = "  robotelos-e2e --url ws://127.0.0.1:8788/v1/ws --transport ws --agent goal --specs runtime/internal/evalkit/e2e/testdata/specs\n" +
		"  robotelos-e2e ... --profile live --k 5 --baseline baseline.json"
	cmd.Args = clikit.NoArgs
	action := e2ecli.ConfigureRun(cmd.Flags(), e2ecli.Config{Name: "robotelos-e2e", Codes: e2ecli.LegacyCodes})
	cmd.RunE = func(c *cobra.Command, _ []string) error {
		// Never hand Cobra's positional arguments to the action: it would read one as --specs.
		// NoArgs has refused them already.
		if code := action(c.Context(), nil, c.OutOrStdout(), c.ErrOrStderr()); code != 0 {
			// The action has printed its own message; a nil Err keeps clikit from printing a second one.
			return &clikit.ExitError{Code: code}
		}
		return nil
	}
	telephony := &cobra.Command{
		Use: "telephony EVIDENCE.json", Short: "Grade a native telephony lab report",
		Long: `Grade a native telephony lab report.

With --profile, grade a version 2 result file against a compatibility profile instead.
Exit codes: 0 passed; 1 failed or incomplete, or the result could not be written; 2 wrong usage.`,
		Args: cobra.ExactArgs(1),
	}
	grade := e2ecli.ConfigureTelephony(telephony.Flags(), e2ecli.Config{Name: "robotelos-e2e telephony", Codes: e2ecli.LegacyCodes})
	telephony.RunE = func(c *cobra.Command, args []string) error {
		if code := grade(c.Context(), args, c.OutOrStdout(), c.ErrOrStderr()); code != 0 {
			return &clikit.ExitError{Code: code}
		}
		return nil
	}
	cmd.AddCommand(telephony)
	return cmd
}
