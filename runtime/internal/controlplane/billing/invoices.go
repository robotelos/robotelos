// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package billing

import (
	"context"
	"fmt"
	"sort"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

// MaxInvoices is how many invoices the account sees: the preview and the newest past ones.
const MaxInvoices = 24

// Invoices returns the bill preview first and then the account's past invoices, newest first, at most MaxInvoices. It needs
// billing.read. An account without a customer in the metering service has none.
func (s *Subscriptions) Invoices(ctx context.Context, actor core.Actor) ([]Invoice, error) {
	if err := s.check(ctx, actor, core.PermBillingRead); err != nil {
		return nil, err
	}
	if s.cfg.Invoices == nil {
		return nil, core.Errorf(core.ErrFailedPrecondition, "invoices are not available: no billing app is configured")
	}
	all, err := s.cfg.Invoices.ListInvoices(ctx, usage.CustomerKey(actor.AccountID))
	if err != nil {
		return nil, fmt.Errorf("read the invoices: %w", err)
	}
	for i := range all {
		all[i].Preview = all[i].Status == StatusGathering
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Preview != all[j].Preview {
			return all[i].Preview
		}
		return all[i].PeriodFrom.After(all[j].PeriodFrom)
	})
	if len(all) > MaxInvoices {
		all = all[:MaxInvoices]
	}
	return all, nil
}
