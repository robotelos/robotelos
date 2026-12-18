// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package gateway is the control API of the voice gateway. A client (the console, later any
// app) asks it to start a voice session for a conversation: the gateway makes a room, joins
// it as the agent, connects to the Robotelos server as the person the conversation belongs to
// (with the token the client passes), and returns the room and a token for the person to
// join. The LiveKit API secret stays in the gateway.
//
// LiveKit's own job dispatch belongs to the Agents framework, which Go does not have, so the
// gateway is told to join (decision D8 of docs/architecture/voice-e2e-plan.md).
//
// Nothing here needs a native library: the call, the conversation and the speech services
// are injected, so the API is tested with fakes on any machine.
package gateway

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/livekit/protocol/auth"

	"github.com/robotelos/robotelos/protocol"

	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/bridge"
)

// ClientKind is what the gateway is to the Robotelos server.
const ClientKind = "voice"

// ClientCapabilities is what the gateway reports to the Robotelos server: it draws no widgets, so
// it is sent the text of a choice and nothing of its A2UI messages.
func ClientCapabilities() protocol.ClientCapabilities {
	return protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{}}}
}

// Config is what the gateway needs to run sessions.
type Config struct {
	// LiveKitURL is the address the gateway uses; PublicLiveKitURL is what the person's
	// browser uses (empty: the same).
	LiveKitURL       string
	PublicLiveKitURL string
	APIKey           string
	APISecret        string

	STT        voice.STT
	TTS        voice.TTS
	STTOptions voice.STTOptions
	TTSOptions voice.TTSOptions
	Quiet      time.Duration
	// Grace and JoinTimeout end a session whose call has no person in it (see voice.Session);
	// zero selects the defaults. They apply to calls that report their people.
	Grace       time.Duration
	JoinTimeout time.Duration
	// StopTimeout is how long Stop waits for a session to end after it was told to; zero selects DefaultStopTimeout. A session that does not
	// end in time is left to wind down by itself, so that a hang-up never waits for ever.
	StopTimeout time.Duration
	// BargeIn lets the speech of the agent be interrupted (see voice.Session); the default is off.
	BargeIn bool

	// NewTransport returns the call for a room.
	NewTransport func(room string) voice.Transport
	// OpenConversation connects to the Robotelos server with the person's token and opens the
	// conversation. The returned closer ends the connection.
	//
	// The connection must be made with the client kind ClientKind ("voice"). The server records the
	// person's messages with that modality; with another kind the spoken turns count as typed text,
	// and with barge-in each of them interrupts the agent, even a single word.
	OpenConversation func(ctx context.Context, req StartRequest) (voice.Conversation, io.Closer, error)

	// DialUpstream opens a protocol connection to the Robotelos server as the person of the request. It
	// is what serves a customer whose only connection is the room: their lane is bridged to this
	// connection, which is opened when they first speak on it. Nil serves no lane.
	DialUpstream func(ctx context.Context, req StartRequest) (transport.Conn, error)

	// CallRecorder, when set, is handed every finished call of an account (see FinishedCall). Nil records nothing.
	CallRecorder CallRecorder
	// Environment is the environment (dev, stg or prod) of this process; it is named on every recorded call.
	Environment string
	// SegmentEvery is how often a running call is recorded, as a segment of the seconds since the last one, so that a gateway that
	// dies loses at most the last segment. Zero is one minute.
	SegmentEvery time.Duration

	// APIToken is the shared secret callers of the control API present as a bearer token.
	// Without it the API is open, which is for tests and a closed local setup only.
	APIToken string
	// AllowRobotelosURL says whether a request may name its own Robotelos server. The gateway sends
	// the person's token there, so an address nobody approved is refused. Nil refuses all.
	AllowRobotelosURL func(url string) bool

	Log *slog.Logger
}

// ParseBargeIn reads the ROBOTELOS_VOICE_BARGE_IN setting: "on" or "off"; empty means off.
func ParseBargeIn(v string) (bool, error) {
	switch v {
	case "on":
		return true, nil
	case "off", "":
		return false, nil
	default:
		return false, fmt.Errorf("gateway: ROBOTELOS_VOICE_BARGE_IN is %q, use on or off", v)
	}
}

