// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"

	"github.com/livekit/protocol/auth"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

type call struct {
	mu      sync.Mutex
	handler func([]int16)
	played  int
	done    chan struct{}
	once    sync.Once
}

func (c *call) Join(context.Context) error { return nil }
func (c *call) SetAudioHandler(h func([]int16)) {
	c.mu.Lock()
	c.handler = h
	c.mu.Unlock()
}

func (c *call) Play(p []int16) error            { c.mu.Lock(); c.played += len(p); c.mu.Unlock(); return nil }
func (c *call) Interrupt()                      {}
func (c *call) SendCaption(voice.Caption) error { return nil }
func (c *call) Done() <-chan struct{}           { return c.done }
func (c *call) Close() error                    { c.once.Do(func() { close(c.done) }); return nil }

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func TestStartingASessionJoinsTheCallAndCarriesTheConversation(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret", "hello gateway")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}

	var rooms []string
	theCall := &call{done: make(chan struct{})}
	var tokenSeen string
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", PublicLiveKitURL: "ws://localhost:7880", APIKey: "devkey", APISecret: "secret",
		STT: inf, TTS: inf, Quiet: 250 * time.Millisecond,
		NewTransport: func(room string) voice.Transport { rooms = append(rooms, room); return theCall },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			tokenSeen = r.RobotelosToken
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	t.Cleanup(g.Close)
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)

	body, _ := json.Marshal(gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok-alice", Language: "en", UserName: "Alice"})
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v1/sessions", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var started gateway.StartResponse
	_ = json.NewDecoder(resp.Body).Decode(&started)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || started.ID == "" || started.Room != "robotelos-"+started.ID || started.LiveKitURL != "ws://localhost:7880" {
		t.Fatalf("%d %+v", resp.StatusCode, started)
	}
	if tokenSeen != "tok-alice" || len(rooms) != 1 || rooms[0] != started.Room {
		t.Errorf("token %q rooms %v", tokenSeen, rooms)
	}

	// The token the person gets lets them into exactly this room and nothing else, and is
	// signed with the project's secret, which the client never sees.
	v, err := auth.ParseAPIToken(started.UserToken)
	if err != nil {
		t.Fatal(err)
	}
	_, grants, err := v.Verify("secret")
	if err != nil || grants.Video == nil || grants.Video.Room != started.Room || !grants.Video.RoomJoin {
		t.Fatalf("grants %+v, %v", grants, err)
	}
	if strings.Contains(started.UserToken, "secret") {
		t.Error("the token carries the secret")
	}

	// Speech in the call reaches the conversation; the answer is spoken back.
	for i := 0; i < 500 && func() bool { theCall.mu.Lock(); defer theCall.mu.Unlock(); return theCall.handler == nil }(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	theCall.mu.Lock()
	h := theCall.handler
	theCall.mu.Unlock()
	for _, p := range [][]int16{inferencetest.Tone(700), inferencetest.Silence(1200)} {
		for off := 0; off < len(p); off += 320 {
			h(p[off:min(off+320, len(p))])
			time.Sleep(2 * time.Millisecond)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && len(fake.Spoken()) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if got := fake.Spoken(); len(got) != 1 || got[0] != "You said: hello gateway" {
		t.Fatalf("spoken %q", got)
	}

	// Stopping ends the session and the call.
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, srv.URL+"/v1/sessions/"+started.ID, http.NoBody)
	del, err := http.DefaultClient.Do(req)
	if err != nil || del.StatusCode != http.StatusNoContent {
		t.Fatalf("%v %v", del, err)
	}
	if g.Active() != 0 {
		t.Errorf("%d sessions still run", g.Active())
	}
	select {
	case <-theCall.done:
	default:
		t.Error("the call was not closed")
	}
}

func TestBadRequestsAreRefusedAndHealthIsReported(t *testing.T) {
	g := gateway.New(gateway.Config{APIKey: "k", APISecret: "s"})
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	for name, body := range map[string]string{
		"no token":      `{"conversation_id":"c"}`,
		"unknown field": `{"conversation_id":"c","robotelos_token":"t","extra":1}`,
		"not json":      `hello`,
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v1/sessions", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, resp.StatusCode)
		}
	}
	health, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/healthz", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(health)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%v %v", resp, err)
	}
	_ = resp.Body.Close()
	g.Stop("never-started") // harmless
}

