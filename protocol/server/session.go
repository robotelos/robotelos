// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/internal/delivery/budget"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
	"github.com/robotelos/robotelos/protocol/transport"
)

type session struct {
	s           *Server
	conn        transport.Conn
	p           Principal
	ctx         context.Context
	initialized bool
	transport   string
	connTrace   *protocol.Trace // the trace context the connection arrived with
	reqErr      string          // the error code of the request being handled, for metrics

	mu   sync.Mutex
	subs map[string]*subscriptionGeneration

	cancel    context.CancelFunc // ends the session
	expMu     sync.Mutex
	expTimer  *time.Timer
	expiresAt time.Time

	// ephemeral is true when the client asked for ephemeral frames at initialize.
	ephemeral atomic.Bool
	// textSurfaces is true when this connection is sent widgets as their plain-text fallback,
	// because it reported that it cannot render them (or, on a strict server, said nothing).
	textSurfaces atomic.Bool
	// queueBudget charges feed events while queued and until their transport send completes.
	queueBudgetOnce sync.Once
	queueBudget     *budget.ConnectionQueue
	connID          string // names this connection in the presence table
	clientKind      string
}

// A distinct generation lets cleanup from an older pump leave its replacement alone.
type subscriptionGeneration struct {
	cancel context.CancelFunc
}

// ErrDraining is returned by Serve once Drain was called: the server takes no
// new connections.
var ErrDraining = errors.New("server: draining")

// ErrConnectionLimit is returned by Serve for a connection that the limit per principal refuses.
// The client has been told why, in the answer to its first request.
var ErrConnectionLimit = errors.New("server: connection limit reached for this principal")

var errSessionInputQueueFull = errors.New("server: session input queue is full")

const sessionInputQueueDepth = 64

// refuse answers the first request of a connection that is not served, so that the client learns
// the reason, and gives up on a client that sends nothing.
func (se *session) refuse(perr *protocol.Error) {
	ctx, cancel := context.WithTimeout(se.ctx, 5*time.Second)
	defer cancel()
	raw, err := se.conn.Recv(ctx)
	if err != nil {
		return
	}
	var env protocol.Envelope
	_ = json.Unmarshal(raw, &env) // a first message that cannot be read is answered without an id
	_ = se.reply(env.ID, nil, perr)
}

// Serve runs the message layer on conn for an already authenticated
// principal until the connection closes or ctx ends. A closed connection
// is a disconnect: it ends this session's subscriptions and cancels no work.
func (s *Server) Serve(ctx context.Context, conn transport.Conn, p Principal) error {
	if p.ID == "" {
		return errors.New("server: principal has no ID")
	}
	ctx, cancel := context.WithCancel(ctx)
	// Everything this connection does acts for the principal's account: the store reaches
	// only conversations whose home account it is (ADR 0023 decision 4).
	ctx = store.WithAccount(ctx, p.Account)
	defer cancel()
	tr := attr(telemetry.KeyTransport, transportOf(ctx))
	id, ok := s.track(cancel)
	if !ok {
		s.metrics.Count(ctx, s.metrics.Connections, 1, tr, attr(telemetry.KeyResult, "draining"))
		_ = conn.Close()
		return ErrDraining
	}
	defer s.untrack(id)
	s.metrics.Count(ctx, s.metrics.Connections, 1, tr, attr(telemetry.KeyResult, "accepted"))
	s.metrics.Gauge(ctx, s.metrics.ConnectionsActive, 1, tr)
	defer s.metrics.Gauge(context.Background(), s.metrics.ConnectionsActive, -1, tr)
	se := &session{s: s, conn: conn, p: p, ctx: ctx, transport: transportOf(ctx), connTrace: traceOfConn(ctx), subs: map[string]*subscriptionGeneration{}, connID: protocol.NewID("conn")}
	defer func() { _ = conn.Close() }()
	key := principalKey(p)
	if !s.principals.admit(key) {
		s.metrics.Count(ctx, s.metrics.LimitRejections, 1, attr(telemetry.KeyReason, "connections"))
		s.metrics.Count(ctx, s.metrics.Connections, 1, tr, attr(telemetry.KeyResult, "limit"))
		se.refuse(&protocol.Error{Code: protocol.CodeLimitExceeded, Message: fmt.Sprintf("this principal already holds %d connections; close one first", s.principals.maxConns)})
		return ErrConnectionLimit
	}
	defer s.principals.release(key)
	se.cancel = cancel
	se.armExpiry(p.ExpiresAt)
	defer se.stopExpiry()
	if _, ok := conn.(transport.SessionInputPump); ok {
		return se.serveWithInputPump(cancel)
	}
	return se.serveInline()
}