// Gateway runs sessions.
type Gateway struct {
	cfg Config

	mu       sync.Mutex
	sessions map[string]*running
	// stopping is set by Close: from then on no session starts and the gateway is not ready.
	stopping bool

	// usage is the context every usage write derives from. It is not the context of a session, so the end of a call does not cut the
	// write that records it; Close cancels it with ErrUsageBound shortly before its deadline, so that no write outlives the shutdown.
	usage     context.Context
	stopUsage context.CancelCauseFunc
}

// ErrUsageBound is the cause with which Close cuts the usage writes that still run shortly before its deadline. A CallRecorder that
// detaches its write from the cancellation of the session must still stop on this cause: the usage pool is closed after Close.
var ErrUsageBound = errors.New("gateway: the shutdown cut the usage write")

type running struct {
	room string
	// usageKey is the key of the call in the usage outbox, empty for a session that records no usage. It is set before the session
	// runs and never changed, so Close may read it while the session ends.
	usageKey string
	timeline *voice.Timeline
	cancel   context.CancelFunc
	done     chan struct{}
	err      error
}

// New returns a gateway.
func New(cfg Config) *Gateway {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.PublicLiveKitURL == "" {
		cfg.PublicLiveKitURL = cfg.LiveKitURL
	}
	usage, stopUsage := context.WithCancelCause(context.Background())
	return &Gateway{cfg: cfg, sessions: map[string]*running{}, usage: usage, stopUsage: stopUsage}
}

// StartRequest asks for a session.
type StartRequest struct {
	ConversationID string `json:"conversation_id"`
	// RobotelosToken is the credential of the person; the gateway acts as them in the conversation.
	RobotelosToken string `json:"robotelos_token"`
	// Language is the language of the speech, for example "de" or "en"; empty for the default.
	Language string `json:"language,omitempty"`
	// RobotelosURL and RobotelosTransport say where the conversation lives and how to connect
	// (ws, grpc or sse); empty: the gateway's own configuration. A console that runs its own
	// server passes its address as the gateway sees it.
	RobotelosURL       string `json:"robotelos_url,omitempty"`
	RobotelosTransport string `json:"robotelos_transport,omitempty"`
	UserIdentity       string `json:"user_identity,omitempty"`
	UserName           string `json:"user_name,omitempty"`
	// AccountID, MemberID and AgentID say whose call this is, for the usage of voice minutes. Only a caller that holds the API token can
	// say it, so it is as trusted as the caller. Without an account the call is not recorded.
	AccountID string `json:"account_id,omitempty"`
	MemberID  string `json:"member_id,omitempty"`
	AgentID   string `json:"agent_id,omitempty"`
}

// FinishedCall is a segment of a call, the last one when the call ended, as the usage of voice minutes needs it.
type FinishedCall struct {
	// SourceKey identifies the call: the same call recorded twice is one row.
	SourceKey                    string
	AccountID, MemberID, AgentID string
	Environment                  string
	OccurredAt                   time.Time
	// OccurredAt is when the segment was recorded: the period it counts in.
	// Seconds is the time a person was in the call since the previous segment of it, whole seconds; never zero. The cut is made on the
	// total of the call rounded up once, so the segments add up to the call's seconds and no segment rounds up on its own.
	Seconds int64
}

// CallRecorder records a finished call. A failure is logged by the gateway and does not change the call.
type CallRecorder interface {
	RecordCall(ctx context.Context, c FinishedCall) error
}

// StartResponse is what the person needs to join.
type StartResponse struct {
	ID         string `json:"id"`
	Room       string `json:"room"`
	LiveKitURL string `json:"livekit_url"`
	UserToken  string `json:"user_token"`
}

// ErrForbiddenURL is returned for a robotelos_url the gateway was not configured to accept.
var ErrForbiddenURL = errors.New("gateway: this robotelos_url is not allowed")

