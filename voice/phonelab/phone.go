// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package phonelab runs a spoken call of two people and an assistant over an IMS core, for the end to end suite. It holds the two SIP
// phones, the mixing bridge on Asterisk and the order in which the assistant is let in and sent away.
//
// It is a lab: the room is Asterisk registered as a third subscriber and no conference service of the core, the audio goes straight
// between the phones and Asterisk, and the consents are given by the lab.
package phonelab

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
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

// Phone is one SIP phone over UDP with PCMU audio. It makes one call.
type Phone struct {
	cfg                           PhoneConfig
	callID, fromTag, inviteBranch string
	responses                     chan message
	over                          chan struct{} // closed when the call has ended at either side
	running                       sync.WaitGroup
	signaling, media              *net.UDPConn

	repeat, inviteLimit, byeLimit time.Duration

	mu       sync.Mutex
	dialog   *dialog // nil until the call was answered
	ack      string  // what answers a repeated 200
	isOver   bool
	hungUp   bool
	hangErr  error
	speaking sync.Mutex // one speech at a time
	queue    [][]byte
	spoken   chan struct{} // closed when the queue has been sent
	events   int           // the payload type of telephone-event in the answer; -1: none or not answered
	keying   sync.Mutex    // one SendDTMF at a time
	keys     []byte        // the event codes still to send
	keyed    chan struct{} // closed when the last of keys has been sent

	alive       chan struct{}           // gets a signal for each accepted packet of the far end
	watched     chan struct{}           // closed when the media watchdog has ended; nil without one
	stopWatch   context.CancelCauseFunc // cancels the BYE of the watchdog
	inactive    error                   // why the watchdog ended the call; set only when the watchdog ended it
	inactiveBye error                   // how its BYE failed
}

// ErrMediaInactive is wrapped by the error of Hangup when the phone ended the call because the far end sent no media for
// PhoneConfig.MediaTimeout.
var ErrMediaInactive = errors.New("phonelab: no media from the far end")

// dialog is what the 200 of the far end fixes for every later request.
type dialog struct {
	target, to string
	routes     []string
}

// NewPhone returns a phone that has not dialed.
func NewPhone(cfg PhoneConfig) *Phone {
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	id := rand.Text()
	return &Phone{
		cfg: cfg, callID: id + "@robotelos-phone-lab", fromTag: rand.Text(), inviteBranch: "z9hG4bK" + rand.Text(),
		responses: make(chan message, 32), over: make(chan struct{}), events: -1, alive: make(chan struct{}, 1),
		repeat: 500 * time.Millisecond, inviteLimit: 32 * time.Second, byeLimit: 10 * time.Second,
	}
}

// CallID is the SIP Call-ID of the call.
func (p *Phone) CallID() string { return p.callID }

// Dial calls the room and returns when it has answered and audio flows. After an error the caller still has to hang up.
func (p *Phone) Dial(ctx context.Context) error {
	var err error
	if p.signaling, err = net.ListenUDP("udp4", net.UDPAddrFromAddrPort(p.cfg.Line.Address)); err != nil {
		return fmt.Errorf("phonelab: bind the SIP address of the phone: %w", err)
	}
	p.running.Go(p.listen)
	if p.media, err = net.ListenUDP("udp4", &net.UDPAddr{IP: p.cfg.Line.Address.Addr().AsSlice()}); err != nil {
		return fmt.Errorf("phonelab: bind the audio address of the phone: %w", err)
	}
	answer, err := p.invite(ctx)
	if err != nil {
		return err
	}
	if limit := p.cfg.MediaTimeout; limit > 0 {
		watched := make(chan struct{})
		watchCtx, stop := context.WithCancelCause(context.Background()) // outlives Dial; Hangup cancels it
		p.mu.Lock()
		p.watched, p.stopWatch = watched, stop
		p.mu.Unlock()
		go p.watch(watchCtx, limit, watched) // not in p.running: it may hang up, and Hangup waits for p.running
	}
	peer, events, err := sdpPeer(answer.body)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.events = events
	p.mu.Unlock()
	p.running.Go(func() { p.receiveAudio(peer, events) })
	p.running.Go(func() { p.sendAudio(peer, events) })
	return nil
}

