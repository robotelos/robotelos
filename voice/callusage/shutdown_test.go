// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package callusage

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/usagestore"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
)

// blockingStore answers no write: each one hangs until its context ends. It counts the writes that are still in flight.
type blockingStore struct {
	began    chan struct{}
	once     sync.Once
	inFlight atomic.Int32
	writes   atomic.Int32
}

func (s *blockingStore) Insert(ctx context.Context, _ usagestore.Row) (bool, error) {
	s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	s.writes.Add(1)
	s.once.Do(func() { close(s.began) })
	<-ctx.Done()
	return false, ctx.Err()
}

// A segment write the ticker began before Close must end before Close returns: the gateway closes the usage pool right after Close, so a
// write still running then would run on a closed pool, and the shutdown would not be bounded by the stop timeout. The cancellation of
// the session alone must not stop it (TestAWriteOutlivesTheContextOfTheSession); the shutdown's bound must.
func TestAWriteTheTickerBeganEndsWithinTheShutdown(t *testing.T) {
	store := &blockingStore{began: make(chan struct{})}
	theCall := &peopleCall{done: make(chan struct{}), people: make(chan int, 4)}
	const stop = 600 * time.Millisecond
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: stuckSTT{}, StopTimeout: stop,
		Grace: time.Minute, JoinTimeout: time.Minute, CallRecorder: newRecorder(store, 3, 10*time.Millisecond), SegmentEvery: 100 * time.Millisecond,
		NewTransport: func(string) voice.Transport { return theCall },
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			return idleConversation{}, nopCloser{}, nil
		},
	})
	if _, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: "c", RobotelosToken: "tok", AccountID: "acct-1"}); err != nil {
		t.Fatal(err)
	}
	theCall.people <- 1
	select {
	case <-store.began:
	case <-time.After(5 * time.Second):
		t.Fatal("the ticker wrote no segment")
	}
	began := time.Now()
	g.Close()
	took := time.Since(began)
	if n := store.inFlight.Load(); n != 0 {
		t.Fatalf("%d usage writes still run after Close returned (after %v): they would run on a closed pool", n, took)
	}
	if took > stop+300*time.Millisecond {
		t.Fatalf("Close took %v, want it within the stop timeout of %v", took, stop)
	}
	writes := store.writes.Load()
	time.Sleep(300 * time.Millisecond)
	if after := store.writes.Load(); after != writes {
		t.Fatalf("%d usage writes began after Close returned", after-writes)
	}
}

type peopleCall struct {
	done   chan struct{}
	once   sync.Once
	people chan int
}

func (*peopleCall) Join(context.Context) error      { return nil }
func (*peopleCall) SetAudioHandler(func([]int16))   {}
func (*peopleCall) Play([]int16) error              { return nil }
func (*peopleCall) Interrupt()                      {}
func (*peopleCall) SendCaption(voice.Caption) error { return nil }
func (c *peopleCall) Done() <-chan struct{}         { return c.done }
func (c *peopleCall) Close() error                  { c.once.Do(func() { close(c.done) }); return nil }
func (c *peopleCall) People() <-chan int            { return c.people }

type idleConversation struct{ voice.Conversation }

func (idleConversation) Send(context.Context, string, ...robotelos.SendOption) error { return nil }
func (idleConversation) Next(ctx context.Context) (client.Message, error) {
	<-ctx.Done()
	return client.Message{}, ctx.Err()
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

type stuckSTT struct{}

func (stuckSTT) Open(context.Context, voice.STTOptions) (voice.STTStream, error) {
	return &stuckStream{ch: make(chan voice.Transcript)}, nil
}

type stuckStream struct{ ch chan voice.Transcript }

func (*stuckStream) Write([]int16) error                    { return nil }
func (s *stuckStream) Transcripts() <-chan voice.Transcript { return s.ch }
func (*stuckStream) Close() error                           { return nil }

// The shutdown's cut ends a write that is running and refuses one that has not begun; the error says so, so the gateway can log the
// outcome as unknown. Only that cause counts: a plain cancellation, the end of the session, does not stop the write.
func TestTheShutdownsCutEndsAWriteThatTheEndOfTheSessionDoesNot(t *testing.T) {
	ctx, cut := context.WithCancelCause(context.Background())
	store := &blockingStore{began: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- newRecorder(store, 3, time.Millisecond).RecordCall(ctx, call()) }()
	<-store.began
	cut(gateway.ErrUsageBound)
	select {
	case err := <-done:
		if !errors.Is(err, gateway.ErrUsageBound) {
			t.Fatalf("the cut write returned %v, want gateway.ErrUsageBound", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the shutdown's cut did not end the write")
	}
	if n := store.writes.Load(); n != 1 {
		t.Fatalf("%d attempts, want the cut to stop the retries after the first", n)
	}
	if err := newRecorder(store, 3, time.Millisecond).RecordCall(ctx, call()); !errors.Is(err, gateway.ErrUsageBound) || store.writes.Load() != 1 {
		t.Fatalf("a write after the cut: %v, %d attempts; want refused without a write", err, store.writes.Load())
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	s := &fakeStore{}
	if err := newRecorder(s, 1, time.Millisecond).RecordCall(ended, call()); err != nil || len(s.rows) != 1 {
		t.Fatalf("a session's cancellation stopped the write: %v, %d rows", err, len(s.rows))
	}
}
