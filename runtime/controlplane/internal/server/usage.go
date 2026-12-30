// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/metering/openmeter"
	"github.com/robotelos/robotelos/runtime/controlplane/billing"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/controlplane/usage/worker"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// usageConfig is the configuration of the usage role: the control database (robotelos_control) and the meter. The role is the
// only one that talks to the meter for writing (ADR 0041, decision 2).
type usageConfig struct {
	databaseURL string
	meterURL    string
	tokenFile   string
	interval    time.Duration
}

func loadUsageConfig(getenv func(string) string) (usageConfig, error) {
	value := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := usageConfig{
		databaseURL: value("ROBOTELOS_CONTROL_DATABASE_URL"), meterURL: value("ROBOTELOS_OPENMETER_URL"),
		tokenFile: value("ROBOTELOS_OPENMETER_TOKEN_FILE"), interval: time.Second,
	}
	var missing []string
	if cfg.databaseURL == "" {
		missing = append(missing, "ROBOTELOS_CONTROL_DATABASE_URL")
	}
	if cfg.meterURL == "" {
		missing = append(missing, "ROBOTELOS_OPENMETER_URL")
	}
	if len(missing) > 0 {
		return usageConfig{}, errors.New("the usage role needs " + strings.Join(missing, " and "))
	}
	// The lock timeout bound of ROBOTELOS_DB_LOCK_TIMEOUT, as for every other role's database URL.
	var err error
	if cfg.databaseURL, err = pgdsn.DSNFromEnv(getenv, cfg.databaseURL); err != nil {
		return usageConfig{}, err
	}
	if raw := value("ROBOTELOS_USAGE_INTERVAL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < 100*time.Millisecond {
			return usageConfig{}, errors.New("ROBOTELOS_USAGE_INTERVAL must be a duration of at least 100ms, for example 1s")
		}
		cfg.interval = d
	}
	return cfg, nil
}

// bearer adds the token of the meter to every request. The token is read from a file when the role starts, never from the
// environment, and never logged.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	resp, err := b.next.RoundTrip(r)
	if err != nil {
		return nil, fmt.Errorf("send the request to the meter: %w", err)
	}
	return resp, nil
}

// meterTimeout bounds every call to the meter. The usage worker derives the claim of a batch from it (worker.WithMeterTimeout),
// and the usage service and worker derive the deadline and claim of an allowance from it (usage.WithMeterTimeout).
const meterTimeout = 15 * time.Second

func newMeterClient(cfg usageConfig) (*openmeter.Client, error) {
	hc := &http.Client{Timeout: meterTimeout}
	if cfg.tokenFile != "" {
		raw, err := os.ReadFile(cfg.tokenFile)
		if err != nil {
			return nil, fmt.Errorf("read the meter token file: %w", err)
		}
		hc.Transport = bearer{token: strings.TrimSpace(string(raw)), next: http.DefaultTransport}
	}
	return openmeter.New(cfg.meterURL, hc)
}

// runUsage stops like the reconciler: the control database pool closes within the close bound (ShutdownBounds.Close).
func runUsage(ctx context.Context, cfg usageConfig, bounds ShutdownBounds, logger *slog.Logger) (err error) {
	stop := newRoleStop(logger, bounds.Close)
	defer func() { err = errors.Join(err, stop.run()) }()
	meter, err := newMeterClient(cfg)
	if err != nil {
		return err
	}
	pool, err := obs.NewPool(ctx, cfg.databaseURL, obs.Providers{})
	if err != nil {
		return fmt.Errorf("configure control database pool: %w", err)
	}
	stop.closeStep("control database pool", pool.Close)
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("connect control database: %w", err)
	}
	limits, err := usage.NewLimitsService(pool, meter)
	if err != nil {
		return err
	}
	w, err := worker.New(pool, meter, nil, worker.WithLogger(logger), worker.WithLimits(limits.Limits), worker.WithDatabaseClock(),
		worker.WithMeterTimeout(meterTimeout))
	if err != nil {
		return err
	}
	logger.Info("usage role running", "interval", cfg.interval.String())
	if err := w.Run(ctx, cfg.interval); err != nil && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("run usage worker: %w", err)
	}
	return nil
}

// newBillingService lets an account see and change its plan. The permission is checked in the account's own database role before
// the metering service is asked; the plan takes over the allowance an administrator set outside a plan.
func newBillingService(app *pgxpool.Pool, meter *openmeter.Client, usageSvc *usage.Service) (*billing.Subscriptions, error) {
	return billing.NewSubscriptions(billing.SubscriptionsConfig{
		Plans: meter, Store: meter, Invoices: meter,
		Authorize: func(ctx context.Context, actor core.Actor, perm core.Permission) error {
			return core.InTx(ctx, app, actor, perm, func(context.Context, pgx.Tx) error { return nil })
		},
		EnsureCustomer: func(ctx context.Context, accountID string) error {
			_, err := meter.EnsureCustomer(ctx, usage.CustomerKey(accountID), usage.CustomerKey(accountID), []string{usage.SubjectKey(accountID)})
			return err
		},
		ClearAllowance:   usageSvc.ClearAllowance,
		ReapplyAllowance: usageSvc.ReapplyAllowance,
	})
}