// invite sends the INVITE until it has a final answer, and acknowledges that. When ctx ends first it cancels the call; an answer that
// crosses the CANCEL still opens the dialog, so that Hangup ends it.
func (p *Phone) invite(ctx context.Context) (message, error) {
	offer := sdpOffer(localAddress(p.media))
	invite := p.request("INVITE", 1, p.inviteBranch, nil, offer)
	if err := p.send(invite); err != nil {
		return message{}, err
	}
	p.cfg.Log.Info("phone: dialing", "call_id", p.callID, "room", p.cfg.Room)
	pause := p.repeat
	again, limit := time.NewTimer(pause), time.NewTimer(p.inviteLimit)
	defer again.Stop()
	defer limit.Stop()
	var givenUp error
	ringing, done := false, ctx.Done()
	giveUp := func(cause error) {
		givenUp, done = cause, nil
		limit.Reset(p.byeLimit)
		if ringing {
			_ = p.send(p.request("CANCEL", 1, p.inviteBranch, nil, ""))
		}
	}
	for {
		select {
		case <-done:
			giveUp(fmt.Errorf("phonelab: dialing: %w", ctx.Err()))
		case <-limit.C:
			if givenUp != nil {
				return message{}, givenUp
			}
			giveUp(errors.New("phonelab: the room did not answer the call"))
		case <-again.C:
			if !ringing {
				_ = p.send(invite)
				pause *= 2
				again.Reset(pause)
			}
		case m := <-p.responses:
			if m.get("CSeq") != "1 INVITE" {
				continue
			}
			p.cfg.Log.Info("phone: answer to INVITE", "call_id", p.callID, "status", m.line)
			switch {
			case m.status < 200:
				if givenUp != nil && !ringing {
					_ = p.send(p.request("CANCEL", 1, p.inviteBranch, nil, ""))
				}
				ringing = true
			case m.status < 300:
				if err := p.establish(m); err != nil {
					return message{}, err
				}
				return m, givenUp
			default:
				_ = p.send(p.request("ACK", 1, p.inviteBranch, &dialog{target: p.cfg.Room, to: m.get("To"), routes: []string{p.cfg.Line.Route}}, ""))
				if givenUp != nil {
					return message{}, givenUp
				}
				return message{}, fmt.Errorf("phonelab: the call was refused: %s", m.line)
			}
		}
	}
}

// establish opens the dialog with the route set of the answer in reverse order, and acknowledges it.
func (p *Phone) establish(answer message) error {
	d := &dialog{target: answer.contactURI(), to: answer.get("To"), routes: answer.recordRoute()}
	if d.target == "" || !strings.Contains(d.to, "tag=") {
		return errors.New("phonelab: the SIP answer has no Contact or no dialog tag")
	}
	slices.Reverse(d.routes)
	ack := p.request("ACK", 1, "z9hG4bK"+rand.Text(), d, "")
	p.mu.Lock()
	p.dialog, p.ack = d, ack
	p.mu.Unlock()
	return p.send(ack)
}

// request writes a request of the phone. Without a dialog it goes to the room over the registered route.
func (p *Phone) request(method string, seq int, branch string, d *dialog, body string) string {
	if d == nil {
		d = &dialog{target: p.cfg.Room, to: "<" + p.cfg.Room + ">", routes: []string{p.cfg.Line.Route}}
	}
	local := localAddress(p.signaling)
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;rport;branch=%s\r\nMax-Forwards: 70\r\n", method, d.target, local, branch)
	if route := strings.Join(d.routes, ", "); route != "" {
		fmt.Fprintf(&b, "Route: %s\r\n", route)
	}
	fmt.Fprintf(&b, "From: <%s>;tag=%s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d %s\r\nContact: <sip:lab@%s>\r\n", p.cfg.Line.Identity, p.fromTag, d.to, p.callID, seq, method, local)
	if method == "INVITE" {
		fmt.Fprintf(&b, "P-Preferred-Identity: <%s>\r\nContent-Type: application/sdp\r\n", p.cfg.Line.Identity)
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return b.String()
}

func localAddress(conn *net.UDPConn) netip.AddrPort {
	return unmapped(conn.LocalAddr().(*net.UDPAddr).AddrPort())
}

func unmapped(a netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
}

func (p *Phone) send(text string) error {
	if _, err := p.signaling.WriteToUDPAddrPort([]byte(text), p.cfg.Proxy); err != nil {
		return fmt.Errorf("phonelab: send SIP: %w", err)
	}
	return nil
}

// listen reads the signaling until the socket is closed.
func (p *Phone) listen() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := p.signaling.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || from.Addr().Unmap() != p.cfg.Proxy.Addr().Unmap() {
			continue // Windows reports an unreachable port as a read error
		}
		m, ok := parseMessage(buf[:n])
		switch {
		case !ok:
		case m.method != "":
			p.answer(m, from)
		case m.get("Call-ID") == p.callID:
			p.mu.Lock()
			ack := p.ack
			p.mu.Unlock()
			if ack != "" && m.status/100 == 2 && m.get("CSeq") == "1 INVITE" {
				_ = p.send(ack)
				continue
			}
			select {
			case p.responses <- m:
			default: // nobody waits; the far end repeats what matters
			}
		}
	}
}

