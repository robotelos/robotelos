// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// writeBuffer is how many frames Write holds before ErrBufferFull: 200 ms.
const writeBuffer = 10

// Call is one call that the far end answered. Its methods are safe for concurrent use.
type Call struct {
	phone                         *Phone
	cfg                           Config
	target                        string
	id, fromTag, inviteBranch     string
	signaling, media              *net.UDPConn
	responses                     chan message
	running                       sync.WaitGroup // the goroutines that teardown waits for
	over                          chan struct{}  // closed when the call has ended: nothing is sent or handed on from then on
	done                          chan struct{}  // closed when the call has been torn down
	alive                         chan struct{}  // gets a signal for each accepted packet of the far end
	live                          chan []byte    // the frames of Write, PCMU
	playing, keying               chan struct{}  // one Play and one SendDTMF at a time
	repeat, inviteLimit, byeLimit time.Duration

	mu      sync.Mutex
	dialog  *dialog // nil until the far end answered
	ack     string  // what answers a repeated 200
	events  int     // the payload type of telephone-event in the answer; -1: none
	reason  error   // why the call ended; set once, when over is closed
	err     error   // what Err reports: reason, joined with a failed BYE; set before done is closed
	clean   bool    // the call ended by a hang-up of either side, and a BYE that was owed was answered
	byeOwed bool    // the dialog opened after the call had ended, so even a hang-up of the far end leaves a BYE owed
	queue   [][]byte
	played  chan struct{} // closed when the last frame of queue has been sent
	keys    []byte
	keyed   chan struct{} // closed when the last of keys has been sent
}

// dialog is what the 200 of the far end fixes for every later request.
type dialog struct {
	target, to string
	routes     []string
}

func newCall(p *Phone, target string) *Call {
	return &Call{
		phone: p, cfg: p.cfg, target: target,
		id: rand.Text() + "@robotelos-softphone", fromTag: rand.Text(), inviteBranch: "z9hG4bK" + rand.Text(),
		responses: make(chan message, 32), over: make(chan struct{}), done: make(chan struct{}), alive: make(chan struct{}, 1),
		live: make(chan []byte, writeBuffer), playing: make(chan struct{}, 1), keying: make(chan struct{}, 1),
		repeat: p.repeat, inviteLimit: p.inviteLimit, byeLimit: p.byeLimit, events: -1,
	}
}

// ID is the SIP Call-ID of the call.
func (c *Call) ID() string { return c.id }

// Done is closed when the call has ended and is torn down.
func (c *Call) Done() <-chan struct{} { return c.done }