// newUsageKey is the identity of a call in the usage outbox, platform wide and for ever: 128 random bits, never the short session id.
func newUsageKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "voice/" + hex.EncodeToString(b[:])
}

// ErrStopping is returned for a session asked for after Close began: a stopping gateway starts no session.
var ErrStopping = errors.New("gateway: the gateway is stopping")

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Start begins a session. The session lives until Stop, until the call ends or until the
// context given to the gateway's Close ends.
func (g *Gateway) Start(ctx context.Context, req StartRequest) (StartResponse, error) {
	if req.ConversationID == "" || req.RobotelosToken == "" {
		return StartResponse{}, errors.New("gateway: conversation_id and robotelos_token are required")
	}
	if req.RobotelosURL != "" && (g.cfg.AllowRobotelosURL == nil || !g.cfg.AllowRobotelosURL(req.RobotelosURL)) {
		return StartResponse{}, ErrForbiddenURL
	}
	if g.Stopping() { // cheap early refusal; startSession checks again together with the insert
		return StartResponse{}, ErrStopping
	}
	id := newID()
	usageKey := newUsageKey()
	room := "robotelos-" + id
	identity := req.UserIdentity
	if identity == "" {
		identity = "user-" + id
	}
	// The conversation is opened for the request, but the session must outlive it.
	conv, closer, err := g.cfg.OpenConversation(ctx, req)
	if err != nil {
		return StartResponse{}, fmt.Errorf("gateway: open the conversation: %w", err)
	}
	token, err := userToken(g.cfg, room, identity, req.UserName)
	if err != nil {
		_ = closer.Close()
		return StartResponse{}, err
	}
	tr := g.cfg.NewTransport(room)
	sctx, err := g.startSession(context.Background(), id, room, false, PreparedSession{
		Conversation: conv, Closer: closer, Transport: tr, Language: req.Language,
	}, &segments{g: g, key: usageKey, req: req})
	if err != nil {
		// Close began while the conversation was opened: nothing runs, so what this start opened is released here.
		_ = tr.Close()
		_ = closer.Close()
		return StartResponse{}, err
	}
	if lp, ok := tr.(voice.LaneProvider); ok && g.cfg.DialUpstream != nil {
		// Only the identity minted for this person has a room data lane.
		go g.serveLane(sctx, lp, identity, req, g.cfg.Log.With("session", id))
	}
	return StartResponse{ID: id, Room: room, LiveKitURL: g.cfg.PublicLiveKitURL, UserToken: token}, nil
}

// PreparedSession holds the resources for a voice session. For a native call,
// the controller admits participation and supplies a conversation whose input
// authority and output audience match the call.
type PreparedSession struct {
	Conversation voice.Conversation
	Closer       io.Closer // releases the conversation connection
	Transport    voice.Transport
	Language     string
}

// StartNative starts a prepared audio session without room provisioning or a
// room data lane. The context owns the participation, so callers must pass its
// lifetime context. On success the gateway owns the transport and closer.
// The returned ID can be passed to Stop and Timings.
func (g *Gateway) StartNative(ctx context.Context, session PreparedSession) (string, error) {
	if session.Conversation == nil || session.Closer == nil || session.Transport == nil {
		return "", errors.New("gateway: native session requires a conversation, closer and transport")
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("gateway: start native session: %w", err)
	}
	if g.Stopping() {
		return "", ErrStopping
	}
	id := newID()
	if _, err := g.startSession(ctx, id, "", true, session, nil); err != nil {
		return "", err // the caller still owns the transport and the closer
	}
	return id, nil
}

