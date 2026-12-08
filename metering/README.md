# metering: the Go SDK for tenant usage and billing

`github.com/robotelos/robotelos/metering` is how Go code in Robotelos talks to the metering and billing service (ADR 0041). It uses
the standard library only, so the control plane, the data plane and an operator module can all import it.

| Package | What it is |
| --- | --- |
| `metering` | Types (`Event`, `Plan`, `Subscription`, `Invoice`), ports (`Meter`, `Catalog`, `SubscriptionStore`, `InvoiceStore`), errors, and the keys of an account. |
| `metering/openmeter` | The implementation of every port on OpenMeter's HTTP API, checked against the pinned OpenMeter in `deploy/dev/openmeter`. The only place that knows OpenMeter's wire format. |
| `metering/meteringtest` | In-memory fakes of every port that follow the rules the real service enforces. |

## Use it

```go
meter, err := openmeter.New("http://openmeter:8888", httpClient)
if err != nil { return err }

// Definitions as code, idempotent.
if err := meter.EnsureMeter(ctx, metering.CreditMeter); err != nil { return err }
if err := meter.EnsureFeature(ctx, metering.CreditFeature); err != nil { return err }

// One customer and one subject per account.
_, err = meter.EnsureCustomer(ctx, metering.CustomerKey(id), name, []string{metering.SubjectKey(id)})

// Count an event once: the id is the key of the source row, so a second send changes nothing.
err = meter.Ingest(ctx, []metering.Event{{ID: sourceKey, Subject: metering.SubjectKey(id), Time: at, Data: map[string]any{"credits": 12}}})
```

Plans, subscriptions and invoices are the ports `Catalog`, `SubscriptionStore` and `InvoiceStore`; `*openmeter.Client` implements all of them.

## Errors

Every port returns errors that wrap one of `ErrNotFound`, `ErrInvalid`, `ErrConflict`, `ErrFailedPrecondition`, `ErrUnavailable`,
`ErrRejected` or `ErrManagedByPlan`. Test with `errors.Is`. `ErrUnavailable` means: show an error, never a guessed figure.

## Test with it

```go
meter := meteringtest.NewMeter()           // metering.Meter
catalog := meteringtest.NewCatalog()       // metering.Catalog
subs := meteringtest.NewSubscriptions()    // metering.SubscriptionStore
invoices := meteringtest.NewInvoices(...)  // metering.InvoiceStore
```

The fakes refuse what the real service refuses: a subscription while a standalone entitlement exists, a second active subscription, a
grant on an entitlement that a plan manages. `ROBOTELOS_TEST_OPENMETER_URL=http://127.0.0.1:48888 go test -tags openmeter ./metering/openmeter/`
runs the same behaviour against the real service.

## Why not OpenMeter's own Go client

OpenMeter publishes `github.com/openmeterio/openmeter/api/client/go`, generated from its OpenAPI file (about 1.2 MB, every operation).
This SDK does not wrap it: it speaks Robotelos's words (accounts, credits, allowance), keeps the standard library as the only
dependency, and limits the surface to what Robotelos uses, with errors in the kinds above. The ports are the seam: an adapter on the
official client can replace `metering/openmeter` without a change anywhere else.
