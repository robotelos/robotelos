// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// getBilling shows the plan of the account and the plans it could move to (robotelos get billing). It needs billing.read.
func getBilling(string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		page, err := c.Billing.GetPlanPage(ctx, &controlplanev1.GetPlanPageRequest{AccountId: acct})
		if err != nil {
			return err
		}
		return emit(stdout, format, page, func(w io.Writer) error { return printPlanPage(w, page) })
	}, nil
}

// getInvoices lists the bill preview and the past invoices of the account (robotelos get invoices). It needs billing.read.
func getInvoices(string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		resp, err := c.Billing.ListInvoices(ctx, &controlplanev1.ListInvoicesRequest{AccountId: acct})
		if err != nil {
			return err
		}
		return emit(stdout, format, resp, func(w io.Writer) error { return printInvoices(w, resp.GetInvoices()) })
	}, nil
}

func printInvoices(w io.Writer, invoices []*controlplanev1.Invoice) error {
	if len(invoices) == 0 {
		if _, err := fmt.Fprintln(w, "no invoices"); err != nil {
			return fmt.Errorf("write the invoices: %w", err)
		}
		return nil
	}
	day := cliDay
	for i, inv := range invoices {
		if i > 0 {
			if _, err := fmt.Fprintln(w); err != nil {
				return fmt.Errorf("write the invoices: %w", err)
			}
		}
		number, state := inv.GetNumber(), inv.GetStatus()
		if inv.GetPreview() {
			number = "preview"
		}
		if _, err := fmt.Fprintf(w, "%s  %s  %s to %s  %s %s\n", number, state, day(inv.GetPeriodFrom()), day(inv.GetPeriodTo()), inv.GetTotal(), inv.GetCurrency()); err != nil {
			return fmt.Errorf("write the invoices: %w", err)
		}
		for _, l := range inv.GetLines() {
			if _, err := fmt.Fprintf(w, "  %s  x%s  %s %s\n", l.GetName(), l.GetQuantity(), l.GetTotal(), inv.GetCurrency()); err != nil {
				return fmt.Errorf("write the invoices: %w", err)
			}
		}
	}
	return nil
}

func printSubscription(w io.Writer, s *controlplanev1.Subscription) error {
	if _, err := fmt.Fprintf(w, "%s version %d, %s, subscription %s", s.GetPlanKey(), s.GetPlanVersion(), s.GetStatus(), s.GetId()); err != nil {
		return fmt.Errorf("write the subscription: %w", err)
	}
	if s.GetActiveFrom() != nil {
		if _, err := fmt.Fprintf(w, ", from %s", cliDay(s.GetActiveFrom())); err != nil {
			return fmt.Errorf("write the subscription: %w", err)
		}
	}
	if s.GetActiveTo() != nil {
		if _, err := fmt.Fprintf(w, ", until %s", cliDay(s.GetActiveTo())); err != nil {
			return fmt.Errorf("write the subscription: %w", err)
		}
	}
	_, err := fmt.Fprintln(w)
	return err
}

// cliDay is a timestamp as a UTC date; an absent one is "-" and not the first of January 1970.
func cliDay(t *timestamppb.Timestamp) string {
	if t == nil {
		return "-"
	}
	return t.AsTime().UTC().Format(time.DateOnly)
}

func printPlanPage(w io.Writer, page *controlplanev1.PlanPage) error {
	if page.GetSubscription() == nil {
		if _, err := fmt.Fprintln(w, "plan     no plan"); err != nil {
			return fmt.Errorf("write the plan page: %w", err)
		}
	} else {
		if _, err := fmt.Fprint(w, "plan     "); err != nil {
			return fmt.Errorf("write the plan page: %w", err)
		}
		if err := printSubscription(w, page.GetSubscription()); err != nil {
			return fmt.Errorf("write the plan page: %w", err)
		}
	}
	if page.GetPending() != nil {
		if _, err := fmt.Fprint(w, "pending  "); err != nil {
			return fmt.Errorf("write the plan page: %w", err)
		}
		if err := printSubscription(w, page.GetPending()); err != nil {
			return fmt.Errorf("write the plan page: %w", err)
		}
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "PLAN\tVERSION\tCURRENCY\tFEE\tCURRENT\tSELECTABLE\tFEE DELTA\tCREDITS DELTA\tREASON"); err != nil {
		return fmt.Errorf("write the plan page: %w", err)
	}
	for _, o := range page.GetOptions() {
		p := o.GetPlan()
		if _, err := fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.GetKey(), p.GetVersion(), p.GetCurrency(), p.GetBaseFee(),
			yesNo(o.GetCurrent()), yesNo(o.GetSelectable()), signedDecimal(o.GetFeeDelta()), signedInt(o.GetCreditsDelta()), o.GetReason()); err != nil {
			return fmt.Errorf("write the plan page: %w", err)
		}
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("write the plan page: %w", err)
	}
	return nil
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func signedInt(n int64) string {
	if n > 0 {
		return fmt.Sprintf("+%d", n)
	}
	return strconv.FormatInt(n, 10)
}

