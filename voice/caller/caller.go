// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package caller is a simulated person on a call, for the end to end suite
// (evalkit/cmd/robotelos-e2e with --channel voice). It asks the voice gateway for a session,
// joins the room as the person, speaks what a scenario says (speech synthesis, played into the
// room in real time) and measures what it can see from the outside: how long the speech took,
// how long the agent took to start answering aloud and how long it spoke.
//
// Nothing here needs a native library: the room is behind the Person interface, which
// voice/livekit implements with the LiveKit client.
package caller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
)

// Gateway is the voice gateway's control API.
type Gateway interface {
	Start(ctx context.Context, r gateway.StartRequest) (gateway.StartResponse, error)
	Stop(ctx context.Context, id string) error
}

// TimingsGateway is a Gateway that also gives the stages of a session's turns (see voice.Timeline). A caller whose gateway does not
// reports the metrics it measures itself.
type TimingsGateway interface {
	Gateway
	Timings(ctx context.Context, id string) ([]voice.Stages, error)
}

// AgentSpeech is one stretch of the agent speaking, as heard in the room.
type AgentSpeech struct {
	Start, End time.Time
}

// Person is the simulated person's end of a room.
type Person interface {
	// Join enters the room with the person's token.
	Join(ctx context.Context, livekitURL, token string) error
	// Speak plays 24 kHz mono PCM into the room in real time and returns when it has been played.
	Speak(ctx context.Context, pcm []int16) error
	// AwaitAgentSpeaking returns when the agent's speech going on now began or, when the agent is
	// quiet, waits up to within for it to start speaking. It reports false when it stayed silent.
	// The returned time given to ListenForAgent as after finds that stretch.
	AwaitAgentSpeaking(ctx context.Context, within time.Duration) (time.Time, bool, error)
	// ListenForAgent waits up to within for the agent to start speaking after the given time and
	// returns that stretch of speech when it ends. It reports false when the agent stayed silent.
	ListenForAgent(ctx context.Context, after time.Time, within time.Duration) (AgentSpeech, bool, error)
	// AgentStretches returns all stretches of the agent speaking so far, timed with the clock of time.Now.
	AgentStretches() []AgentSpeech
	// Leave leaves the room.
	Leave() error
}

// StartRequest says which conversation the call is about and how the gateway reaches it.
type StartRequest struct {
	ConversationID     string `json:"conversation_id"`
	RobotelosToken     string `json:"robotelos_token"`
	RobotelosURL       string `json:"robotelos_url,omitempty"`
	RobotelosTransport string `json:"robotelos_transport,omitempty"`
	Language           string `json:"language,omitempty"`
	// Voice is the provider voice the person speaks with; empty: the caller's default.
	Voice string `json:"voice,omitempty"`
	// Record asks for the call to be recorded at the simulated caller. It needs Caller.RecordingAllowed, else Start returns ErrRecordingNotAllowed.
	Record bool `json:"record,omitempty"`
	// Call makes it a call of two people that the assistant joins (see SharedCall). It needs a SharedCallGateway.
	Call *SharedCall `json:"call,omitempty"`
}

// ErrHungUp is returned by Say on a call that has ended.
var ErrHungUp = errors.New("caller: the call has ended")

// ErrAgentSilent is returned by Say with TalkOver when the agent did not speak in time. Nothing was said.
var ErrAgentSilent = errors.New("caller: the agent did not speak")

// DefaultTalkOverTimeout is Caller.TalkOverTimeout when it is zero.
const DefaultTalkOverTimeout = 30 * time.Second

// loudSample is the level above which a sample of the person's speech counts as sound, as for the agent's speech (see Detector).
const loudSample = 1500

// SayOption changes how Say speaks.
type SayOption func(*sayOptions)

type sayOptions struct {
	talkOver bool
	after    time.Duration
	noise    time.Duration // above zero: make noise instead of speaking
	by       string        // ByOther: the other person of a call of two says it (see As)
}

