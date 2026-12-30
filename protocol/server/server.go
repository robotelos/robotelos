// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package server is the RoboCoP server core. It is written against
// transport.Conn and has no dependency on HTTP, and against store.Store, so it
// has no idea whether conversations live in memory or in a database. By
// default it uses memstore.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/internal/delivery/budget"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
	usageorigin "github.com/robotelos/robotelos/protocol/usage"
)

// Agent is the port behind which an agent runs. The server calls Reply after a
// message is committed and commits what the turn contains. When a turn asks
// for approval, the server records an obligation and calls Resume once a human
// has answered. An implementation must honor ctx; a disconnect never cancels it.
type Agent interface {
	Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error)
	Resume(ctx context.Context, history []protocol.Event, req protocol.ApprovalRequest, approved bool) (protocol.AgentTurn, error)
}

// AgentSpec registers an agent that conversations can reference by ID.
type AgentSpec struct {
	ID      string
	Version string
	Display string
	Agent   Agent
	// TurnTimeout limits each call into the agent during a turn. Zero selects the
	// server's Config.TurnTimeout; a negative value sets no limit.
	TurnTimeout time.Duration
	// Personal says that each verified principal has one assistant of this agent with one conversation (ADR 0063): every direct
	// conversation a principal starts with it is that one.
	Personal bool
}

// Principal is the authenticated identity of a connection. ID becomes the
// event sender; Account is the home account of conversations it creates.
type Principal struct {
	ID      string
	Account string
	Display string
	// Channel and CallerClass say how the connection arrived. The server sets both, from the transport and
	// from whether an end-user identity came with the credential; whatever an authenticator put there is
	// overwritten. They are recorded on the conversations the connection starts.
	Channel     string
	CallerClass string
	// Via is the path the person came by: ViaDirect, or ViaGateway of the credential that acts for them. Only the
	// server's authentication sets it, never a token. Empty means unknown and is never treated as direct.
	Via string
	// Claims are the string claims of a verified token that the authenticator was told to keep
	// (JWTConfig.LabelClaims). They are never read from an unverified token. Nil when none.
	Claims map[string]string
	// ExpiresAt is when the credential behind the principal stops being valid. A
	// connection is closed at ExpiresAt plus Config.AuthGrace unless the client
	// refreshes the token first. The zero value means it does not expire.
	ExpiresAt time.Time
}

// ViaDirect is the path of a person who presents their own credential.
const ViaDirect = "direct"

// ViaGateway is the path of an end user for whom a gateway credential acts. The prefix keeps a credential whose id is
// "direct" apart from a direct login.
func ViaGateway(credentialID string) string { return "gateway:" + credentialID }

// SameIdentity reports whether both credentials are the same principal of the same account, by the same path.
func (p Principal) SameIdentity(other Principal) bool {
	return p.ID == other.ID && p.Account == other.Account && p.Via == other.Via
}

