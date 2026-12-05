// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package metering is the Go SDK for tenant usage and billing in Robotelos (ADR 0038). It states, in Robotelos's own words and
// with the standard library only, what a metering and billing service must offer, so that the control plane, the data plane and
// an operator module can use one contract without importing the service's wire types.
//
// # Parts
//
//   - This package: the types (Event, Plan, Subscription, Invoice and others), the ports (Meter, Catalog, SubscriptionStore,
//     InvoiceStore), the errors, and the keys that tie an account to a customer and a subject in the service.
//   - metering/openmeter: the implementation of every port on OpenMeter's HTTP API, checked against the pinned OpenMeter in
//     deploy/dev/openmeter. It is the only place that knows OpenMeter's wire format.
//   - metering/meteringtest: in-memory fakes of every port that follow the rules the real service enforces, for tests of code
//     that uses the ports.
//
// # Words
//
// The names follow OpenMeter: a customer is who is billed, a subject is the identity usage events are attributed to, a feature is
// what a meter measures, an entitlement says what a customer may use of a feature, a grant adds credits to an entitlement, a plan
// has versions, and a subscription ties a customer to one plan version. An account of Robotelos is a customer with the key
// CustomerKey(accountID) and has one subject with the key SubjectKey(accountID).
//
// # Errors
//
// Every port returns errors that wrap one of ErrNotFound, ErrInvalid, ErrConflict, ErrFailedPrecondition, ErrUnavailable,
// ErrRejected or ErrManagedByPlan, so a caller tests with errors.Is and never with a status code of the service. ErrUnavailable
// means the service could not be reached or failed: show an error, never a guessed figure.
//
// # Using it
//
// The control plane builds an openmeter.Client and gives it to the services that need a port:
//
//	meter, err := openmeter.New("http://openmeter:8888", httpClient)
//	if err != nil { ... }
//	if err := meter.EnsureMeter(ctx, metering.CreditMeter); err != nil { ... }
//	err = meter.Ingest(ctx, []metering.Event{{ID: sourceKey, Subject: metering.SubjectKey(accountID), Time: at, Data: data}})
//
// A test builds meteringtest.NewMeter() instead and checks what the code under test sent.
package metering