func (se *session) serveInline() error {
	for {
		raw, err := se.conn.Recv(se.ctx)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
				return nil
			}
			return fmt.Errorf("receive: %w", err)
		}
		if err := se.handle(raw); err != nil {
			return err
		}
	}
}

func (se *session) serveWithInputPump(cancel context.CancelFunc) error {
	type request struct {
		raw  []byte
		size int
	}
	requests := make(chan request, sessionInputQueueDepth)
	readErr := make(chan error, 1)
	readDone := make(chan struct{})
	var inputOverflow atomic.Bool
	var queuedMu sync.Mutex
	queuedBytes := 0
	queueLimit := se.s.limits.MaxMessageBytes
	reserve := func(n int) bool {
		queuedMu.Lock()
		defer queuedMu.Unlock()
		if n > queueLimit-queuedBytes {
			return false
		}
		queuedBytes += n
		return true
	}
	release := func(n int) {
		queuedMu.Lock()
		queuedBytes -= n
		queuedMu.Unlock()
	}
	defer func() {
		cancel()
		if inputOverflow.Load() {
			_ = transport.CloseImmediately(se.conn)
		} else {
			_ = se.conn.Close() // Close also releases transports whose Recv does not observe cancellation promptly.
		}
		<-readDone
	}()
	go func() {
		defer close(readDone)
		for {
			raw, err := se.conn.Recv(se.ctx)
			if err != nil {
				readErr <- err
				cancel() // a disconnect must cancel an in-flight handler's session-scoped reads
				return
			}
			if !reserve(len(raw)) {
				inputOverflow.Store(true)
				readErr <- errSessionInputQueueFull
				cancel()
				_ = transport.CloseImmediately(se.conn)
				se.s.log.Warn("session input byte budget exceeded; closing connection", "connection", se.connID)
				return
			}
			select {
			case requests <- request{raw: raw, size: len(raw)}:
			default:
				release(len(raw))
				inputOverflow.Store(true)
				readErr <- errSessionInputQueueFull
				cancel()
				_ = transport.CloseImmediately(se.conn) // unblock the read pump after refusing excess pipelined input
				se.s.log.Warn("session input queue full; closing connection", "connection", se.connID)
				return
			}
		}
	}()
	readResult := func(err error) error {
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			return nil
		}
		return fmt.Errorf("receive: %w", err)
	}
	for {
		select {
		case err := <-readErr:
			return readResult(err)
		case <-se.ctx.Done():
			select { // prefer the published terminal read result over ordinary cancellation
			case err := <-readErr:
				return readResult(err)
			default:
				return nil
			}
		case req := <-requests:
			release(req.size)
			if se.ctx.Err() != nil { // don't dispatch an input received after the peer closed
				select {
				case err := <-readErr:
					return readResult(err)
				default:
					return nil
				}
			}
			if err := se.handle(req.raw); err != nil {
				if se.ctx.Err() != nil {
					select {
					case readErr := <-readErr:
						return readResult(readErr)
					default:
					}
				}
				return err
			}
		}
	}
}

func (se *session) send(v any) error {
	return se.write(se.ctx, v, func(b []byte) error { return se.conn.Send(se.ctx, b) })
}

func (se *session) sendContext(ctx context.Context, v any, terminal bool) error {
	if scoped, ok := se.conn.(transport.GenerationSender); ok {
		return se.write(ctx, v, func(b []byte) error {
			return scoped.SendGeneration(ctx, b, terminal)
		})
	}
	return se.write(ctx, v, func(b []byte) error { return se.conn.Send(se.ctx, b) })
}

func (se *session) write(ctx context.Context, v any, send func([]byte) error) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := send(b); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	se.s.metrics.Count(se.ctx, se.s.metrics.TransportBytes, int64(len(b)), attr(telemetry.KeyTransport, se.transport), attr(telemetry.KeyDirection, "out"))
	return nil
}