// startSession runs a session. A native session keeps recognized words out of
// the log, because its audience is a shared call and not a single customer.
// usage records the voice minutes of the call as it runs; nil records nothing
// (a native session names no account).
// A stopping gateway refuses it with ErrStopping and runs nothing; the caller
// keeps the transport and the closer then.
func (g *Gateway) startSession(ctx context.Context, id, room string, native bool, session PreparedSession, usage *segments) (context.Context, error) {
	sctx, cancel := context.WithCancel(ctx)
	timeline := voice.NewTimeline(time.Now)
	r := &running{room: room, cancel: cancel, done: make(chan struct{}), timeline: timeline}
	if usage != nil {
		r.usageKey = usage.key
	}
	stt := g.cfg.STTOptions
	tts := g.cfg.TTSOptions
	if session.Language != "" {
		stt.Language = session.Language
		tts.Language = session.Language
	}
	sess := &voice.Session{
		Conversation: session.Conversation, STT: g.cfg.STT, TTS: g.cfg.TTS, Transport: session.Transport,
		STTOptions: stt, TTSOptions: tts, Quiet: g.cfg.Quiet, Grace: g.cfg.Grace, JoinTimeout: g.cfg.JoinTimeout, Log: g.cfg.Log.With("session", id), Timeline: timeline,
		BargeIn: g.cfg.BargeIn, SuppressTranscriptLogs: native,
	}
	// The check and the insert are one step, so that no session starts after Close took its list.
	g.mu.Lock()
	if g.stopping {
		g.mu.Unlock()
		cancel()
		return nil, ErrStopping
	}
	g.sessions[id] = r
	g.mu.Unlock()
	go func() {
		defer close(r.done)
		stopTicks := make(chan struct{})
		ticked := make(chan struct{})
		go func() {
			defer close(ticked)
			if usage != nil {
				usage.tick(sess, stopTicks)
			}
		}()
		r.err = sess.Run(sctx)
		close(stopTicks)
		<-ticked
		cancel()
		_ = session.Closer.Close()
		if r.err != nil {
			g.cfg.Log.Warn("voice session ended with an error", "session", id, "error", r.err)
		}
		if usage != nil {
			usage.flush(sess.Length())
		}
		g.mu.Lock()
		delete(g.sessions, id)
		g.mu.Unlock()
	}()
	return sctx, nil
}

// serveLane bridges the customer's lane to the server for as long as the session lives. A customer
// that leaves the room and comes back gets a new lane and a new connection to the server; a customer
// that never speaks costs none.
func (g *Gateway) serveLane(ctx context.Context, lp voice.LaneProvider, identity string, req StartRequest, log *slog.Logger) {
	for ctx.Err() == nil {
		started := time.Now()
		c := lane.New(lp.Lane(identity), lane.Options{KeepAlive: laneKeepAlive, IdleTimeout: laneIdleTimeout})
		err := bridge.RunLazy(ctx, c, func(ctx context.Context) (transport.Conn, error) { return g.cfg.DialUpstream(ctx, req) })
		if err != nil && ctx.Err() == nil {
			log.Warn("voice: the customer's lane ended with an error", "error", err)
		}
		if time.Since(started) < laneRetryAfter { // a lane that fails at once must not be retried in a spin
			select {
			case <-ctx.Done():
			case <-time.After(laneRetryAfter):
			}
		}
	}
}

// Timings of the customer's lane: a customer that sent nothing for the idle timeout is gone (a crashed
// browser says nothing), and the keepalive keeps a healthy idle lane well within it.
const (
	laneKeepAlive   = 5 * time.Second
	laneIdleTimeout = 30 * time.Second
	laneRetryAfter  = 500 * time.Millisecond
)

// DefaultStopTimeout is how long Stop waits for a session to end.
const DefaultStopTimeout = 10 * time.Second

// Stop ends a session and waits for it, up to the stop timeout. Stopping an unknown session is not an error.
func (g *Gateway) Stop(id string) {
	g.mu.Lock()
	r := g.sessions[id]
	g.mu.Unlock()
	if r == nil {
		return
	}
	r.cancel()
	timeout := g.stopTimeout()
	g.awaitEnd(r, time.Now().Add(timeout), timeout)
}

func (g *Gateway) stopTimeout() time.Duration {
	if g.cfg.StopTimeout > 0 {
		return g.cfg.StopTimeout
	}
	return DefaultStopTimeout
}

