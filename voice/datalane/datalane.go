// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package datalane is a lane (protocol/transport/lane) over the reliable data packets of a LiveKit
// room: the way a customer whose only connection is the room speaks the conversation protocol,
// to the voice gateway that bridges it to the Robotelos server.
//
// What a lane trusts is the sender identity that the LiveKit server sets on every packet, never
// anything in a payload. A Router hands out one Lane per expected peer; a packet from any other
// participant, on any topic, is dropped. Packets to a peer are addressed to that identity only,
// so no one else in the room sees them.
//
// The limit of a reliable packet is about 15 KiB (LiveKit documentation); MaxPacket keeps a margin
// for the routing headers.
package datalane

import (
	"context"
	"errors"
	"fmt"
	"sync"

	lksdk "github.com/livekit/server-sdk-go/v2"

	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/lane"
)

// Topic of the packets of the lane.
const Topic = "robotelos.lane"

// MaxPacket is the largest packet a Lane sends.
const MaxPacket = 14 * 1024

// queueLength bounds the packets waiting for a reader; a peer that outruns its reader breaks the
// connection (the lane is then over and the client resumes) instead of growing without limit.
const queueLength = 1024

// Publisher sends a reliable data packet with a topic to the named participants only. Participant
// adapts the local participant of a joined room.
type Publisher interface {
	Publish(payload []byte, topic string, destinations []string) error
}

type participant struct{ lp *lksdk.LocalParticipant }

// Participant is the Publisher of a joined room.
func Participant(lp *lksdk.LocalParticipant) Publisher { return participant{lp} }

func (p participant) Publish(payload []byte, topic string, destinations []string) error {
	if err := p.lp.PublishDataPacket(lksdk.UserData(payload),
		lksdk.WithDataPublishReliable(true), lksdk.WithDataPublishTopic(topic), lksdk.WithDataPublishDestination(destinations)); err != nil {
		return fmt.Errorf("publish a data packet: %w", err)
	}
	return nil
}

// Router connects the callbacks of one room to the lanes of its peers.
type Router struct {
	mu    sync.Mutex
	lanes map[string]*Lane
	pub   Publisher
}

// NewRouter returns a router that has no peers yet.
func NewRouter() *Router { return &Router{lanes: map[string]*Lane{}} }

// Attach says where to publish; call it once the room is joined.
func (r *Router) Attach(p Publisher) {
	r.mu.Lock()
	r.pub = p
	r.mu.Unlock()
}

// Expect returns the lane to the participant with this identity, and only to them. It can be
// called before the participant has joined: their first packets are queued.
func (r *Router) Expect(peer string) *Lane {
	r.mu.Lock()
	defer r.mu.Unlock()
	if l, ok := r.lanes[peer]; ok && !l.ended() {
		return l
	}
	l := &Lane{r: r, peer: peer, in: make(chan []byte, queueLength), done: make(chan struct{})}
	r.lanes[peer] = l
	return l
}

// Peers lists the identities that have a lane.
func (r *Router) Peers() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]bool, len(r.lanes))
	for id := range r.lanes {
		out[id] = true
	}
	return out
}

// OnDataPacket is the room's ParticipantCallback.OnDataPacket.
func (r *Router) OnDataPacket(d lksdk.DataPacket, params lksdk.DataReceiveParams) {
	up, ok := d.(*lksdk.UserDataPacket)
	if !ok || up.Topic != Topic {
		return
	}
	r.mu.Lock()
	l := r.lanes[params.SenderIdentity]
	r.mu.Unlock()
	if l == nil {
		return // not a peer this router expects
	}
	l.deliver(up.Payload)
}

// OnParticipantDisconnected is the room's RoomCallback.OnParticipantDisconnected: a peer that left
// ends its lane.
func (r *Router) OnParticipantDisconnected(rp *lksdk.RemoteParticipant) {
	r.OnParticipantGone(rp.Identity())
}

// OnParticipantGone ends the lane of a peer that is no longer in the room. The next connection of
// that peer gets a fresh lane from Expect.
func (r *Router) OnParticipantGone(identity string) {
	r.mu.Lock()
	l := r.lanes[identity]
	r.mu.Unlock()
	if l != nil {
		_ = l.Close()
	}
}

// Lane is the lane to one peer. It implements lane.Lane.
type Lane struct {
	r    *Router
	peer string
	in   chan []byte
	done chan struct{}
	once sync.Once
}

var _ lane.Lane = (*Lane)(nil)

func (l *Lane) ended() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// MaxPacket implements lane.Lane.
func (l *Lane) MaxPacket() int { return MaxPacket }

func (l *Lane) deliver(p []byte) {
	select {
	case <-l.done:
		return
	default:
	}
	select {
	case l.in <- append([]byte(nil), p...):
	default:
		// A reader that is a thousand packets behind has lost the thread; end the lane so that the
		// connection above it ends and the client resumes.
		_ = l.Close()
	}
}

// Send implements lane.Lane.
func (l *Lane) Send(ctx context.Context, packet []byte) error {
	select {
	case <-l.done:
		return transport.ErrClosed
	default:
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("datalane: %w", err)
	}
	if len(packet) > MaxPacket {
		return fmt.Errorf("datalane: a packet of %d bytes is above the limit of %d", len(packet), MaxPacket)
	}
	l.r.mu.Lock()
	pub := l.r.pub
	l.r.mu.Unlock()
	if pub == nil {
		return errors.New("datalane: the router is not attached to a room")
	}
	if err := pub.Publish(packet, Topic, []string{l.peer}); err != nil {
		return fmt.Errorf("datalane: publish to %s: %w", l.peer, err)
	}
	return nil
}

// Recv implements lane.Lane.
func (l *Lane) Recv(ctx context.Context) ([]byte, error) {
	select {
	case p := <-l.in:
		return p, nil
	default:
	}
	select {
	case p := <-l.in:
		return p, nil
	case <-l.done:
		select {
		case p := <-l.in:
			return p, nil
		default:
			return nil, transport.ErrClosed
		}
	case <-ctx.Done():
		return nil, fmt.Errorf("datalane: %w", ctx.Err())
	}
}

// Close implements lane.Lane. It does not tell the peer; the connection above sends its close
// packet before it closes the lane.
func (l *Lane) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}