// Config configures a Server.
type Config struct {
	Agents []AgentSpec
	// Resolve finds an agent that Agents does not list. It is asked only when the fixed set misses,
	// at every place the server looks an agent up: creating a conversation, adding an agent,
	// queueing replies and running a turn. It must be pure and fast: no I/O, and it gets no
	// account, because two of those places run inside a store transaction and the caller's
	// account must never decide which agent an id names. Nil means only Agents exist.
	Resolve func(agentID string) (AgentSpec, bool)
	// Environment is the environment this server serves; it is part of an assistant's identity (ADR 0063 decision 2).
	Environment string
	Limits      protocol.Limits // zero value selects protocol.DefaultLimits
	Now         func() time.Time
	Logger      *slog.Logger
	// StrictCapabilities follows the proposal to the letter (section 9.2, rule 1): what a client
	// does not report it cannot do, so a client that says nothing about widgets is sent the plain
	// text only. The default is the older behaviour: such a client is sent everything.
	StrictCapabilities bool
	// ObligationTTL is how long an approval stays answerable. Zero selects 15 minutes.
	ObligationTTL time.Duration
	// Store keeps the conversations. Nil selects an in-memory store.
	Store store.Store
	// Workers is how many agent turns run at once in this process. Zero selects 8;
	// a negative number runs none (this process only takes commands).
	Workers int
	// TurnLease is how long a worker owns a turn without a heartbeat before
	// another worker may take it. Zero selects 60 seconds.
	TurnLease time.Duration
	// TurnPoll is how often an idle worker looks for work when nothing wakes it
	// (a commit in another process). Zero selects 500 milliseconds.
	TurnPoll time.Duration
	// FeedQueueBytes bounds estimated bytes waiting in the feed queue for one subscription. The event
	// charge is content length plus 256 bytes for metadata and framing. A subscription over the bound
	// leaves the feed and reads the journal itself until it catches up; it is never disconnected. Zero
	// selects four times the message limit. One event may exceed this per-subscription limit so the
	// subscription can make progress.
	FeedQueueBytes int
	// ConnectionQueueBytes bounds queued plus in-flight live-feed event bytes shared by all
	// subscriptions on one connection. A subscription that cannot reserve space leaves the feed and
	// pulls from the journal. Zero selects four times the message limit.
	ConnectionQueueBytes int
	// ProcessQueueBytes bounds queued plus in-flight live-feed event bytes across this server
	// process. A connection that cannot reserve space leaves live fan-out and pulls from the journal.
	// Zero selects the per-connection limit multiplied by the default connection limit; a negative
	// value disables this aggregate bound. This estimate covers feed queue charges through completion
	// of transport Send, not bytes retained by the transport after Send returns.
	ProcessQueueBytes int
	// FeedLinger is how long a feed is kept after its last subscription left, so that a client that
	// reconnects does not make it come and go. Zero selects one second.
	FeedLinger time.Duration
	// MaxConnectionsPerPrincipal is how many connections one principal may hold at once. Zero
	// selects 20; negative means no limit. A connection over the limit is answered with
	// limit_exceeded and closed.
	MaxConnectionsPerPrincipal int
	// MaxSubscriptionsPerConnection is how many conversations one connection may follow. Zero
	// selects 100; negative means no limit. Subscribing again to a conversation already followed
	// does not count.
	MaxSubscriptionsPerConnection int
	// CommandRate is how many commands per second one principal may send, over all its
	// connections, and CommandBurst how many it may send at once. Zero selects 20 and twice the
	// rate; a negative rate means no limit. A command over the limit is answered with rate_limited
	// and the time to wait.
	CommandRate  float64
	CommandBurst int
	// Backoff is how long a worker waits after its nth failure in a row to claim a turn or to
	// read the history of one. Nil selects ExponentialBackoff from TurnPoll up to 30 seconds with
	// 20 percent jitter; the wait is forgotten at the first success.
	Backoff Backoff
	// TrafficClass names the class of the model calls a turn makes ("live", ...: protocol/usage). The server puts the
	// origin of each attempt, with this class, into the context of the agent, and the models record usage under it.
	// Nil, or an empty answer, sets no origin: the calls are then counted as unattributed, never as live.
	TrafficClass func(t *store.Turn) string
	// MaxTurnAttempts is how many times a turn may be claimed before it ends as a
	// failed outcome. Zero selects 3.
	MaxTurnAttempts int

	// MaxTurnReleases is how often a claim may be given back before the agent started
	// (an infrastructure error, not an attempt). Past it the claim expires and counts.
	// Zero means 10.
	MaxTurnReleases int
	// TurnTimeout limits each call into an agent during a turn (Reply, Resume,
	// Acknowledge) for agents whose spec sets none. A call past it gets a cancelled
	// context and the turn ends as a failed outcome. Zero selects 5 minutes; a
	// negative value sets no limit. It is separate from the lease, which only says
	// that the worker is alive.
	TurnTimeout time.Duration
	// MeterProvider and TracerProvider receive the server's metrics and spans. Nil
	// selects the global OpenTelemetry providers, which record nothing until the
	// process installs an SDK.
	MeterProvider  metric.MeterProvider
	TracerProvider trace.TracerProvider

	// Presence and Bus connect several server processes for ephemeral frames. Presence
	// tells a producer in any process whether somebody listens to a conversation; the
	// bus carries a frame to the listeners connected to other processes. Both are
	// optional: without them a frame reaches only the clients of this process.
	Presence store.Presence
	Bus      store.EphemeralBus
	// PresenceLease is how long a listener counts as present without being renewed.
	// Zero selects 60 seconds.
	PresenceLease time.Duration

	// Reauthenticate checks the token of a refresh_auth request, with auth.Reauthenticate or
	// auth.Admission.Reauthenticate. It must return the
	// same principal ID as the connection's; a different one is refused. Nil means
	// connections cannot be refreshed and end when their token expires.
	Reauthenticate func(ctx context.Context, token string) (Principal, error)
	// AuthGrace is how long a connection outlives its token's expiry, so that a
	// refresh in flight can arrive. Zero selects 30 seconds; a negative value means
	// none.
	AuthGrace time.Duration
}

// Server is a RoboCoP server.
type Server struct {
	agents  map[string]AgentSpec
	resolve func(agentID string) (AgentSpec, bool)
	limits  protocol.Limits
	now     func() time.Time
	log     *slog.Logger
	ttl     time.Duration
	store   store.Store
	// environment is Config.Environment.
	environment string
	// strictCaps: a client that reports nothing about widgets is sent the plain text (Config.StrictCapabilities).
	strictCaps bool

	workerID        string
	turnLease       time.Duration
	turnPoll        time.Duration
	backoff         Backoff
	principals      *principalLimits
	snaps           snapFlight // reads of a conversation that concurrent subscribes share
	feedMu          sync.Mutex
	feeds           map[string]*feed
	feedsClosed     bool
	feedQueue       int
	connectionQueue int
	processQueue    *budget.ConnectionQueue
	feedLinger      time.Duration
	maxAttempts     int
	trafficClass    func(t *store.Turn) string
	maxReleases     int
	turnTimeout     time.Duration

	metrics    *telemetry.Metrics
	tracer     trace.Tracer
	unregister []func() error

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	smu      sync.Mutex
	sessions map[uint64]context.CancelFunc
	nextSess uint64
	draining bool

	listeners     listeners // live subscriptions, for ephemeral frames
	presence      store.Presence
	bus           store.EphemeralBus
	presenceLease time.Duration
	live          liveListeners

	reauth    func(ctx context.Context, token string) (Principal, error)
	authGrace time.Duration
}