// Err says why the call ended: ErrHungUp, ErrRemoteHangup, an error that wraps ErrMediaInactive, or the failure that ended it. When
// a BYE of this side was not answered, that is joined to it. Err is nil until Done is closed.
func (c *Call) Err() error {
	select {
	case <-c.done:
	default:
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// End ends the call and returns at once; the BYE and the teardown follow in the background. It may be called from a Listener and
// more than once. A call that has already ended keeps its reason.
func (c *Call) End() { c.finish(ErrHungUp) }

// Hangup ends the call like End and waits until it is torn down. It returns nil when the call ended by a hang-up of either side
// and a BYE that was owed was answered, and Err otherwise. When ctx ends first, Hangup returns the error of ctx joined with the
// reason so far, and the teardown completes in the background, bounded by the time a BYE is repeated (10 s).
func (c *Call) Hangup(ctx context.Context) error {
	c.End()
	select {
	case <-c.done:
	case <-ctx.Done():
		select {
		case <-c.done:
		default:
			c.mu.Lock()
			reason := c.reason
			c.mu.Unlock()
			return errors.Join(reason, fmt.Errorf("softphone: hanging up: %w", context.Cause(ctx)))
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clean {
		return nil
	}
	return c.err
}

// dial binds the sockets, calls and starts the audio. After an error the caller tears the call down.
func (c *Call) dial(ctx context.Context) error {
	var err error
	if c.signaling, err = net.ListenUDP("udp4", net.UDPAddrFromAddrPort(c.cfg.Bind)); err != nil {
		return fmt.Errorf("softphone: bind the SIP address of the phone: %w", err)
	}
	c.running.Go(c.listen)
	if c.media, err = net.ListenUDP("udp4", &net.UDPAddr{IP: c.cfg.Bind.Addr().AsSlice()}); err != nil {
		return fmt.Errorf("softphone: bind the audio address of the phone: %w", err)
	}
	answer, err := c.invite(ctx)
	if err != nil {
		return err
	}
	peer, events, err := sdpPeer(answer.body)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.events = events
	c.mu.Unlock()
	c.cfg.Listener.Answered()
	c.running.Go(func() { c.receiveAudio(peer, events) })
	c.running.Go(func() { c.sendAudio(peer, events) })
	if limit := c.cfg.MediaTimeout; limit > 0 {
		c.running.Go(func() { c.watch(limit) })
	}
	return nil
}

// finish notes why the call ended, if it had not ended yet, and reports whether this was news.
func (c *Call) finish(reason error) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reason != nil {
		return false
	}
	c.reason = reason
	close(c.over)
	return true
}

// supervise tears the call down once it has ended.
func (c *Call) supervise() {
	<-c.over
	c.teardown()
}

// teardown sends the BYE that is owed, closes the sockets, waits for the goroutines, tells the Listener and frees the phone. The BYE
// has a limit of its own and no context: whoever ended the call may have given up already.
func (c *Call) teardown() {
	c.mu.Lock()
	d, reason, owed := c.dialog, c.reason, c.byeOwed
	c.mu.Unlock()
	var byeErr error
	if d != nil && (owed || !errors.Is(reason, ErrRemoteHangup)) {
		byeErr = c.bye(d)
	}
	for _, conn := range []*net.UDPConn{c.signaling, c.media} {
		if conn != nil {
			_ = conn.Close()
		}
	}
	c.running.Wait()
	err := reason
	if byeErr != nil {
		err = errors.Join(reason, byeErr)
	}
	c.mu.Lock()
	c.err = err
	c.clean = byeErr == nil && (errors.Is(reason, ErrHungUp) || errors.Is(reason, ErrRemoteHangup))
	c.mu.Unlock()
	c.cfg.Listener.Ended(err)
	c.phone.busy.Store(false)
	close(c.done)
}

// invite sends the INVITE until it has a final answer, and acknowledges that. When ctx ends or the far end hangs up first it cancels
// the call and still waits for the final answer; an answer that crosses the CANCEL still opens the dialog, so that teardown ends it.
func (c *Call) invite(ctx context.Context) (message, error) {
	offer := sdpOffer(localAddress(c.media))
	invite := c.request("INVITE", 1, c.inviteBranch, nil, offer)
	if err := c.send(invite); err != nil {
		return message{}, err
	}
	c.cfg.Log.Info("phone: dialing", "call_id", c.id, "target", c.target)
	pause := c.repeat
	again, limit := time.NewTimer(pause), time.NewTimer(c.inviteLimit)
	defer again.Stop()
	defer limit.Stop()
	var givenUp error
	var over <-chan struct{} = c.over
	provisional, rang, done := false, false, ctx.Done()
	giveUp := func(cause error) {
		givenUp, done, over = cause, nil, nil
		limit.Reset(c.byeLimit)
		if provisional {
			_ = c.send(c.request("CANCEL", 1, c.inviteBranch, nil, ""))
		}
	}
	for {
		select {
		case <-done:
			giveUp(fmt.Errorf("softphone: dialing: %w", ctx.Err()))
		case <-over: // the far end hung up before it answered: cancel the INVITE like ctx does
			c.mu.Lock()
			reason := c.reason
			c.mu.Unlock()
			giveUp(reason)
		case <-limit.C:
			if givenUp != nil {
				return message{}, givenUp
			}
			giveUp(errors.New("softphone: the far end did not answer the call"))
		case <-again.C:
			if !provisional {
				_ = c.send(invite)
				pause *= 2
				again.Reset(pause)
			}
		case m := <-c.responses:
			if m.get("CSeq") != "1 INVITE" {
				continue
			}
			c.cfg.Log.Info("phone: answer to INVITE", "call_id", c.id, "status", m.line)
			switch {
			case m.status < 200:
				if givenUp != nil && !provisional {
					_ = c.send(c.request("CANCEL", 1, c.inviteBranch, nil, ""))
				}
				provisional = true
				if m.status == 180 && !rang {
					rang = true
					c.cfg.Listener.Ringing()
				}
			case m.status < 300:
				if err := c.establish(m); err != nil {
					return message{}, err
				}
				return m, givenUp
			default:
				_ = c.send(c.request("ACK", 1, c.inviteBranch, &dialog{target: c.target, to: m.get("To"), routes: c.cfg.Route}, ""))
				if givenUp != nil {
					return message{}, givenUp
				}
				reason := ""
				if fields := strings.SplitN(m.line, " ", 3); len(fields) == 3 {
					reason = fields[2]
				}
				return message{}, &RefusedError{Status: m.status, Reason: reason}
			}
		}
	}
}

// establish opens the dialog with the route set of the answer in reverse order, and acknowledges it.
func (c *Call) establish(answer message) error {
	d := &dialog{target: answer.contactURI(), to: answer.get("To"), routes: answer.recordRoute()}
	if d.target == "" || !strings.Contains(d.to, "tag=") {
		return errors.New("softphone: the SIP answer has no Contact or no dialog tag")
	}
	slices.Reverse(d.routes)
	ack := c.request("ACK", 1, "z9hG4bK"+rand.Text(), d, "")
	c.mu.Lock()
	c.dialog, c.ack = d, ack
	c.byeOwed = c.reason != nil // a far end that hung up before it answered has not hung up the dialog that its answer opens
	c.mu.Unlock()
	return c.send(ack)
}

// request writes a request of the phone. Without a dialog it goes to the target over the route of the registration.
func (c *Call) request(method string, seq int, branch string, d *dialog, body string) string {
	if d == nil {
		d = &dialog{target: c.target, to: "<" + c.target + ">", routes: c.cfg.Route}
	}
	local := localAddress(c.signaling)
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s SIP/2.0\r\nVia: SIP/2.0/UDP %s;rport;branch=%s\r\nMax-Forwards: 70\r\n", method, d.target, local, branch)
	if route := strings.Join(d.routes, ", "); route != "" {
		fmt.Fprintf(&b, "Route: %s\r\n", route)
	}
	// The user part of the Contact is the one that the lab registers; the core routes by the address.
	fmt.Fprintf(&b, "From: <%s>;tag=%s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %d %s\r\nContact: <sip:lab@%s>\r\n", c.cfg.Identity, c.fromTag, d.to, c.id, seq, method, local)
	if method == "INVITE" {
		fmt.Fprintf(&b, "P-Preferred-Identity: <%s>\r\nContent-Type: application/sdp\r\n", c.cfg.Identity)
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

func (c *Call) send(text string) error {
	if _, err := c.signaling.WriteToUDPAddrPort([]byte(text), c.cfg.Proxy); err != nil {
		return fmt.Errorf("softphone: send SIP: %w", err)
	}
	return nil
}

// listen reads the signaling until the socket is closed. It takes SIP only from the IP of the proxy.
func (c *Call) listen() {
	buf := make([]byte, 64<<10)
	for {
		n, from, err := c.signaling.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || from.Addr().Unmap() != c.cfg.Proxy.Addr().Unmap() {
			continue // Windows reports an unreachable port as a read error
		}
		m, ok := parseMessage(buf[:n])
		switch {
		case !ok:
		case m.method != "":
			c.answer(m, from)
		case m.get("Call-ID") == c.id:
			c.mu.Lock()
			ack := c.ack
			c.mu.Unlock()
			if ack != "" && m.status/100 == 2 && m.get("CSeq") == "1 INVITE" {
				_ = c.send(ack)
				continue
			}
			select {
			case c.responses <- m:
			default: // nobody waits; the far end repeats what matters
			}
		}
	}
}

// answer answers a request of the far end or of the core.
func (c *Call) answer(m message, from netip.AddrPort) {
	status, ours := "501 Not Implemented", m.get("Call-ID") == c.id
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
			c.cfg.Log.Info("phone: the far end hung up", "call_id", c.id)
			defer c.finish(ErrRemoteHangup) // after the answer: the teardown closes the socket
		}
	}
	c.cfg.Log.Debug("phone: request of the far end", "call_id", m.get("Call-ID"), "method", m.method, "answered", status)
	var b strings.Builder
	fmt.Fprintf(&b, "SIP/2.0 %s\r\n", status)
	for _, via := range m.all("Via") {
		fmt.Fprintf(&b, "Via: %s\r\n", via)
	}
	to := m.get("To")
	if !strings.Contains(to, "tag=") {
		to += ";tag=" + c.fromTag
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %s\r\nContent-Length: 0\r\n\r\n", m.get("From"), to, m.get("Call-ID"), m.get("CSeq"))
	_, _ = c.signaling.WriteToUDPAddrPort([]byte(b.String()), from)
}

// bye repeats the BYE until it is answered or byeLimit has passed.
func (c *Call) bye(d *dialog) error {
	request := c.request("BYE", 2, "z9hG4bK"+rand.Text(), d, "")
	limit := time.NewTimer(c.byeLimit)
	defer limit.Stop()
	for pause := c.repeat; ; pause *= 2 {
		if err := c.send(request); err != nil {
			return err
		}
		again := time.NewTimer(pause)
		for waiting := true; waiting; {
			select {
			case m := <-c.responses:
				if m.get("CSeq") == "2 BYE" && m.status >= 200 {
					again.Stop()
					c.cfg.Log.Info("phone: answer to BYE", "call_id", c.id, "status", m.line)
					return nil
				}
			case <-again.C:
				waiting = false
			case <-limit.C:
				again.Stop()
				c.cfg.Log.Error("phone: no answer to BYE", "call_id", c.id)
				return errors.New("softphone: the hang-up was not answered")
			}
		}
	}
}
