// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice_test

import (
	"context"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

// peopleCall is a call that also reports how many people are in it.
type peopleCall struct {
	*callFake
	people chan int
}

func newPeopleCall() *peopleCall {
	return &peopleCall{callFake: newCall(), people: make(chan int, 8)}
}

func (c *peopleCall) People() <-chan int { return c.people }

// session starts a session on a call with the given timings and returns what Run returned.
func startPeopleSession(t *testing.T, call *peopleCall, grace, joinTimeout time.Duration) (cancel context.CancelFunc, done <-chan error, started time.Time) {
	t.Helper()
	env := protocoltest.Start(t)
	conn := env.Connect(protocoltest.NewPrincipal("par_alice", "acct_1"))
	conv, err := conn.Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	gw := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	sess := &voice.Session{Conversation: conv, STT: gw, TTS: gw, Transport: call, Grace: grace, JoinTimeout: joinTimeout}
	ctx, cancelFn := context.WithCancel(env.Context())
	out := make(chan error, 1)
	started = time.Now()
	go func() { out <- sess.Run(ctx) }()
	t.Cleanup(cancelFn)
	return cancelFn, out, started
}

func TestTheSessionEndsWhenThePersonHasLeftForLongerThanTheGrace(t *testing.T) {
	call := newPeopleCall()
	_, done, _ := startPeopleSession(t, call, 300*time.Millisecond, time.Minute)
	call.people <- 1
	time.Sleep(100 * time.Millisecond)
	left := time.Now()
	call.people <- 0
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the session ended with %v", err)
		}
		if took := time.Since(left); took < 250*time.Millisecond {
			t.Errorf("the session ended after %v, before the grace of 300 ms", took)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the session did not end after the person left")
	}
}

func TestAPersonWhoComesBackWithinTheGraceKeepsTheSession(t *testing.T) {
	call := newPeopleCall()
	cancel, done, _ := startPeopleSession(t, call, 400*time.Millisecond, time.Minute)
	call.people <- 1
	call.people <- 0
	time.Sleep(150 * time.Millisecond)
	call.people <- 1 // back in time
	select {
	case err := <-done:
		t.Fatalf("the session ended (%v) although the person came back", err)
	case <-time.After(900 * time.Millisecond): // longer than the grace
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("the session ended with %v", err)
	}
}

func TestTheSessionEndsWhenNobodyEverJoins(t *testing.T) {
	call := newPeopleCall()
	_, done, started := startPeopleSession(t, call, time.Minute, 300*time.Millisecond)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the session ended with %v", err)
		}
		if took := time.Since(started); took < 250*time.Millisecond {
			t.Errorf("the session ended after %v, before the join timeout", took)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the session waited for ever for a person who never came")
	}
}

func TestAPersonWhoJoinsInTimeCancelsTheJoinTimeout(t *testing.T) {
	call := newPeopleCall()
	cancel, done, _ := startPeopleSession(t, call, time.Minute, 300*time.Millisecond)
	call.people <- 1
	select {
	case err := <-done:
		t.Fatalf("the session ended (%v) although a person is in the call", err)
	case <-time.After(700 * time.Millisecond):
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("the session ended with %v", err)
	}
}

func TestACallThatDoesNotReportPeopleRunsUntilItEnds(t *testing.T) {
	// The existing transports and tests do not report presence: nothing ends their session early.
	env := protocoltest.Start(t)
	conn := env.Connect(protocoltest.NewPrincipal("par_alice", "acct_1"))
	conv, _ := conn.Start(env.Context(), "mock", "Call")
	fake := inferencetest.New(t, "secret")
	gw := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	call := newCall()
	sess := &voice.Session{Conversation: conv, STT: gw, TTS: gw, Transport: call, Grace: 50 * time.Millisecond, JoinTimeout: 50 * time.Millisecond}
	ctx, cancel := context.WithCancel(env.Context())
	done := make(chan error, 1)
	go func() { done <- sess.Run(ctx) }()
	select {
	case err := <-done:
		t.Fatalf("the session ended (%v) on a call that reports no presence", err)
	case <-time.After(400 * time.Millisecond):
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("the session ended with %v", err)
	}
}

// The length of a call is what a person was in it: from the first person who came to the last one who left, never the grace that
// waited for a return, and never a call nobody joined.
func TestTheLengthOfACallIsTheTimeAPersonWasInIt(t *testing.T) {
	call := newPeopleCall()
	sess, done := startMeasuredSession(t, call, 300*time.Millisecond, time.Minute)
	call.people <- 1
	time.Sleep(400 * time.Millisecond)
	call.people <- 0
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := sess.Length()
	if got < 350*time.Millisecond || got > 650*time.Millisecond {
		t.Fatalf("length %v, want about 400 ms: the person's time without the 300 ms grace", got)
	}
}

func TestACallNobodyJoinedHasNoLength(t *testing.T) {
	call := newPeopleCall()
	sess, done := startMeasuredSession(t, call, time.Minute, 200*time.Millisecond)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := sess.Length(); got != 0 {
		t.Fatalf("length %v, want 0 for a call nobody joined", got)
	}
}

func TestAPersonWhoLeftAndCameBackIsCountedForTheWholeTimeTheyWereIn(t *testing.T) {
	call := newPeopleCall()
	sess, done := startMeasuredSession(t, call, 500*time.Millisecond, time.Minute)
	call.people <- 1
	time.Sleep(200 * time.Millisecond)
	call.people <- 0
	time.Sleep(100 * time.Millisecond)
	call.people <- 1
	time.Sleep(200 * time.Millisecond)
	call.people <- 0
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := sess.Length()
	if got < 350*time.Millisecond || got > 650*time.Millisecond {
		t.Fatalf("length %v, want about 400 ms (200 + 200): the 100 ms the person was away are not counted", got)
	}
}

func startMeasuredSession(t *testing.T, call *peopleCall, grace, joinTimeout time.Duration) (*voice.Session, <-chan error) {
	t.Helper()
	env := protocoltest.Start(t)
	conn := env.Connect(protocoltest.NewPrincipal("par_alice", "acct_1"))
	conv, err := conn.Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	gw := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	sess := &voice.Session{Conversation: conv, STT: gw, TTS: gw, Transport: call, Grace: grace, JoinTimeout: joinTimeout}
	ctx, cancel := context.WithCancel(env.Context())
	out := make(chan error, 1)
	go func() { out <- sess.Run(ctx) }()
	t.Cleanup(cancel)
	return sess, out
}