// awaitEnd waits for a session that was told to end, until the deadline.
func (g *Gateway) awaitEnd(r *running, deadline time.Time, timeout time.Duration) {
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-r.done:
	case <-timer.C:
		// The key names the call in the usage outbox, so that the seconds of a session that ends after the shutdown can be found.
		g.cfg.Log.Warn("voice session did not end in time; it is left to wind down", "room", r.room, "source_key", r.usageKey, "timeout", timeout.String())
	}
}

// usageMargin is the time Close keeps between the cut of the usage writes and its own deadline: the session still closes its done channel
// after its last write, and the caller closes the usage pool after Close.
func usageMargin(timeout time.Duration) time.Duration { return timeout / 10 }

// Timings are the stages of the turns of a running session (see voice.Timeline); ok is false for a session that does not run.
func (g *Gateway) Timings(id string) ([]voice.Stages, bool) {
	g.mu.Lock()
	r := g.sessions[id]
	g.mu.Unlock()
	if r == nil {
		return nil, false
	}
	stages := r.timeline.Stages()
	if stages == nil {
		stages = []voice.Stages{}
	}
	return stages, true
}

// Stopping reports whether Close began; a stopping gateway starts no session and is not ready.
func (g *Gateway) Stopping() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stopping
}

// Active is how many sessions run.
func (g *Gateway) Active() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.sessions)
}

// Close stops every session: it tells all of them to end at once and waits for them within one stop timeout in all. A session that is
// ending sends the heard markers of the messages it cut, within 2 s (voice.Session.Run), so the waits must not add up. From the start of
// Close the gateway refuses new sessions with ErrStopping and is not ready; a closed gateway is not started again.
func (g *Gateway) Close() {
	g.mu.Lock()
	g.stopping = true
	all := make([]*running, 0, len(g.sessions))
	for _, r := range g.sessions {
		all = append(all, r)
	}
	g.mu.Unlock()
	for _, r := range all {
		r.cancel()
	}
	timeout := g.stopTimeout()
	deadline := time.Now().Add(timeout)
	// Every usage write, also one the ticker began before Close, ends before the deadline, so none runs on the pool closed after Close.
	cut := time.AfterFunc(timeout-usageMargin(timeout), func() { g.stopUsage(ErrUsageBound) })
	defer func() {
		cut.Stop()
		g.stopUsage(ErrUsageBound) // a session that ends later writes nothing: it logs what it could not record
	}()
	for _, r := range all {
		g.awaitEnd(r, deadline, timeout)
	}
}

func userToken(cfg Config, room, identity, name string) (string, error) {
	at := auth.NewAccessToken(cfg.APIKey, cfg.APISecret)
	yes := true
	at.SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: room, CanPublish: &yes, CanSubscribe: &yes, CanPublishData: &yes}).
		SetIdentity(identity).SetName(name).SetValidFor(2 * time.Hour)
	tok, err := at.ToJWT()
	if err != nil {
		return "", fmt.Errorf("gateway: user token: %w", err)
	}
	return tok, nil
}

// Handler is the HTTP API: POST /v1/sessions, DELETE /v1/sessions/{id}, GET /v1/sessions/{id}/timings, GET /healthz, GET /readyz.
// /readyz answers 503 once the gateway is stopping; /healthz stays 200 while the process lives.
func (g *Gateway) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "sessions": g.Active()})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if g.Stopping() {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "stopping"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req StartRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request: " + err.Error()})
			return
		}
		res, err := g.Start(r.Context(), req)
		if err != nil {
			status := http.StatusBadGateway
			switch {
			case errors.Is(err, ErrForbiddenURL):
				status = http.StatusForbidden
			case errors.Is(err, ErrStopping):
				status = http.StatusServiceUnavailable
			case strings.Contains(err.Error(), "required"):
				status = http.StatusBadRequest
			}
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, res)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/timings", func(w http.ResponseWriter, r *http.Request) {
		stages, ok := g.Timings(r.PathValue("id"))
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such session"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"stages": stages})
	})
	mux.HandleFunc("DELETE /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		g.Stop(r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	return g.authorized(mux)
}