// TalkOver makes the person speak over the agent: Say waits until the agent is speaking (it returns at once if it already is), waits
// for after and then speaks while it goes on listening. after counts from the end of that wait: from the start of the agent's speech,
// or from the request when the agent was speaking already.
//
// The metrics then also have quiet_after_onset_ms, from the person's onset (the first loud sample of the speech, not the start of Speak)
// to the last audio of the agent's stretch of speech. It is absent when the agent had finished before the onset, did not go quiet within
// the timeout (Caller.TalkOverTimeout, which also bounds the wait for the agent to speak), or the speech has no loud sample. A stretch
// ends only after a short silence, so a reply that follows at once is part of it.
//
// A gateway with barge-in does not interrupt on sound or speech in the first 3 s of agent audio of a session (echo warmup): with after
// below 3 s the person cannot interrupt the first reply.
func TalkOver(after time.Duration) SayOption {
	return func(o *sayOptions) { o.talkOver, o.after = true, after }
}

// Caller makes calls.
type Caller struct {
	Gateway    Gateway
	TTS        voice.TTS
	TTSOptions voice.TTSOptions
	NewPerson  func() Person
	// TalkOverTimeout bounds, for TalkOver, the wait for the agent to speak and then for it to go quiet; zero selects DefaultTalkOverTimeout.
	TalkOverTimeout time.Duration
	// TimelineTimeout bounds the wait of Call.Timeline for the call to settle; zero selects DefaultTimelineTimeout.
	TimelineTimeout time.Duration
	// OtherHeardTimeout bounds the wait, after a line of the other person was played, for the user's end to hear it (see As); zero
	// selects DefaultOtherHeardTimeout.
	OtherHeardTimeout time.Duration
	// RecordingAllowed is the process switch for recording (CALLER_RECORDING=on, see ParseRecordingSwitch). A call is recorded only when this
	// is set and its StartRequest has Record.
	RecordingAllowed bool
	// Now is the clock of the recording retention; nil: time.Now.
	Now func() time.Time

	mu    sync.Mutex
	calls map[string]*Call

	recMu     sync.Mutex // guards the rest, and is held while a recording is written or removed
	recRoot   string     // the temporary directory of this process; made on the first recording
	recs      map[string]*savedRecording
	recClosed bool
}

