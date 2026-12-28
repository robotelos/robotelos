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

// The plan catalog commands are for platform administrators; the Control API refuses everyone else.

func printPlan(w io.Writer, p *controlplanev1.Plan) error {
	fee := "no fee"
	if p.GetBaseFee() != "" && p.GetBaseFee() != "0" {
		fee = p.GetBaseFee() + " " + p.GetCurrency() + " per month"
	}
	over := "usage beyond the credits is not priced"
	if p.GetCreditPrice() != "" {
		over = p.GetCreditPrice() + " " + p.GetCurrency() + " per credit beyond them"
	}
	_, err := fmt.Fprintf(w, "%s (%s) version %d, %s\n  %s\n  fee        %s\n  included   %d credits per month\n  beyond     %s\n  currency   %s\n",
		p.GetKey(), p.GetName(), p.GetVersion(), p.GetStatus(), p.GetDescription(), fee, p.GetIncludedCredits(), over, p.GetCurrency())
	if err != nil {
		return fmt.Errorf("write the plan: %w", err)
	}
	return nil
}

func buildPlanList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "plan list [-o text|json]", 0)
	return func([]string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			r, err := c.Plans.ListPlans(ctx, &controlplanev1.ListPlansRequest{})
			if err != nil {
				return err
			}
			return emit(stdout, format, r, func(w io.Writer) error {
				for _, p := range r.GetPlans() {
					if _, err := fmt.Fprintf(w, "%-24s v%-3d %-9s %-4s %10s fee %12d credits  %s\n", p.GetKey(), p.GetVersion(), p.GetStatus(), p.GetCurrency(), p.GetBaseFee(), p.GetIncludedCredits(), p.GetName()); err != nil {
						return fmt.Errorf("write the plans: %w", err)
					}
				}
				return nil
			})
		}, nil
	}
}

func buildPlanShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var version int32
	output := commandOutput(cmd, "plan show <key> [--version N] [-o text|json]", 1)
	cmd.Flags().Int32Var(&version, "version", 0, "the version; 0 is the latest")
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Plans.GetPlan(ctx, &controlplanev1.GetPlanRequest{Key: positional[0], Version: version})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return printPlan(w, p) })
		}, nil
	}
}

// planFlags are the fields of a plan that an administrator sets.
type planFlags struct {
	name, description, currency, baseFee, creditPrice string
	includedCredits                                   int64
}

func (f *planFlags) bind(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.name, "name", "", "the plan name")
	cmd.Flags().StringVar(&f.description, "description", "", "what the plan is for")
	cmd.Flags().StringVar(&f.currency, "currency", "", "ISO 4217 code such as EUR; there is no default and it cannot change later")
	cmd.Flags().StringVar(&f.baseFee, "base-fee", "", "price per month as a decimal such as 49 or 49.90")
	cmd.Flags().Int64Var(&f.includedCredits, "included-credits", 0, "credits granted each month")
	cmd.Flags().StringVar(&f.creditPrice, "credit-price", "", "price of one credit beyond the included ones; empty for none")
}

func buildPlanCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var f planFlags
	output := commandOutput(cmd, "plan create <key> --name TEXT --currency CODE [--base-fee N] [--included-credits N] [--credit-price N] [--description TEXT] [-o text|json]", 1)
	f.bind(cmd)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if f.name == "" || f.currency == "" {
			return nil, errors.New("usage: robotelos plan create <key> --name TEXT --currency CODE (the currency has no default)")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Plans.CreatePlan(ctx, &controlplanev1.CreatePlanRequest{Plan: &controlplanev1.Plan{
				Key: positional[0], Name: f.name, Description: f.description, Currency: f.currency, BaseFee: f.baseFee,
				IncludedCredits: f.includedCredits, CreditPrice: f.creditPrice,
			}})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return printPlan(w, p) })
		}, nil
	}
}

// buildPlanUpdate reads the plan, applies the flags that were given and sends the draft with the version it read, so
// that a change made in between is refused and not overwritten.
func buildPlanUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var f planFlags
	output := commandOutput(cmd, "plan update <key> [--name TEXT] [--base-fee N] [--included-credits N] [--credit-price N] [--description TEXT] [-o text|json]", 1)
	f.bind(cmd)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		changed := func(name string) bool { return cmd.Flags().Changed(name) }
		if !changed("name") && !changed("description") && !changed("base-fee") && !changed("included-credits") && !changed("credit-price") {
			return nil, errors.New("usage: robotelos plan update <key> with at least one of --name, --description, --base-fee, --included-credits, --credit-price")
		}
		if changed("currency") {
			return nil, errors.New("the currency of a plan cannot change; create a new plan")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			cur, err := c.Plans.GetPlan(ctx, &controlplanev1.GetPlanRequest{Key: positional[0]})
			if err != nil {
				return err
			}
			next := &controlplanev1.Plan{
				Key: cur.GetKey(), Name: cur.GetName(), Description: cur.GetDescription(), Currency: cur.GetCurrency(),
				BaseFee: cur.GetBaseFee(), IncludedCredits: cur.GetIncludedCredits(), CreditPrice: cur.GetCreditPrice(),
			}
			if changed("name") {
				next.Name = f.name
			}
			if changed("description") {
				next.Description = f.description
			}
			if changed("base-fee") {
				next.BaseFee = f.baseFee
			}
			if changed("included-credits") {
				next.IncludedCredits = f.includedCredits
			}
			if changed("credit-price") {
				next.CreditPrice = f.creditPrice
			}
			p, err := c.Plans.UpdatePlan(ctx, &controlplanev1.UpdatePlanRequest{Key: positional[0], Plan: next, BasedOnVersion: cur.GetVersion()})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return printPlan(w, p) })
		}, nil
	}
}

func buildPlanTransition(use string, call func(context.Context, controlplanev1.PlanAdminClient, *controlplanev1.PlanVersionRequest) (*controlplanev1.Plan, error)) func(*cobra.Command) argumentBuilder[platformInvocation] {
	return func(cmd *cobra.Command) argumentBuilder[platformInvocation] {
		var version int32
		output := commandOutput(cmd, "plan "+use+" <key> --version N [-o text|json]", 1)
		cmd.Flags().Int32Var(&version, "version", 0, "the version to "+use)
		return func(positional []string) (platformInvocation, error) {
			format, err := output()
			if err != nil {
				return nil, err
			}
			if version <= 0 {
				return nil, fmt.Errorf("usage: robotelos plan %s <key> --version N", use)
			}
			return func(ctx context.Context, c platformClients, stdout io.Writer) error {
				p, err := call(ctx, c.Plans, &controlplanev1.PlanVersionRequest{Key: positional[0], Version: version})
				if err != nil {
					return err
				}
				return emit(stdout, format, p, func(w io.Writer) error { return printPlan(w, p) })
			}, nil
		}
	}
}

var (
	buildPlanPublish = buildPlanTransition("publish", func(ctx context.Context, c controlplanev1.PlanAdminClient, r *controlplanev1.PlanVersionRequest) (*controlplanev1.Plan, error) {
		return c.PublishPlan(ctx, r)
	})
	buildPlanArchive = buildPlanTransition("archive", func(ctx context.Context, c controlplanev1.PlanAdminClient, r *controlplanev1.PlanVersionRequest) (*controlplanev1.Plan, error) {
		return c.ArchivePlan(ctx, r)
	})
)

func buildPlanNewVersion(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "plan new-version <key> [-o text|json]", 1)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Plans.CreatePlanVersion(ctx, &controlplanev1.CreatePlanVersionRequest{Key: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return printPlan(w, p) })
		}, nil
	}
}