func (se *session) reserveDeliveryQueueBytes(n int) (bool, string) {
	if n <= 0 {
		return true, ""
	}
	if ok, reason := se.deliveryQueue().ReserveWithReason(n); !ok {
		return false, reason
	}
	se.s.metrics.Gauge(context.Background(), se.s.metrics.DeliveryQueueBytes, int64(n))
	return true, ""
}

func (se *session) releaseDeliveryQueueBytes(n int) {
	if n <= 0 {
		return
	}
	if !se.deliveryQueue().Release(n) {
		se.s.log.Error("live-feed queue accounting underflow", "connection", se.connID, "bytes", n)
		return
	}
	se.s.metrics.Gauge(context.Background(), se.s.metrics.DeliveryQueueBytes, -int64(n))
}

func (se *session) deliveryQueue() *budget.ConnectionQueue {
	se.queueBudgetOnce.Do(func() {
		se.queueBudget = budget.NewChildConnectionQueue(se.s.connectionQueue, se.s.processQueue)
	})
	return se.queueBudget
}

func (se *session) reply(id string, result any, perr *protocol.Error) error {
	if perr != nil {
		se.reqErr = perr.Code
		return se.send(protocol.Response{ID: id, OK: false, Error: perr})
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return se.send(protocol.Response{ID: id, OK: false, Error: &protocol.Error{Code: protocol.CodeInternal}})
	}
	return se.send(protocol.Response{ID: id, OK: true, Result: raw})
}

var errUnknownConversation = &protocol.Error{Code: protocol.CodeUnknownConversation, Message: "unknown conversation"}

var errReceiptSnapshotUnavailable = errors.New("store reader does not support consistent receipt recovery")

// storeError maps a failure on a read path to a protocol error.
func storeError(err error) *protocol.Error {
	var pe *protocol.Error
	switch {
	case errors.As(err, &pe):
		return pe
	case errors.Is(err, store.ErrNotFound):
		return errUnknownConversation
	}
	return &protocol.Error{Code: protocol.CodeInternal, Message: "store failure", Retryable: true}
}

// requireMember is the visibility rule for reads: a conversation the principal
// has not joined is reported as unknown.
func (se *session) requireMember(r store.Reader) error {
	if m, ok := r.Member(se.p.ID); !ok || m.Membership != "join" {
		return errUnknownConversation
	}
	return nil
}

func (se *session) handle(raw []byte) error {
	se.s.metrics.Count(se.ctx, se.s.metrics.TransportBytes, int64(len(raw)), attr(telemetry.KeyTransport, se.transport), attr(telemetry.KeyDirection, "in"))
	if len(raw) > se.s.limits.MaxMessageBytes {
		return se.reply("", nil, &protocol.Error{Code: protocol.CodePayloadTooLarge, Message: "message exceeds max_message_bytes"})
	}
	var env protocol.Envelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Kind() != "request" || env.ID == "" {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed request"})
	}
	if env.Op != protocol.OpInitialize && !se.initialized {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "initialize must be the first message"})
	}
	// The request is a span of its own, a child of the caller's trace when the
	// client sent one. It runs under the server's context, not the connection's:
	// a disconnect never cancels a command that is being committed.
	merged := MergeTrace(env.Trace, se.connTrace)
	spanAttrs := []attribute.KeyValue{telemetry.KeyOp.String(env.Op), telemetry.KeyParticipantID.String(se.p.ID), telemetry.KeyTransport.String(se.transport)}
	var runID string // validated; "" if the request carried none
	if merged != nil {
		// The load run id goes on the request span and, through a private context key, on the
		// turns the command queues: not into attrs, which feeds the metrics, and not into a log field.
		if id, ok := runIDOf(merged.Baggage); ok {
			runID = id
			spanAttrs = append(spanAttrs, attribute.String(protocol.RunIDBaggageKey, id))
		}
	}
	rctx, span := se.s.tracer.Start(withRemoteTrace(se.s.ctx, merged), "robotelos.request "+env.Op,
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(spanAttrs...))
	rctx = withRunID(rctx, runID)
	started := time.Now()
	se.reqErr = ""
	attrs := []attribute.KeyValue{attr(telemetry.KeyOp, env.Op)}
	se.s.metrics.Bytes(rctx, se.s.metrics.RequestSize, len(raw), attrs...)
	defer func() {
		result := "ok"
		if se.reqErr != "" {
			result = "error"
			attrs = append(attrs, attr(telemetry.KeyErrorType, se.reqErr))
			span.SetAttributes(telemetry.KeyErrorType.String(se.reqErr))
		}
		attrs = append(attrs, attr(telemetry.KeyResult, result))
		se.s.metrics.Seconds(rctx, se.s.metrics.RequestDuration, time.Since(started), attrs...)
		span.End()
	}()

	switch env.Op {
	case protocol.OpInitialize:
		return se.initialize(env)
	case protocol.OpCommand:
		var cmd protocol.Command
		if err := json.Unmarshal(env.Body, &cmd); err != nil {
			return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed command"})
		}
		attrs = append(attrs, attr(telemetry.KeyCommandType, commandKind(cmd.Type)))
		if ok, wait := se.s.principals.allow(principalKey(se.p)); !ok {
			se.s.metrics.Count(rctx, se.s.metrics.LimitRejections, 1, attr(telemetry.KeyReason, "commands"))
			return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeRateLimited, Message: "too many commands; wait and send again", Retryable: true, RetryAfterMs: retryAfterMs(wait)})
		}
		rcp, perr := se.s.execute(context.WithValue(rctx, clientKindKey{}, se.clientKind), se.p, cmd)
		if perr != nil {
			return se.reply(env.ID, nil, perr)
		}
		return se.reply(env.ID, rcp, nil)
	case protocol.OpSubscribe:
		return se.subscribe(env)
	case protocol.OpReadAfter:
		return se.readAfter(env)
	case protocol.OpGetReceipt:
		return se.getReceipt(env)
	case protocol.OpUnsubscribe:
		return se.unsubscribe(env)
	case protocol.OpUpdateCapabilities:
		return se.updateCapabilities(env)
	case protocol.OpRefreshAuth:
		return se.refreshAuth(env)
	}
	if op, ok := se.s.operations[env.Op]; ok {
		return se.operate(rctx, env, op)
	}
	return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "unknown operation " + env.Op})
}