// authorized requires the bearer token on every route except the health and readiness checks.
func (g *Gateway) authorized(next http.Handler) http.Handler {
	if g.cfg.APIToken == "" {
		return next
	}
	want := []byte("Bearer " + g.cfg.APIToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && r.URL.Path != "/readyz" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// UpstreamTransport is the transport for the raw connection that serves a customer's lane. Unlike a
// client that discovers the server's transports, the bridge needs one: the one that is named, or
// WebSocket for a ws:// or wss:// address.
func UpstreamTransport(url, named string) (string, error) {
	if named != "" {
		return named, nil
	}
	if strings.HasPrefix(url, "ws://") || strings.HasPrefix(url, "wss://") {
		return "ws", nil
	}
	return "", fmt.Errorf("gateway: name the transport (ws, grpc or sse) of %q: the customer's lane cannot discover one", url)
}

// segments records a call as it runs. Segment n is the seconds from the end of segment n-1 to the call's length so far rounded up.
// A segment that could not be written stays pending exactly as it was, key, seconds and time: the retry sends the same row, so a write
// that landed but was reported as failed is stored once and nothing is lost or counted twice. The next segment is cut after it.
type segments struct {
	g        *Gateway
	key      string
	req      StartRequest
	n        int
	recorded int64
	pending  *FinishedCall
}

func (s *segments) tick(sess *voice.Session, stop <-chan struct{}) {
	if s.g.cfg.CallRecorder == nil || s.req.AccountID == "" {
		return
	}
	every := s.g.cfg.SegmentEvery
	if every <= 0 {
		every = time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			s.flush(sess.Length())
		}
	}
}

// flush records the seconds of the call that are not recorded yet. A call nobody joined, a request without an account and a gateway
// without a recorder record nothing. The write must outlive the session's context, so it derives from the gateway's usage context, which
// only Close cuts.
func (s *segments) flush(length time.Duration) {
	g := s.g
	if g.cfg.CallRecorder == nil || s.req.AccountID == "" {
		return
	}
	var total int64
	if length > 0 {
		total = int64((length + time.Second - 1) / time.Second)
	}
	// unrecorded is every second of the call that no stored row holds: the pending segment and what was cut after it.
	unrecorded := total - s.recorded
	if s.pending != nil {
		unrecorded = max(unrecorded, s.pending.Seconds)
		if !s.write(*s.pending, unrecorded) {
			return
		}
		unrecorded = total - s.recorded
	}
	if unrecorded <= 0 {
		return
	}
	c := FinishedCall{
		SourceKey: fmt.Sprintf("%s/%d", s.key, s.n), AccountID: s.req.AccountID, MemberID: s.req.MemberID, AgentID: s.req.AgentID,
		Environment: g.cfg.Environment, OccurredAt: time.Now().UTC(), Seconds: unrecorded,
	}
	s.pending = &c
	s.write(c, unrecorded)
}

// write sends one segment and, when it is stored, moves on to the next. A failure logs all the seconds of the call that are not recorded,
// so that a call whose last write fails can be booked by hand. A write that was cut, by its own timeout or by the shutdown, may have
// landed: its outcome is unknown, and a retry with the same key would store it once.
func (s *segments) write(c FinishedCall, unrecorded int64) bool {
	ctx, cancel := context.WithTimeout(s.g.usage, 10*time.Second)
	defer cancel()
	if err := s.g.cfg.CallRecorder.RecordCall(ctx, c); err != nil {
		outcome := "failed"
		if ctx.Err() != nil {
			outcome = "unknown"
		}
		s.g.cfg.Log.Error("usage of a voice call was not recorded", "account", c.AccountID, "source_key", c.SourceKey, "seconds", c.Seconds,
			"unrecorded_seconds", unrecorded, "outcome", outcome, "error", err)
		return false
	}
	s.recorded += c.Seconds
	s.n++
	s.pending = nil
	return true
}
