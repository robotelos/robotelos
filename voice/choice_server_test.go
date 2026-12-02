// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Barge-in against the real in-process protocol server: typed text, stale replies and choices as the gateway's client sees them.

const question = "Which one do you want?"

var aliceCall, bobCall = protocoltest.NewPrincipal("par_alice", "acct_1"), protocoltest.NewPrincipal("par_bob", "acct_1")

// heldAgent is the mock, except that its reply to a message in hold waits for release.
type heldAgent struct {
	mockagent.Agent
	hold    string
	release chan struct{}
}

func (a heldAgent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	var mc protocol.MessageContent
	if len(history) > 0 && json.Unmarshal(history[len(history)-1].Content, &mc) == nil &&
		len(mc.Parts) > 0 && mc.Parts[0].Text != nil && *mc.Parts[0].Text == a.hold {
		select {
		case <-a.release:
		case <-ctx.Done():
			return protocol.AgentTurn{}, ctx.Err()
		}
	}
	return a.Agent.Reply(ctx, history)
}

// splitPushes gives every frame a push of its own, some time apart, and says up to date with the last one only: a question and its
// obligation then arrive separately.
type splitPushes struct {
	transport.Conn
	queued [][]byte     // used by the one receiving goroutine
	split  atomic.Int32 // pushes that were split
}

func (s *splitPushes) Recv(ctx context.Context) ([]byte, error) {
	if len(s.queued) > 0 {
		time.Sleep(100 * time.Millisecond)
		raw := s.queued[0]
		s.queued = s.queued[1:]
		return raw, nil
	}
	raw, err := s.Conn.Recv(ctx)
	if err != nil {
		return nil, err
	}
	var env protocol.Envelope
	var fp protocol.FramesPush
	if json.Unmarshal(raw, &env) != nil || env.Push != protocol.PushFrames || json.Unmarshal(env.Body, &fp) != nil || len(fp.Frames) < 2 {
		return raw, nil
	}
	for i := range fp.Frames {
		one := fp
		one.Frames = fp.Frames[i : i+1]
		one.UpToDate = fp.UpToDate && i == len(fp.Frames)-1
		body, err := json.Marshal(one)
		if err != nil {
			return nil, fmt.Errorf("split a push: %w", err)
		}
		out, err := json.Marshal(protocol.Push{Push: protocol.PushFrames, Body: body})
		if err != nil {
			return nil, fmt.Errorf("split a push: %w", err)
		}
		s.queued = append(s.queued, out)
	}
	s.split.Add(1)
	first := s.queued[0]
	s.queued = s.queued[1:]
	return first, nil
}

// dialAs connects as a client of a kind, "voice" being what the gateway is.
func dialAs(t *testing.T, env *protocoltest.Env, p server.Principal, kind string, wrap func(transport.Conn) transport.Conn) *robotelos.Client {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = env.Server().Serve(context.Background(), b, p) }()
	conn := a
	if wrap != nil {
		conn = wrap(a)
	}
	c, err := robotelos.FromConn(env.Context(), conn, "voice-test", robotelos.WithKind(kind))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// serverCall records the captions and the interrupts of a session.
type serverCall struct {
	done chan struct{}

	mu         sync.Mutex
	captions   []Caption
	interrupts int
	spoken     []string
}

func (c *serverCall) Join(context.Context) error    { return nil }
func (c *serverCall) SetAudioHandler(func([]int16)) {}
func (c *serverCall) Play([]int16) error            { return nil }
func (c *serverCall) Done() <-chan struct{}         { return c.done }
func (c *serverCall) Close() error                  { return nil }

func (c *serverCall) Interrupt() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.interrupts++
}

func (c *serverCall) SendCaption(x Caption) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.captions = append(c.captions, x)
	return nil
}

// Synthesize makes ten seconds of audio at once, so that the agent is speaking for the rest of a test.
func (c *serverCall) Synthesize(_ context.Context, text string, _ TTSOptions, emit func([]int16) error) error {
	c.mu.Lock()
	c.spoken = append(c.spoken, text)
	c.mu.Unlock()
	return emit(make([]int16, 10*TTSRate))
}

func (c *serverCall) interrupted() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.interrupts
}

func (c *serverCall) said() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.spoken)
}

func (c *serverCall) captioned(role, text string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Contains(c.captions, Caption{Role: role, Text: text, Final: true})
}

func await(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func startCall(t *testing.T, conv Conversation) (*Session, *serverCall) {
	t.Helper()
	call := &serverCall{done: make(chan struct{})}
	s := &Session{Conversation: conv, STT: silentSTT{}, TTS: call, Transport: call, BargeIn: true, Log: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the session ended with %v", err)
		}
	})
	return s, call
}

// served is one person with a call and a text client in the same conversation.
type served struct {
	t     *testing.T
	env   *protocoltest.Env
	s     *Session
	call  *serverCall
	voice *robotelos.Conversation
	text  *robotelos.Conversation
}

func serve(t *testing.T, wrap func(transport.Conn) transport.Conn, opts ...protocoltest.Option) *served {
	t.Helper()
	env := protocoltest.Start(t, opts...)
	agent := "mock"
	if len(opts) > 0 {
		agent = "held"
	}
	conv, err := dialAs(t, env, aliceCall, protocol.ModalityVoice, wrap).Start(env.Context(), agent, "Call")
	if err != nil {
		t.Fatal(err)
	}
	text, err := env.Connect(aliceCall).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	s, call := startCall(t, conv)
	return &served{t: t, env: env, s: s, call: call, voice: conv, text: text}
}

