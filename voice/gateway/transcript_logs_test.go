// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// A room session logs what it heard; a native call session logs only the
// length, because its audience is a shared call and not one customer.
func TestOnlyNativeSessionsKeepTranscriptsOutOfTheLog(t *testing.T) {
	for _, native := range []bool{false, true} {
		env := protocoltest.Start(t)
		person := protocoltest.NewPrincipal("par_alice", "acct_1")
		conv, err := env.Connect(person).Start(env.Context(), "mock", "Logs")
		if err != nil {
			t.Fatal(err)
		}
		fake := inferencetest.New(t, "secret", "hello transcript")
		speech := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
		var logs syncBuffer
		media := &call{done: make(chan struct{})}
		g := gateway.New(gateway.Config{
			LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret",
			STT: speech, TTS: speech, Quiet: 250 * time.Millisecond, Log: slog.New(slog.NewTextHandler(&logs, nil)),
			NewTransport: func(string) voice.Transport { return media },
			OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
				c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
				return c, nopCloser{}, err
			},
		})
		t.Cleanup(g.Close)
		if native {
			_, err = g.StartNative(t.Context(), gateway.PreparedSession{Conversation: conv, Closer: nopCloser{}, Transport: media, Language: "en"})
		} else {
			_, err = g.Start(env.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok", Language: "en"})
		}
		if err != nil {
			t.Fatal(err)
		}
		var handler func([]int16)
		for deadline := time.Now().Add(5 * time.Second); handler == nil && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
			media.mu.Lock()
			handler = media.handler
			media.mu.Unlock()
		}
		if handler == nil {
			t.Fatal("the session did not listen")
		}
		for _, pcm := range [][]int16{inferencetest.Tone(700), inferencetest.Silence(1200)} {
			for off := 0; off < len(pcm); off += 320 {
				handler(pcm[off:min(off+320, len(pcm))])
			}
		}
		for deadline := time.Now().Add(5 * time.Second); !strings.Contains(logs.String(), "voice: heard") && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		out := logs.String()
		if !strings.Contains(out, "voice: heard") {
			t.Fatalf("native=%t: recognition was not logged:\n%s", native, out)
		}
		if logged := strings.Contains(out, "hello transcript"); logged == native {
			t.Fatalf("native=%t: transcript in log=%t:\n%s", native, logged, out)
		}
	}
}
