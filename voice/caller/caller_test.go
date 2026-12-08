// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
	"github.com/robotelos/robotelos/voice/gateway"
)

type fakeGateway struct {
	mu      sync.Mutex
	started []gateway.StartRequest
	stopped []string
	failing error
}

func (g *fakeGateway) Start(_ context.Context, r gateway.StartRequest) (gateway.StartResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failing != nil {
		return gateway.StartResponse{}, g.failing
	}
	g.started = append(g.started, r)
	return gateway.StartResponse{ID: "s1", Room: "robotelos-s1", LiveKitURL: "ws://lk:7880", UserToken: "person-token"}, nil
}

func (g *fakeGateway) Stop(_ context.Context, id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stopped = append(g.stopped, id)
	return nil
}

type fakePerson struct {
	mu       sync.Mutex
	joinedTo []string
	spoken   [][]int16
	left     int
	joinErr  error
	speech   *caller.AgentSpeech // what the agent says back, if anything
	order    *[]string
	sink     func(at time.Time, pcm []int16) // set by the caller when it records
	speakErr error
	flush    []int16 // delivered to the sink while leaving
}

// SetAgentAudioSink makes fakePerson a caller.AgentAudioSink.
func (p *fakePerson) SetAgentAudioSink(f func(at time.Time, pcm []int16)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sink = f
}

// hear is the agent's audio arriving in the room.
func (p *fakePerson) hear(at time.Time, pcm []int16) {
	p.mu.Lock()
	f := p.sink
	p.mu.Unlock()
	if f != nil {
		f(at, pcm)
	}
}

func (p *fakePerson) note(s string) {
	if p.order != nil {
		*p.order = append(*p.order, s)
	}
}

func (p *fakePerson) Join(_ context.Context, url, token string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.joinErr != nil {
		return p.joinErr
	}
	p.joinedTo = []string{url, token}
	p.note("join")
	return nil
}

func (p *fakePerson) Speak(_ context.Context, pcm []int16) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.spoken = append(p.spoken, append([]int16(nil), pcm...))
	p.note("speak")
	return p.speakErr
}

func (p *fakePerson) ListenForAgent(_ context.Context, after time.Time, _ time.Duration) (caller.AgentSpeech, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.speech == nil {
		return caller.AgentSpeech{}, false, nil
	}
	s := *p.speech
	s.Start, s.End = after.Add(700*time.Millisecond), after.Add(2200*time.Millisecond)
	return s, true, nil
}

func (p *fakePerson) AwaitAgentSpeaking(context.Context, time.Duration) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (p *fakePerson) AgentStretches() []caller.AgentSpeech { return nil }

func (p *fakePerson) Leave() error {
	p.mu.Lock()
	p.left++
	p.note("leave")
	sink, flush := p.sink, p.flush
	p.sink = nil // the contract: after Leave the sink is not called again
	p.mu.Unlock()
	if sink != nil && flush != nil {
		sink(time.Now(), flush) // the last audio that was in flight when the person left
	}
	return nil
}

type fakeTTS struct {
	mu    sync.Mutex
	texts []string
	opts  []voice.TTSOptions
	fail  error
}

func (f *fakeTTS) Synthesize(_ context.Context, text string, o voice.TTSOptions, emit func([]int16) error) error {
	f.mu.Lock()
	f.texts = append(f.texts, text)
	f.opts = append(f.opts, o)
	f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	return emit(make([]int16, voice.TTSRate)) // one second of audio
}

func newCaller(g *fakeGateway, p *fakePerson, tts *fakeTTS) *caller.Caller {
	return &caller.Caller{Gateway: g, TTS: tts, NewPerson: func() caller.Person { return p }, TTSOptions: voice.TTSOptions{Model: "cartesia/sonic-2"}}
}

