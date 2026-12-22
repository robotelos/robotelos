// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// ErrRejected is what an adapter wraps when the service said no for good (a wrong key, a request it does not take): asking again is
// refused again.
var ErrRejected = errors.New("research: the source rejected the request")

// ErrUnusable is what an adapter wraps when the service answered and the answer cannot be used: the request is paid for.
var ErrUnusable = errors.New("research: the answer of the source cannot be used")

// RateLimitedError is what an adapter returns when the service asks for fewer requests. RetryAfter is how long it wants to be left alone;
// zero when it did not say.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e *RateLimitedError) Error() string { return "research: the source limits the rate of requests" }

// Budget decides whether a call may be sent and keeps what became of it. Reserve is asked before every attempt and counts it; an attempt
// that was counted once is not counted again.
type Budget interface {
	Reserve(ctx context.Context, c engine.Call, source string) error
	Settle(ctx context.Context, c engine.Call, outcome string, costMicros int64) error
}

// ErrBudgetSpent is what Budget.Reserve wraps when the run or the account has used up its calls.
var ErrBudgetSpent = errors.New("research: the budget of requests is spent")

// Config is what both providers need besides their source.
type Config struct {
	// Source names the service in records and metrics: a word from the operator's configuration, never something a source said.
	Source string
	Budget Budget
	// CostMicros is the price of one answered request in millionths of a US dollar; zero when it is not known or free.
	CostMicros int64
	// Timeout bounds one request; MaxAttempts is how often a request that failed is sent in all. Zero selects the defaults.
	Timeout     time.Duration
	MaxAttempts int
	// RetryWait is how long the second attempt of a call waits before it is sent; each further one waits twice as long. Zero selects the default.
	RetryWait time.Duration
	// MaxAge is how old the evidence of an offer may be; zero selects DefaultMaxAge.
	MaxAge    time.Duration
	Now       func() time.Time
	Telemetry obs.Providers
	Logger    *slog.Logger
}

// The defaults of Config.
const (
	DefaultTimeout     = 10 * time.Second
	DefaultMaxAttempts = 3
	DefaultRetryWait   = time.Second
	DefaultMaxAge      = 24 * time.Hour
)

// maxWait is the longest a call waits, inside its step, before it is sent. The lease of a run (75 s) is not renewed while the engine works
// on it, and all attempts of a step belong to one claim: with the defaults a step takes at most 3 waits and 3 requests, 45 s.
const maxWait = 5 * time.Second

// What became of an attempt: the closed set of the metric and of the ledger of requests.
const (
	outcomeAnswered = "answered"
	outcomeRejected = "rejected"
	outcomeLimited  = "rate_limited"
	outcomeFailed   = "failed"
)

// caller sends requests to one source within the limits: the budget, the timeout, the number of attempts and the pause that the source
// asked for. A failure that may pass is an error, and the engine sends the Operation again at once, so the pause between two attempts is made
// here; one that will not pass is engine.ErrRefused, which is true of a read: nothing was done.
type caller struct {
	cfg      Config
	requests metric.Int64Counter
	cost     metric.Int64Counter

	mu        sync.Mutex
	notBefore time.Time
}

