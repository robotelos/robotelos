// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/rtp"
)

// memProvider is a Provider on the in-memory mixer. Create opens the leg of the assistant, and only Attach makes the
// mixer mix it. It holds one resource.
type memProvider struct {
	*mixer
	// enter puts the assistant on a transport.
	enter func(ctx context.Context, conn socket, peer netip.AddrPort) (voice.Transport, error)
	conn  socket
	peer  netip.AddrPort
}

var errNoResource = errors.New("no such resource")

func (p *memProvider) Create(_ context.Context, id string) error {
	receive, peer, err := p.openLeg(legX, 1)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.id, p.conn, p.peer = id, receive[0].(socket), peer
	return nil
}

func (p *memProvider) Transport(ctx context.Context, _ string) (voice.Transport, error) {
	return p.enter(ctx, p.conn, p.peer)
}

func (p *memProvider) Attach(_ context.Context, _, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id != p.id || p.state.removes > 0 {
		return errNoResource
	}
	p.state.attaches++
	p.attachedAt = p.state.frame
	return nil
}

// Members are the two people, and the assistant from its attach to its removal.
func (p *memProvider) Members(context.Context, string) ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	members := []string{"person a", "person b"}
	if p.state.attached() {
		members = append(members, p.id)
	}
	return members, nil
}

// Exists is true from Create on, before the resource is in the call.
func (p *memProvider) Exists(_ context.Context, id string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return (id == p.id && p.state.removes == 0 || p.wrong.existsForever) && !p.wrong.existsNever, nil
}

// memVoice gives a memTransport the rest of a voice.Transport, which no case uses.
type memVoice struct{ AudioTransport }

func (memVoice) Join(context.Context) error      { return nil }
func (memVoice) Interrupt()                      {}
func (memVoice) SendCaption(voice.Caption) error { return nil }
func (memVoice) Done() <-chan struct{}           { return nil }
func (memVoice) Close() error                    { return nil }

// memParticipation is a call in virtual time. The assistant is on a memTransport.
func memParticipation(m *mixer) ParticipationCall {
	join := joinMem(m, transportFault{})
	return participationOn(m, func(ctx context.Context, conn socket, peer netip.AddrPort) (voice.Transport, error) {
		transport, err := join(ctx, conn, peer)
		return memVoice{transport}, err
	})
}

// nativeParticipation is a call on real sockets. The assistant is on the transport of the product.
func nativeParticipation(m *mixer) ParticipationCall {
	return participationOn(m, func(ctx context.Context, conn socket, peer netip.AddrPort) (voice.Transport, error) {
		transport, err := rtp.New(conn.(*net.UDPConn), peer)
		if err != nil {
			return nil, err
		}
		err = transport.Join(ctx)
		return transport, err
	})
}

func participationOn(m *mixer, enter func(context.Context, socket, netip.AddrPort) (voice.Transport, error)) ParticipationCall {
	return ParticipationCall{A: m.people[0], B: m.people[1], Bridge: "bridge", Provider: &memProvider{mixer: m, enter: enter}}
}