// New returns a Server.
func New(cfg Config) (*Server, error) {
	s := &Server{
		agents:  map[string]AgentSpec{},
		resolve: cfg.Resolve,
		limits:  cfg.Limits,
		now:     cfg.Now,
		log:     cfg.Logger,
		ttl:     cfg.ObligationTTL,
		store:   cfg.Store,

		environment: cfg.Environment,
		strictCaps:  cfg.StrictCapabilities,
	}
	if s.store == nil {
		s.store = memstore.New()
	}
	s.metrics, _ = telemetry.New(cfg.MeterProvider) // a nil Metrics is valid: the server then records nothing
	s.tracer = telemetry.Tracer(cfg.TracerProvider)
	s.workerID = protocol.NewID("srv")
	s.turnLease, s.turnPoll, s.maxAttempts = cfg.TurnLease, cfg.TurnPoll, cfg.MaxTurnAttempts
	s.trafficClass = cfg.TrafficClass
	if s.turnLease <= 0 {
		s.turnLease = 30 * time.Second
	}
	if s.turnPoll <= 0 {
		s.turnPoll = 500 * time.Millisecond
	}
	s.backoff = cfg.Backoff
	if s.backoff == nil {
		s.backoff = ExponentialBackoff(s.turnPoll, 30*time.Second, 0.2)
	}
	if s.maxAttempts <= 0 {
		s.maxAttempts = 3
	}
	if cfg.MaxTurnReleases <= 0 {
		cfg.MaxTurnReleases = 10
	}
	s.maxReleases = cfg.MaxTurnReleases
	s.turnTimeout = cfg.TurnTimeout
	if s.turnTimeout == 0 {
		s.turnTimeout = defaultTurnTimeout
	}
	workers := cfg.Workers
	switch {
	case workers == 0:
		workers = 8
	case workers < 0:
		workers = 0 // none: a front that only takes commands, while other processes run the turns
	}
	if s.ttl == 0 {
		s.ttl = 15 * time.Minute
	}
	if s.limits == (protocol.Limits{}) {
		s.limits = protocol.DefaultLimits()
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.principals = newPrincipalLimits(cfg.MaxConnectionsPerPrincipal, cfg.MaxSubscriptionsPerConnection, cfg.CommandRate, cfg.CommandBurst, s.now)
	s.feedQueue, s.feedLinger = cfg.FeedQueueBytes, cfg.FeedLinger
	if s.feedQueue <= 0 {
		s.feedQueue = scaledMessageQueueBytes(s.limits.MaxMessageBytes, 4)
	}
	s.connectionQueue = cfg.ConnectionQueueBytes
	if s.connectionQueue <= 0 {
		s.connectionQueue = scaledMessageQueueBytes(s.limits.MaxMessageBytes, 4)
	}
	processQueueBytes := cfg.ProcessQueueBytes
	if processQueueBytes == 0 {
		maxInt := int(^uint(0) >> 1)
		if s.connectionQueue > maxInt/defaultMaxConnections {
			processQueueBytes = maxInt
		} else {
			processQueueBytes = s.connectionQueue * defaultMaxConnections
		}
	}
	if processQueueBytes > 0 {
		s.processQueue = budget.NewConnectionQueue(processQueueBytes)
	}
	if s.feedLinger <= 0 {
		s.feedLinger = time.Second
	}
	s.reauth, s.authGrace = cfg.Reauthenticate, cfg.AuthGrace
	switch {
	case s.authGrace == 0:
		s.authGrace = 30 * time.Second
	case s.authGrace < 0:
		s.authGrace = 0
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.observeStore()
	for _, a := range cfg.Agents {
		if a.ID == "" || a.Agent == nil {
			return nil, errors.New("server: agent needs an ID and an implementation")
		}
		if _, dup := s.agents[a.ID]; dup {
			return nil, fmt.Errorf("server: duplicate agent %q", a.ID)
		}
		s.agents[a.ID] = a
	}
	s.presence, s.bus, s.presenceLease = cfg.Presence, cfg.Bus, cfg.PresenceLease
	if s.presenceLease <= 0 {
		s.presenceLease = 60 * time.Second
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	if s.bus != nil {
		s.wg.Add(1)
		go s.runBus()
	}
	if s.presence != nil {
		s.wg.Add(1)
		go s.keepPresence()
	}
	for i := range workers {
		s.wg.Add(1)
		go s.worker(i)
	}
	return s, nil
}

func scaledMessageQueueBytes(messageBytes, multiplier int) int {
	if messageBytes <= 0 || multiplier <= 0 {
		return 0
	}
	maxInt := int(^uint(0) >> 1)
	if messageBytes > maxInt/multiplier {
		return maxInt
	}
	return messageBytes * multiplier
}

// agent finds an agent by id: the fixed set first, then the resolver.
func (s *Server) agent(id string) (AgentSpec, bool) {
	if spec, ok := s.agents[id]; ok {
		return spec, true
	}
	if s.resolve != nil {
		if spec, ok := s.resolve(id); ok && spec.Agent != nil {
			return spec, true
		}
	}
	return AgentSpec{}, false
}

// Close cancels running agents and waits for them.
// track registers a running session; it fails once the server drains.
func (s *Server) track(cancel context.CancelFunc) (uint64, bool) {
	s.smu.Lock()
	defer s.smu.Unlock()
	if s.draining {
		return 0, false
	}
	if s.sessions == nil {
		s.sessions = map[uint64]context.CancelFunc{}
	}
	s.nextSess++
	s.sessions[s.nextSess] = cancel
	return s.nextSess, true
}

func (s *Server) untrack(id uint64) {
	s.smu.Lock()
	delete(s.sessions, id)
	s.smu.Unlock()
}

// Drain stops the server taking part in new connections and ends the open
// ones: Serve returns for each, so the transports close their streams and
// clients reconnect elsewhere. It cancels no agent work (a disconnect never
// does), and the commands already committed stay committed. Draining is
// permanent; stop the server with Close afterwards.
func (s *Server) Drain() {
	s.smu.Lock()
	s.draining = true
	cancels := make([]context.CancelFunc, 0, len(s.sessions))
	for _, c := range s.sessions {
		cancels = append(cancels, c)
	}
	s.smu.Unlock()
	for _, c := range cancels {
		c()
	}
	s.metrics.Count(context.Background(), s.metrics.SessionsDrained, int64(len(cancels)))
}

// Draining reports whether Drain was called.
func (s *Server) Draining() bool {
	s.smu.Lock()
	defer s.smu.Unlock()
	return s.draining
}

func (s *Server) Close() {
	s.cancel()
	s.feedMu.Lock()
	s.feedsClosed = true // no feed is added after this, so that wg.Wait does not race an Add
	s.feedMu.Unlock()
	s.snaps.close()
	s.wg.Wait()
	for _, u := range s.unregister {
		_ = u()
	}
}

// Limits returns the limits in force.
func (s *Server) Limits() protocol.Limits { return s.limits }

type draft struct {
	typ       string
	sender    string
	via       string // set by appendAs; empty for an event of an agent
	stateKey  *string
	content   any
	relations []protocol.Relation
}

// appendAs appends the events that the command of the person p causes: p is the sender of each of them, and each says by
// which path p came.
func (s *Server) appendAs(tx store.Tx, convID string, p Principal, commandID string, drafts []draft) ([]store.StoredEvent, error) {
	for i := range drafts {
		drafts[i].sender, drafts[i].via = p.ID, p.Via
	}
	return s.appendDrafts(tx, convID, p.ID, commandID, drafts)
}

// appendDrafts turns drafts into events (ids, time, size limit) and appends
// them in the transaction.
func (s *Server) appendDrafts(tx store.Tx, convID, origin, commandID string, drafts []draft) ([]store.StoredEvent, error) {
	events := make([]protocol.Event, 0, len(drafts))
	for _, d := range drafts {
		raw, err := marshal(d.content)
		if err != nil {
			return nil, fmt.Errorf("marshal %s content: %w", d.typ, err)
		}
		if len(raw) > s.limits.MaxEventBytes {
			return nil, &protocol.Error{Code: protocol.CodePayloadTooLarge, Message: "event exceeds max_event_bytes"}
		}
		events = append(events, protocol.Event{
			EventID:        protocol.NewID("evt"),
			ConversationID: convID,
			Type:           d.typ,
			Sender:         d.sender,
			CreatedAt:      s.now().UTC().Format(time.RFC3339Nano),
			Content:        raw,
			StateKey:       d.stateKey,
			Relations:      d.relations,
			Via:            d.via,
		})
	}
	stored, err := tx.Append(origin, commandID, events)
	if err == nil {
		for _, d := range drafts {
			s.metrics.Count(context.Background(), s.metrics.JournalEvents, 1, attr(telemetry.KeyEventType, shortType(d.typ)))
		}
	}
	return stored, err
}

func projectionID(conversationID string) string { return "view_" + conversationID }

func cursorAt(conversationID string, seq uint64) protocol.Cursor {
	return protocol.Cursor{ProjectionID: projectionID(conversationID), Epoch: protocol.DefaultEpoch, Sequence: seq}
}

// SurfaceFormatOffered reports whether the server produces widgets in this format ("a2ui/1.0").
func SurfaceFormatOffered(format string) bool { return format == "a2ui/1.0" }

// asText turns a surface event into the event a client that cannot render widgets is sent: the same
// fact (same id, cursor and revision) with the plain-text fallback and without the widget's messages.
func asText(ev protocol.Event) protocol.Event {
	if ev.Type != protocol.TypeSurface {
		return ev
	}
	var sc protocol.SurfaceContent
	if json.Unmarshal(ev.Content, &sc) != nil {
		return ev
	}
	sc.Messages = []json.RawMessage{}
	sc.Actions = nil // no button to press in text
	sc.Format = protocol.SurfaceFormatText
	b, err := json.Marshal(sc)
	if err != nil {
		return ev
	}
	ev.Content = b
	return ev
}

// eventFor returns the event as one reader sees it: the sender of the
// command that produced it gets the command_id echo in unsigned, and nobody
// gets the paths, which name the operator's gateway credentials.
func eventFor(st store.StoredEvent, reader string) protocol.Event {
	ev := withoutPaths(st.Event)
	if st.CommandID != "" && st.Origin == reader {
		ev.Unsigned = &protocol.Unsigned{CommandID: st.CommandID}
	}
	return ev
}

func withoutPaths(ev protocol.Event) protocol.Event {
	ev.Via = ""
	if ev.Type != protocol.TypeParticipant || !bytes.Contains(ev.Content, []byte(`"owner_via"`)) {
		return ev
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(ev.Content, &fields) != nil {
		return ev // not an object: it holds no such field
	}
	delete(fields, "owner_via")
	if b, err := json.Marshal(fields); err == nil {
		ev.Content = b
	}
	return ev
}

// enqueueReplies queues one reply turn per joined agent other than the sender (in
// a group, only the agents the message mentions), in
// the transaction that committed the message. The turn is claimed by a worker
// after the commit, so a crash between the commit and the agent's reply loses
// nothing: the turn is still queued, or its lease expires and another worker
// takes it.
func (s *Server) enqueueReplies(ctx context.Context, tx store.Tx, convID, sender, triggerEventID string, mentions []string) {
	traceparent := traceparentOf(ctx)
	runID := runIDFrom(ctx)
	head := tx.Head()
	kind := conversationKind(tx)
	for id, m := range tx.Members() {
		if m.Kind != "agent" || m.Membership != "join" || id == sender {
			continue
		}
		if _, ok := s.agent(m.AgentID); !ok || !shouldReply(kind, id, mentions) {
			continue
		}
		tx.EnqueueTurn(store.Turn{
			ID: protocol.NewID("trn"), ConversationID: convID, Kind: store.TurnReply,
			ParticipantID: id, AgentID: m.AgentID, TriggerEventID: triggerEventID, HistoryUpTo: head,
			Principal:   sender,
			Traceparent: traceparent,
			RunID:       runID,
		})
	}
}

// worker claims and runs turns until the server closes. When the store fails it waits longer each
// time in a row (Backoff) and starts again from the short wait at the first sign that the store is
// well: an idle poll, or a turn that was run.
func (s *Server) worker(n int) {
	defer s.wg.Done()
	owner := fmt.Sprintf("%s-w%d", s.workerID, n)
	failures := 0 // in a row: claims that failed, and turns given back because their history could not be read
	for s.ctx.Err() == nil {
		wake := s.store.TurnWake() // before the claim, so no wake-up is missed
		t, err := s.store.ClaimTurn(s.ctx, owner, s.turnLease)
		if err != nil {
			failures++
			wait := s.backoff(failures)
			if s.ctx.Err() == nil {
				s.log.Error("claim turn", "error", err, "failures", failures, "retry_in", wait)
			}
			if !s.sleep(wait) {
				return
			}
			continue
		}
		if t == nil {
			failures = 0
			select {
			case <-wake:
			case <-time.After(s.turnPoll):
			case <-s.ctx.Done():
				return
			}
			continue
		}
		if s.runTurnGuarded(owner, t) { // given back: the store failed under it
			failures++
			if !s.sleep(s.backoff(failures)) {
				return
			}
			continue
		}
		failures = 0
	}
}

func (s *Server) sleep(d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-s.ctx.Done():
		return false
	}
}

// runTurn runs one claimed turn: it keeps the lease alive while the agent works,
// then commits the result and the completion in one transaction. If the server
// stops first, the turn is left as it is and its lease expires, so another
// worker (or this process after a restart) runs it.
func (s *Server) runTurn(owner string, t *store.Turn) (released bool) {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()

	// The turn is its own trace, linked to the command that caused it: a slow
	// command must not make the turn look slow.
	turnAttrs := []attribute.KeyValue{
		telemetry.KeyConversationID.String(t.ConversationID), telemetry.KeyTurnID.String(t.ID),
		telemetry.KeyParticipantID.String(t.ParticipantID), telemetry.KeyAgentID.String(t.AgentID),
		attribute.Int("robotelos.turn.attempt", t.Attempts), telemetry.KeyKind.String(string(t.Kind)),
	}
	// The load run id of the request that queued the turn goes on the turn span only: not on a metric,
	// not in a log field. The stored value is checked again; an invalid one is dropped.
	if protocol.ValidRunID(t.RunID) {
		turnAttrs = append(turnAttrs, attribute.String(protocol.RunIDBaggageKey, t.RunID))
	}
	ctx, span := s.tracer.Start(ctx, "robotelos.turn", trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithLinks(linkFrom(t.Traceparent)...),
		trace.WithAttributes(turnAttrs...))
	// Whatever calls a model with this context, or one derived from it, is counted for this turn.
	ctx, usage := telemetry.WithModelUsage(ctx)
	ctx = s.withUsageOrigin(ctx, t)
	called := false // the agent was asked
	started := time.Now()
	outcome := "abandoned" // until a result is committed
	attemptKind := "first"
	if t.Attempts > 1 {
		attemptKind = "retry"
	}
	agentAttr := attr(telemetry.KeyAgentID, t.AgentID)
	s.metrics.Count(ctx, s.metrics.TurnClaims, 1, agentAttr, attr(telemetry.KeyAttempt, attemptKind))
	if t.Attempts <= 1 && !t.QueuedAt.IsZero() {
		s.metrics.Seconds(ctx, s.metrics.TurnWait, time.Since(t.QueuedAt), agentAttr)
	}
	s.metrics.Gauge(ctx, s.metrics.WorkersActive, 1)
	defer func() {
		s.metrics.Gauge(ctx, s.metrics.WorkersActive, -1)
		s.metrics.Seconds(ctx, s.metrics.TurnDuration, time.Since(started), agentAttr, attr(telemetry.KeyOutcome, outcome))
		span.SetAttributes(telemetry.KeyOutcome.String(outcome))
		if called {
			calls, tokens := usage.Totals()
			s.metrics.Number(ctx, s.metrics.TurnModelCalls, calls, agentAttr, attr(telemetry.KeyOutcome, outcome))
			s.metrics.Number(ctx, s.metrics.TurnModelTokens, tokens, agentAttr, attr(telemetry.KeyOutcome, outcome))
			span.SetAttributes(telemetry.KeyTurnModelCalls.Int64(calls), telemetry.KeyTurnModelTokens.Int64(tokens))
		}
		span.End()
	}()
	go s.heartbeat(ctx, cancel, owner, t.ConversationID, t.ID)

	spec, ok := s.agent(t.AgentID)
	if !ok {
		s.log.Error("turn for an agent this server does not run", "agent", t.AgentID, "turn", t.ID)
		return // the lease expires; a server that has the agent can take it
	}

	var turn protocol.AgentTurn
	var err error
	var history []protocol.Event
	var unheard []protocol.UnheardChoice
	var heard []HeardReply
	if t.Attempts > s.maxAttempts {
		err = fmt.Errorf("gave up after %d attempts", t.Attempts-1)
		s.metrics.Count(ctx, s.metrics.TurnDeadLettered, 1, agentAttr)
	} else {
		// Reading the history can fail because the database is briefly unreachable.
		// That says nothing about the agent: retry a little, and if it still fails
		// leave the turn alone, so its lease expires and it is claimed again.
		hist, choices, unh, hrd, herr := s.readHistory(ctx, t)
		history, unheard, heard = hist, unh, hrd
		// The press that caused the turn, if one did, is read the same way: a read that fails is no failure of the agent's.
		var (
			pr      protocol.Event
			pressed bool
		)
		if herr == nil && t.Kind != store.TurnResume {
			pr, pressed, herr = s.pressOf(ctx, t)
		}
		if herr != nil {
			if ctx.Err() == nil {
				s.log.Warn("could not read the history of a turn; giving it back to the queue", "turn", t.ID, "error", herr)
				s.releaseTurn(ctx, owner, t)
				released = true
			}
			return
		}
		// What the person heard of earlier replies is set once on the turn context, so every agent
		// call of the turn sees it: this one, the further calls and the acknowledgement below.
		ctx = context.WithValue(ctx, heardKey{}, heard)
		// The OpenTelemetry GenAI conventions for an agent run, so tools that know
		// them show it. No messages or arguments are recorded.
		actx, aspan := s.tracer.Start(ctx, "invoke_agent "+spec.ID, trace.WithAttributes(
			attribute.String("gen_ai.operation.name", "invoke_agent"),
			attribute.String("gen_ai.agent.id", spec.ID),
			attribute.String("gen_ai.agent.name", spec.Display),
			attribute.String("gen_ai.agent.version", spec.Version)))
		actx = context.WithValue(context.WithValue(actx, choicesKey{}, choices), unheardKey{}, unheard)
		called = true
		turn, err = s.callAgent(actx, spec, t, func(ctx context.Context) (protocol.AgentTurn, error) {
			if t.Kind == store.TurnResume && t.Resume != nil {
				return spec.Agent.Resume(ctx, history, t.Resume.Request, t.Resume.Approved)
			}
			if pressed {
				presser, ok := spec.Agent.(Presser)
				if !ok {
					return protocol.AgentTurn{}, fmt.Errorf("agent %s takes no presses", spec.ID)
				}
				return presser.Press(ctx, history, pr)
			}
			return spec.Agent.Reply(ctx, history)
		})
		telemetry.EndSpan(aspan, err)
	}
	if ctx.Err() != nil {
		return // shutting down, or the lease was lost: leave the turn to its next owner
	}
	// An agent that says it cannot work now (its provider is down, a circuit breaker is open) does
	// not fail the turn: the turn goes back to the queue and is tried again after the worker's
	// backoff. The attempt is not counted, and the release budget bounds how long this can go on.
	if errors.Is(err, ErrAgentUnavailable) {
		s.fault(ctx, t.AgentID, faultUnavailable)
		s.log.Warn("the agent is unavailable; giving the turn back to the queue", "turn", t.ID, "agent", t.AgentID, "error", err)
		s.releaseTurn(ctx, owner, t)
		outcome, released = "unavailable", true
		return
	}

	cause := t.TriggerEventID
	if t.Resume != nil {
		cause = t.Resume.AnswerEventID
	}
	cctx, cspan := s.tracer.Start(ctx, "robotelos.commit")
	// A bound answer is applied by the server or not at all. If it was not applied (a tap
	// came first, it expired, the checks failed) the person's message still deserves its
	// normal reply, so the turn is left open and the agent answers again without binding.
	// If it was applied, the agent may acknowledge it afterwards.
	// A re-ask the server refused (ADR 0038 M9) is handled the same way: nothing was written, and a
	// further call answers the message without open or unheard choices.
	// A refused spoken answer and a re-ask are logged and counted after the commit, because the store
	// may run the transaction function more than once.
	var notApplied, applied, reaskRefused bool
	var refusal *bindRefusal
	var reask *reaskResult
	reset := func() { notApplied, applied, reaskRefused, refusal, reask = false, false, false, nil, nil }
	commit := func() error {
		reset()
		return s.store.Update(store.AsSystem(cctx), t.ConversationID, func(tx store.Tx) error {
			reset()
			switch {
			case err != nil:
				s.log.Warn("agent turn failed", "agent", spec.ID, "conversation", t.ConversationID, "turn", t.ID, "error", err)
				if _, cerr := s.commitTurn(tx, t.ConversationID, spec, t.ParticipantID, protocol.AgentTurn{
					Parts: []protocol.Part{protocol.TextPart("The agent could not answer.")}, Outcome: "failed",
				}, cause); cerr != nil {
					return cerr
				}
			case turn.Reask != nil && t.Kind == store.TurnReply:
				res, rerr := s.applyReask(tx, t, spec, turn)
				if rerr != nil {
					return rerr
				}
				reask = &res
				if res.rejected() {
					reaskRefused = true
					return nil // nothing was written; the turn stays open
				}
			case turn.Approval != nil && t.Kind == store.TurnReply:
				if rerr := s.raiseApproval(tx, t, spec, turn); rerr != nil {
					return rerr
				}
			case turn.Answers != nil && t.Kind == store.TurnReply:
				ok, why, aerr := s.applyAnswerEffect(tx, t, *turn.Answers)
				if aerr != nil {
					return aerr
				}
				if !ok {
					notApplied, refusal = true, why
					return nil // nothing was written; the turn stays open
				}
				applied = true
			case turn.Choice != nil && t.Kind == store.TurnReply:
				if rerr := s.raiseChoice(tx, t, spec, turn); rerr != nil {
					return rerr
				}
			default:
				if turn.Reask != nil {
					// A Resume turn: Resume is never called again (it would repeat the approved action),
					// so the re-ask is ignored and the turn's words are its reply.
					reask = &reaskResult{outcome: reaskRejectedPrefix + reaskResume, obligation: turn.Reask.ObligationID, version: turn.Reask.Version}
				}
				if _, cerr := s.commitTurn(tx, t.ConversationID, spec, t.ParticipantID, turn, cause); cerr != nil {
					return cerr
				}
			}
			return tx.CompleteTurn(t.ID, owner)
		})
	}
	// committed logs and counts what the last commit decided. It runs once per commit that succeeded,
	// never inside the transaction function.
	committed := func() {
		if refusal != nil {
			// Silent for the person: no error, no event, no acknowledgement. The message is still
			// answered below. Never the text of the message here.
			s.log.Warn("a spoken answer was not bound: no heard evidence", "agent", spec.ID, "conversation", t.ConversationID,
				"turn", t.ID, "obligation", refusal.obligation, "version", refusal.version, "reason", refusal.reason)
			s.metrics.Count(ctx, s.metrics.BindRefused, 1, attr(telemetry.KeyReason, refusal.reason))
		}
		if reask != nil {
			// Never the words of the question here.
			if reask.rejected() {
				s.log.Warn("re-ask: refused, nothing was written", "agent", spec.ID, "conversation", t.ConversationID,
					"turn", t.ID, "obligation", reask.obligation, "version", reask.version, "outcome", reask.outcome)
			} else {
				s.log.Info("re-ask: an unheard choice was asked again", "agent", spec.ID, "conversation", t.ConversationID,
					"turn", t.ID, "obligation", reask.obligation, "version", reask.newVersion, "outcome", reask.outcome)
			}
			s.metrics.Count(ctx, s.metrics.Reasked, 1, attr(telemetry.KeyOutcome, reask.outcome))
		}
	}
	// again calls Reply once more for the same message, with these open and unheard choices. It is a
	// fresh call with its own time limit: it must not inherit the first call's deadline.
	again := func(open []protocol.OpenChoice, unh []protocol.UnheardChoice) bool {
		rctx := context.WithValue(context.WithValue(ctx, choicesKey{}, open), unheardKey{}, unh)
		turn, err = s.callAgent(rctx, spec, t, func(ctx context.Context) (protocol.AgentTurn, error) { return spec.Agent.Reply(ctx, history) })
		return ctx.Err() == nil
	}
	uerr := commit()
	if uerr == nil {
		committed()
	}
	if uerr == nil && notApplied {
		// No open choice: an agent that binds again would loop. The unheard choices stay, so the agent
		// can ask the question again that the person answered without hearing it.
		if !again(nil, unheard) {
			return
		}
		if err == nil && turn.Answers != nil {
			err, turn = errors.New("the agent bound an answer although no choice is open"), protocol.AgentTurn{}
		}
		if uerr = commit(); uerr == nil {
			committed()
		}
	}
	if uerr == nil && reaskRefused {
		// The last call of a turn: at most three (the first, one after a refused answer, this one).
		if !again(nil, nil) {
			return
		}
		if err == nil && (turn.Answers != nil || turn.Reask != nil) {
			err, turn = errors.New("the agent bound an answer or asked again although no choice is offered"), protocol.AgentTurn{}
		}
		if uerr = commit(); uerr == nil {
			committed()
		}
	}
	if uerr == nil && applied {
		s.acknowledge(ctx, spec, t, history, cause, *turn.Answers)
	}
	telemetry.EndSpan(cspan, uerr)
	switch {
	case uerr == nil:
		outcome = "ok"
		if err != nil {
			outcome = "failed"
		}
	case errors.Is(uerr, store.ErrLeaseLost):
		outcome = "lease_lost"
		s.metrics.Count(ctx, s.metrics.TurnLeaseLost, 1)
		s.log.Info("turn lease was lost before the result was committed; the new owner commits it", "turn", t.ID)
	case s.ctx.Err() == nil:
		s.log.Error("commit agent turn", "turn", t.ID, "error", uerr)
	}
	return released
}

// releaseTurn gives a claimed turn back without counting the attempt. It runs even when
// the turn context has ended, with its own short deadline, because the claim must not stay
// with a worker that is no longer going to run it.
func (s *Server) releaseTurn(ctx context.Context, owner string, t *store.Turn) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := s.store.ReleaseTurn(rctx, t.ConversationID, t.ID, owner, s.maxReleases)
	switch {
	case err == nil, errors.Is(err, store.ErrLeaseLost):
	case errors.Is(err, store.ErrReleaseBudgetSpent):
		s.log.Warn("release budget spent; the claim expires and counts as an attempt", "turn", t.ID)
	default:
		s.log.Warn("release turn", "turn", t.ID, "error", err)
	}
}

// readHistory reads the messages a turn works on, retrying briefly on failure. For a reply to a
// message it also lists the open choices the sender may answer and, when the message was spoken, the
// choices of this agent whose question the sender has not heard (UnheardChoices), and the agent
// messages of the history the sender did not hear in full (Heard), all in the same read. A failed
// read of the markers fails the read, so the turn goes back to the queue (fail closed).
func (s *Server) readHistory(ctx context.Context, t *store.Turn) ([]protocol.Event, []protocol.OpenChoice, []protocol.UnheardChoice, []HeardReply, error) {
	var history []protocol.Event
	var choices []protocol.OpenChoice
	var unheard []protocol.UnheardChoice
	var heard []HeardReply
	var err error
	for i := range 5 {
		err = s.store.View(store.AsSystem(ctx), t.ConversationID, func(r store.Reader) error {
			history = r.Messages(t.HistoryUpTo)
			choices, unheard, heard = nil, nil, nil
			if t.Kind == store.TurnReply && len(history) > 0 {
				trigger := history[len(history)-1]
				choices = s.openChoicesFor(r, t.ParticipantID, trigger.Sender)
				if spoken(trigger) {
					unheard = s.unheardChoicesFor(r, t.ParticipantID, trigger)
				}
				heard = heardRepliesFor(r, t.HistoryUpTo, history)
			}
			return nil
		})
		if err == nil || ctx.Err() != nil {
			return history, choices, unheard, heard, err
		}
		select {
		case <-time.After(time.Duration(i+1) * 50 * time.Millisecond):
		case <-ctx.Done():
			return nil, nil, nil, nil, ctx.Err()
		}
	}
	return nil, nil, nil, nil, err
}

// heartbeat extends the lease while the turn runs and cancels the agent's
// context if the lease is lost.
func (s *Server) heartbeat(ctx context.Context, cancel context.CancelFunc, owner, conversationID, turnID string) {
	t := time.NewTicker(s.turnLease / 3)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.store.ExtendLease(ctx, conversationID, turnID, owner, s.turnLease); err != nil {
				if errors.Is(err, store.ErrLeaseLost) {
					cancel()
					return
				}
				if ctx.Err() == nil {
					s.log.Warn("extend turn lease", "turn", turnID, "error", err)
				}
			}
		}
	}
}

