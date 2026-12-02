// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package datalane_test

import (
	"context"
	"errors"
	"testing"
	"time"

	lksdk "github.com/livekit/server-sdk-go/v2"

	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/voice/datalane"
)

func packet(topic, payload string) *lksdk.UserDataPacket {
	return &lksdk.UserDataPacket{Topic: topic, Payload: []byte(payload)}
}

func recvNow(t *testing.T, l *datalane.Lane) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	b, err := l.Recv(ctx)
	return string(b), err
}

// What a lane believes is the sender identity that the LiveKit server sets, and the topic. Nothing
// from anybody else gets in, however well formed it is.
func TestALaneAcceptsPacketsOfItsPeerOnTheLaneTopicOnly(t *testing.T) {
	r := datalane.NewRouter()
	l := r.Expect("customer")
	r.OnDataPacket(packet(datalane.Topic, "from the customer"), lksdk.DataReceiveParams{SenderIdentity: "customer"})
	r.OnDataPacket(packet(datalane.Topic, "from mallory"), lksdk.DataReceiveParams{SenderIdentity: "mallory"})
	r.OnDataPacket(packet("lk.chat", "on another topic"), lksdk.DataReceiveParams{SenderIdentity: "customer"})

	if got, err := recvNow(t, l); err != nil || got != "from the customer" {
		t.Fatalf("first packet = %q, %v", got, err)
	}
	if got, err := recvNow(t, l); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a packet that should have been dropped arrived: %q, %v", got, err)
	}
	if _, ok := r.Peers()["mallory"]; ok {
		t.Error("a participant nobody expected has a lane")
	}
}

// A customer that leaves the room and comes back (a dropped network) is a new connection to the
// protocol: the old lane ends, and Expect gives the next one a fresh lane.
func TestALaneEndsWhenItsPeerLeavesAndTheNextConnectionGetsAFreshOne(t *testing.T) {
	r := datalane.NewRouter()
	first := r.Expect("customer")
	r.OnParticipantGone("customer")
	if _, err := recvNow(t, first); !errors.Is(err, transport.ErrClosed) {
		t.Fatalf("after the peer left: %v", err)
	}
	if err := first.Send(t.Context(), []byte("x")); !errors.Is(err, transport.ErrClosed) {
		t.Errorf("Send on the ended lane = %v", err)
	}
	second := r.Expect("customer")
	if second == first {
		t.Fatal("Expect returned the ended lane")
	}
	r.OnDataPacket(packet(datalane.Topic, "again"), lksdk.DataReceiveParams{SenderIdentity: "customer"})
	if got, err := recvNow(t, second); err != nil || got != "again" {
		t.Errorf("the fresh lane got %q, %v", got, err)
	}
	// While a lane lives, Expect returns that lane.
	if r.Expect("customer") != second {
		t.Error("Expect made a second lane for a peer that has one")
	}
}

// A reader that falls a thousand packets behind has lost the thread: the lane ends, so that the
// connection above it ends and the client resumes, instead of the queue growing without limit.
func TestAPeerThatOutrunsItsReaderEndsItsLane(t *testing.T) {
	r := datalane.NewRouter()
	l := r.Expect("customer")
	for range 5000 {
		r.OnDataPacket(packet(datalane.Topic, "x"), lksdk.DataReceiveParams{SenderIdentity: "customer"})
	}
	var err error
	for range 5000 {
		if _, err = l.Recv(t.Context()); err != nil {
			break
		}
	}
	if !errors.Is(err, transport.ErrClosed) {
		t.Errorf("the lane of a reader that fell behind: %v, want it ended", err)
	}
}

func TestSendNeedsAttachedRouterAndRespectsTheLimit(t *testing.T) {
	r := datalane.NewRouter()
	l := r.Expect("customer")
	if err := l.Send(t.Context(), []byte("x")); err == nil {
		t.Error("a packet was sent before the router was attached to a room")
	}
	pub := &recordingPublisher{}
	r.Attach(pub)
	if err := l.Send(t.Context(), make([]byte, datalane.MaxPacket+1)); err == nil {
		t.Error("a packet above the limit was sent")
	}
	if err := l.Send(t.Context(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if len(pub.sent) != 1 || string(pub.sent[0]) != "hello" || len(pub.dest) != 1 || pub.dest[0] != "customer" || pub.topic != datalane.Topic {
		t.Errorf("published %q to %v on %q want hello, to the customer only, on the lane topic", pub.sent, pub.dest, pub.topic)
	}
}

type recordingPublisher struct {
	sent  [][]byte
	dest  []string
	topic string
}

func (p *recordingPublisher) Publish(payload []byte, topic string, destinations []string) error {
	p.sent = append(p.sent, payload)
	p.dest, p.topic = destinations, topic
	return nil
}
