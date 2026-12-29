// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package phonelab runs a spoken call of two people and an assistant over an IMS core, for the end to end suite. It holds the two SIP
// phones, the mixing bridge on Asterisk and the order in which the assistant is let in and sent away.
//
// It is a lab: the room is Asterisk registered as a third subscriber and no conference service of the core, the audio goes straight
// between the phones and Asterisk, and the consents are given by the lab. The phones are voice/softphone.
package phonelab

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/voice/softphone"
)

const (
	phoneRate = softphone.SampleRate // Hz, of PCMU and of the recordings
	frameTime = softphone.FrameDuration
)

// Line is the registration of one phone.
type Line struct {
	Identity string         `json:"identity"`
	Address  netip.AddrPort `json:"address"` // the registered contact
	Route    string         `json:"route"`   // the Service-Route header as received
}

// PhoneConfig is what a phone needs to call the room.
type PhoneConfig struct {
	Proxy netip.AddrPort // the P-CSCF; every request of the phone goes there
	Room  string         // the URI that is called
	Line  Line
	// Sent and Heard get each frame of 20 ms (8 kHz) that the phone sent or received. Neither is called after Hangup.
	Sent, Heard func(at time.Time, pcm []int16)
	// Pressed gets each key that the far end pressed (RFC 4733 telephone-event), once per press. Keys are never given to Heard. It is
	// not called after Hangup.
	Pressed func(at time.Time, digit string)
	// MediaTimeout ends the call when no RTP packet of the far end was accepted for so long, counted from the answer. Duplicate and
	// late packets do not count. The phone then sends BYE itself, and Hangup returns an error that wraps ErrMediaInactive. Zero:
	// never.
	MediaTimeout time.Duration
	Log          *slog.Logger
}

// ErrMediaInactive is wrapped by the error of Hangup when the phone ended the call because the far end sent no media for
// PhoneConfig.MediaTimeout.
var ErrMediaInactive = softphone.ErrMediaInactive

// ErrNoTelephoneEvent is wrapped by the error of SendDTMF when the answer of the far end has no telephone-event (RFC 4733).
var ErrNoTelephoneEvent = softphone.ErrNoTelephoneEvent

// Phone is the phone of one person in the lab: a softphone that calls the room once and speaks 24 kHz speech.
type Phone struct {
	cfg     PhoneConfig
	soft    *softphone.Phone
	invalid error       // why cfg cannot make a softphone
	stopped atomic.Bool // set by Hangup: from then on nothing reaches Sent, Heard or Pressed

	mu      sync.Mutex
	call    *softphone.Call // nil until Dial succeeded
	callID  string          // of the last call that was dialed, also of one that failed
	hungUp  bool
	hangErr error
}

// NewPhone returns a phone that has not dialed. A configuration that softphone refuses makes Dial fail.
func NewPhone(cfg PhoneConfig) *Phone {
	p := &Phone{cfg: cfg}
	var route []string
	if cfg.Line.Route != "" {
		route = []string{cfg.Line.Route}
	}
	p.soft, p.invalid = softphone.New(softphone.Config{
		Bind: cfg.Line.Address, Proxy: cfg.Proxy, Identity: cfg.Line.Identity, Route: route,
		MediaTimeout: cfg.MediaTimeout, Log: cfg.Log, Listener: listener{p: p},
	})
	return p
}

// listener hands the events of the softphone to the PhoneConfig until Hangup.
type listener struct {
	softphone.NopListener
	p *Phone
}

func (l listener) Audio(at time.Time, pcm []int16) {
	if l.p.cfg.Heard != nil && !l.p.stopped.Load() {
		l.p.cfg.Heard(at, pcm)
	}
}

func (l listener) Sent(at time.Time, pcm []int16) {
	if l.p.cfg.Sent != nil && !l.p.stopped.Load() {
		l.p.cfg.Sent(at, pcm)
	}
}

func (l listener) Digit(at time.Time, digit string) {
	if l.p.cfg.Pressed != nil && !l.p.stopped.Load() {
		l.p.cfg.Pressed(at, digit)
	}
}

// CallID is the SIP Call-ID of the call, also after a Dial that failed once the INVITE had one, and after a hang-up while it
// dialed. It is empty before Dial and after a Dial that failed before it had a Call-ID.
func (p *Phone) CallID() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.callID
}

func (p *Phone) current() *softphone.Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.call
}

