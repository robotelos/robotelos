// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

// callFake is a call with one person in it: the test speaks into it and listens to it.
type callFake struct {
	mu       sync.Mutex
	handler  func([]int16)
	played   int
	captions []voice.Caption
	done     chan struct{}
	once     sync.Once
}

func newCall() *callFake { return &callFake{done: make(chan struct{})} }

func (c *callFake) Join(context.Context) error { return nil }
func (c *callFake) SetAudioHandler(h func([]int16)) {
	c.mu.Lock()
	c.handler = h
	c.mu.Unlock()
}

func (c *callFake) Play(pcm []int16) error {
	c.mu.Lock()
	c.played += len(pcm)
	c.mu.Unlock()
	return nil
}
func (c *callFake) Interrupt() {}
func (c *callFake) SendCaption(x voice.Caption) error {
	c.mu.Lock()
	c.captions = append(c.captions, x)
	c.mu.Unlock()
	return nil
}
func (c *callFake) Done() <-chan struct{} { return c.done }
func (c *callFake) Close() error          { c.once.Do(func() { close(c.done) }); return nil }

// speak plays audio into the call in real time chunks of 20 ms.
func (c *callFake) speak(pcm []int16) {
	var h func([]int16)
	for i := 0; i < 500 && h == nil; i++ { // the session registers its receiver when it starts
		c.mu.Lock()
		h = c.handler
		c.mu.Unlock()
		if h == nil {
			time.Sleep(10 * time.Millisecond)
		}
	}
	for off := 0; off < len(pcm); off += 320 {
		h(pcm[off:min(off+320, len(pcm))])
		time.Sleep(2 * time.Millisecond)
	}
}

func (c *callFake) playedSamples() int { c.mu.Lock(); defer c.mu.Unlock(); return c.played }
func (c *callFake) finals(role string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, x := range c.captions {
		if x.Role == role && x.Final {
			out = append(out, x.Text)
		}
	}
	return out
}

func (c *callFake) interims() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, x := range c.captions {
		if !x.Final {
			n++
		}
	}
	return n
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The person in the call says something; it becomes a message of the conversation as that
// person; the agent's answer is spoken into the call and shown as captions. A second client
// of the same person, a text client, sees the same conversation.
func TestACallAndATextClientOfTheSamePersonShowTheSameConversation(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	voiceConn, textConn := env.Connect(person), env.Connect(person) // two clients, one person
	conv, err := voiceConn.Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	text, err := textConn.Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}

	fake := inferencetest.New(t, "secret", "Book a table for two")
	gw := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	call := newCall()
	sess := &voice.Session{
		Conversation: conv, STT: gw, TTS: gw, Transport: call, Quiet: 300 * time.Millisecond,
		STTOptions: voice.STTOptions{Model: "deepgram/nova-3"}, TTSOptions: voice.TTSOptions{Model: "cartesia/sonic-2"},
	}
	ctx, cancel := context.WithCancel(env.Context())
	done := make(chan error, 1)
	go func() { done <- sess.Run(ctx) }()

	// The person speaks for a moment, then is quiet.
	call.speak(inferencetest.Tone(700))
	call.speak(inferencetest.Silence(1200))

	// The text client of the same person reads what was said and what the agent answered.
	var said, answered string
	for said == "" || answered == "" {
		m, err := text.Next(env.Context())
		if err != nil {
			t.Fatal(err)
		}
		if m.Mine {
			said = m.Text
		} else {
			answered = m.Text
		}
	}
	if said != "Book a table for two" || answered != "You said: Book a table for two" {
		t.Fatalf("said %q, answered %q", said, answered)
	}

	// The call hears the answer, spoken once, and shows the same words.
	eventually(t, "the answer to be spoken", func() bool { return len(fake.Spoken()) == 1 && call.playedSamples() > 0 })
	if got := fake.Spoken()[0]; got != "You said: Book a table for two" {
		t.Errorf("the agent spoke %q", got)
	}
	eventually(t, "captions of both sides", func() bool {
		return len(call.finals("user")) == 1 && len(call.finals("agent")) == 1
	})
	if call.finals("user")[0] != said || call.finals("agent")[0] != answered {
		t.Errorf("captions %q and %q differ from the conversation", call.finals("user"), call.finals("agent"))
	}
	if call.interims() == 0 {
		t.Error("no interim caption was shown while the person spoke")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("the session ended with %v", err)
	}
}

