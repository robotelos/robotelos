// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

type sessionCloser chan struct{}

func (c sessionCloser) Close() error {
	close(c)
	return nil
}

type failingNativeCall struct {
	*call
}

func (failingNativeCall) Join(context.Context) error {
	return errors.New("media negotiation failed")
}

func awaitNativeSignal(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestNativeSessionCarriesAudioAndStopsWithItsOwner(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Native lab")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret", "hello native")
	speech := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	g := gateway.New(gateway.Config{STT: speech, TTS: speech, Quiet: 250 * time.Millisecond})
	t.Cleanup(g.Close)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	media := &call{done: make(chan struct{})}
	closer := make(sessionCloser)
	id, err := g.StartNative(ctx, gateway.PreparedSession{
		Conversation: conv, Closer: closer, Transport: media, Language: "en",
	})
	if err != nil || id == "" || g.Active() != 1 {
		t.Fatalf("id=%q active=%d err=%v", id, g.Active(), err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		media.mu.Lock()
		handler := media.handler
		media.mu.Unlock()
		if handler != nil {
			for _, pcm := range [][]int16{inferencetest.Tone(700), inferencetest.Silence(1200)} {
				for off := 0; off < len(pcm); off += 320 {
					handler(pcm[off:min(off+320, len(pcm))])
				}
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("native transport never received an audio handler")
		}
		time.Sleep(10 * time.Millisecond)
	}

	deadline = time.Now().Add(5 * time.Second)
	for {
		media.mu.Lock()
		played := media.played
		media.mu.Unlock()
		if played > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("native transport never played the answer")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := fake.Spoken(); len(got) != 1 || got[0] != "You said: hello native" {
		t.Fatalf("spoken %q", got)
	}
	cancel()
	awaitNativeSignal(t, media.done, "media close")
	awaitNativeSignal(t, closer, "conversation close")
	g.Stop(id)
	if g.Active() != 0 {
		t.Fatal("native session remained registered after cleanup")
	}
}

func TestNativeSessionCleansUpAfterJoinFails(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Failed media")
	if err != nil {
		t.Fatal(err)
	}
	g := gateway.New(gateway.Config{})
	t.Cleanup(g.Close)
	media := &call{done: make(chan struct{})}
	closer := make(sessionCloser)
	session := gateway.PreparedSession{Conversation: conv, Closer: closer, Transport: failingNativeCall{media}}
	if _, err := g.StartNative(t.Context(), gateway.PreparedSession{}); err == nil {
		t.Fatal("accepted incomplete session")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := g.StartNative(ctx, session); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled admission, got %v", err)
	}
	id, err := g.StartNative(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	awaitNativeSignal(t, media.done, "failed transport close")
	awaitNativeSignal(t, closer, "conversation close after join failure")
	deadline := time.Now().Add(5 * time.Second)
	for g.Active() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d native sessions remained registered after the failed join", g.Active())
		}
		time.Sleep(10 * time.Millisecond)
	}
	g.Stop(id)
}