func TestTheControlAPIRequiresTheTokenAndRefusesUnapprovedRobotelosAddresses(t *testing.T) {
	opened := 0
	g := gateway.New(gateway.Config{
		APIKey: "k", APISecret: "s", LiveKitURL: "wss://lk.example", APIToken: "s3cret",
		AllowRobotelosURL: func(u string) bool { return u == "http://approved:8787" },
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			opened++
			return nil, nil, errors.New("not needed here")
		},
	})
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	post := func(auth, body string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v1/sessions", strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	ok := `{"conversation_id":"c","robotelos_token":"t"}`
	if s := post("", ok); s != http.StatusUnauthorized {
		t.Errorf("no token: %d", s)
	}
	if s := post("Bearer wrong", ok); s != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", s)
	}
	if s := post("Bearer s3cret", `{"conversation_id":"c","robotelos_token":"t","robotelos_url":"http://169.254.169.254"}`); s != http.StatusForbidden {
		t.Errorf("unapproved address: %d", s)
	}
	if opened != 0 {
		t.Errorf("the gateway connected to %d servers it was not allowed to", opened)
	}
	// An approved address, or none, is let through to opening the conversation.
	if s := post("Bearer s3cret", `{"conversation_id":"c","robotelos_token":"t","robotelos_url":"http://approved:8787"}`); s != http.StatusBadGateway || opened != 1 {
		t.Errorf("approved address: %d, opened %d", s, opened)
	}
	// The health check needs no token.
	health, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/healthz", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(health)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%v %v", resp, err)
	}
	_ = resp.Body.Close()
}

type peopleCall struct {
	*call
	people chan int
}

func (c *peopleCall) People() <-chan int { return c.people }

// A session of a call that reports its people ends, and leaves the gateway's list, when the
// person has left; the conversation (the work of the agent) is not touched by that.
func TestASessionEndsWhenThePersonLeavesTheCall(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	theCall := &peopleCall{call: &call{done: make(chan struct{})}, people: make(chan int, 4)}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: inf, TTS: inf,
		Grace: 200 * time.Millisecond, JoinTimeout: time.Minute,
		NewTransport: func(string) voice.Transport { return theCall },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	t.Cleanup(g.Close)
	if _, err := g.Start(env.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok"}); err != nil {
		t.Fatal(err)
	}
	theCall.people <- 1
	theCall.people <- 0
	deadline := time.Now().Add(5 * time.Second)
	for g.Active() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the session stayed after the person left")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The conversation is still there for the person: a text client can still use it.
	again, err := env.Connect(person).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatalf("the conversation is gone: %v", err)
	}
	if err := again.Send(env.Context(), "still here"); err != nil {
		t.Fatalf("the conversation does not accept messages any more: %v", err)
	}
}

// The gateway speaks and listens and draws nothing: as a client of the server it says so, and is
// sent the text of a choice instead of its widget.
func TestTheGatewayReportsThatItIsAVoiceClientThatCannotRenderWidgets(t *testing.T) {
	caps := gateway.ClientCapabilities()
	if caps.UI == nil || len(caps.UI.Surfaces) != 0 {
		t.Fatalf("capabilities = %+v, want an empty list of surfaces (cannot render)", caps)
	}
	if declared, renders := protocol.SurfaceSupport(caps.Raw()); !declared || renders {
		t.Errorf("as the server reads it: declared %v, renders %v", declared, renders)
	}
	if gateway.ClientKind != "voice" {
		t.Errorf("kind = %q", gateway.ClientKind)
	}
}