// commitTurn commits an agent turn without approval as a message or, when the
// turn reports an outcome, as a robotelos.outcome related to its cause. It returns the id of
// the event it wrote; that is empty when a silent turn wrote nothing.
func (s *Server) commitTurn(tx store.Tx, convID string, spec AgentSpec, participantID string, turn protocol.AgentTurn, causeEventID string) (string, error) {
	if turn.Silent && turn.Outcome == "" {
		return "", nil // a silent turn writes nothing; the caller still completes the turn
	}
	d := draft{
		typ:    protocol.TypeMessage,
		sender: participantID,
		content: protocol.MessageContent{
			Parts: turn.Parts, Agent: &protocol.AgentRef{AgentID: spec.ID, Version: spec.Version},
			// The keys of the guesses the words ask to confirm (issue #522). An outcome below has no such field and drops them.
			AsksConfirmation: turn.AsksConfirmation,
		},
		relations: []protocol.Relation{{EventID: causeEventID, RelType: protocol.RelReply}},
	}
	if turn.Outcome != "" {
		d = draft{
			typ:       protocol.TypeOutcome,
			sender:    participantID,
			content:   protocol.OutcomeContent{Status: turn.Outcome, Parts: turn.Parts},
			relations: []protocol.Relation{{EventID: causeEventID, RelType: protocol.RelCause}},
		}
	}
	stored, err := s.appendDrafts(tx, convID, "", "", []draft{d})
	if err != nil {
		return "", err
	}
	if len(stored) != 1 {
		return "", fmt.Errorf("commit turn: the store returned %d events for one", len(stored))
	}
	return stored[0].Event.EventID, nil
}

// withUsageOrigin says where the model calls of this attempt come from, when the server knows the class of the turn.
func (s *Server) withUsageOrigin(ctx context.Context, t *store.Turn) context.Context {
	if s.trafficClass == nil || t.AccountID == "" {
		return ctx
	}
	class := s.trafficClass(t)
	if class == "" {
		return ctx
	}
	return usageorigin.WithOrigin(ctx, &usageorigin.Origin{
		AccountID: t.AccountID, ConversationID: t.ConversationID, TurnID: t.ID, Attempt: t.Attempts,
		AgentID: t.AgentID, MemberID: t.Principal, TrafficClass: class,
	})
}