// Call is one call: one simulated person in one room.
type Call struct {
	ID string

	c       *Caller
	session string
	person  Person
	req     StartRequest

	say       sync.Mutex // one utterance at a time
	dismissed bool       // guarded by say
	mu        sync.Mutex
	hungUp    bool
	hangupMu  sync.Once

	joined   time.Time     // the zero of the timeline
	ended    chan struct{} // closed on hang-up
	sounding bool          // a sound of the person is being played; guarded by mu, as sounds is
	sounds   []ownSound

	rec       *Recorder // nil: the call is not recorded
	agentSink bool      // the person hands over the agent's audio
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Start asks the gateway for a session and joins its room as the person. A call that cannot be
// made leaves nothing behind: a session that was started is stopped again.
func (c *Caller) Start(ctx context.Context, r StartRequest) (*Call, error) {
	if r.ConversationID == "" || r.RobotelosToken == "" {
		return nil, errors.New("caller: conversation_id and robotelos_token are required")
	}
	if r.Record && !c.RecordingAllowed {
		return nil, ErrRecordingNotAllowed
	}
	if r.Call != nil {
		if err := r.Call.validate(); err != nil {
			return nil, err
		}
	}
	s, err := c.startSession(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("caller: start a voice session: %w", err)
	}
	p := c.NewPerson()
	if err := p.Join(ctx, s.LiveKitURL, s.UserToken); err != nil {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = c.Gateway.Stop(stopCtx, s.ID)
		return nil, fmt.Errorf("caller: join the room: %w", err)
	}
	call := &Call{ID: newID(), c: c, session: s.ID, person: p, req: r, joined: time.Now(), ended: make(chan struct{})}
	if r.Record {
		call.rec = NewRecorder(call.joined, MaxRecording)
		if sink, ok := p.(AgentAudioSink); ok {
			sink.SetAgentAudioSink(call.rec.AddAgent)
			call.agentSink = true
		}
	}
	c.mu.Lock()
	if c.calls == nil {
		c.calls = map[string]*Call{}
	}
	c.calls[call.ID] = call
	c.mu.Unlock()
	return call, nil
}

// Call returns a call that has not ended.
func (c *Caller) Call(id string) (*Call, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	call, ok := c.calls[id]
	return call, ok
}

// Close hangs up every call.
func (c *Caller) Close(ctx context.Context) {
	c.mu.Lock()
	all := make([]*Call, 0, len(c.calls))
	for _, call := range c.calls {
		all = append(all, call)
	}
	c.mu.Unlock()
	for _, call := range all {
		_ = call.Hangup(ctx)
	}
	c.closeRecordings()
}

// Say speaks the text into the room. With listen above zero it then waits up to that long for
// the agent to answer aloud. The metrics (all in milliseconds) are speech_ms, the duration of
// the person's speech, and, when the agent answered aloud, first_audio_ms (from the end of the
// person's speech to the first audio of the agent) and agent_audio_ms.
//
// With TalkOver the person speaks while the agent speaks. A Say before it must not have listened for that speech: calls on one Call run
// one after another.
func (k *Call) Say(ctx context.Context, text, language string, listen time.Duration, options ...SayOption) (map[string]float64, error) {
	var o sayOptions
	for _, f := range options {
		f(&o)
	}
	k.say.Lock()
	defer k.say.Unlock()
	k.mu.Lock()
	gone := k.hungUp
	k.mu.Unlock()
	if gone {
		return nil, ErrHungUp
	}
	if err := k.checkSpeaker(o); err != nil {
		return nil, err
	}
	other := o.by == ByOther
	opts := k.c.TTSOptions
	switch {
	case other && k.req.Call.Other.Voice != "":
		opts.Voice = k.req.Call.Other.Voice
	case !other && k.req.Voice != "":
		opts.Voice = k.req.Voice
	}
	if language == "" {
		language = k.req.Language
	}
	if language != "" {
		opts.Language = language
	}
	if err := k.forgetUnheard(ctx); err != nil {
		return nil, err
	}
	pcm, err := k.sound(ctx, text, opts, o.noise)
	if err != nil {
		return nil, err
	}
	if o.noise > 0 {
		listen = 0
	}
	var over time.Time // when the speech of the agent that is talked over began
	if o.talkOver {
		if over, err = k.awaitTalkOver(ctx, o.after); err != nil {
			return nil, err
		}
	}
	if other {
		err = k.speakOther(ctx, pcm)
	} else {
		err = k.play(ctx, pcm, o.talkOver)
	}
	if err != nil {
		return nil, err
	}
	spokenAt := time.Now()
	m := map[string]float64{"speech_ms": float64(len(pcm)) * 1000 / voice.TTSRate}
	if o.talkOver {
		if err := k.addQuiet(ctx, m, over, spokenAt, pcm); err != nil {
			return nil, err
		}
	}
	if listen > 0 {
		sp, ok, err := k.person.ListenForAgent(ctx, spokenAt, listen)
		if err != nil {
			return nil, fmt.Errorf("caller: listen to the agent: %w", err)
		}
		if ok {
			m["first_audio_ms"] = float64(sp.Start.Sub(spokenAt).Milliseconds())
			m["agent_audio_ms"] = float64(sp.End.Sub(sp.Start).Milliseconds())
			k.addStages(ctx, m, spokenAt)
		}
	}
	return m, nil
}

// sound is the audio of one Say: noise when noise is above zero, else the synthesized text.
func (k *Call) sound(ctx context.Context, text string, opts voice.TTSOptions, noise time.Duration) ([]int16, error) {
	if noise > 0 {
		if s, ok := k.c.TTS.(noiseScripter); ok {
			if err := s.ScriptNoise(ctx); err != nil {
				return nil, fmt.Errorf("caller: announce the noise: %w", err)
			}
		}
		return noisePCM(noise), nil
	}
	var pcm []int16
	if err := k.c.TTS.Synthesize(ctx, text, opts, func(p []int16) error { pcm = append(pcm, p...); return nil }); err != nil {
		return nil, fmt.Errorf("caller: synthesize the speech: %w", err)
	}
	return pcm, nil
}

func (k *Call) talkOverTimeout() time.Duration {
	if k.c.TalkOverTimeout > 0 {
		return k.c.TalkOverTimeout
	}
	return DefaultTalkOverTimeout
}

// awaitTalkOver waits until the agent speaks and then for after. It returns when that speech of the agent began.
func (k *Call) awaitTalkOver(ctx context.Context, after time.Duration) (time.Time, error) {
	since, ok, err := k.person.AwaitAgentSpeaking(ctx, k.talkOverTimeout())
	if err != nil {
		return time.Time{}, fmt.Errorf("caller: wait for the agent to speak: %w", err)
	}
	if !ok {
		return time.Time{}, ErrAgentSilent
	}
	timer := time.NewTimer(after)
	defer timer.Stop()
	select {
	case <-timer.C:
		return since, nil
	case <-ctx.Done():
		return time.Time{}, fmt.Errorf("caller: wait to talk over the agent: %w", ctx.Err())
	}
}

// addQuiet adds quiet_after_onset_ms (see TalkOver). over is when the agent's stretch of speech began and spokenAt when the person's
// speech pcm had been played.
func (k *Call) addQuiet(ctx context.Context, m map[string]float64, over, spokenAt time.Time, pcm []int16) error {
	first := slices.IndexFunc(pcm, func(v int16) bool { return v > loudSample || v < -loudSample })
	if first < 0 {
		return nil
	}
	// Counted back from the end: a Person may have had to wait before it could start to play.
	onset := spokenAt.Add(-time.Duration(len(pcm)-first) * time.Second / voice.TTSRate)
	window := k.talkOverTimeout()
	began := time.Now()
	sp, ok, err := k.person.ListenForAgent(ctx, over, window)
	if err != nil {
		return fmt.Errorf("caller: listen for the agent to go quiet: %w", err)
	}
	// A stretch that is returned only because the window is over is still going.
	if ok && time.Since(began) < window && sp.End.After(onset) {
		m["quiet_after_onset_ms"] = float64(sp.End.Sub(onset).Milliseconds())
	}
	return nil
}

// Hangup leaves the room and stops the gateway's session. It may be called more than once.
func (k *Call) Hangup(ctx context.Context) error {
	var err error
	k.hangupMu.Do(func() {
		k.mu.Lock()
		k.hungUp = true
		close(k.ended)
		k.mu.Unlock()
		k.c.mu.Lock()
		delete(k.c.calls, k.ID)
		k.c.mu.Unlock()
		leaveErr := k.person.Leave()
		if k.rec != nil {
			// After Leave the sink has stopped, so the recording is complete.
			k.c.finishRecording(k, k.timeline(0))
		}
		stopErr := k.c.Gateway.Stop(ctx, k.session)
		err = errors.Join(leaveErr, stopErr, k.forgetUnheard(ctx))
	})
	return err
}

// addStages adds what the gateway recorded of the last turn: turn_wait_ms (the quiet that ends a turn), agent_ms (the agent's time),
// tts_first_audio_ms (making the first audio of the answer) and speak_ms (speaking it), and recognition_ms, the time from the end of
// the person's speech to the recognition of the last of it. The last needs the clocks of the caller and the gateway to agree, as they do
// on one machine. A gateway that cannot say costs a measurement and nothing else.
func (k *Call) addStages(ctx context.Context, m map[string]float64, spokenAt time.Time) {
	tg, ok := k.c.Gateway.(TimingsGateway)
	if !ok {
		return
	}
	stages, err := tg.Timings(ctx, k.session)
	if err != nil || len(stages) == 0 {
		return
	}
	last := stages[len(stages)-1]
	m["turn_wait_ms"] = float64(last.TurnWaitMS)
	m["agent_ms"] = float64(last.AgentMS)
	m["tts_first_audio_ms"] = float64(last.TTSFirstAudioMS)
	m["speak_ms"] = float64(last.SpeakMS)
	if last.FinalAtUnixMS > 0 {
		m["recognition_ms"] = float64(max(0, last.FinalAtUnixMS-spokenAt.UnixMilli()))
	}
}