// typed sends from the text client and waits until the call has the message.
func (v *served) typed(text string) {
	v.t.Helper()
	if err := v.text.Send(v.env.Context(), text); err != nil {
		v.t.Fatal(err)
	}
	await(v.t, "the typed message in the call", func() bool { return v.call.captioned("user", text) })
}

func (v *served) spoke(text string) {
	v.t.Helper()
	await(v.t, text+" to be spoken", func() bool { return slices.Contains(v.call.said(), text) })
}

// Design 6, item 13, and the reply to what was typed.
func TestTypedTextInterruptsAndIsAnsweredAloud(t *testing.T) {
	v := serve(t, nil)
	v.typed("hello")
	v.spoke("You said: hello")
	v.typed("second")
	if n := v.call.interrupted(); n != 1 {
		t.Errorf("Interrupt was called %d times, want once", n)
	}
	v.spoke("You said: second")
}

// Design 6, item 13.
func TestAnOwnVoiceMessageDoesNotInterrupt(t *testing.T) {
	v := serve(t, nil)
	v.typed("hello")
	v.spoke("You said: hello")
	if err := v.voice.Send(v.env.Context(), "spoken words"); err != nil {
		t.Fatal(err)
	}
	v.spoke("You said: spoken words")
	if n := v.call.interrupted(); n != 0 {
		t.Errorf("Interrupt was called %d times", n)
	}
}

// Design 6, item 12.
func TestAnOpenChoiceOfTheServerIsNotInterrupted(t *testing.T) {
	v := serve(t, nil)
	v.typed("pick tea,coffee")
	v.spoke(question)
	v.typed("hmm")
	v.spoke("You said: hmm")
	if n := v.call.interrupted(); n != 0 {
		t.Errorf("Interrupt was called %d times", n)
	}
}

func TestAChoiceAnsweredElsewhereAllowsBargeInAgain(t *testing.T) {
	v := serve(t, nil)
	v.typed("pick tea,coffee")
	v.spoke(question)
	for len(v.text.Choices()) == 0 { // the text client reads only when it is asked to
		if _, err := v.text.Subscription().Next(v.env.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.text.Choose(v.env.Context(), v.text.Choices()[0].ID, "tea"); err != nil {
		t.Fatal(err)
	}
	v.typed("next")
	v.typed("and again") // the answer can be on its way at "next"
	v.spoke("You said: and again")
	if v.call.interrupted() == 0 {
		t.Error("typed text did not interrupt after the choice was answered")
	}
}

func TestAnExpiredChoiceOfTheServerIsInterrupted(t *testing.T) {
	v := serve(t, nil, protocoltest.WithAgent("held", mockagent.Agent{}),
		protocoltest.WithConfig(func(c *server.Config) { c.ObligationTTL = time.Nanosecond }))
	v.typed("pick tea,coffee")
	v.spoke(question)
	v.typed("hmm")
	if n := v.call.interrupted(); n != 1 {
		t.Errorf("Interrupt was called %d times, want once", n)
	}
}

func TestAChoiceForSomebodyElseDoesNotDisableBargeIn(t *testing.T) {
	env := protocoltest.Start(t)
	conv, err := env.Connect(aliceCall).StartGroup(env.Context(), "g", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Invite(env.Context(), bobCall.ID, ""); err != nil {
		t.Fatal(err)
	}
	bob, err := dialAs(t, env, bobCall, protocol.ModalityVoice, nil).Join(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	bobText, err := env.Connect(bobCall).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	var agent string
	for _, p := range conv.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	s, call := startCall(t, bob)
	v := &served{t: t, env: env, s: s, call: call, voice: bob, text: bobText}
	if err := conv.Send(env.Context(), "pick tea,coffee", robotelos.Mention(agent)); err != nil {
		t.Fatal(err)
	}
	v.spoke(question)
	v.typed("hmm")
	if n := call.interrupted(); n != 1 {
		t.Errorf("Interrupt was called %d times, want once", n)
	}
}

// Design 6, items 11, 14 and 15: the reply to a message from before an interrupt.
func TestAfterAnInterruptOnlyAChoiceQuestionForAnEarlierMessageIsSpoken(t *testing.T) {
	var splitter *splitPushes
	split := func(c transport.Conn) transport.Conn {
		splitter = &splitPushes{Conn: c}
		return splitter
	}
	for name, tc := range map[string]struct {
		send, reply string
		wrap        func(transport.Conn) transport.Conn
		spoken      bool
	}{
		"a reply":                               {send: "hello", reply: "You said: hello"},
		"a reply, in separate pushes":           {send: "hello", reply: "You said: hello", wrap: split},
		"a choice question":                     {send: "pick tea,coffee", reply: question, spoken: true},
		"a choice question, in separate pushes": {send: "pick tea,coffee", reply: question, wrap: split, spoken: true},
	} {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			v := serve(t, tc.wrap, protocoltest.WithAgent("held", heldAgent{hold: tc.send, release: release}))
			v.typed(tc.send)
			v.s.interrupt()
			close(release)
			await(t, "the caption of the reply", func() bool { return v.call.captioned("agent", tc.reply) })
			if tc.wrap != nil && tc.spoken && splitter.split.Load() == 0 {
				t.Error("setup: the question and its obligation came in one push")
			}
			if tc.spoken {
				v.spoke(tc.reply)
				return
			}
			v.typed("new")
			v.spoke("You said: new")
			if slices.Contains(v.call.said(), tc.reply) {
				t.Errorf("the stale reply was spoken: %q", v.call.said())
			}
		})
	}
}