func (se *session) initialize(env protocol.Envelope) error {
	var in protocol.InitializeRequest
	if err := json.Unmarshal(env.Body, &in); err != nil {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed initialize"})
	}
	if !slices.Contains(in.ProtocolVersions, protocol.Version) {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeUnsupportedVersion, Message: "this server speaks protocol version " + protocol.Version})
	}
	se.initialized = true
	se.ephemeral.Store(in.WantsEphemeral())
	se.clientKind = cleanKind(in.Client.Kind)
	agreed := map[string]any{}
	if se.ephemeral.Load() {
		agreed[protocol.FeatureEphemeralFrames] = true
	}
	downgrades := []string{}
	downgrades = append(downgrades, se.applySurfaces(in.Capabilities, agreed)...)
	return se.reply(env.ID, protocol.InitializeResult{
		ProtocolVersion:      protocol.Version,
		ConversationVersions: []int{protocol.ConversationVersion},
		Server:               protocol.ServerInfo{Name: "robotelos-protocol", Version: "0.1.0"},
		Principal:            se.p.ID,
		Capabilities:         protocol.ServerCapabilities{Limits: se.s.limits, Features: append([]string{protocol.FeatureEphemeralFrames, protocol.FeatureHeardSpokeBeforeEnd}, se.s.opFeatures...)},
		Agreed:               agreed,
		Downgrades:           downgrades,
		SessionExpiresAt:     se.expiryString(),
	}, nil)
}

// applySurfaces sets what this connection is sent of widgets from what it reported, records the
// agreement and returns the downgrades. A client that reported nothing about widgets is sent
// everything, unless the server is strict.
func (se *session) applySurfaces(caps json.RawMessage, agreed map[string]any) []string {
	declared, renders := protocol.SurfaceSupport(caps)
	if !declared && !se.s.strictCaps {
		se.textSurfaces.Store(false)
		return nil
	}
	se.textSurfaces.Store(!renders)
	if renders {
		agreed["surface_format"] = "a2ui/1.0"
		return nil
	}
	agreed["surface_format"] = "none"
	return []string{protocol.DowngradeSurfacesAsText}
}

// deliver turns a stored event into the event this connection is sent: its own command id on its
// own commands, and widgets as text when it cannot render them.
func (se *session) deliver(st store.StoredEvent) protocol.Event {
	ev := eventFor(st, se.p.ID)
	if se.textSurfaces.Load() {
		ev = asText(ev)
	}
	return ev
}

