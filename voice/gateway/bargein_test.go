// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

func TestBargeInIsOnOffOrEmpty(t *testing.T) {
	for v, want := range map[string]bool{"on": true, "off": false, "": false} {
		if got, err := gateway.ParseBargeIn(v); err != nil || got != want {
			t.Errorf("%q: %v, %v; want %v", v, got, err, want)
		}
	}
	for _, v := range []string{"true", "1", "ON", "On", " on", "off ", "yes"} {
		if got, err := gateway.ParseBargeIn(v); err == nil || got || !strings.Contains(err.Error(), "ROBOTELOS_VOICE_BARGE_IN") {
			t.Errorf("%q: %v, %v; want an error that names ROBOTELOS_VOICE_BARGE_IN", v, got, err)
		}
	}
}

// Every session follows the playback of its speech (issue #381), so the timings of both say what was played. Only a session with
// barge-in lets typed text of the person interrupt the agent.
func TestTheGatewayPassesBargeInToItsSessions(t *testing.T) {
	for _, bargeIn := range []bool{false, true} {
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
			LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: inf, TTS: inf, Quiet: 250 * time.Millisecond, BargeIn: bargeIn,
			NewTransport: func(string) voice.Transport { return theCall },
			OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
				c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
				return c, nopCloser{}, err
			},
		})
		t.Cleanup(g.Close)
		started, err := g.Start(env.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok"})
		if err != nil {
			t.Fatal(err)
		}
		var h func([]int16)
		for i := 0; i < 500 && h == nil; i++ {
			time.Sleep(10 * time.Millisecond)
			theCall.mu.Lock()
			h = theCall.handler
			theCall.mu.Unlock()
		}
		if h == nil {
			t.Fatal("the session did not listen")
		}
		for _, p := range [][]int16{inferencetest.Tone(700), inferencetest.Silence(1200)} {
			for off := 0; off < len(p); off += 320 {
				h(p[off:min(off+320, len(p))])
				time.Sleep(2 * time.Millisecond)
			}
		}
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && len(fake.Spoken()) == 0; {
			time.Sleep(time.Millisecond)
		}
		// While the reply plays (it is paced, about 100 ms ahead), the person types: only barge-in interrupts.
		if err := conv.Send(env.Context(), "typed while it speaks"); err != nil {
			t.Fatal(err)
		}
		var stages []voice.Stages
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if stages, _ = g.Timings(started.ID); len(stages) == 1 && (stages[0].PlayedMS > 0 || stages[0].Interrupted) {
				break
			}
		}
		if len(stages) != 1 {
			t.Fatalf("barge-in %v: stages %+v, spoken %q", bargeIn, stages, fake.Spoken())
		}
		if s := stages[0]; s.Interrupted != bargeIn || (!bargeIn && s.PlayedMS <= 0) {
			t.Errorf("barge-in %v: %+v, want the reply interrupted only with barge-in, and played in full without", bargeIn, s)
		}
		g.Stop(started.ID)
	}
}