// What the person types in the text client is shown in the call and the agent's answer is
// spoken: the text client and the call are two views of one conversation.
func TestWhatIsTypedInTheOtherClientIsAnsweredAloud(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	voiceConn, textConn := env.Connect(person), env.Connect(person)
	conv, _ := voiceConn.Start(env.Context(), "mock", "Call")
	text, _ := textConn.Open(env.Context(), conv.ID())

	fake := inferencetest.New(t, "secret")
	gw := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	call := newCall()
	sess := &voice.Session{Conversation: conv, STT: gw, TTS: gw, Transport: call, Quiet: 200 * time.Millisecond}
	ctx, cancel := context.WithCancel(env.Context())
	done := make(chan error, 1)
	go func() { done <- sess.Run(ctx) }()

	time.Sleep(300 * time.Millisecond) // the session is listening
	if err := text.Send(env.Context(), "hello from the keyboard"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the answer to be spoken in the call", func() bool { return call.playedSamples() > 0 })
	if got := fake.Spoken(); len(got) != 1 || got[0] != "You said: hello from the keyboard" {
		t.Errorf("spoken %q", got)
	}
	if got := call.finals("user"); len(got) != 1 || got[0] != "hello from the keyboard" {
		t.Errorf("the call did not show what was typed: %q", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("stop session: %v", err)
	}
}

// The call ending ends the session cleanly, and nothing that was never said becomes a message.
func TestTheCallEndingEndsTheSession(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conn := env.Connect(person)
	conv, _ := conn.Start(env.Context(), "mock", "Call")
	fake := inferencetest.New(t, "secret")
	gw := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	call := newCall()
	sess := &voice.Session{Conversation: conv, STT: gw, TTS: gw, Transport: call}
	done := make(chan error, 1)
	go func() { done <- sess.Run(env.Context()) }()
	time.Sleep(200 * time.Millisecond)
	_ = call.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the session did not end with the call")
	}
	if fake.Recognitions() != 0 {
		t.Error("silence was recognized as speech")
	}
}

// A session with a timeline records the stages of the turn it carried: the quiet that ended it, the agent's time, and the making and the
// speaking of the answer, all of them seen from inside the session.
func TestASessionRecordsTheStagesOfTheTurnItCarried(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret", "Book a table for two")
	gw := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	call := newCall()
	tl := voice.NewTimeline(time.Now)
	sess := &voice.Session{
		Conversation: conv, STT: gw, TTS: gw, Transport: call, Quiet: 300 * time.Millisecond, Timeline: tl,
		STTOptions: voice.STTOptions{Model: "deepgram/nova-3"}, TTSOptions: voice.TTSOptions{Model: "cartesia/sonic-2"},
	}
	ctx, cancel := context.WithCancel(env.Context())
	done := make(chan error, 1)
	go func() { done <- sess.Run(ctx) }()
	call.speak(inferencetest.Tone(700))
	call.speak(inferencetest.Silence(1200))

	eventually(t, "the answer to be spoken", func() bool { return len(fake.Spoken()) == 1 && call.playedSamples() > 0 })
	eventually(t, "the turn to be timed", func() bool { return len(tl.Stages()) == 1 })
	s := tl.Stages()[0]
	if s.Turn != 1 || s.TurnWaitMS < 250 || s.FinalAtUnixMS == 0 {
		t.Errorf("the turn waited %d ms for a quiet of 300 ms: %+v", s.TurnWaitMS, s)
	}
	// The other stages of a mock that answers at once may be under a millisecond; their order is proved with a fake clock (timeline_test.go).
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("stop session: %v", err)
	}
}