func (se *session) updateCapabilities(env protocol.Envelope) error {
	var in protocol.UpdateCapabilitiesRequest
	if err := json.Unmarshal(env.Body, &in); err != nil {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed update_capabilities"})
	}
	was := se.textSurfaces.Load()
	agreed := map[string]any{}
	if se.ephemeral.Load() {
		agreed[protocol.FeatureEphemeralFrames] = true
	}
	downgrades := append([]string{}, se.applySurfaces(in.Capabilities, agreed)...)
	if res := (protocol.UpdateCapabilitiesResult{Agreed: agreed, Downgrades: downgrades}); !was || se.textSurfaces.Load() {
		return se.reply(env.ID, res, nil)
	}
	// The connection could not render widgets and now can: what it holds of the surfaces was sent
	// without them. It has to read the conversations again.
	se.mu.Lock()
	convs := make([]string, 0, len(se.subs))
	for id := range se.subs {
		convs = append(convs, id)
	}
	se.mu.Unlock()
	for _, id := range convs {
		body, _ := json.Marshal(protocol.ResnapshotRequired{ConversationID: id, Reason: protocol.ReasonCapabilitiesChanged})
		_ = se.send(protocol.Push{Push: protocol.PushResnapshot, Body: body})
	}
	return se.reply(env.ID, protocol.UpdateCapabilitiesResult{Agreed: agreed, Downgrades: downgrades}, nil)
}

// snapshotFrom builds the snapshot a reader sees from one read of the conversation: its
// current state and the tail of its timeline.
func (s *Server) snapshotFrom(convID string, d *snapRead, reader string, textSurfaces bool) protocol.Snapshot {
	event := func(st store.StoredEvent) protocol.Event {
		ev := eventFor(st, reader)
		if textSurfaces {
			ev = asText(ev)
		}
		return ev
	}
	snap := protocol.Snapshot{
		Type:                "snapshot",
		Cursor:              cursorAt(convID, d.head),
		ConversationVersion: protocol.ConversationVersion,
		State:               []protocol.Event{},
		Timeline:            protocol.TimelinePage{Events: []protocol.Event{}},
	}
	for _, st := range d.state {
		snap.State = append(snap.State, event(st))
	}
	for _, st := range d.tail {
		snap.Timeline.Events = append(snap.Timeline.Events, event(st))
	}
	if d.olderBefore > 0 {
		snap.Timeline.OlderToken = fmt.Sprintf("tok_%d", d.olderBefore)
	}
	return snap
}

// checkCursor tells whether a cursor can be resumed; otherwise it returns the
// reason a resnapshot is required.
func checkCursor(convID string, head uint64, cur protocol.Cursor) string {
	switch {
	case cur.ProjectionID != projectionID(convID):
		return protocol.CodeCursorExpired
	case cur.Epoch != protocol.DefaultEpoch:
		return protocol.CodeEpochChanged
	case cur.Sequence > head:
		return protocol.CodeCursorExpired
	}
	return ""
}

func (se *session) subscribe(env protocol.Envelope) error {
	var in protocol.SubscribeRequest
	if err := json.Unmarshal(env.Body, &in); err != nil || in.ConversationID == "" {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed subscribe"})
	}
	if limit := se.s.principals.maxSubs; limit > 0 {
		se.mu.Lock()
		_, followed := se.subs[in.ConversationID]
		n := len(se.subs)
		se.mu.Unlock()
		if !followed && n >= limit {
			se.s.metrics.Count(se.ctx, se.s.metrics.LimitRejections, 1, attr(telemetry.KeyReason, "subscriptions"))
			return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeLimitExceeded, Message: fmt.Sprintf("this connection already follows %d conversations; unsubscribe one first", limit)})
		}
	}
	s, convID := se.s, in.ConversationID
	// The shared read is per account: a cohort of another account never shares it, and the
	// read runs in the subscriber's account under the server's context.
	key := snapKey{account: se.p.Account, conversation: convID}
	d, err := s.snaps.do(se.ctx, key, func() (*snapRead, error) { return s.readSnap(store.WithAccount(s.ctx, se.p.Account), convID) })
	if err != nil {
		return se.reply(env.ID, nil, storeError(err))
	}
	res, start, refused := se.decideSubscribe(in, d)
	if refused != nil {
		return se.reply(env.ID, nil, storeError(refused))
	}
	if !se.admitRequest(env.ID) {
		return nil
	}
	// The response goes out before the subscription starts pushing, so a
	// client sees the snapshot before the frames after it. Frames after the
	// snapshot cannot be missed: they are read from the journal by position.
	// Retire the previous generation before admitting the replacement reply.
	se.stopSub(in.ConversationID, nil)
	if err := se.reply(env.ID, res, nil); err != nil {
		return err
	}
	se.startSub(in.ConversationID, start, d.head, res.UpToDate)
	return nil
}

