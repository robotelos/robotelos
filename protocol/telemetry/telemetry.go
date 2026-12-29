// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package telemetry holds the OpenTelemetry instruments and attribute names of
// Robotelos, in one place. It imports only the OpenTelemetry API: without an SDK
// installed by the process, every call here does nothing (ADR 0006).
//
// The catalog and the reasons for each metric are in
// docs/architecture/observability.md. Rules that this package enforces by
// construction and by test:
//
//   - metric attributes come from small closed sets (the keys in Allowed);
//   - never an account, conversation or participant id on a metric (those belong
//     in traces and logs);
//   - no message content anywhere.
package telemetry

import (
	"context"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// ScopeName is the instrumentation scope of the protocol packages.
const ScopeName = "github.com/robotelos/robotelos/protocol"

// Attribute keys. The first block is allowed on metrics; the second only on
// spans and logs.
const (
	KeyTransport   = attribute.Key("robotelos.transport")    // ws, grpc, sse, memory
	KeyOp          = attribute.Key("robotelos.op")           // initialize, command, subscribe, ...
	KeyCommandType = attribute.Key("robotelos.command.type") // create_conversation, ...
	KeyDisposition = attribute.Key("robotelos.disposition")  // ACCEPTED, REJECTED, CONFLICT, STALE
	KeyResult      = attribute.Key("robotelos.result")       // ok, error, ...
	KeyErrorType   = attribute.Key("error.type")             // the protocol error code
	KeyAgentID     = attribute.Key("robotelos.agent.id")     // from the server's configuration
	KeyOutcome     = attribute.Key("robotelos.outcome")
	KeyEventType   = attribute.Key("robotelos.event.type")
	KeyDirection   = attribute.Key("robotelos.direction")
	KeyReason      = attribute.Key("robotelos.reason")
	KeyProvider    = attribute.Key("robotelos.auth.provider") // static, jwt, end_user, admission
	KeyAnswer      = attribute.Key("robotelos.answer")        // approve, reject, expired, stale
	KeyMembership  = attribute.Key("robotelos.membership")    // invite, join, leave
	KeyKind        = attribute.Key("robotelos.kind")
	KeyState       = attribute.Key("robotelos.state")
	KeyAttempt     = attribute.Key("robotelos.attempt") // first, retry
	KeyOperation   = attribute.Key("robotelos.store.operation")
	KeyPool        = attribute.Key("db.client.connection.pool.name")
	KeyPoolState   = attribute.Key("db.client.connection.state")
	KeySource      = attribute.Key("robotelos.source")

	// Span and log attributes: unbounded values, never on a metric.
	KeyConversationID  = attribute.Key("robotelos.conversation.id")
	KeyParticipantID   = attribute.Key("robotelos.participant.id")
	KeyTurnID          = attribute.Key("robotelos.turn.id")
	KeyCommandID       = attribute.Key("robotelos.command.id")
	KeyTurnModelCalls  = attribute.Key("robotelos.turn.model.calls")
	KeyTurnModelTokens = attribute.Key("robotelos.turn.model.tokens")
)

// Allowed is the set of attribute keys a metric may carry. A test records every
// metric of a full scenario and fails on any key outside it.
var Allowed = map[attribute.Key]bool{
	KeyTransport: true, KeyOp: true, KeyCommandType: true, KeyDisposition: true, KeyResult: true,
	KeyErrorType: true, KeyAgentID: true, KeyOutcome: true, KeyEventType: true, KeyDirection: true,
	KeyReason: true, KeyProvider: true, KeyAnswer: true, KeyMembership: true, KeyKind: true,
	KeyState: true, KeyAttempt: true, KeyOperation: true, KeyPool: true, KeyPoolState: true, KeySource: true,
}

// Metrics is every instrument of the protocol, server and store layers. Create
// one with New. A nil *Metrics is valid and records nothing, so a component
// may be built without telemetry.
type Metrics struct {
	meter metric.Meter

	ConnectionsActive   metric.Int64UpDownCounter
	Connections         metric.Int64Counter
	AuthRequests        metric.Int64Counter
	SubscriptionsActive metric.Int64UpDownCounter
	FeedsActive         metric.Int64UpDownCounter
	FeedFallbacks       metric.Int64Counter
	DeliveryQueueBytes  metric.Int64UpDownCounter
	TransportBytes      metric.Int64Counter

	EphemeralBusFrames  metric.Int64UpDownCounter
	EphemeralBusBytes   metric.Int64UpDownCounter
	EphemeralBusDropped metric.Int64Counter

	RequestDuration  metric.Float64Histogram
	Commands         metric.Int64Counter
	CommandsReplayed metric.Int64Counter
	RequestSize      metric.Int64Histogram

	JournalEvents   metric.Int64Counter
	StreamFrames    metric.Int64Counter
	EphemeralDrops  metric.Int64Counter
	DeliveryLag     metric.Float64Histogram
	Resnapshots     metric.Int64Counter
	SessionsDrained metric.Int64Counter

	StoreDuration        metric.Float64Histogram
	StoreLockWait        metric.Float64Histogram
	StoreErrors          metric.Int64Counter
	ListenWakeups        metric.Int64Counter
	CommitHintsCoalesced metric.Int64Counter
	PoolConns            metric.Int64ObservableGauge
	PoolWaitTime         metric.Float64ObservableCounter
	TurnQueueDepth       metric.Int64ObservableGauge
	TurnQueueAge         metric.Float64ObservableGauge
	ApprovalsOpen        metric.Int64UpDownCounter

	TurnWait         metric.Float64Histogram
	TurnDuration     metric.Float64Histogram
	TurnClaims       metric.Int64Counter
	TurnDeadLettered metric.Int64Counter
	TurnLeaseLost    metric.Int64Counter
	TurnFaults       metric.Int64Counter
	SessionsExpired  metric.Int64Counter
	AuthRefreshes    metric.Int64Counter
	LimitRejections  metric.Int64Counter
	WorkersActive    metric.Int64UpDownCounter
	TurnModelCalls   metric.Int64Histogram
	TurnModelTokens  metric.Int64Histogram

	ApprovalsRaised     metric.Int64Counter
	ApprovalsAnswered   metric.Int64Counter
	BindRefused         metric.Int64Counter
	Reasked             metric.Int64Counter
	ApprovalTimeToReply metric.Float64Histogram

	ParticipantChanges metric.Int64Counter

	ClientReconnects metric.Int64Counter
	ClientDuration   metric.Float64Histogram
	ClientRetries    metric.Int64Counter
}

// DefaultBuckets suit request-sized durations in seconds.
var DefaultBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// New creates the instruments on the meter provider; nil selects the global one.
func New(mp metric.MeterProvider) (*Metrics, error) {
	if mp == nil {
		mp = otel.GetMeterProvider()
	}
	m := &Metrics{meter: mp.Meter(ScopeName)}
	var err error
	// first captures the first error and lets construction read as a list.
	first := func(e error) {
		if err == nil {
			err = e
		}
	}
	i64c := func(name, unit, desc string) metric.Int64Counter {
		c, e := m.meter.Int64Counter(name, metric.WithUnit(unit), metric.WithDescription(desc))
		first(e)
		return c
	}
	i64u := func(name, unit, desc string) metric.Int64UpDownCounter {
		c, e := m.meter.Int64UpDownCounter(name, metric.WithUnit(unit), metric.WithDescription(desc))
		first(e)
		return c
	}
	f64h := func(name, desc string, buckets ...float64) metric.Float64Histogram {
		if len(buckets) == 0 {
			buckets = DefaultBuckets
		}
		h, e := m.meter.Float64Histogram(name, metric.WithUnit("s"), metric.WithDescription(desc), metric.WithExplicitBucketBoundaries(buckets...))
		first(e)
		return h
	}

	i64h := func(name, unit, desc string, buckets ...float64) metric.Int64Histogram {
		h, e := m.meter.Int64Histogram(name, metric.WithUnit(unit), metric.WithDescription(desc), metric.WithExplicitBucketBoundaries(buckets...))
		first(e)
		return h
	}

	m.ConnectionsActive = i64u("robotelos.connections.active", "{connection}", "Open client connections")
	m.Connections = i64c("robotelos.connections", "{connection}", "Connection attempts by result")
	m.AuthRequests = i64c("robotelos.auth.requests", "{request}", "Authentication decisions by provider and result")
	m.SubscriptionsActive = i64u("robotelos.subscriptions.active", "{subscription}", "Open conversation streams")
	m.FeedsActive = i64u("robotelos.feeds.active", "{feed}", "Conversation feeds in this process: one reader of the journal per followed conversation")
	m.EphemeralBusFrames = i64u("robotelos.ephemeral.bus.frames", "{frame}", "Ephemeral bus frames queued or in a PostgreSQL send")
	m.EphemeralBusBytes = i64u("robotelos.ephemeral.bus.bytes", "By", "Ephemeral bus payload and channel bytes queued or in a PostgreSQL send")
	m.EphemeralBusDropped = i64c("robotelos.ephemeral.bus.dropped", "{frame}", "Ephemeral frames dropped by the PostgreSQL bus, by reason")
	m.FeedFallbacks = i64c("robotelos.feed.fallbacks", "{subscription}", "Subscriptions that left the feed and read the journal themselves, by reason (overflow: per-subscription budget; connection_budget: aggregate connection budget; process_budget: aggregate process budget; gap: missed event; stopped: feed ended)")
	m.DeliveryQueueBytes = i64u("robotelos.connection.delivery_queue.bytes", "By", "Feed event bytes queued or in-flight across active connections")
	m.TransportBytes = i64c("robotelos.transport.bytes", "By", "Bytes carried by the message layer")

	m.RequestDuration = f64h("robotelos.request.duration", "Time to answer a request")
	m.Commands = i64c("robotelos.commands", "{command}", "Commands by type and disposition")
	m.CommandsReplayed = i64c("robotelos.commands.replayed", "{command}", "Commands answered from a saved receipt")
	var e error
	m.RequestSize, e = m.meter.Int64Histogram("robotelos.request.size", metric.WithUnit("By"),
		metric.WithDescription("Size of a request"), metric.WithExplicitBucketBoundaries(256, 1024, 4096, 16384, 65536, 262144, 1048576))
	first(e)

	m.JournalEvents = i64c("robotelos.journal.events", "{event}", "Events appended to journals")
	m.StreamFrames = i64c("robotelos.stream.frames", "{frame}", "Frames pushed to streams")
	m.EphemeralDrops = i64c("robotelos.ephemeral.drops", "{frame}", "Ephemeral frames dropped before local admission")
	m.DeliveryLag = f64h("robotelos.stream.delivery.lag", "Time from an event's creation to its push on a stream")
	m.Resnapshots = i64c("robotelos.stream.resnapshots", "{resnapshot}", "Streams told to take a new snapshot")
	m.SessionsDrained = i64c("robotelos.sessions.drained", "{session}", "Sessions ended by a drain")

	m.StoreDuration = f64h("robotelos.store.operation.duration", "Duration of a store operation")
	m.StoreLockWait = f64h("robotelos.store.lock.wait", "Time waiting for a conversation lock")
	m.StoreErrors = i64c("robotelos.store.errors", "{error}", "Store failures by kind")
	m.CommitHintsCoalesced = i64c("robotelos.commit.hint.coalesced", "{hint}", "Exact commit hints replaced by shard reconciliation on the notification limit")
	m.ListenWakeups = i64c("robotelos.listen.wakeups", "{wakeup}", "Wake-ups of waiters by source")
	m.PoolConns, e = m.meter.Int64ObservableGauge("db.client.connection.count", metric.WithUnit("{connection}"),
		metric.WithDescription("Database connections by pool and state"))
	first(e)
	m.PoolWaitTime, e = m.meter.Float64ObservableCounter("db.client.connection.wait_time", metric.WithUnit("s"),
		metric.WithDescription("Total time spent waiting for a database connection"))
	first(e)
	m.TurnQueueDepth, e = m.meter.Int64ObservableGauge("robotelos.turn.queue.depth", metric.WithUnit("{turn}"),
		metric.WithDescription("Agent turns by state"))
	first(e)
	m.TurnQueueAge, e = m.meter.Float64ObservableGauge("robotelos.turn.queue.oldest_age", metric.WithUnit("s"),
		metric.WithDescription("Age of the oldest queued agent turn"))
	first(e)
	m.ApprovalsOpen = i64u("robotelos.approvals.open", "{approval}", "Approvals raised and not yet answered (an expired one stays counted until someone tries to answer it)")

	m.TurnWait = f64h("robotelos.turn.wait", "Time from queueing a turn to its first claim")
	m.TurnDuration = f64h("robotelos.turn.duration", "Time an agent turn runs", 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120)
	m.TurnClaims = i64c("robotelos.turn.claims", "{claim}", "Turn claims, first or retry")
	m.TurnDeadLettered = i64c("robotelos.turn.dead_lettered", "{turn}", "Turns that ended as failed after all attempts")
	m.TurnLeaseLost = i64c("robotelos.turn.lease_lost", "{event}", "Turns whose lease was lost")
	m.TurnFaults = i64c("robotelos.turn.faults", "{fault}", "Agent calls that panicked or ran past their time limit, and server panics while running a turn")
	m.SessionsExpired = i64c("robotelos.session.expired", "{connection}", "Connections closed because their token expired and was not refreshed")
	m.AuthRefreshes = i64c("robotelos.session.auth_refreshes", "{request}", "refresh_auth requests, by result")
	m.LimitRejections = i64c("robotelos.limit.rejected", "{request}", "Connections, subscriptions and commands refused because a principal reached its limit, by reason (connections, subscriptions, commands)")
	m.WorkersActive = i64u("robotelos.workers.active", "{worker}", "Workers running a turn")

	m.TurnModelCalls = i64h("robotelos.turn.model.calls", "{call}", "Model calls of an agent turn",
		0, 1, 2, 3, 4, 5, 7, 10, 15, 20, 30)
	m.TurnModelTokens = i64h("robotelos.turn.model.tokens", "{token}", "Tokens, input and output, of the model calls of an agent turn",
		0, 100, 250, 500, 1000, 2000, 4000, 8000, 16000, 32000, 64000, 128000)

	m.ApprovalsRaised = i64c("robotelos.approvals.raised", "{approval}", "Approvals requested by agents")
	m.ApprovalsAnswered = i64c("robotelos.approvals.answered", "{approval}", "Approvals by answer")
	m.BindRefused = i64c("robotelos.approvals.bind.refused", "{answer}", "Spoken answers an agent bound to a choice that the server refused for lack of heard evidence, by reason (not_heard, no_question)")
	m.Reasked = i64c("robotelos.approvals.reasked", "{question}", "Requests of agents to ask an unheard choice again, by outcome (reasked, or rejected_<reason>)")
	m.ApprovalTimeToReply = f64h("robotelos.approval.time_to_answer", "Time from raising an approval to its answer",
		1, 5, 15, 30, 60, 120, 300, 600, 900)

	m.ParticipantChanges = i64c("robotelos.participants.changes", "{change}", "Participant changes")

	m.ClientReconnects = i64c("robotelos.client.reconnects", "{reconnect}", "Client reconnections")
	m.ClientDuration = f64h("robotelos.client.request.duration", "Duration of a client call, retries included")
	m.ClientRetries = i64c("robotelos.client.retries", "{retry}", "Client retries")
	return m, err
}

// Meter exposes the meter for callers that register callbacks (observable gauges).
func (m *Metrics) Meter() metric.Meter {
	if m == nil {
		return nil
	}
	return m.meter
}

// Attrs makes a metric option from attributes.
func Attrs(kv ...attribute.KeyValue) metric.MeasurementOption { return metric.WithAttributes(kv...) }

// Add increments a counter; it is safe on a nil *Metrics only through the helper
// methods below, which check for nil.

// Count adds n to a counter.
func (m *Metrics) Count(ctx context.Context, c metric.Int64Counter, n int64, kv ...attribute.KeyValue) {
	if m == nil || c == nil {
		return
	}
	c.Add(ctx, n, metric.WithAttributes(kv...))
}

// Gauge adds delta to an up-down counter.
func (m *Metrics) Gauge(ctx context.Context, c metric.Int64UpDownCounter, delta int64, kv ...attribute.KeyValue) {
	if m == nil || c == nil {
		return
	}
	c.Add(ctx, delta, metric.WithAttributes(kv...))
}

// Seconds records a duration on a histogram.
func (m *Metrics) Seconds(ctx context.Context, h metric.Float64Histogram, d time.Duration, kv ...attribute.KeyValue) {
	if m == nil || h == nil {
		return
	}
	h.Record(ctx, d.Seconds(), metric.WithAttributes(kv...))
}

// Number records a count on an integer histogram.
func (m *Metrics) Number(ctx context.Context, h metric.Int64Histogram, n int64, kv ...attribute.KeyValue) {
	if m == nil || h == nil {
		return
	}
	h.Record(ctx, n, metric.WithAttributes(kv...))
}

// Bytes records a size on the request-size histogram.
func (m *Metrics) Bytes(ctx context.Context, h metric.Int64Histogram, n int, kv ...attribute.KeyValue) {
	if m == nil || h == nil {
		return
	}
	h.Record(ctx, int64(n), metric.WithAttributes(kv...))
}

// Tracer returns the tracer of the protocol packages from the given provider
// (nil selects the global one).
func Tracer(tp trace.TracerProvider) trace.Tracer {
	if tp == nil {
		tp = otel.GetTracerProvider()
	}
	return tp.Tracer(ScopeName)
}

// EndSpan ends a span, marking it as failed when err is not nil.
func EndSpan(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

// ModelUsage adds up the model calls made on behalf of one agent turn. The server puts one into the
// context of a turn; whatever calls a model with that context adds to it. It is safe for concurrent
// use.
type ModelUsage struct{ calls, tokens atomic.Int64 }

type modelUsageKey struct{}

// WithModelUsage returns a context that carries a new, empty ModelUsage.
func WithModelUsage(ctx context.Context) (context.Context, *ModelUsage) {
	u := &ModelUsage{}
	return context.WithValue(ctx, modelUsageKey{}, u), u
}

// AddModelCall counts one model call, failed or not, and the tokens it used (zero if it failed or the
// provider stated none). A context without a ModelUsage, which is any context outside an agent turn,
// records nothing.
func AddModelCall(ctx context.Context, tokens int64) {
	if u, ok := ctx.Value(modelUsageKey{}).(*ModelUsage); ok {
		u.calls.Add(1)
		u.tokens.Add(tokens)
	}
}

// Totals returns the calls and tokens added so far.
func (u *ModelUsage) Totals() (calls, tokens int64) { return u.calls.Load(), u.tokens.Load() }
