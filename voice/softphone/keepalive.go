// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo/sip"
)

// DefaultOptionsKeepAlive is the interval of the OPTIONS keep-alive that Config.OptionsKeepAlive turns on when set to it.
const DefaultOptionsKeepAlive = 25 * time.Second

const (
	// keepDefaultLeast and keepDefaultMost bound the STUN interval when the proxy negotiated keep=0: the default of a UDP flow.
	keepDefaultLeast = 24 * time.Second
	keepDefaultMost  = 29 * time.Second
	// The retransmissions of a Binding request over UDP (RFC 5389 7.2.1): RTO 500 ms, doubled after each send, Rc = 7 sends,
	// and Rm = 16 RTO after the last. Their failure, or an error response, is a failure of the flow (RFC 5626 4.4.2).
	stunRTO   = 500 * time.Millisecond
	stunSends = 7
	stunLast  = 16 * stunRTO
	// optionsLimit is how long the OPTIONS keep-alive waits for a final answer; one that comes later counts as lost.
	optionsLimit = 4 * time.Second
	// maxOptionsLost is how many OPTIONS probes in a row may go unanswered before the flow counts as failed.
	maxOptionsLost = 3

	// The STUN message format (RFC 5389 6 and 15).
	stunHeader       = 20
	stunCookie       = 0x2112A442
	stunBindingReq   = 0x0001
	stunBindingOK    = 0x0101
	stunBindingError = 0x0111
	stunXORMapped    = 0x0020
	// maxStun is the largest STUN message the phone reads: what fits in an IPv4 datagram of 576 bytes (RFC 5389 7.1).
	maxStun = 548
)

// FlowError is Registration.Err while the phone registers again because its keep-alive found the flow to the proxy broken: no
// answer, a STUN error response, or a changed public address (RFC 5626 4.4). It holds only a fixed reason, no address and no
// secret.
type FlowError struct {
	// Reason is one of "no answer to the keep-alive", "the keep-alive was refused" and "the public address changed".
	Reason string
}

func (e *FlowError) Error() string { return "softphone: the flow to the proxy failed: " + e.Reason }

const (
	flowLost    = "no answer to the keep-alive"
	flowRefused = "the keep-alive was refused"
	flowMoved   = "the public address changed"
)

// flowTerms is what the 200 of a REGISTER said about the keep-alive and the public address of the phone.
type flowTerms struct {
	stun   bool           // the Via had keep with a value: send STUN
	keep   time.Duration  // that value; 0 for keep=0, which means the default
	mapped netip.AddrPort // the received and rport of the Via; invalid when it had none
}

// flowOf reads the Via of the 200 of a REGISTER (RFC 6223 4.2.2, RFC 3581).
func flowOf(res *sip.Response) flowTerms {
	via := res.Via()
	if via == nil {
		return flowTerms{}
	}
	var f flowTerms
	if v, ok := via.Params.Get("keep"); ok && v != "" {
		if n, err := strconv.ParseUint(v, 10, 32); err == nil {
			f.stun, f.keep = true, time.Duration(n)*time.Second
		}
	}
	f.mapped = viaMapping(via)
	return f
}