func newCaller(cfg Config) (*caller, error) {
	if cfg.Source == "" || cfg.Budget == nil {
		return nil, errors.New("research: a source name and a budget are required")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = DefaultMaxAttempts
	}
	if cfg.RetryWait <= 0 {
		cfg.RetryWait = DefaultRetryWait
	}
	if cfg.MaxAge <= 0 {
		cfg.MaxAge = DefaultMaxAge
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	c := &caller{cfg: cfg}
	c.requests, c.cost = instruments(cfg.Telemetry)
	return c, nil
}

func instruments(p obs.Providers) (requests, cost metric.Int64Counter) {
	m := p.MeterOf(obs.ScopeResearch)
	requests, _ = m.Int64Counter("robotelos.research.requests", metric.WithDescription("Requests to a source of research, by source and outcome"))
	cost, _ = m.Int64Counter("robotelos.research.cost", metric.WithUnit("{microdollar}"), metric.WithDescription("List price of the answered requests, by source"))
	return requests, cost
}

// CreateInstruments creates the instruments and records nothing: the check of the dashboards reads their names from it.
func CreateInstruments(p obs.Providers) { instruments(p) }

func refuse(why error) error { return fmt.Errorf("%w: %w", engine.ErrRefused, why) }

// do sends one attempt of the call.
func (c *caller) do(ctx context.Context, call engine.Call, send func(context.Context) error) error {
	if err := c.awaitTurn(ctx, call.Attempt); err != nil {
		return err
	}
	if err := c.cfg.Budget.Reserve(ctx, call, c.cfg.Source); err != nil {
		if errors.Is(err, ErrBudgetSpent) {
			return refuse(err)
		}
		return fmt.Errorf("research: reserve a request: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	err := send(reqCtx)
	outcome, result := c.classify(ctx, call, err)
	c.settle(ctx, call, outcome, err == nil || errors.Is(err, ErrUnusable))
	return result
}

func (c *caller) classify(ctx context.Context, call engine.Call, err error) (string, error) {
	limited, isLimited := errors.AsType[*RateLimitedError](err)
	switch {
	case err == nil:
		return outcomeAnswered, nil
	case errors.Is(err, ErrRejected):
		return outcomeRejected, refuse(err)
	case ctx.Err() != nil: // the person stopped the run, or the engine shuts down: this says nothing about the source
		return outcomeFailed, err
	case isLimited:
		c.pause(limited.RetryAfter)
		if limited.RetryAfter > maxWait || call.Attempt >= c.cfg.MaxAttempts {
			return outcomeLimited, refuse(err)
		}
		return outcomeLimited, err
	case call.Attempt >= c.cfg.MaxAttempts:
		return outcomeFailed, refuse(fmt.Errorf("research: no answer after %d attempts: %w", call.Attempt, err))
	}
	return outcomeFailed, err
}

func (c *caller) pause(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until := c.cfg.Now().Add(d); until.After(c.notBefore) {
		c.notBefore = until
	}
}

// awaitTurn waits until the call may be sent: a repeated attempt after its pause, and any call once the source may be asked again. A source
// that wants to be left alone for longer than a step can wait is a refusal: asking sooner is what it forbade.
func (c *caller) awaitTurn(ctx context.Context, attempt int) error {
	c.mu.Lock()
	wait := c.notBefore.Sub(c.cfg.Now())
	c.mu.Unlock()
	if wait > maxWait {
		return refuse(&RateLimitedError{RetryAfter: wait})
	}
	if attempt > 1 {
		wait = max(wait, min(c.cfg.RetryWait<<min(attempt-2, 10), maxWait))
	}
	if wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("research: wait for the source: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}

// settle records what became of the attempt. The answer stands even when the record cannot be written: the attempt was counted before.
func (c *caller) settle(ctx context.Context, call engine.Call, outcome string, paid bool) {
	cost := int64(0)
	if paid {
		cost = c.cfg.CostMicros
	}
	source := obs.KeyProvider.String(c.cfg.Source)
	c.requests.Add(ctx, 1, metric.WithAttributes(source, obs.KeyOutcome.String(outcome)))
	if cost > 0 {
		c.cost.Add(ctx, cost, metric.WithAttributes(source))
	}
	recCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := c.cfg.Budget.Settle(recCtx, call, outcome, cost); err != nil {
		c.cfg.Logger.Warn("research: the outcome of a request was not recorded", "run", call.RunID, "op", call.OpKey, "attempt", call.Attempt, "error", err)
	}
}

// The shapes of what names one person or one contract: an e-mail address, an IBAN, and a number as people write one, in groups.
var (
	mail   = regexp.MustCompile(`[^\s@]+@[^\s@]+\.[^\s@]+`)
	iban   = regexp.MustCompile(`\b[A-Za-z]{2}\d{2}(?: ?[A-Za-z0-9]{2,4}){3,8}\b`)
	number = regexp.MustCompile(`\+?\d(?:[ ()/.-]{0,3}\d)+`)
	dates  = regexp.MustCompile(`\b(?:\d{4}-\d{1,2}-\d{1,2}|\d{1,2}([./-])\d{1,2}[./-]\d{4})\b`)
)

var errIdentifier = errors.New("research: the request holds what looks like a contact, an account or a contract number of a person")

// identifies says whether text holds something of that shape: a number of nine digits or more in one or in at least three groups (a
// meter, a customer), or of eight with the leading 0 or + of a telephone number. Dates, years and a postal code before an amount are none. A name or a street has no shape: the description of the
// capability keeps the planner from writing one, and nothing here can promise it.
func identifies(text string) bool {
	if mail.MatchString(text) || slices.ContainsFunc(iban.FindAllString(text, -1), isIBAN) {
		return true
	}
	return slices.ContainsFunc(number.FindAllString(dates.ReplaceAllString(text, "|"), -1), namesSomeone)
}

// namesSomeone judges one number, written with or without separators.
func namesSomeone(n string) bool {
	groups := strings.FieldsFunc(n, func(r rune) bool { return r < '0' || r > '9' })
	digits, short, years := 0, false, true
	for _, g := range groups {
		digits += len(g)
		short = short || len(g) < 3
		years = years && len(g) == 4 && (strings.HasPrefix(g, "19") || strings.HasPrefix(g, "20"))
	}
	switch {
	case years:
		return false
	case n[0] == '+':
		return digits >= 8
	case len(groups) == 2 && len(groups[0]) == 5 && len(groups[1]) <= 5: // a postal code and an amount: "01067 3500"
		return false
	case n[0] == '0' && len(groups[0]) > 1:
		return digits >= 8
	case len(groups) == 1:
		return digits >= 9
	}
	return len(groups) >= 3 && !short && digits >= 9
}

// isIBAN checks the two check digits, so that a word such as "WM26 Spielplan2026" is none.
func isIBAN(s string) bool {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	rest := 0
	for _, r := range s[4:] + s[:4] {
		if r >= 'A' {
			rest = (rest*100 + int(r-'A') + 10) % 97
		} else {
			rest = (rest*10 + int(r-'0')) % 97
		}
	}
	return rest == 1
}