// answer answers a request of the far end or of the core.
func (p *Phone) answer(m message, from netip.AddrPort) {
	status, ours := "501 Not Implemented", m.get("Call-ID") == p.callID
	switch m.method {
	case "ACK":
		return
	case "OPTIONS":
		status = "200 OK"
	case "INVITE":
		status = "488 Not Acceptable Here"
	case "BYE":
		status = "481 Call/Transaction Does Not Exist"
		if ours {
			status = "200 OK"
			p.cfg.Log.Info("phone: the far end hung up", "call_id", p.callID)
			p.end()
		}
	}
	p.cfg.Log.Debug("phone: request of the far end", "call_id", m.get("Call-ID"), "method", m.method, "answered", status)
	var b strings.Builder
	fmt.Fprintf(&b, "SIP/2.0 %s\r\n", status)
	for _, via := range m.all("Via") {
		fmt.Fprintf(&b, "Via: %s\r\n", via)
	}
	to := m.get("To")
	if !strings.Contains(to, "tag=") {
		to += ";tag=" + p.fromTag
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %s\r\nContent-Length: 0\r\n\r\n", m.get("From"), to, m.get("Call-ID"), m.get("CSeq"))
	_, _ = p.signaling.WriteToUDPAddrPort([]byte(b.String()), from)
}

// end notes that the call is over; nothing is sent or heard from now on. It reports whether this was news.
func (p *Phone) end() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.endLocked()
}

// endLocked is end for a caller that holds p.mu.
func (p *Phone) endLocked() bool {
	if p.isOver {
		return false
	}
	p.isOver = true
	close(p.over)
	return true
}

// Hangup ends the call, when there is one, and releases the sockets. Again it returns the same result. When the phone had already
// ended the call for PhoneConfig.MediaTimeout, the error wraps ErrMediaInactive, joined with the failure of that BYE if it failed; when
// ctx ends while that BYE is still repeated, it gives up with the cause of ctx.
func (p *Phone) Hangup(ctx context.Context) error {
	p.mu.Lock()
	if p.hungUp {
		defer p.mu.Unlock()
		return p.hangErr
	}
	p.hungUp = true
	d, watched, stopWatch := p.dialog, p.watched, p.stopWatch
	p.mu.Unlock()
	var err error
	if p.end() && d != nil {
		err = p.bye(ctx, d)
	}
	if watched != nil {
		select {
		case <-watched:
		case <-ctx.Done(): // the BYE of the watchdog gives up with ctx
		}
		stopWatch(context.Cause(ctx))
		<-watched // its BYE needs the sockets, and inactiveBye is final only now
	}
	p.mu.Lock()
	if p.inactive != nil {
		err = errors.Join(p.inactive, p.inactiveBye, err)
	}
	p.mu.Unlock()
	for _, conn := range []*net.UDPConn{p.signaling, p.media} {
		if conn != nil {
			_ = conn.Close()
		}
	}
	p.running.Wait()
	p.mu.Lock()
	p.hangErr = err
	p.mu.Unlock()
	return err
}

// watch ends the call when no packet of the far end was accepted for limit. It claims the end and stores why under one lock, so that
// Hangup, which waits for done, reports ErrMediaInactive only when the watchdog itself ended the call. Its BYE ends with ctx.
func (p *Phone) watch(ctx context.Context, limit time.Duration, done chan<- struct{}) {
	defer close(done)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for {
		select {
		case <-p.over:
			return
		case <-p.alive:
			timer.Reset(limit)
			continue
		case <-timer.C:
		}
		p.mu.Lock()
		claimed := p.endLocked()
		if claimed {
			p.inactive = fmt.Errorf("%w for %v", ErrMediaInactive, limit)
		}
		d := p.dialog
		p.mu.Unlock()
		if !claimed {
			return // ended meanwhile for another reason
		}
		p.cfg.Log.Error("phone: no media from the far end, hanging up", "call_id", p.callID, "limit", limit)
		if d != nil {
			err := p.bye(ctx, d) // bounded by byeLimit and by the ctx of Hangup
			p.mu.Lock()
			p.inactiveBye = err
			p.mu.Unlock()
		}
		return
	}
}

// bye repeats the BYE until it is answered.
func (p *Phone) bye(ctx context.Context, d *dialog) error {
	request := p.request("BYE", 2, "z9hG4bK"+rand.Text(), d, "")
	limit := time.NewTimer(p.byeLimit)
	defer limit.Stop()
	for pause := p.repeat; ; pause *= 2 {
		if err := p.send(request); err != nil {
			return err
		}
		again := time.After(pause)
		for waiting := true; waiting; {
			select {
			case m := <-p.responses:
				if m.get("CSeq") == "2 BYE" && m.status >= 200 {
					p.cfg.Log.Info("phone: answer to BYE", "call_id", p.callID, "status", m.line)
					return nil
				}
			case <-again:
				waiting = false
			case <-limit.C:
				p.cfg.Log.Error("phone: no answer to BYE", "call_id", p.callID)
				return errors.New("phonelab: the hang-up was not answered")
			case <-ctx.Done():
				p.cfg.Log.Error("phone: no answer to BYE", "call_id", p.callID)
				return fmt.Errorf("phonelab: hanging up: %w", context.Cause(ctx))
			}
		}
	}
}