// viaMapping is the received and rport of a Via, the address the proxy saw; invalid when either is missing.
func viaMapping(via *sip.ViaHeader) netip.AddrPort {
	if via == nil {
		return netip.AddrPort{}
	}
	received, _ := via.Params.Get("received")
	rport, _ := via.Params.Get("rport")
	ip, err := netip.ParseAddr(received)
	port, perr := strconv.ParseUint(rport, 10, 16)
	if err != nil || perr != nil || port == 0 {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(ip.Unmap(), uint16(port))
}

// isStun reports whether a datagram is STUN rather than SIP: the first byte below 2, a whole header and the magic cookie (RFC
// 5389 6, RFC 7983).
func isStun(b []byte) bool {
	return len(b) >= stunHeader && b[0] < 2 && binary.BigEndian.Uint32(b[4:8]) == stunCookie
}

// stunMessage is a Binding response.
type stunMessage struct {
	refused bool           // an error response
	id      [12]byte       // the transaction ID
	mapped  netip.AddrPort // the XOR-MAPPED-ADDRESS; invalid when it had none
}

// readStun reads a Binding response of at most maxStun bytes. It refuses anything else, and a message whose length or
// attributes do not add up.
func readStun(b []byte) (stunMessage, error) {
	switch {
	case !isStun(b):
		return stunMessage{}, errors.New("softphone: not a STUN message")
	case len(b) > maxStun:
		return stunMessage{}, fmt.Errorf("softphone: the STUN message has %d bytes, more than %d", len(b), maxStun)
	case int(binary.BigEndian.Uint16(b[2:4])) != len(b)-stunHeader || (len(b)-stunHeader)%4 != 0:
		return stunMessage{}, errors.New("softphone: the length of the STUN message is wrong")
	}
	var m stunMessage
	switch binary.BigEndian.Uint16(b[0:2]) {
	case stunBindingOK:
	case stunBindingError:
		m.refused = true
	default:
		return stunMessage{}, errors.New("softphone: the STUN message is not a Binding response")
	}
	copy(m.id[:], b[8:stunHeader])
	for rest := b[stunHeader:]; len(rest) > 0; {
		if len(rest) < 4 {
			return stunMessage{}, errors.New("softphone: a STUN attribute is cut short")
		}
		kind, size := binary.BigEndian.Uint16(rest[0:2]), int(binary.BigEndian.Uint16(rest[2:4]))
		padded := 4 + (size+3)&^3
		if padded > len(rest) {
			return stunMessage{}, errors.New("softphone: a STUN attribute is cut short")
		}
		if kind == stunXORMapped && !m.mapped.IsValid() {
			m.mapped = xorMapped(rest[4:4+size], m.id)
		}
		rest = rest[padded:]
	}
	return m, nil
}

// xorMapped reads the value of an XOR-MAPPED-ADDRESS (RFC 5389 15.2); invalid when it is not one.
func xorMapped(v []byte, id [12]byte) netip.AddrPort {
	if len(v) < 4 {
		return netip.AddrPort{}
	}
	port := binary.BigEndian.Uint16(v[2:4]) ^ (stunCookie >> 16)
	var key [16]byte
	binary.BigEndian.PutUint32(key[:4], stunCookie)
	copy(key[4:], id[:])
	switch {
	case v[1] == 1 && len(v) == 8:
		var ip [4]byte
		for i := range ip {
			ip[i] = v[4+i] ^ key[i]
		}
		return netip.AddrPortFrom(netip.AddrFrom4(ip), port)
	case v[1] == 2 && len(v) == 20:
		var ip [16]byte
		for i := range ip {
			ip[i] = v[4+i] ^ key[i]
		}
		return netip.AddrPortFrom(netip.AddrFrom16(ip).Unmap(), port)
	}
	return netip.AddrPort{}
}

// stunRequest is a Binding request without attributes.
func stunRequest(id [12]byte) []byte {
	b := make([]byte, stunHeader)
	binary.BigEndian.PutUint16(b[0:2], stunBindingReq)
	binary.BigEndian.PutUint32(b[4:8], stunCookie)
	copy(b[8:], id[:])
	return b
}

// stunWaiter is the Binding request that the keep-alive has outstanding.
type stunWaiter struct {
	id    [12]byte
	reply chan stunMessage // capacity 1
}

// heardStun takes a STUN datagram from the read loop. Only a Binding response from the proxy to the outstanding request counts
// (RFC 5389 7.3); everything else is dropped without a word. It never waits.
func (l *link) heardStun(b []byte, from netip.AddrPort) {
	m, err := readStun(b)
	if err != nil || unmapped(from) != l.proxy {
		return
	}
	l.mu.Lock()
	w := l.stun
	if w != nil && w.id == m.id {
		l.stun = nil
	} else {
		w = nil
	}
	l.mu.Unlock()
	if w != nil {
		w.reply <- m
	}
}

// expectStun makes w the outstanding request; nil clears it.
func (l *link) expectStun(w *stunWaiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stun = w
}

// keeper is the goroutine of the keep-alive of one grant.
type keeper struct {
	cancel context.CancelFunc
	done   chan struct{}
	passed bool // a probe passed; written by the goroutine only, read only after done is closed
}

// startKeepalive starts the keep-alive of the registration that was just granted, if it has one: STUN when the 200 negotiated a
// keep value, else OPTIONS when Config.OptionsKeepAlive is set. It returns nil when none runs.
func (p *Phone) startKeepalive(ctx context.Context, l *link, w *regWatch) *keeper {
	p.regMu.Lock()
	f, registered := p.reg.flow, p.reg.State == Registered
	p.regMu.Unlock()
	if !registered || (!f.stun && p.cfg.OptionsKeepAlive == 0) {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	k := &keeper{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(k.done)
		p.keepAlive(ctx, l, w, f, &k.passed)
	}()
	return k
}

// stop ends the keep-alive, if one runs, and waits for it; then it clears a flow failure that the upkeep has not taken yet, so
// that no stale one reaches a later wait. It reports whether a probe of this keep-alive passed: the flow of its registration was
// then successful (RFC 5626 4.5). It may be called on nil, which reports false.
func (k *keeper) stop(w *regWatch) bool {
	passed := false
	if k != nil {
		k.cancel()
		<-k.done
		passed = k.passed
	}
	w.clearFlow()
	return passed
}

// keepAlive probes the flow to the proxy at its interval until ctx ends or the flow failed, which it tells the upkeep through w.
// One probe is in flight at a time. The baseline of the public address is the one of the 200, else the first one a probe saw.
// It sets passed once a probe got an answer that shows the flow intact.
func (p *Phone) keepAlive(ctx context.Context, l *link, w *regWatch, f flowTerms, passed *bool) {
	base, lost := f.mapped, 0
	for {
		if p.keepWait(ctx, p.keepInterval(f)) != nil {
			return
		}
		var mapped netip.AddrPort
		var reason string
		if f.stun {
			mapped, reason = p.stunProbe(ctx, l)
		} else {
			mapped, reason = p.optionsProbe(ctx, l)
		}
		switch {
		case ctx.Err() != nil:
			return
		case reason == flowLost && !f.stun:
			lost++
			if lost < maxOptionsLost {
				continue
			}
		case reason != "":
		case mapped.IsValid() && base.IsValid() && mapped != base:
			reason = flowMoved
		default: // the probe passed
			if !base.IsValid() {
				base = mapped
			}
			lost, *passed = 0, true
			continue
		}
		p.cfg.Log.Warn("phone: the keep-alive found the flow to the proxy broken; registering again", "reason", reason)
		w.flowFailed(reason)
		return
	}
}

// keepInterval is the wait before the next probe: a random time between 80 and 100 % of the negotiated keep value (RFC 6223 5),
// 24 to 29 s for keep=0, and 80 to 100 % of Config.OptionsKeepAlive for OPTIONS.
func (p *Phone) keepInterval(f flowTerms) time.Duration {
	r := p.keepRandom()
	switch {
	case f.stun && f.keep == 0:
		return keepDefaultLeast + time.Duration(r*float64(keepDefaultMost-keepDefaultLeast))
	case f.stun:
		return f.keep - time.Duration((1-r)*float64(f.keep/5))
	}
	return p.cfg.OptionsKeepAlive - time.Duration((1-r)*float64(p.cfg.OptionsKeepAlive/5))
}

// stunProbe sends a Binding request from the SIP socket to the proxy, again per RFC 5389 7.2.1 until a response. It returns the
// public address of the response, or why the probe failed.
func (p *Phone) stunProbe(ctx context.Context, l *link) (netip.AddrPort, string) {
	waiter := &stunWaiter{reply: make(chan stunMessage, 1)}
	_, _ = rand.Read(waiter.id[:])
	l.expectStun(waiter)
	defer l.expectStun(nil)
	req, to := stunRequest(waiter.id), unmapped(p.cfg.Proxy)
	wake := make(chan struct{}, 1)
	var got stunMessage
	var forward sync.WaitGroup
	fctx, stop := context.WithCancel(ctx)
	forward.Go(func() {
		select {
		case got = <-waiter.reply:
			wake <- struct{}{}
		case <-fctx.Done():
		}
	})
	defer forward.Wait()
	defer stop()
	rto := stunRTO
	for sent := 1; ; sent++ {
		if _, err := l.conn.WriteToUDPAddrPort(req, to); err != nil {
			return netip.AddrPort{}, flowLost
		}
		wait := rto
		if sent == stunSends {
			wait = stunLast
		}
		woke, err := pause(ctx, p.keepWait, wait, wake)
		switch {
		case woke:
			stop()
			forward.Wait()
			if got.refused {
				return netip.AddrPort{}, flowRefused
			}
			return got.mapped, ""
		case err != nil, sent == stunSends:
			return netip.AddrPort{}, flowLost
		}
		rto *= 2
	}
}

// optionsProbe sends an OPTIONS to the proxy from the SIP socket and waits optionsLimit for a final answer; any final answer
// counts. It returns the public address in the Via of the answer, or why the probe failed. Not a standard keep-alive: for a
// proxy that negotiates none and does not answer STUN.
func (p *Phone) optionsProbe(ctx context.Context, l *link) (netip.AddrPort, string) {
	req, err := p.optionsRequest(l)
	if err != nil {
		return netip.AddrPort{}, flowLost
	}
	tx, err := l.transactions.Request(context.Background(), req)
	if err != nil {
		return netip.AddrPort{}, flowLost
	}
	defer tx.Terminate()
	wake := make(chan struct{}, 1)
	var final *sip.Response
	var forward sync.WaitGroup
	fctx, stop := context.WithCancel(ctx)
	forward.Go(func() {
		for {
			select {
			case res := <-tx.Responses():
				if res.StatusCode >= 200 {
					final = res
					wake <- struct{}{}
					return
				}
			case <-tx.Done():
				return
			case <-fctx.Done():
				return
			}
		}
	})
	woke, _ := pause(ctx, p.keepWait, optionsLimit, wake)
	stop()
	forward.Wait()
	if !woke {
		return netip.AddrPort{}, flowLost
	}
	return viaMapping(final.Via()), ""
}

// checkKeepAliveTarget takes only what Config.OptionsKeepAliveTarget allows: an IPv4 address or a DNS name of letters, digits,
// dots and hyphens (RFC 1123 2.1), with an optional port of 1 to 65535. sipgo reads any character as a host, so nothing else
// passes. The error does not repeat the value.
func checkKeepAliveTarget(target string) error {
	host, port, hasPort := strings.CutLast(target, ":")
	if !hasPort {
		host = target
	} else {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || strings.Trim(port, "0123456789") != "" {
			return errors.New("softphone: the port of OptionsKeepAliveTarget is not a number from 1 to 65535")
		}
	}
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is4() {
		return nil
	}
	if !isDNSName(host) {
		return errors.New("softphone: OptionsKeepAliveTarget is not an IPv4 address or a DNS name, with an optional port")
	}
	return nil
}

// isDNSName reports whether host is a DNS name of letters, digits and hyphens in labels of 1 to 63 characters that neither start
// nor end with a hyphen, at most 253 characters with one optional final dot, whose last label is not all digits.
func isDNSName(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if host == "" || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range []byte(label) {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return strings.Trim(labels[len(labels)-1], "0123456789") != ""
}

// optionsTarget is what the OPTIONS keep-alive is addressed to: Config.OptionsKeepAliveTarget, else the Proxy.
func (p *Phone) optionsTarget() string {
	if p.cfg.OptionsKeepAliveTarget != "" {
		return p.cfg.OptionsKeepAliveTarget
	}
	return p.cfg.Proxy.String()
}

// optionsRequest writes an OPTIONS to the proxy itself, or to Config.OptionsKeepAliveTarget, outside any dialog. Either way it
// goes to the Proxy.
func (p *Phone) optionsRequest(l *link) (*sip.Request, error) {
	target := "sip:" + p.optionsTarget()
	var uri sip.Uri
	if err := sip.ParseUri(target, &uri); err != nil {
		return nil, fmt.Errorf("softphone: read the SIP URI %q: %w", target, err)
	}
	req := sip.NewRequest(sip.OPTIONS, uri)
	via := &sip.ViaHeader{ProtocolName: "SIP", ProtocolVersion: "2.0", Transport: "UDP", Host: l.local.Addr().String(), Port: int(l.local.Port()), Params: sip.NewParams()}
	via.Params.Add("rport", "")
	via.Params.Add("branch", newBranch())
	maxForwards, callID := sip.MaxForwardsHeader(70), sip.CallIDHeader(rand.Text()+"@robotelos-softphone")
	req.AppendHeader(via)
	req.AppendHeader(&maxForwards)
	req.AppendHeader(sip.NewHeader("From", fmt.Sprintf("<%s>;tag=%s", p.cfg.Subscriber.IMPU, rand.Text())))
	req.AppendHeader(sip.NewHeader("To", "<"+target+">"))
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: 1, MethodName: sip.OPTIONS})
	req.SetBody(nil)
	req.SetTransport("UDP")
	req.SetDestination(p.cfg.Proxy.String())
	req.Laddr = sip.Addr{IP: l.local.Addr().AsSlice(), Port: int(l.local.Port())}
	_, _ = req.From(), req.To()
	return req, nil
}

// flowFailed hands the upkeep a failure of the flow: it registers again (react).
func (w *regWatch) flowFailed(reason string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if next := w.pending.worse(regOutcome{kind: outcomeFlow, event: reason}); next != w.pending {
		w.pending = next
	}
	signal(w.wake)
}

// clearFlow drops a flow failure that the upkeep has not taken, and the wake of it when nothing else waits.
func (w *regWatch) clearFlow() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending.kind != outcomeFlow {
		return
	}
	w.pending, w.pendingSent = regOutcome{}, nil
	select {
	case <-w.wake:
	default:
	}
}