// admitRequest uses the binding's cancellation-aware admission point when
// available. Other transports preserve their existing inline request lifetime.
func (se *session) admitRequest(id string) bool {
	admitter, ok := se.conn.(transport.RequestAdmission)
	return !ok || admitter.AdmitRequest(id)
}

// startSub starts a subscription that sends what follows next. memberAt is the position of the
// journal at which the participant was read as a member, which a resumed cursor can be far behind.
func (se *session) startSub(convID string, next, memberAt uint64, upToDate bool) {
	ctx, cancel := context.WithCancel(se.ctx)
	generation := &subscriptionGeneration{cancel: cancel}
	se.mu.Lock()
	if old := se.subs[convID]; old != nil {
		old.cancel()
	}
	se.subs[convID] = generation
	se.mu.Unlock()
	se.s.metrics.Gauge(ctx, se.s.metrics.SubscriptionsActive, 1)
	li := &listener{se: se, ctx: ctx}
	se.s.listeners.add(convID, li)
	if se.ephemeral.Load() && (se.s.presence != nil || se.s.bus != nil) {
		go se.s.holdListener(ctx, se, convID)
	}
	go func() {
		defer se.stopSub(convID, generation)
		defer se.s.listeners.remove(convID, li)
		defer se.s.metrics.Gauge(context.Background(), se.s.metrics.SubscriptionsActive, -1)
		defer cancel()
		sub := newSubscription(se, convID, next, upToDate)
		sub.seenAsMember(memberAt)
		sub.run(ctx)
	}()
}

func (se *session) readAfter(env protocol.Envelope) error {
	var in protocol.ReadAfterRequest
	if err := json.Unmarshal(env.Body, &in); err != nil || in.ConversationID == "" {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed read_after"})
	}
	limit := in.Limit
	if limit <= 0 || limit > 200 {
		limit = se.s.limits.PageSize
	}
	var res protocol.ReadAfterResult
	err := se.s.store.View(se.ctx, in.ConversationID, func(r store.Reader) error {
		if err := se.requireMember(r); err != nil {
			return err
		}
		head := r.Head()
		if reason := checkCursor(in.ConversationID, head, in.Cursor); reason != "" {
			res = protocol.ReadAfterResult{Cursor: in.Cursor, ResnapshotReason: reason}
			return nil
		}
		batch := r.Range(in.Cursor.Sequence, limit)
		end := in.Cursor.Sequence + uint64(len(batch))
		res = protocol.ReadAfterResult{Cursor: in.Cursor, More: end < head, UpToDate: end >= head}
		for _, st := range batch {
			cur := cursorAt(in.ConversationID, st.Seq)
			res.Frames = append(res.Frames, protocol.Frame{Type: "frame", Cursor: cur, Event: se.deliver(st)})
			res.Cursor = cur
		}
		return nil
	})
	if ctxErr := se.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return se.reply(env.ID, nil, storeError(err))
	}
	return se.reply(env.ID, res, nil)
}

