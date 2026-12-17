// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package callusage records a finished voice call as a row of the usage outbox (ADR 0041, slice S8). The voice gateway connects as
// robotelos_voice, a database role that inserts rows and does nothing else, so a compromised gateway can add voice calls and can read and
// change nothing. Which account a call names is the caller's word: the isolation between accounts rests on the gateway's API token and on
// the fleet's grants of accounts, not on the role.
package callusage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/usagestore"
	"github.com/robotelos/robotelos/voice/envconfig"
	"github.com/robotelos/robotelos/voice/gateway"
)

type store interface {
	Insert(ctx context.Context, r usagestore.Row) (bool, error)
}

// Recorder implements gateway.CallRecorder over a usagestore writer.
type Recorder struct {
	store    store
	attempts int
	wait     time.Duration
}

var _ gateway.CallRecorder = (*Recorder)(nil)

// New returns a Recorder that tries a write three times, 50 ms apart.
func New(w *usagestore.Writer) *Recorder { return newRecorder(w, 3, 50*time.Millisecond) }

func newRecorder(s store, attempts int, wait time.Duration) *Recorder {
	return &Recorder{store: s, attempts: attempts, wait: wait}
}

// RecordCall implements gateway.CallRecorder. The write outlives a context the end of the session cancels: the call was made and is owed.
// Two things still end it: the deadline the caller set, and a cancellation whose cause is gateway.ErrUsageBound, with which the gateway's
// shutdown cuts the writes that still run before it closes the pool.
func (r *Recorder) RecordCall(ctx context.Context, c gateway.FinishedCall) error {
	row := usagestore.Row{
		SourceKey: c.SourceKey, AccountID: c.AccountID, OccurredAt: c.OccurredAt, AgentID: c.AgentID, MemberID: c.MemberID,
		Provider: usagestore.ProviderVoice, Model: usagestore.ModelVoice, TrafficClass: usagestore.TrafficLive, Status: usagestore.StatusOK,
		Environment: environmentOf(c.Environment), VoiceSeconds: c.Seconds,
	}
	if bounded(ctx) {
		return fmt.Errorf("record the voice call %q: %w", c.SourceKey, gateway.ErrUsageBound)
	}
	detached, cut := context.WithCancelCause(context.WithoutCancel(ctx))
	defer cut(nil)
	stop := context.AfterFunc(ctx, func() {
		if bounded(ctx) {
			cut(gateway.ErrUsageBound)
		}
	})
	defer stop()
	// The deadline the caller set holds: the attempts all fit inside it.
	base := detached
	if dl, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		base, cancel = context.WithDeadline(detached, dl)
		defer cancel()
	}
	var err error
	for i := range r.attempts {
		wctx, cancel := context.WithTimeout(base, 5*time.Second)
		_, err = r.store.Insert(wctx, row)
		cancel()
		if err == nil {
			return nil
		}
		if i == r.attempts-1 || base.Err() != nil {
			break
		}
		select {
		case <-base.Done():
		case <-time.After(r.wait):
		}
		if base.Err() != nil {
			break
		}
	}
	if cause := context.Cause(base); cause != nil && errors.Is(cause, gateway.ErrUsageBound) {
		return fmt.Errorf("record the voice call %q: %w: %w", c.SourceKey, cause, err)
	}
	return fmt.Errorf("record the voice call %q: %w", c.SourceKey, err)
}

// bounded reports whether the gateway's shutdown cut ctx; any other cancellation, the end of the session, is not one.
func bounded(ctx context.Context) bool {
	return ctx.Err() != nil && errors.Is(context.Cause(ctx), gateway.ErrUsageBound)
}

// environmentOf maps the environment a process states to the one a row may name.
func environmentOf(env string) string {
	switch env {
	case usagestore.EnvDev, usagestore.EnvStg, usagestore.EnvProd:
		return env
	}
	return ""
}

// Connect returns the recorder of finished calls, connected to the data database as robotelos_voice, and the function that closes it.
// Without a database URL it returns no recorder and nothing to close. The account of a call is named by the caller of the control API, so
// a gateway without the API token must not record: anyone could then put calls on any account.
func Connect(ctx context.Context, databaseURL, apiToken string) (gateway.CallRecorder, func(), error) {
	if databaseURL == "" {
		return nil, func() {}, nil
	}
	if apiToken == "" {
		return nil, nil, envconfig.Errorf("VOICE_USAGE_DATABASE_URL needs ROBOTELOS_VOICE_GATEWAY_TOKEN: the account of a call is named by the caller")
	}
	// pgxpool.New does not connect; it fails only on a URL it cannot read, which is a configuration error (exit status 2).
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, nil, envconfig.Wrap(fmt.Errorf("connect the usage database: %w", err))
	}
	w, err := usagestore.NewWriter(pool)
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("usage writer: %w", err)
	}
	return New(w), pool.Close, nil
}
