// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package meteringtest

import (
	"context"
	"sync"

	"github.com/robotelos/robotelos/metering"
)

// Invoices implements metering.InvoiceStore with a fixed list, in no particular order.
type Invoices struct {
	mu       sync.Mutex
	invoices []metering.Invoice
	calls    int
	last     string
	err      error
}

var _ metering.InvoiceStore = (*Invoices)(nil)

// NewInvoices returns a store that answers with the invoices for every customer.
func NewInvoices(invoices ...metering.Invoice) *Invoices { return &Invoices{invoices: invoices} }

// Calls is how many calls reached the store.
func (s *Invoices) Calls() int { s.mu.Lock(); defer s.mu.Unlock(); return s.calls }

// LastCustomer is the customer key of the last call.
func (s *Invoices) LastCustomer() string { s.mu.Lock(); defer s.mu.Unlock(); return s.last }

// Fail makes every following call return err.
func (s *Invoices) Fail(err error) { s.mu.Lock(); defer s.mu.Unlock(); s.err = err }

func (s *Invoices) ListInvoices(_ context.Context, customerKey string) ([]metering.Invoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.last = customerKey
	if s.err != nil {
		return nil, s.err
	}
	return append([]metering.Invoice(nil), s.invoices...), nil
}