// The stages of the turns of a session are served at GET /v1/sessions/{id}/timings, behind the same token as the rest of the API. A session
// that does not exist has none.
func TestTheStagesOfASessionsTurnsAreServed(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret", "hello gateway")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	theCall := &call{done: make(chan struct{})}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: inf, TTS: inf, Quiet: 250 * time.Millisecond, APIToken: "api-token",
		NewTransport: func(string) voice.Transport { return theCall },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	t.Cleanup(g.Close)
	srv := httptest.NewServer(g.Handler())
	t.Cleanup(srv.Close)
	do := func(method, path string, body []byte, token string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), method, srv.URL+path, bytes.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	body, _ := json.Marshal(gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok-alice", Language: "en"})
	resp, raw := do(http.MethodPost, "/v1/sessions", body, "api-token")
	var started gateway.StartResponse
	_ = json.Unmarshal(raw, &started)
	if resp.StatusCode != http.StatusCreated || started.ID == "" {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}

	for i := 0; i < 500 && func() bool { theCall.mu.Lock(); defer theCall.mu.Unlock(); return theCall.handler == nil }(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	theCall.mu.Lock()
	h := theCall.handler
	theCall.mu.Unlock()
	for _, p := range [][]int16{inferencetest.Tone(700), inferencetest.Silence(1200)} {
		for off := 0; off < len(p); off += 320 {
			h(p[off:min(off+320, len(p))])
			time.Sleep(2 * time.Millisecond)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && len(fake.Spoken()) == 0 {
		time.Sleep(20 * time.Millisecond)
	}

	if resp, _ := do(http.MethodGet, "/v1/sessions/"+started.ID+"/timings", nil, ""); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the token: %d, want 401", resp.StatusCode)
	}
	if resp, _ := do(http.MethodGet, "/v1/sessions/nope/timings", nil, "api-token"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown session: %d, want 404", resp.StatusCode)
	}
	resp, raw = do(http.MethodGet, "/v1/sessions/"+started.ID+"/timings", nil, "api-token")
	var got struct {
		Stages []voice.Stages `json:"stages"`
	}
	if err := json.Unmarshal(raw, &got); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s: %v", resp.StatusCode, raw, err)
	}
	if len(got.Stages) != 1 || got.Stages[0].Turn != 1 || got.Stages[0].TurnWaitMS < 200 {
		t.Errorf("stages %+v, want one turn that waited about 250 ms for the quiet", got.Stages)
	}
}

// stuckSTT is a recognizer that never ends: its transcripts stay open whatever happens to the call.
type stuckSTT struct{}

func (stuckSTT) Open(context.Context, voice.STTOptions) (voice.STTStream, error) {
	return &stuckStream{ch: make(chan voice.Transcript)}, nil
}

type stuckStream struct{ ch chan voice.Transcript }

func (*stuckStream) Write([]int16) error                    { return nil }
func (s *stuckStream) Transcripts() <-chan voice.Transcript { return s.ch }
func (*stuckStream) Close() error                           { return nil }

// A hang-up must not wait for ever for a session that does not end (found with a real call: the request timed out). Stopping returns after
// the time the gateway is given, and the session is told to end in any case.
func TestStoppingASessionThatDoesNotEndReturnsAfterTheStopTimeout(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	theCall := &call{done: make(chan struct{})}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: stuckSTT{}, TTS: inf, StopTimeout: 300 * time.Millisecond,
		NewTransport: func(string) voice.Transport { return theCall },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	started, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the session is running
	began := time.Now()
	g.Stop(started.ID)
	if took := time.Since(began); took < 250*time.Millisecond || took > 3*time.Second {
		t.Errorf("Stop took %v, want about the stop timeout of 300 ms", took)
	}
}

type callRecord struct {
	mu    sync.Mutex
	calls []gateway.FinishedCall
	fail  bool
	// failFirst refuses this many first writes and takes the later ones.
	failFirst, attempts int
}

func (r *callRecord) RecordCall(_ context.Context, c gateway.FinishedCall) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts++
	if r.fail || (r.failFirst > 0 && r.attempts <= r.failFirst) {
		return errors.New("the database is down")
	}
	r.calls = append(r.calls, c)
	return nil
}

func (r *callRecord) got() []gateway.FinishedCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]gateway.FinishedCall(nil), r.calls...)
}