// Dial calls the room and returns when it has answered and audio flows. A failed Dial leaves nothing behind.
func (p *Phone) Dial(ctx context.Context) error {
	if p.invalid != nil {
		return fmt.Errorf("phonelab: the phone: %w", p.invalid)
	}
	call, err := p.soft.Dial(ctx, p.cfg.Room)
	if err != nil {
		if failed, ok := errors.AsType[*softphone.DialError](err); ok {
			p.mu.Lock()
			p.callID = failed.CallID
			p.mu.Unlock()
		}
		return err
	}
	p.mu.Lock()
	hungUp := p.hungUp
	p.callID = call.ID()
	if !hungUp {
		p.call = call
	}
	p.mu.Unlock()
	if hungUp {
		_ = call.Hangup(ctx)
		return errors.New("phonelab: the phone was hung up while it dialed")
	}
	return nil
}

// Speak says 24 kHz speech in real time and returns when the last of it was sent.
func (p *Phone) Speak(ctx context.Context, pcm []int16) error {
	call := p.current()
	if call == nil {
		return errors.New("phonelab: speaking: there is no call")
	}
	return call.Play(ctx, from24kHz(pcm))
}

// SendDTMF presses the keys of digits as RFC 4733 telephone-events, as softphone.Call.SendDTMF does.
func (p *Phone) SendDTMF(ctx context.Context, digits string) error {
	call := p.current()
	if call == nil {
		return errors.New("phonelab: sending DTMF: the call has not been answered")
	}
	return call.SendDTMF(ctx, digits)
}

// Hangup ends the call, when there is one, and waits until it is torn down. Again it returns the same result. It returns nil after a
// hang-up of either side. When the phone had ended the call for PhoneConfig.MediaTimeout, the error wraps ErrMediaInactive, joined
// with the failure of the BYE if it failed; when ctx ends first, it gives up with the cause of ctx.
func (p *Phone) Hangup(ctx context.Context) error {
	p.mu.Lock()
	if p.hungUp {
		defer p.mu.Unlock()
		return p.hangErr
	}
	p.hungUp = true
	p.stopped.Store(true)
	call := p.call
	p.mu.Unlock()
	var err error
	if call != nil {
		err = call.Hangup(ctx)
		p.logMediaStats(call)
	}
	p.mu.Lock()
	p.hangErr = err
	p.mu.Unlock()
	return err
}

// MediaStats returns the RTP figures of the call as softphone.Call.MediaStats measures them. It is false when no call was ever
// established: before Dial, after a Dial that failed, and after a hang-up while it dialed. After the call ended it still returns the
// figures; it may be called at any time.
func (p *Phone) MediaStats() (softphone.MediaStats, bool) {
	call := p.current()
	if call == nil {
		return softphone.MediaStats{}, false
	}
	return call.MediaStats(), true
}

// logMediaStats writes the one line of figures of the call at its first Hangup. complete is false when the call was not torn down yet,
// for Hangup gave up with ctx; the packets may still count until the socket closes.
func (p *Phone) logMediaStats(call *softphone.Call) {
	if p.cfg.Log == nil {
		return
	}
	complete := true
	select {
	case <-call.Done():
	default:
		complete = false
	}
	s := call.MediaStats()
	p.cfg.Log.Info("phone call media statistics", "call_id", call.ID(), "packets_received", s.PacketsReceived,
		"packets_sent", s.PacketsSent, "packets_lost", s.PacketsLost, "fraction_lost", s.FractionLost, "jitter", s.Jitter,
		"codec", s.Codec, "rtcp_mux", s.RTCPMux, "rtcp_received", s.RTCPReceived, "complete", complete)
}

// from24kHz makes 24 kHz speech into 8 kHz by averaging each three samples; a last short group is averaged with silence.
func from24kHz(pcm []int16) []int16 {
	out := make([]int16, (len(pcm)+2)/3)
	for i := range out {
		sum := 0
		for _, v := range pcm[3*i : min(3*i+3, len(pcm))] {
			sum += int(v)
		}
		out[i] = int16(sum / 3)
	}
	return out
}

// doubled makes the 8 kHz audio of a phone into the 16 kHz of the detector and of the recorder.
func doubled(pcm []int16) []int16 {
	out := make([]int16, 2*len(pcm))
	for i, v := range pcm {
		out[2*i], out[2*i+1] = v, v
	}
	return out
}
