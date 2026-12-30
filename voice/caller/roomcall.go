// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
)

// RoomCall is a SharedCallGateway for a call of two people in the room of a voice gateway session (WebRTC, LiveKit): the session is
// started as usual, and the other person joins its room as a second participant, with a token of its own for the identity
// other-<session>. The phone lab (voice/phonelab) is the other SharedCallGateway, over SIP.
//
// What differs from the phone lab: the assistant is in the room from the start, so there are no lines before it and no lines after it
// was sent away (a call block with Before or After is ErrInvalidCall), and the notice is not spoken (it is only checked as required by
// the call block). Dismiss lets the other person leave and stops the session. The other person speaks during the call (OtherSpeaker).
type RoomCall struct {
	// Gateway starts and stops the sessions (HTTPGateway).
	Gateway Gateway
	// Token mints a LiveKit token that lets identity join room, with the LiveKit key of the harness.
	Token func(room, identity string) (string, error)
	// NewPerson makes the other person's end of the room.
	NewPerson func() Person

	mu     sync.Mutex
	others map[string]*roomOther
}

type roomOther struct {
	// op serializes Dismiss and Stop of one call, so that the session is stopped once when they race. Lock order: op, then RoomCall.mu.
	op      sync.Mutex
	person  Person // nil when it has left; guarded by RoomCall.mu
	stopped bool   // the session was stopped by Dismiss; guarded by op
	gone    bool   // Stop has run; guarded by op
}

var (
	_ SharedCallGateway = (*RoomCall)(nil)
	_ OtherSpeaker      = (*RoomCall)(nil)
	_ TimingsGateway    = (*RoomCall)(nil)
)

// Start implements Gateway: a call of one is the gateway's own.
func (g *RoomCall) Start(ctx context.Context, r gateway.StartRequest) (gateway.StartResponse, error) {
	return g.Gateway.Start(ctx, r)
}

// StartShared implements SharedCallGateway. It returns when the other person is in the room. A call that cannot be made leaves nothing
// behind: the other person leaves and the session is stopped.
func (g *RoomCall) StartShared(ctx context.Context, r StartRequest) (gateway.StartResponse, error) {
	if r.Call == nil {
		return gateway.StartResponse{}, errors.New("caller: a room call needs the call block")
	}
	if len(r.Call.Before) > 0 || len(r.Call.After) > 0 {
		return gateway.StartResponse{}, fmt.Errorf("%w: on a WebRTC call the assistant is in the room from the start, so there are no lines before or after it", ErrInvalidCall)
	}
	s, err := g.Gateway.Start(ctx, gateway.StartRequest{
		ConversationID: r.ConversationID, RobotelosToken: r.RobotelosToken, Language: r.Language,
		RobotelosURL: r.RobotelosURL, RobotelosTransport: r.RobotelosTransport,
	})
	if err != nil {
		return gateway.StartResponse{}, err
	}
	p, err := g.join(ctx, s)
	if err != nil {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return gateway.StartResponse{}, errors.Join(err, g.Gateway.Stop(stopCtx, s.ID))
	}
	g.mu.Lock()
	if g.others == nil {
		g.others = map[string]*roomOther{}
	}
	g.others[s.ID] = &roomOther{person: p}
	g.mu.Unlock()
	return s, nil
}

// join brings the other person into the room of the session.
func (g *RoomCall) join(ctx context.Context, s gateway.StartResponse) (Person, error) {
	token, err := g.Token(s.Room, "other-"+s.ID)
	if err != nil {
		return nil, fmt.Errorf("caller: the token of the other person: %w", err)
	}
	p := g.NewPerson()
	if err := p.Join(ctx, s.LiveKitURL, token); err != nil {
		_ = p.Leave()
		return nil, fmt.Errorf("caller: the other person could not join: %w", err)
	}
	return p, nil
}

// SpeakOther implements OtherSpeaker.
func (g *RoomCall) SpeakOther(ctx context.Context, id string, pcm []int16) error {
	g.mu.Lock()
	o := g.others[id]
	var p Person
	if o != nil {
		p = o.person
	}
	g.mu.Unlock()
	if p == nil {
		return errors.New("caller: the other person is not in this call")
	}
	if err := p.Speak(ctx, pcm); err != nil {
		return fmt.Errorf("caller: the other person speaks: %w", err)
	}
	return nil
}

// Dismiss implements SharedCallGateway: the other person leaves and the session stops. A Stop after it does not stop it again.
func (g *RoomCall) Dismiss(ctx context.Context, id string) error {
	g.mu.Lock()
	o := g.others[id]
	g.mu.Unlock()
	if o == nil {
		return ErrNotDismissible
	}
	o.op.Lock()
	defer o.op.Unlock()
	if o.gone || o.stopped {
		return ErrNotDismissible
	}
	leaveErr := g.leave(o)
	if err := g.Gateway.Stop(ctx, id); err != nil {
		return errors.Join(leaveErr, err)
	}
	o.stopped = true
	return leaveErr
}

// leave lets the other person of o leave, if it is still in the room. The caller holds o.op.
func (g *RoomCall) leave(o *roomOther) error {
	g.mu.Lock()
	p := o.person
	o.person = nil
	g.mu.Unlock()
	if p == nil {
		return nil
	}
	return p.Leave()
}

// Stop implements Gateway: the other person leaves, then the session is stopped, unless Dismiss stopped it. A Stop that races a
// Dismiss waits for it, so the session is stopped once.
func (g *RoomCall) Stop(ctx context.Context, id string) error {
	g.mu.Lock()
	o := g.others[id]
	delete(g.others, id)
	g.mu.Unlock()
	if o == nil {
		return g.Gateway.Stop(ctx, id)
	}
	o.op.Lock()
	defer o.op.Unlock()
	o.gone = true
	leaveErr := g.leave(o)
	if o.stopped {
		return leaveErr
	}
	return errors.Join(leaveErr, g.Gateway.Stop(ctx, id))
}

// Timings implements TimingsGateway with the gateway's stages, when it has them.
func (g *RoomCall) Timings(ctx context.Context, id string) ([]voice.Stages, error) {
	tg, ok := g.Gateway.(TimingsGateway)
	if !ok {
		return nil, errors.New("caller: the gateway does not give the stages")
	}
	return tg.Timings(ctx, id)
}