func TestACallAsksTheGatewayForASessionAndTheSimulatedPersonJoinsItsRoom(t *testing.T) {
	g, p := &fakeGateway{}, &fakePerson{}
	c := newCaller(g, p, &fakeTTS{})
	call, err := c.Start(t.Context(), caller.StartRequest{ConversationID: "conv_1", RobotelosToken: "tok", RobotelosURL: "ws://robotelos", RobotelosTransport: "ws", Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if call.ID == "" {
		t.Error("a call has no id")
	}
	r := g.started[0]
	if r.ConversationID != "conv_1" || r.RobotelosToken != "tok" || r.RobotelosURL != "ws://robotelos" || r.RobotelosTransport != "ws" || r.Language != "de" {
		t.Errorf("gateway request = %+v", r)
	}
	if p.joinedTo[0] != "ws://lk:7880" || p.joinedTo[1] != "person-token" {
		t.Errorf("the person joined %v", p.joinedTo)
	}
}

func TestWhatThePersonSaysIsSynthesizedAndSpokenAndTheDurationIsReported(t *testing.T) {
	g, p, tts := &fakeGateway{}, &fakePerson{}, &fakeTTS{}
	call, _ := newCaller(g, p, tts).Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t", Language: "de"})
	m, err := call.Say(t.Context(), "Hallo, ich möchte einen Tisch", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(tts.texts) != 1 || tts.texts[0] != "Hallo, ich möchte einen Tisch" || tts.opts[0].Language != "de" || tts.opts[0].Model != "cartesia/sonic-2" {
		t.Errorf("synthesized %q with %+v", tts.texts, tts.opts)
	}
	if len(p.spoken) != 1 || len(p.spoken[0]) != voice.TTSRate {
		t.Errorf("the person spoke %d samples", len(p.spoken[0]))
	}
	if m["speech_ms"] != 1000 {
		t.Errorf("speech_ms = %v", m["speech_ms"])
	}
	if _, ok := m["first_audio_ms"]; ok {
		t.Error("a latency was reported without listening")
	}
}

func TestListeningReportsHowLongTheAgentTookToAnswerAndHowLongItSpoke(t *testing.T) {
	p := &fakePerson{speech: &caller.AgentSpeech{}}
	call, _ := newCaller(&fakeGateway{}, p, &fakeTTS{}).Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	m, err := call.Say(t.Context(), "hi", "en", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if m["first_audio_ms"] != 700 || m["agent_audio_ms"] != 1500 {
		t.Errorf("metrics = %v", m)
	}
}

func TestAnAgentThatStaysSilentIsNoErrorAndHasNoLatency(t *testing.T) {
	call, _ := newCaller(&fakeGateway{}, &fakePerson{}, &fakeTTS{}).Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	m, err := call.Say(t.Context(), "hi", "", 5*time.Second)
	if err != nil {
		t.Fatalf("silence of the agent is a finding of the run, not an error of the caller: %v", err)
	}
	if _, ok := m["first_audio_ms"]; ok {
		t.Errorf("metrics = %v", m)
	}
}

func TestHangingUpLeavesTheRoomThenStopsTheSessionAndHappensOnce(t *testing.T) {
	var order []string
	g, p := &fakeGateway{}, &fakePerson{order: &order}
	call, _ := newCaller(g, p, &fakeTTS{}).Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatalf("a second hang-up: %v", err)
	}
	if p.left != 1 || len(g.stopped) != 1 || g.stopped[0] != "s1" {
		t.Errorf("left %d times, stopped %v", p.left, g.stopped)
	}
	if _, err := call.Say(t.Context(), "hello?", "", 0); !errors.Is(err, caller.ErrHungUp) {
		t.Errorf("Say after the hang-up = %v", err)
	}
}

func TestACallThatCannotBeMadeLeavesNothingBehind(t *testing.T) {
	t.Run("the gateway refuses", func(t *testing.T) {
		g, p := &fakeGateway{failing: errors.New("no session")}, &fakePerson{}
		if _, err := newCaller(g, p, &fakeTTS{}).Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"}); err == nil {
			t.Fatal("no error")
		}
		if p.joinedTo != nil {
			t.Error("the person joined without a session")
		}
	})
	t.Run("the person cannot join", func(t *testing.T) {
		g, p := &fakeGateway{}, &fakePerson{joinErr: errors.New("ICE failed")}
		if _, err := newCaller(g, p, &fakeTTS{}).Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"}); err == nil {
			t.Fatal("no error")
		}
		if len(g.stopped) != 1 {
			t.Errorf("the session of the failed call was not stopped: %v", g.stopped)
		}
	})
	t.Run("missing fields", func(t *testing.T) {
		if _, err := newCaller(&fakeGateway{}, &fakePerson{}, &fakeTTS{}).Start(t.Context(), caller.StartRequest{}); err == nil {
			t.Error("a call without conversation and token was made")
		}
	})
}

func TestSynthesisThatFailsIsAnErrorOfTheUtterance(t *testing.T) {
	call, _ := newCaller(&fakeGateway{}, &fakePerson{}, &fakeTTS{fail: errors.New("quota")}).Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if _, err := call.Say(t.Context(), "hi", "", 0); err == nil {
		t.Error("a failed synthesis was reported as spoken")
	}
}

func TestACallerHoldsSeveralCallsAndLooksThemUpByID(t *testing.T) {
	c := newCaller(&fakeGateway{}, &fakePerson{}, &fakeTTS{})
	a, _ := c.Start(t.Context(), caller.StartRequest{ConversationID: "a", RobotelosToken: "t"})
	b, _ := c.Start(t.Context(), caller.StartRequest{ConversationID: "b", RobotelosToken: "t"})
	if a.ID == b.ID {
		t.Fatal("two calls share an id")
	}
	if got, ok := c.Call(b.ID); !ok || got != b {
		t.Error("the call was not found by its id")
	}
	_ = b.Hangup(t.Context())
	if _, ok := c.Call(b.ID); ok {
		t.Error("a hung-up call is still listed")
	}
	c.Close(t.Context())
	if _, ok := c.Call(a.ID); ok {
		t.Error("Close left a call open")
	}
}

func TestAPersonasVoiceIsUsedForItsCallOnly(t *testing.T) {
	tts := &fakeTTS{}
	c := newCaller(&fakeGateway{}, &fakePerson{}, tts)
	a, _ := c.Start(t.Context(), caller.StartRequest{ConversationID: "a", RobotelosToken: "t", Voice: "voice-7"})
	b, _ := c.Start(t.Context(), caller.StartRequest{ConversationID: "b", RobotelosToken: "t"})
	if _, err := a.Say(t.Context(), "one", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Say(t.Context(), "two", "", 0); err != nil {
		t.Fatal(err)
	}
	if tts.opts[0].Voice != "voice-7" || tts.opts[1].Voice != "" || tts.opts[1].Model != "cartesia/sonic-2" {
		t.Errorf("synthesized with %+v", tts.opts)
	}
}

// timedGateway is a gateway that also serves the stages of a session's turns.
type timedGateway struct {
	fakeGateway
	stages []voice.Stages
	err    error
}

func (g *timedGateway) Timings(_ context.Context, _ string) ([]voice.Stages, error) {
	if g.err != nil {
		return nil, g.err
	}
	out := append([]voice.Stages(nil), g.stages...)
	for i := range out {
		out[i].FinalAtUnixMS = time.Now().UnixMilli() + 400 // the last words were recognized 400 ms after the person stopped speaking
	}
	return out, nil
}

// After the agent has answered aloud the caller asks the gateway for the stages of the turn and reports them with its own: the system's
// time inside each stage, and the time from the end of the person's speech to the recognition of it.
func TestTheStagesOfTheTurnAreReportedWithTheCallersOwnMetrics(t *testing.T) {
	g := &timedGateway{stages: []voice.Stages{
		{Turn: 1, TurnWaitMS: 100, AgentMS: 50, TTSFirstAudioMS: 10, SpeakMS: 20},
		{Turn: 2, TurnWaitMS: 900, AgentMS: 300, TTSFirstAudioMS: 700, SpeakMS: 2000},
	}}
	p := &fakePerson{speech: &caller.AgentSpeech{}}
	c := &caller.Caller{Gateway: g, TTS: &fakeTTS{}, NewPerson: func() caller.Person { return p }, TTSOptions: voice.TTSOptions{Model: "cartesia/sonic-2"}}
	call, _ := c.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	m, err := call.Say(t.Context(), "hi", "en", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if m["turn_wait_ms"] != 900 || m["agent_ms"] != 300 || m["tts_first_audio_ms"] != 700 || m["speak_ms"] != 2000 {
		t.Errorf("the stages of the last turn were not reported: %v", m)
	}
	if got := m["recognition_ms"]; got < 300 || got > 5000 {
		t.Errorf("recognition_ms = %v, want about 400", got)
	}
	if m["first_audio_ms"] != 700 {
		t.Errorf("the caller's own metrics must stay: %v", m)
	}
}

// A gateway that cannot give the stages costs the run a measurement, not the utterance.
func TestAGatewayThatCannotGiveTheStagesIsNoErrorOfTheUtterance(t *testing.T) {
	g := &timedGateway{err: errors.New("no timings here")}
	p := &fakePerson{speech: &caller.AgentSpeech{}}
	c := &caller.Caller{Gateway: g, TTS: &fakeTTS{}, NewPerson: func() caller.Person { return p }, TTSOptions: voice.TTSOptions{Model: "cartesia/sonic-2"}}
	call, _ := c.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	m, err := call.Say(t.Context(), "hi", "en", 10*time.Second)
	if err != nil {
		t.Fatalf("an error of the timings must not fail the utterance: %v", err)
	}
	if _, ok := m["agent_ms"]; ok || m["first_audio_ms"] != 700 {
		t.Errorf("metrics = %v", m)
	}
}