func (se *session) getReceipt(env protocol.Envelope) error {
	var in protocol.GetReceiptRequest
	if err := json.Unmarshal(env.Body, &in); err != nil || in.Command.CommandID == "" {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed get_receipt"})
	}
	digest, err := protocol.CommandDigest(in.Command)
	if err != nil {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: err.Error()})
	}
	key := store.ReceiptKey{Sender: se.p.ID, ConversationID: in.Command.ConversationID, CommandID: in.Command.CommandID}
	var rec store.ReceiptRecord
	var ok bool
	var authorized bool
	if in.Command.ConversationID == "" {
		// Create receipts are scoped to the caller's home account because there
		// is no conversation membership to check yet. PostgreSQL enforces this
		// account scope with RLS; in-memory stores are not tenant-isolation tests.
		rec, ok, err = se.s.store.Receipt(store.WithAccount(se.ctx, se.p.Account), key)
	} else {
		// Read membership and the receipt in one read-only snapshot. This gives
		// recovery the same authorization boundary as command replay without
		// taking the conversation's writer lock or outliving this connection.
		err = se.s.store.View(se.ctx, in.Command.ConversationID, func(r store.Reader) error {
			rr, supportsReceipts := r.(store.ReceiptReader)
			if !supportsReceipts {
				return errReceiptSnapshotUnavailable
			}
			authorized = joinedMember(r, se.p.ID)
			rec, ok = rr.Receipt(key)
			if !authorized {
				authorized = ok && canRecoverReceipt(r, se.p.ID, in.Command, rec, digest)
			}
			return nil
		})
		if errors.Is(err, errReceiptSnapshotUnavailable) {
			// Legacy custom stores may expose only the existing Reader contract.
			// Use their transaction capability so membership and receipt are still
			// checked atomically rather than failing every recovery at runtime.
			rec, ok, authorized = store.ReceiptRecord{}, false, false
			err = se.s.store.Update(se.ctx, in.Command.ConversationID, func(tx store.Tx) error {
				authorized = joinedMember(tx, se.p.ID)
				rec, ok = tx.Receipt(key)
				if !authorized {
					authorized = ok && canRecoverReceipt(tx, se.p.ID, in.Command, rec, digest)
				}
				return nil
			})
		}
	}
	if ctxErr := se.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	switch {
	case err != nil:
		return se.reply(env.ID, nil, storeError(err))
	case in.Command.ConversationID != "" && !authorized:
		return se.reply(env.ID, nil, errUnknownConversation)
	case !ok:
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeUnknownTarget, Message: "no receipt for this command"})
	case rec.Digest != digest:
		return se.reply(env.ID, conflictReceipt(in.Command), nil)
	}
	return se.reply(env.ID, rec.Receipt, nil)
}

func (se *session) unsubscribe(env protocol.Envelope) error {
	var in protocol.UnsubscribeRequest
	if err := json.Unmarshal(env.Body, &in); err != nil || in.ConversationID == "" {
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "malformed unsubscribe"})
	}
	if !se.admitRequest(env.ID) {
		return nil
	}
	// The response goes out before the subscription starts pushing, so a
	// client sees the snapshot before the frames after it. Frames after the
	// snapshot cannot be missed: they are read from the journal by position.
	// Retire the previous generation before admitting the replacement reply.
	se.stopSub(in.ConversationID, nil)
	return se.reply(env.ID, struct{}{}, nil)
}

// stopSub ends a generation. A nil expected value retires the current one,
// as requested by unsubscribe or replacement.
func (se *session) stopSub(convID string, expected *subscriptionGeneration) {
	se.mu.Lock()
	defer se.mu.Unlock()
	if current := se.subs[convID]; current != nil && (expected == nil || current == expected) {
		current.cancel()
		delete(se.subs, convID)
	}
}

// cleanKind keeps a client's self-declared kind to a short, plain label before it is
// stored in presence: letters, digits, dot, dash and underscore, at most 32 characters.
func cleanKind(k string) string {
	if len(k) > 32 {
		return ""
	}
	for _, r := range k {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '-' && r != '_' {
			return ""
		}
	}
	return k
}

// decideSubscribe answers a subscribe from a read of the conversation: a snapshot, or a resume when the
// cursor is good. It returns errUnknownConversation when the participant is not a member.
func (se *session) decideSubscribe(in protocol.SubscribeRequest, d *snapRead) (res protocol.SubscribeResult, start uint64, refused error) {
	if !d.isMember(se.p.ID) {
		return res, 0, errUnknownConversation
	}
	reason := ""
	if in.Cursor != nil {
		reason = checkCursor(in.ConversationID, d.head, *in.Cursor)
	}
	if in.Cursor != nil && reason == "" {
		res.Resumed = true
		res.Cursor = in.Cursor
		start = in.Cursor.Sequence
	} else {
		snap := se.s.snapshotFrom(in.ConversationID, d, se.p.ID, se.textSurfaces.Load())
		res.Snapshot = &snap
		res.ResnapshotReason = reason
		if reason != "" {
			se.s.metrics.Count(se.ctx, se.s.metrics.Resnapshots, 1, attr(telemetry.KeyReason, reason))
		}
		start = snap.Cursor.Sequence
	}
	res.UpToDate = start == d.head
	return res, start, nil
}
