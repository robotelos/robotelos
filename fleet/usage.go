// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

// UsageRow is one model call as the agent carries it from the data database to the control plane: identifiers and
// counts, never content. It mirrors usagestore.Row, which this package must not import.
type UsageRow struct {
	SourceKey         string
	AccountID         string
	OccurredAt        time.Time
	ConversationID    string
	TurnID            string
	Attempt           int
	AgentID           string
	MemberID          string
	Provider          string
	Model             string
	InputTokens       int64
	OutputTokens      int64
	CachedInputTokens int64
	ReasoningTokens   int64
	TrafficClass      string
	Status            string
	Environment       string
	// VoiceSeconds is the length of a finished voice call; such a row carries no tokens.
	VoiceSeconds int64
}

// UsageSource is where the rows wait: the data database. A row is marked reported one by one after the control plane
// committed it; a cursor would skip a row that committed late.
type UsageSource interface {
	Unreported(ctx context.Context, limit int) ([]UsageRow, error)
	MarkReported(ctx context.Context, sourceKeys []string) (int64, error)
}

// UsageReporter is the control plane as the usage loop sees it. It returns the source keys the control plane holds
// and the keys it refused.
type UsageReporter interface {
	ReportUsage(ctx context.Context, epoch string, seq int64, rows []UsageRow) (committed, refused []string, err error)
}

// UsageLimit is what stops one account on a fleet: the account itself (Reason set) or the members who used up their budget.
type UsageLimit struct {
	AccountID      string
	Reason         string
	BlockedMembers []string
}

// UsageLimits is the limit state of the accounts a fleet serves. A zero ComputedAt means the control plane has none yet.
type UsageLimits struct {
	ComputedAt time.Time
	Limits     []UsageLimit
}

// maxRefusals is how often the control plane may refuse one row before the agent stops sending it. A grant of the
// fleet can arrive after its first usage, so one refusal proves little; a row refused this often is lost for good,
// and the agent says so in its log. The control plane counts every refusal (robotelos.usage.report.refused).
const maxRefusals = 10

// UsageLoop reports usage rows until its context ends. A control plane that is down delays the rows and loses none: they
// stay unreported in the data database, and the loop tries again with a growing wait.
type UsageLoop struct {
	Source   UsageSource
	Reporter UsageReporter
	// Epoch names this run of the agent; the control plane sees a gap in the batch numbers of an epoch.
	Epoch string
	// BatchSize is how many rows go in one call; zero selects 500.
	BatchSize int
	// Interval is the wait when nothing is to report; zero selects 2 seconds. MaxBackoff caps the wait after failures;
	// zero selects 30 seconds.
	Interval   time.Duration
	MaxBackoff time.Duration
	Log        *slog.Logger

	seq      int64
	refusals map[string]int
	reported metric.Int64Counter
	failures metric.Int64Counter
}

func (l *UsageLoop) init() error {
	if l.Source == nil || l.Reporter == nil || l.Epoch == "" {
		return errors.New("a usage loop needs a source, a reporter and an epoch")
	}
	if l.BatchSize <= 0 {
		l.BatchSize = 500
	}
	if l.Interval <= 0 {
		l.Interval = 2 * time.Second
	}
	if l.MaxBackoff <= 0 {
		l.MaxBackoff = 30 * time.Second
	}
	if l.Log == nil {
		l.Log = slog.Default()
	}
	if l.reported == nil {
		l.reported, l.failures = usageInstruments(otel.GetMeterProvider())
	}
	return nil
}

// Once sends one batch and marks what the control plane committed. It returns how many rows were committed.
func (l *UsageLoop) Once(ctx context.Context) (int, error) {
	if err := l.init(); err != nil {
		return 0, err
	}
	rows, err := l.Source.Unreported(ctx, l.BatchSize)
	if err != nil {
		return 0, fmt.Errorf("read unreported usage: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	l.seq++
	committed, refused, err := l.Reporter.ReportUsage(ctx, l.Epoch, l.seq, rows)
	if err != nil {
		l.failures.Add(ctx, 1)
		return 0, fmt.Errorf("report usage: %w", err)
	}
	for _, k := range committed {
		delete(l.refusals, k) // a row that went through later (a grant arrived) is forgotten, so the map does not grow
	}
	dropped := l.giveUpOn(refused)
	if len(committed) == 0 && len(dropped) == 0 {
		// Every row was refused (an account this fleet does not serve): looping on them would never end, so it is an error.
		l.failures.Add(ctx, 1)
		return 0, fmt.Errorf("the control plane committed none of %d usage rows", len(rows))
	}
	if _, err := l.Source.MarkReported(ctx, append(committed, dropped...)); err != nil {
		return 0, fmt.Errorf("mark usage reported: %w", err)
	}
	l.reported.Add(ctx, int64(len(committed)))
	return len(committed), nil
}

// giveUpOn counts a refusal for each key and returns the keys refused maxRefusals times. The count lives in memory: an
// agent that restarts counts again, which only delays the decision.
func (l *UsageLoop) giveUpOn(refused []string) []string {
	var dropped []string
	for _, k := range refused {
		if l.refusals == nil {
			l.refusals = map[string]int{}
		}
		l.refusals[k]++
		if l.refusals[k] >= maxRefusals {
			delete(l.refusals, k)
			dropped = append(dropped, k)
			l.Log.Error("usage row refused by the control plane again and again; it is no longer sent and its usage is not metered", "source_key", k)
		}
	}
	return dropped
}

// Run reports until ctx ends. It returns the error of the context.
func (l *UsageLoop) Run(ctx context.Context) error {
	if err := l.init(); err != nil {
		return err
	}
	wait := l.Interval
	for {
		n, err := l.Once(ctx)
		switch {
		case err != nil:
			l.Log.Warn("reporting usage failed; trying again", "error", err, "wait", wait)
			wait = min(wait*2, l.MaxBackoff)
		case n >= l.BatchSize:
			wait = 0 // a full batch means more is waiting
		default:
			wait = l.Interval
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func usageInstruments(mp metric.MeterProvider) (reported, failures metric.Int64Counter) {
	m := mp.Meter("github.com/robotelos/robotelos/fleet")
	reported, _ = m.Int64Counter("robotelos.usage.reported", metric.WithDescription("Usage rows the control plane committed"), metric.WithUnit("{row}"))
	failures, _ = m.Int64Counter("robotelos.usage.report.failures", metric.WithDescription("Reports of usage rows that failed"), metric.WithUnit("{call}"))
	return reported, failures
}
