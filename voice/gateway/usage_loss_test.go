// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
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

// logBook keeps the records a gateway logs, as JSON, for a test to read.
type logBook struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBook) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBook) logger() *slog.Logger { return slog.New(slog.NewJSONHandler(b, nil)) }

func (b *logBook) records(msg string) []map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	for line := range strings.SplitSeq(b.buf.String(), "\n") {
		var r map[string]any
		if json.Unmarshal([]byte(line), &r) == nil && r["msg"] == msg {
			out = append(out, r)
		}
	}
	return out
}

const notRecorded = "usage of a voice call was not recorded"

// Seconds that are lost must be visible: when the last write of a call fails, the log names the account, the key of the row and all the
// seconds that are not recorded, the pending segment and those cut after it, so that they can be booked by hand.
func TestALostCallLogsItsAccountItsKeyAndAllItsUnrecordedSeconds(t *testing.T) {
	book := &logBook{}
	rec := &callRecord{fail: true}
	startRecordedCallLogged(t, rec, gateway.StartRequest{AccountID: "acct-1"}, 1500*time.Millisecond, 400*time.Millisecond, book.logger())
	got := book.records(notRecorded)
	if len(got) == 0 {
		t.Fatal("no lost usage was logged")
	}
	last := got[len(got)-1]
	key, _ := last["source_key"].(string)
	if last["account"] != "acct-1" || !strings.HasPrefix(key, "voice/") || !strings.HasSuffix(key, "/0") {
		t.Fatalf("last record %v, want the account and the key of the pending segment 0", last)
	}
	if last["unrecorded_seconds"] != float64(2) {
		t.Fatalf("last record %v, want unrecorded_seconds 2: all of a 1.5 s call, not only the pending segment", last)
	}
	if last["outcome"] != "failed" {
		t.Fatalf("last record %v, want outcome failed for a write the store refused", last)
	}
}

// hangingRecorder answers no write until its context ends.
type hangingRecorder struct{}

func (hangingRecorder) RecordCall(ctx context.Context, _ gateway.FinishedCall) error {
	<-ctx.Done()
	return ctx.Err()
}

// A write the shutdown cuts may have landed: it is logged as of unknown outcome, not as lost. A session that does not end in time is named
// by the key of its call, so that its usage can be found.
func TestAShutdownLogsACutWriteAsUnknownAndNamesTheCallThatDidNotEnd(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	book := &logBook{}
	theCall := &peopleCall{call: &call{done: make(chan struct{})}, people: make(chan int, 4)}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: stuckSTT{}, TTS: inf, StopTimeout: 500 * time.Millisecond,
		Grace: time.Minute, JoinTimeout: time.Minute, CallRecorder: hangingRecorder{}, SegmentEvery: 100 * time.Millisecond, Log: book.logger(),
		NewTransport: func(string) voice.Transport { return theCall },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	if _, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok", AccountID: "acct-1"}); err != nil {
		t.Fatal(err)
	}
	theCall.people <- 1
	time.Sleep(300 * time.Millisecond) // the ticker's write hangs
	g.Close()
	cut := book.records(notRecorded)
	if len(cut) == 0 || cut[0]["outcome"] != "unknown" || cut[0]["account"] != "acct-1" {
		t.Fatalf("records of the cut write %v, want one with outcome unknown and the account", cut)
	}
	key, _ := cut[0]["source_key"].(string)
	late := book.records("voice session did not end in time; it is left to wind down")
	if len(late) == 0 || key == "" || late[0]["source_key"] != strings.TrimSuffix(key, "/0") {
		t.Fatalf("the session that did not end is logged as %v, want the key of its call %q", late, strings.TrimSuffix(key, "/0"))
	}
}