func startRecordedCall(t *testing.T, rec gateway.CallRecorder, req gateway.StartRequest, stay time.Duration) {
	t.Helper()
	startRecordedCallEvery(t, rec, req, stay, 0)
}

func startRecordedCallEvery(t *testing.T, rec gateway.CallRecorder, req gateway.StartRequest, stay, every time.Duration) {
	t.Helper()
	startRecordedCallLogged(t, rec, req, stay, every, nil)
}

func startRecordedCallLogged(t *testing.T, rec gateway.CallRecorder, req gateway.StartRequest, stay, every time.Duration, log *slog.Logger) {
	t.Helper()
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	theCall := &peopleCall{call: &call{done: make(chan struct{})}, people: make(chan int, 4)}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: inf, TTS: inf,
		Grace: 100 * time.Millisecond, JoinTimeout: 300 * time.Millisecond, CallRecorder: rec, Environment: "prod", SegmentEvery: every, Log: log,
		NewTransport: func(string) voice.Transport { return theCall },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	t.Cleanup(g.Close)
	req.ConversationID, req.RobotelosToken = conv.ID(), "tok"
	if _, err := g.Start(env.Context(), req); err != nil {
		t.Fatal(err)
	}
	if stay > 0 {
		theCall.people <- 1
		time.Sleep(stay)
		theCall.people <- 0
	}
	deadline := time.Now().Add(5 * time.Second)
	for g.Active() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the session did not end")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A finished call of an account is recorded once, with its whole seconds rounded up, the account, the agent and the environment of the
// process; the source key is the session, so a retry of the write is the same row.
func TestAFinishedCallIsRecordedWithItsSecondsAndItsAccount(t *testing.T) {
	rec := &callRecord{}
	startRecordedCall(t, rec, gateway.StartRequest{AccountID: "acct-1", MemberID: "u1", AgentID: "agent-1"}, 1100*time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for len(rec.got()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := rec.got()
	if len(got) != 1 {
		t.Fatalf("%d calls recorded, want 1", len(got))
	}
	c := got[0]
	if c.AccountID != "acct-1" || c.MemberID != "u1" || c.AgentID != "agent-1" || c.Environment != "prod" || c.SourceKey == "" || c.OccurredAt.IsZero() {
		t.Fatalf("call %+v", c)
	}
	if c.Seconds != 2 {
		t.Fatalf("seconds %d, want 1.1 s rounded up to 2", c.Seconds)
	}
	if len(c.SourceKey) != len("voice/")+32+len("/0") || !strings.HasPrefix(c.SourceKey, "voice/") || !strings.HasSuffix(c.SourceKey, "/0") {
		t.Fatalf("source key %q, want voice/, 128 random bits and the number of the segment", c.SourceKey)
	}
}

// Nothing is recorded for a call nobody joined, for a request without an account, or without a recorder; a recorder that fails does
// not hurt the call.
func TestACallThatCostsNothingOrHasNoAccountIsNotRecorded(t *testing.T) {
	rec := &callRecord{}
	startRecordedCall(t, rec, gateway.StartRequest{AccountID: "acct-1"}, 0) // nobody joins; the join timeout ends it
	startRecordedCall(t, rec, gateway.StartRequest{}, 300*time.Millisecond) // no account
	time.Sleep(200 * time.Millisecond)
	if got := rec.got(); len(got) != 0 {
		t.Fatalf("recorded %+v, want nothing", got)
	}
	startRecordedCall(t, nil, gateway.StartRequest{AccountID: "acct-1"}, 200*time.Millisecond) // no recorder: must not panic
	failing := &callRecord{fail: true}
	startRecordedCall(t, failing, gateway.StartRequest{AccountID: "acct-1"}, 200*time.Millisecond)
}

// A running call is recorded in segments, so that a gateway that dies loses at most the last one. The segments add up to the whole
// seconds of the call rounded up once, and each has a key of its own that a retry repeats.
func TestARunningCallIsRecordedInSegmentsThatAddUpToItsLength(t *testing.T) {
	rec := &callRecord{}
	startRecordedCallEvery(t, rec, gateway.StartRequest{AccountID: "acct-1"}, 2500*time.Millisecond, 400*time.Millisecond)
	got := rec.got()
	if len(got) < 3 {
		t.Fatalf("%d rows for a call of 2.5 s cut every 0.4 s, want several: %+v", len(got), got)
	}
	var sum int64
	keys := map[string]bool{}
	var prefix string
	for i, c := range got {
		sum += c.Seconds
		if c.Seconds < 1 {
			t.Errorf("segment %d has %d seconds, a row has at least one", i, c.Seconds)
		}
		if keys[c.SourceKey] {
			t.Errorf("segment key %q repeated", c.SourceKey)
		}
		keys[c.SourceKey] = true
		base, _, _ := strings.Cut(strings.TrimPrefix(c.SourceKey, "voice/"), "/")
		if prefix != "" && base != prefix {
			t.Errorf("segments of one call have different calls in their keys: %q and %q", prefix, base)
		}
		prefix = base
	}
	if sum != 3 {
		t.Fatalf("segments add up to %d seconds, want 2.5 s rounded up once to 3", sum)
	}
}

// A write that fails is not lost: the next one carries what it missed, under the key of the segment that failed.
func TestASegmentThatFailedIsCarriedByTheNext(t *testing.T) {
	rec := &callRecord{failFirst: 1}
	startRecordedCallEvery(t, rec, gateway.StartRequest{AccountID: "acct-1"}, 2200*time.Millisecond, 700*time.Millisecond)
	got := rec.got()
	var sum int64
	for _, c := range got {
		sum += c.Seconds
	}
	if sum != 3 {
		t.Fatalf("recorded %d seconds after one failed write, want all 3 of a 2.2 s call: %+v", sum, got)
	}
	if len(got) == 0 || !strings.HasSuffix(got[0].SourceKey, "/0") {
		t.Fatalf("the first row that got through is %+v, want the key of segment 0, repeated", got)
	}
	// The retry is the row that failed, not a bigger one: a write that landed and was reported as failed must not lose seconds.
	if got[0].Seconds != 1 {
		t.Fatalf("the retried segment has %d seconds, want the 1 it had when it failed", got[0].Seconds)
	}
}

// A session that does not end after it was told to must not keep a call running on the account's bill: the call is over when the
// session decided to end, not when its last goroutine returns.
func TestASessionThatDoesNotEndStopsCountingWhenItWasToldToEnd(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	rec := &callRecord{}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: stuckSTT{}, TTS: inf, StopTimeout: 100 * time.Millisecond,
		CallRecorder: rec, SegmentEvery: 200 * time.Millisecond,
		NewTransport: func(string) voice.Transport { return &call{done: make(chan struct{})} },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	started, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok", AccountID: "acct-1"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	g.Stop(started.ID)
	time.Sleep(200 * time.Millisecond)
	before := sum(rec.got())
	time.Sleep(2500 * time.Millisecond)
	if after := sum(rec.got()); after != before {
		t.Fatalf("the seconds grew from %d to %d after the session was told to end", before, after)
	}
	if before > 2 {
		t.Fatalf("%d seconds for a call that lasted about half a second", before)
	}
}

func sum(calls []gateway.FinishedCall) (n int64) {
	for _, c := range calls {
		n += c.Seconds
	}
	return n
}

// Close stops every session at once and waits for all of them within one stop timeout, not one after another: a session that ends a call
// still sends the heard markers of what it cut (issue #381), and a shutdown must not add up those waits.
func TestClosingTheGatewayWaitsOneStopTimeoutForAllSessions(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: stuckSTT{}, TTS: inf, StopTimeout: 300 * time.Millisecond,
		NewTransport: func(string) voice.Transport { return &call{done: make(chan struct{})} },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	for range 3 {
		conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok"}); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(200 * time.Millisecond) // the sessions are running
	began := time.Now()
	g.Close()
	if took := time.Since(began); took < 250*time.Millisecond || took > 600*time.Millisecond {
		t.Errorf("Close took %v, want about one stop timeout of 300 ms for the three sessions", took)
	}
}
