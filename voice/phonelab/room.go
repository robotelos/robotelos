// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/asterisk"
	"github.com/robotelos/robotelos/voice/participation"
	"github.com/robotelos/robotelos/voice/rtp"
)

// Room is the mixing bridge of one call.
type Room interface {
	participation.BridgeAttachment
	// Open makes the bridge and returns its name. The room stays open after ctx has ended.
	Open(ctx context.Context) (string, error)
	// Admit waits for the next person who calls the room and puts them into the bridge.
	Admit(ctx context.Context) error
	// Create makes a media leg that is not in the bridge yet, and Transport its audio.
	Create(ctx context.Context, id string) error
	Transport(ctx context.Context, id string) (voice.Transport, error)
	// Close hangs up whoever is left and removes the bridge.
	Close(ctx context.Context) error
}

// RoomConfig is how the room reaches Asterisk.
type RoomConfig struct {
	Endpoint       string // ARI with its /ari prefix; plain http only to this machine
	User, Password string
	App            string     // the Stasis application that people who call end up in
	RTPHost        netip.Addr // where Asterisk sends the audio of a media leg
}

type ariRoom struct {
	*asterisk.Client
	cfg    RoomConfig
	bridge string
	events *asterisk.Events
	people chan string
	stop   context.CancelFunc

	mu   sync.Mutex
	in   []string // channels of people
	legs map[string]*net.UDPConn
}

// NewRoom checks the configuration. It asks Asterisk nothing.
func NewRoom(cfg RoomConfig) (Room, error) {
	client, err := asterisk.New(cfg.Endpoint, cfg.User, cfg.Password, cfg.App)
	if err != nil {
		return nil, fmt.Errorf("phonelab: the room: %w", err)
	}
	return &ariRoom{
		Client: client, cfg: cfg,
		bridge: "phone-lab-" + rand.Text(), people: make(chan string, 8), legs: map[string]*net.UDPConn{},
	}, nil
}

// Open implements Room. It listens for callers first, so that none is missed.
func (r *ariRoom) Open(ctx context.Context) (string, error) {
	events, err := r.Events(ctx)
	if err != nil {
		return "", fmt.Errorf("phonelab: listen for callers of the room: %w", err)
	}
	r.events = events
	listening, stop := context.WithCancel(context.WithoutCancel(ctx))
	r.stop = stop
	go r.listen(listening)
	if err := r.CreateBridge(ctx, r.bridge); err != nil {
		return r.bridge, roomError(http.MethodPost, err)
	}
	return r.bridge, nil
}

// roomError says what a request about the room's bridge ran into.
func roomError(method string, err error) error {
	if refused, ok := errors.AsType[*asterisk.StatusError](err); ok {
		return fmt.Errorf("phonelab: the room answered %d to %s bridges: %w", refused.Code, method, err)
	}
	return fmt.Errorf("phonelab: ask the room: %w", err)
}

func (r *ariRoom) listen(ctx context.Context) {
	defer close(r.people)
	for {
		event, err := r.events.Next(ctx)
		if err != nil {
			return
		}
		// Media legs enter the same application, so only SIP channels are people.
		if event.Type != "StasisStart" || !strings.HasPrefix(event.Channel.Name, "PJSIP/") {
			continue
		}
		select {
		case r.people <- event.Channel.ID:
		case <-ctx.Done():
			return
		}
	}
}

// Admit implements Room.
func (r *ariRoom) Admit(ctx context.Context) error {
	select {
	case channel, ok := <-r.people:
		if !ok {
			return errors.New("phonelab: the events of the room have ended")
		}
		r.mu.Lock()
		r.in = append(r.in, channel)
		r.mu.Unlock()
		if err := r.Attach(ctx, r.bridge, channel); err != nil {
			return fmt.Errorf("phonelab: put the person into the room: %w", err)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("phonelab: waiting for the person in the room: %w", ctx.Err())
	}
}

// Create implements Room. The socket comes first, because Asterisk needs its address.
func (r *ariRoom) Create(ctx context.Context, id string) error {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return fmt.Errorf("phonelab: bind the audio of a leg: %w", err)
	}
	r.mu.Lock()
	r.legs[id] = conn
	r.mu.Unlock()
	if err := r.Client.Create(ctx, id, netip.AddrPortFrom(r.cfg.RTPHost, conn.LocalAddr().(*net.UDPAddr).AddrPort().Port())); err != nil {
		return fmt.Errorf("phonelab: create a leg: %w", err)
	}
	return nil
}

// Transport implements Room.
func (r *ariRoom) Transport(ctx context.Context, id string) (voice.Transport, error) {
	r.mu.Lock()
	conn := r.legs[id]
	r.mu.Unlock()
	if conn == nil {
		return nil, errors.New("phonelab: no such leg")
	}
	peer, err := r.Peer(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("phonelab: the audio address of a leg: %w", err)
	}
	transport, err := rtp.New(conn, peer)
	if err != nil {
		return nil, fmt.Errorf("phonelab: the audio of a leg: %w", err)
	}
	return transport, nil
}

// Close implements Room. Everything it removes may be gone already.
func (r *ariRoom) Close(ctx context.Context) error {
	if r.events == nil {
		return nil // never opened
	}
	r.stop()
	_ = r.events.Close()
	r.mu.Lock()
	channels := r.in
	for id, conn := range r.legs {
		_ = conn.Close()
		channels = append(channels, id)
	}
	r.mu.Unlock()
	for channel := range r.people { // arrived, but nobody waited any more
		channels = append(channels, channel)
	}
	var errs []error
	for _, id := range channels {
		errs = append(errs, r.Remove(ctx, id))
	}
	if err := r.DestroyBridge(ctx, r.bridge); err != nil {
		errs = append(errs, roomError(http.MethodDelete, err))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("phonelab: close the room: %w", err)
	}
	return nil
}
