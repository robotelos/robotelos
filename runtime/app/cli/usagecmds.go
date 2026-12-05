// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// getUsage shows what the account has used of its allowance (robotelos get usage). It needs the usage.read permission.
func getUsage(string) (reader, error) {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		r, err := c.Usage.GetUsage(ctx, &controlplanev1.GetUsageRequest{AccountId: acct})
		if err != nil {
			return err
		}
		return emit(stdout, format, r, func(w io.Writer) error { return printUsage(w, r) })
	}, nil
}

func printUsage(w io.Writer, r *controlplanev1.UsageReport) error {
	if r.GetProvisioning() {
		_, err := fmt.Fprintln(w, "usage: the account is being set up in the metering service; figures follow shortly")
		return err
	}
	allowance := "unlimited"
	if !r.GetUnlimited() {
		allowance = fmt.Sprintf("%d credits per month", r.GetAllowanceCredits())
	}
	state := "active"
	if r.GetSuspended() {
		state = "suspended: " + r.GetSuspendedReason()
	}
	if _, err := fmt.Fprintf(w, "allowance  %s\nstate      %s\nused       %.0f credits\nleft       %.0f credits\nover       %.0f credits\n",
		allowance, state, r.GetUsedCredits(), r.GetBalanceCredits(), r.GetOverageCredits()); err != nil {
		return fmt.Errorf("write the usage: %w", err)
	}
	if r.GetPeriodEnd() != "" {
		if _, err := fmt.Fprintf(w, "renews     %s\n", r.GetPeriodEnd()); err != nil {
			return fmt.Errorf("write the usage: %w", err)
		}
	}
	for _, b := range r.GetBreakdown() {
		member := b.GetMember()
		if member == "" {
			member = "-"
		}
		if _, err := fmt.Fprintf(w, "  %-16s %-36s %.0f credits\n", b.GetTrafficClass(), member, b.GetCredits()); err != nil {
			return fmt.Errorf("write the usage: %w", err)
		}
	}
	return nil
}

func printAllowance(w io.Writer, a *controlplanev1.UsageAllowance) error {
	state := "active"
	if a.GetSuspended() {
		state = "suspended: " + a.GetSuspendedReason()
	}
	_, err := fmt.Fprintf(w, "account %s: %d credits per month, version %d, %s\n", a.GetAccountId(), a.GetCredits(), a.GetVersion(), state)
	return err
}

func buildUsageAllowanceShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "usage allowance show <account-id> [-o text|json]", 1)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			a, err := c.UsageAdmin.GetUsageAllowance(ctx, &controlplanev1.GetUsageAllowanceRequest{AccountId: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, a, func(w io.Writer) error { return printAllowance(w, a) })
		}, nil
	}
}

func buildUsageAllowanceSet(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var credits, version int64
	output := commandOutput(cmd, "usage allowance set <account-id> --credits N [--based-on-version V] [-o text|json]", 1)
	cmd.Flags().Int64Var(&credits, "credits", -1, "credits per month (0 or more)")
	cmd.Flags().Int64Var(&version, "based-on-version", 0, "the version last read; 0 creates the allowance")
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if credits < 0 {
			return nil, errors.New("usage: robotelos usage allowance set <account-id> --credits N [--based-on-version V]")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			a, err := c.UsageAdmin.SetUsageAllowance(ctx, &controlplanev1.SetUsageAllowanceRequest{AccountId: positional[0], Credits: credits, BasedOnVersion: version})
			if err != nil {
				return err
			}
			return emit(stdout, format, a, func(w io.Writer) error { return printAllowance(w, a) })
		}, nil
	}
}

func buildUsageAllowanceSuspend(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var reason string
	var lift bool
	output := commandOutput(cmd, "usage allowance suspend <account-id> (--reason TEXT | --lift) [-o text|json]", 1)
	cmd.Flags().StringVar(&reason, "reason", "", "why the allowance is suspended")
	cmd.Flags().BoolVar(&lift, "lift", false, "lift the suspension")
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if lift == (reason != "") {
			return nil, errors.New("usage: robotelos usage allowance suspend <account-id> (--reason TEXT | --lift)")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			a, err := c.UsageAdmin.SuspendUsageAllowance(ctx, &controlplanev1.SuspendUsageAllowanceRequest{AccountId: positional[0], Suspended: !lift, Reason: reason})
			if err != nil {
				return err
			}
			return emit(stdout, format, a, func(w io.Writer) error { return printAllowance(w, a) })
		}, nil
	}
}
