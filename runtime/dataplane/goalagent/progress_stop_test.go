// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// stuckBus blocks in Publish until released and ignores the context, like a send that hangs. It hands the context of the
// call out, so the test can see whether the line was cancelled.
type stuckBus struct {
	entered chan context.Context
	release chan struct{}
}

func (b stuckBus) Publish(ctx context.Context, _ string, _ protocol.EphemeralFrame) error {
	b.entered <- ctx
	<-b.release
	return nil
}

func (stuckBus) Subscribe(ctx context.Context, _ func(string, protocol.EphemeralFrame)) error {
	<-ctx.Done()
	return nil
}

func stuckEmitter(t *testing.T) (*ProgressEmitter, stuckBus) {
	t.Helper()
	pres := memstore.NewPresence(time.Now)
	if err := pres.Touch(context.Background(), store.Listener{
		AccountID: "a", ConversationID: "c", ConnectionID: "x", Ephemeral: true,
	}, time.Minute); err != nil {
		t.Fatal(err)
	}
	bus := stuckBus{entered: make(chan context.Context, 1), release: make(chan struct{})}
	t.Cleanup(func() { close(bus.release) })
	g := gate{release: make(chan struct{})}
	close(g.release)
	return &ProgressEmitter{
		Narrator:  &narrator.Narrator{Model: g},
		Publisher: server.EphemeralPublisher{Presence: pres, Bus: bus, Origin: "engine"},
		Timeout:   time.Minute,
	}, bus
}

// A line stuck in its send holds the emitter's lock. Stop must still return within its bound, cancel the line and not wait
// for it any further.
func TestStopReturnsWithinItsBoundWhileALineIsStuckInItsSend(t *testing.T) {
	e, bus := stuckEmitter(t)
	if _, err := e.Invoke(context.Background(), runProgressCall("r1", "g/step1")); err != nil {
		t.Fatal(err)
	}
	var lineCtx context.Context
	select {
	case lineCtx = <-bus.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the line never reached the bus")
	}
	start := time.Now()
	if e.Stop(200 * time.Millisecond) {
		t.Error("Stop reported that every line ended, but one is stuck")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("Stop took %s with a bound of 200ms", took)
	}
	select {
	case <-lineCtx.Done():
	case <-time.After(time.Second):
		t.Error("the stuck line was not cancelled when Stop gave up")
	}
}

// After Stop no new line is started: the work loop has ended and the bus is about to close.
func TestStopRefusesNewLines(t *testing.T) {
	e, bus := stuckEmitter(t)
	if !e.Stop(time.Second) {
		t.Fatal("Stop with nothing in flight must report that everything ended")
	}
	out, err := e.Invoke(context.Background(), runProgressCall("r1", "g/step1"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "stopping") {
		t.Errorf("a line after Stop = %s, want it skipped as stopping", out)
	}
	select {
	case <-bus.entered:
		t.Error("a line was sent after Stop")
	case <-time.After(100 * time.Millisecond):
	}
}

// A process without an emitter has no line to wait for: Stop on a nil emitter reports that everything ended, at once.
func TestStopOnANilEmitterReportsThatEverythingEnded(t *testing.T) {
	var e *ProgressEmitter
	start := time.Now()
	if !e.Stop(time.Minute) {
		t.Error("Stop on a nil emitter reported a line that did not end")
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("Stop on a nil emitter waited %s", took)
	}
}

// Lines that end within the bound are waited for, and Stop reports it.
func TestStopWaitsForLinesThatEndInTime(t *testing.T) {
	g := gate{release: make(chan struct{})}
	e, out := newEmitter(t, g)
	if _, err := e.Invoke(context.Background(), runProgressCall("r1", "g/step1")); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, func() { close(g.release) })
	if !e.Stop(5 * time.Second) {
		t.Fatal("Stop gave up on a line that ended in time")
	}
	deadline := time.Now().Add(2 * time.Second)
	for out.count() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if out.count() != 1 {
		t.Errorf("%d lines, want 1", out.count())
	}
}