// signedDecimal marks an increase of a decimal string; a decrease already carries its minus sign.
func signedDecimal(s string) string {
	if s == "" || s == "0" || s[0] == '-' || s[0] == '+' {
		return s
	}
	return "+" + s
}

// changeTimingFlag maps the --when flag to the timing of the request.
func changeTimingFlag(when string) (controlplanev1.ChangeTiming, error) {
	switch when {
	case "now":
		return controlplanev1.ChangeTiming_CHANGE_TIMING_NOW, nil
	case "period-end":
		return controlplanev1.ChangeTiming_CHANGE_TIMING_PERIOD_END, nil
	}
	return controlplanev1.ChangeTiming_CHANGE_TIMING_UNSPECIFIED, errors.New("--when must be now or period-end")
}

func printSubscribed(w io.Writer, verb string, s *controlplanev1.Subscription) error {
	if _, err := fmt.Fprint(w, verb+" "); err != nil {
		return fmt.Errorf("write the subscription: %w", err)
	}
	return printSubscription(w, s)
}

func buildBillingSubscribe(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var version int32
	output := commandOutput(cmd, "billing subscribe <account-id> <plan-key> --version N [-o text|json]", 2)
	cmd.Flags().Int32Var(&version, "version", 0, "the plan version, as get billing lists it")
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if version <= 0 {
			return nil, errors.New("usage: robotelos billing subscribe <account-id> <plan-key> --version N")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			s, err := c.Billing.Subscribe(ctx, &controlplanev1.SubscribeRequest{AccountId: positional[0], PlanKey: positional[1], PlanVersion: version})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return printSubscribed(w, "subscribed", s) })
		}, nil
	}
}

func buildBillingChange(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var version int32
	var when, basedOn string
	output := commandOutput(cmd, "billing change <account-id> <plan-key> --version N --when now|period-end --based-on <subscription-id> [-o text|json]", 2)
	cmd.Flags().Int32Var(&version, "version", 0, "the plan version to move to")
	cmd.Flags().StringVar(&when, "when", "", "when the change takes effect: now or period-end")
	cmd.Flags().StringVar(&basedOn, "based-on", "", "the subscription id shown by get billing")
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		const usage = "usage: robotelos billing change <account-id> <plan-key> --version N --when now|period-end --based-on <subscription-id>"
		if version <= 0 || basedOn == "" {
			return nil, errors.New(usage)
		}
		timing, err := changeTimingFlag(when)
		if err != nil {
			return nil, fmt.Errorf("%w; %s", err, usage)
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			s, err := c.Billing.ChangePlan(ctx, &controlplanev1.ChangePlanRequest{AccountId: positional[0], PlanKey: positional[1], PlanVersion: version, Timing: timing, BasedOnSubscriptionId: basedOn})
			if err != nil {
				return err
			}
			return emit(stdout, format, s, func(w io.Writer) error { return printSubscribed(w, "changed to", s) })
		}, nil
	}
}

func buildBillingCancel(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var when, basedOn string
	output := commandOutput(cmd, "billing cancel <account-id> --when now|period-end --based-on <subscription-id> [-o text|json]", 1)
	cmd.Flags().StringVar(&when, "when", "", "when the cancellation takes effect: now or period-end")
	cmd.Flags().StringVar(&basedOn, "based-on", "", "the subscription id shown by get billing")
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		const usage = "usage: robotelos billing cancel <account-id> --when now|period-end --based-on <subscription-id>"
		if basedOn == "" {
			return nil, errors.New(usage)
		}
		timing, err := changeTimingFlag(when)
		if err != nil {
			return nil, fmt.Errorf("%w; %s", err, usage)
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			r, err := c.Billing.CancelSubscription(ctx, &controlplanev1.CancelSubscriptionRequest{AccountId: positional[0], Timing: timing, BasedOnSubscriptionId: basedOn})
			if err != nil {
				return err
			}
			return emit(stdout, format, r, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "cancelled the plan of %s (%s)\n", positional[0], when)
				return err
			})
		}, nil
	}
}

// buildBillingFocus writes the FOCUS cost file of one billing month: to stdout, or to the file named by --out.
func buildBillingFocus(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var period, out string
	output := commandOutput(cmd, "billing focus <account-id> --period YYYY-MM [--out file.csv] [-o text|json]", 1)
	cmd.Flags().StringVar(&period, "period", "", "the billing month, written YYYY-MM")
	cmd.Flags().StringVar(&out, "out", "", "write the CSV to this file instead of standard output")
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if period == "" {
			return nil, errors.New("usage: robotelos billing focus <account-id> --period YYYY-MM [--out file.csv]")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			r, err := c.Billing.ExportFocus(ctx, &controlplanev1.ExportFocusRequest{AccountId: positional[0], Period: period})
			if err != nil {
				return err
			}
			if out == "" {
				if format == "json" {
					return emit(stdout, format, r, nil)
				}
				_, err := io.WriteString(stdout, r.GetContent())
				return err
			}
			if err := os.WriteFile(out, []byte(r.GetContent()), 0o600); err != nil {
				return fmt.Errorf("write %s: %w", out, err)
			}
			_, err = fmt.Fprintf(stdout, "wrote %d charges of %s to %s\n", r.GetRows(), period, out)
			return err
		}, nil
	}
}
