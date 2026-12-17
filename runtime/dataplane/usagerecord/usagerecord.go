// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package usagerecord turns the usage of a model call into a row of the data database (ADR 0041). It
// is the platform side of the model seam: the models package hands it a call, and it writes through
// usagestore. A write that fails is retried briefly, then counted and logged; it never changes the
// result of the model call, which has already happened.
package usagerecord

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/usagestore"
)

// store is what a Recorder needs of usagestore.Writer.
type store interface {
	Insert(ctx context.Context, r usagestore.Row) (bool, error)
}

// Recorder implements models.UsageRecorder.
type Recorder struct {
	store    store
	log      *slog.Logger
	failures metric.Int64Counter
	attempts int
	wait     time.Duration
	// environment is the environment the process serves (dev, stg or prod), or empty.
	environment string
}

var _ models.UsageRecorder = (*Recorder)(nil)

// New returns a Recorder over the writer. The recorder tries a write three times, 50 ms apart. Every row it writes names
// the environment of the process (dev, stg or prod); a local run, which has no tenant meter, names none.
func New(w *usagestore.Writer, p obs.Providers, log *slog.Logger, environment string) *Recorder {
	r := newRecorder(w, p, log, 3, 50*time.Millisecond)
	r.environment = environmentOf(environment)
	return r
}

// environmentOf maps the environment a process states to the one a row may name.
func environmentOf(env string) string {
	switch env {
	case usagestore.EnvDev, usagestore.EnvStg, usagestore.EnvProd:
		return env
	}
	return ""
}

func newRecorder(s store, p obs.Providers, log *slog.Logger, attempts int, wait time.Duration) *Recorder {
	failures := writeFailures(p)
	return &Recorder{store: s, log: log, failures: failures, attempts: attempts, wait: wait}
}

// RecordUsage implements models.UsageRecorder.
func (r *Recorder) RecordUsage(ctx context.Context, c models.UsageCall) {
	row := usagestore.Row{
		SourceKey: c.SourceKey, AccountID: c.Origin.AccountID, OccurredAt: c.OccurredAt,
		ConversationID: c.Origin.ConversationID, TurnID: c.Origin.TurnID, Attempt: c.Origin.Attempt,
		AgentID: c.Origin.AgentID, MemberID: c.Origin.MemberID, Provider: c.Provider, Model: c.Model,
		InputTokens: c.Input, OutputTokens: c.Output, CachedInputTokens: c.Cached, ReasoningTokens: c.Reasoning,
		TrafficClass: c.Origin.TrafficClass, Status: c.Status, Environment: r.environment,
	}
	var err error
	for range r.attempts {
		// The write must outlive a context that the end of the turn cancels: the call was made and is owed.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_, err = r.store.Insert(wctx, row)
		cancel()
		if err == nil {
			return
		}
		time.Sleep(r.wait)
	}
	r.failures.Add(ctx, 1)
	// The error can name the row; it holds no content. The key is enough to find the call.
	r.log.Error("usage of a model call was not recorded", "source_key", c.SourceKey, "account", c.Origin.AccountID, "error", err)
}

func writeFailures(p obs.Providers) metric.Int64Counter {
	c, _ := p.MeterOf(obs.ScopeModels).Int64Counter("robotelos.usage.write_failures",
		metric.WithDescription("Usage rows that could not be written after the retries; the usage of those calls is lost"), metric.WithUnit("{row}"))
	return c
}

// CreateInstruments creates the instrument and records nothing: the check of the dashboards reads its name from it.
func CreateInstruments(p obs.Providers) { writeFailures(p) }
