// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"context"
	"io"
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
		if got, err := gateway.ParseBargeIn(v); err == nil || got {
			t.Errorf("%q: %v, %v; want an error", v, got, err)
		}
	}
}

// Only a session with barge-in follows the playback of its speech, so only its timings say what was played.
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
		wait := 10 * time.Second
		if !bargeIn {
			wait = 2 * time.Second // nothing to wait for
		}
		var stages []voice.Stages
		for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if stages, _ = g.Timings(started.ID); len(stages) == 1 && stages[0].PlayedMS > 0 {
				break
			}
		}
		if len(stages) != 1 || len(fake.Spoken()) != 1 {
			t.Fatalf("barge-in %v: stages %+v, spoken %q", bargeIn, stages, fake.Spoken())
		}
		if played := stages[0].PlayedMS > 0; played != bargeIn {
			t.Errorf("barge-in %v: played %d ms", bargeIn, stages[0].PlayedMS)
		}
		g.Stop(started.ID)
	}
}
