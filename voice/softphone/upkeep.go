// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// upkeep keeps the registration up until ctx ends: it refreshes it before it ends (TS 24.229 5.1.1.4.1) and, after a refresh
// that failed in a way that may pass, sends it again after a backoff (RFC 5626 4.5). It ends when ctx ends or the registration
// is Failed. It never waits for the Listener.
//
// A refresh is a REGISTER of the same registration (same Call-ID, Contact and From tag, the next CSeq, a new branch) with the
// empty Authorization of the first form, answered through the same exchange as Register. The phone has no security association,
// so the network takes it as an initial registration and challenges it (TS 24.229 5.4.1.2.1).
//
// It also keeps the subscription to the reg event (TS 24.229 5.1.1.3) and acts on what its NOTIFY requests mean; it is the only
// goroutine that sends REGISTER. A shortened binding brings the refresh forward, never back (5.1.1.5A). A contact deactivated or on
// probation registers again, at once or after its retry-after, as Recovering with a *NetworkDeregistered, counted like a failed
// refresh; once registered, it subscribes again. A registration that the network ended otherwise is Failed with a
// *NetworkDeregistered, and the phone releases the SIP socket after it answered the NOTIFY; a rejected one also ends the call
// (5.1.1.7).
func (p *Phone) upkeep(ctx context.Context, l *link) {
	w := newRegWatch(p.contactUser)
	l.setWatch(w, nil)
	sub := p.subscribe(ctx, l, w)
	ka := p.startKeepalive(ctx, l, w)
	flow := 0        // the flow failures in a row: since the last registration whose keep-alive saw a probe pass
	halt := func() { // the keep-alive runs only while Registered: it stops before every REGISTER and the release of the socket
		if ka.stop(w) { // the flow of the registration was successful: the count starts again (RFC 5626 4.5)
			flow = 0
		}
		ka = nil
	}
	defer func() {
		halt()
		sub.stop()
		w.drop() // Unregister and Close send no SUBSCRIBE of Expires 0: the dialog ends here (5.1.1.6.1)
		l.setWatch(nil, w)
	}()
	renew := false
	for failures := 0; ; {
		if failures == 0 {
			if due := p.untilRefresh(); due > 0 {
				woke, err := pause(ctx, p.wait, min(due, upkeepTick), w.wake)
				switch {
				case woke:
					switch r, fe := p.react(ctx, l, w, sub, halt); r {
					case reactEnd:
						return
					case reactRegister:
						failures, renew = 1, true
					case reactFlow:
						flow++
						if p.flowFailed(ctx, l, w, sub, halt, flow, fe) {
							return
						}
						failures, renew = flow, true
					}
				case err != nil:
					return
				}
				continue // read the clocks again: the wall clock may have jumped meanwhile
			}
		}
		halt()
		reg, granted, err := p.bindAsked(ctx, l)
		state, after := Registered, time.Duration(0)
		if err != nil {
			failures++
			state = Failed
			if retry, retryAfter := retryable(err); retry && failures <= maxRecoveries {
				state, after = Recovering, retryAfter
			}
		} else {
			failures = 0
		}
		if !p.refreshed(ctx, state, reg, granted, err) {
			return
		}
		switch state {
		case Registered:
			p.cfg.Log.Info("phone: registration refreshed", "granted", granted, "service_routes", len(reg.ServiceRoute))
			if renew { // a new registration subscribes again
				renew = false
				sub.stop()
				w.forget()
				sub = p.subscribe(ctx, l, w)
			}
			ka = p.startKeepalive(ctx, l, w) // with what this 200 negotiated (RFC 6223 4.2.2)
		case Recovering:
			wait := p.backoff(failures, after)
			p.cfg.Log.Warn("phone: refresh failed, retrying", "error", err, "failures", failures, "wait", wait)
			again, end := p.recoveryWait(ctx, l, w, sub, halt, wait)
			if end {
				return
			}
			renew = renew || again
		default:
			p.cfg.Log.Warn("phone: refresh failed, the registration has failed", "error", err, "failures", failures)
			return
		}
	}
}

// recoveryWait waits the backoff wait of a failed refresh and acts on the outcomes of the reg event that arrive meanwhile. One that
// registers again ends the wait; any other (a shortened binding, a wake whose outcome was already taken) keeps the rest of it, so
// the backoff is never skipped. It reports whether to register anew and whether the upkeep ends.
func (p *Phone) recoveryWait(ctx context.Context, l *link, w *regWatch, sub *subscription, halt func(), wait time.Duration) (renew, end bool) {
	for until := p.mono() + wait; wait > 0; wait = until - p.mono() {
		woke, err := pause(ctx, p.wait, wait, w.wake)
		if !woke {
			return false, err != nil
		}
		switch r, _ := p.react(ctx, l, w, sub, halt); r {
		case reactEnd:
			return false, true
		case reactRegister:
			return true, false
		case reactNone, reactFlow: // no keep-alive runs while Recovering, and a flow failure never ends a backoff
		}
	}
	return false, false
}

// flowFailed acts on the flow-th failure in a row of the flow, fe, which the keep-alive found; the keep-alive has stopped. The first
// registers again at once, a later one after the backoff of a failed refresh, as Recovering with fe. The one after maxRecoveries
// is Failed with fe, although the last REGISTER got a 200: a flow that breaks after every registration does not pass. A
// failure that a due refresh cleared, or that an outcome of the reg event outranked, does not count. It reports whether the
// upkeep ends.
func (p *Phone) flowFailed(ctx context.Context, l *link, w *regWatch, sub *subscription, halt func(), flow int, fe *FlowError) bool {
	if flow > maxRecoveries {
		if p.refreshed(ctx, Failed, Registration{}, 0, fe) {
			p.cfg.Log.Warn("phone: the flow to the proxy failed again, the registration has failed", "reason", fe.Reason, "failures", flow)
		}
		return true
	}
	if !p.refreshed(ctx, Recovering, Registration{}, 0, fe) {
		return true
	}
	if flow == 1 {
		return false
	}
	wait := p.backoff(flow-1, 0)
	p.cfg.Log.Warn("phone: the flow to the proxy failed again, registering after a backoff", "reason", fe.Reason, "failures", flow, "wait", wait)
	_, end := p.recoveryWait(ctx, l, w, sub, halt, wait) // one that registers again ends the wait early; the upkeep subscribes anew anyway
	return end
}

// untilRefresh is how long it is until the registration is due for its refresh: 600 s before it ends when more than 1200 s were
// granted, else at half the time granted, or earlier when the network shortened it.
func (p *Phone) untilRefresh() time.Duration {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	return p.dueLocked()
}

// refreshAfter is when a binding that lasts life is refreshed: 600 s before it ends when it lasts more than 1200 s, else at half.
func refreshAfter(life time.Duration) time.Duration {
	if life > 2*refreshMargin {
		return life - refreshMargin
	}
	return life / 2
}

// dueLocked is untilRefresh under regMu.
func (p *Phone) dueLocked() time.Duration {
	due := refreshAfter(p.granted) - p.sinceGrant()
	if p.refreshBy > 0 {
		due = min(due, p.refreshBy-p.mono())
	}
	return due
}

// reaction is what the upkeep does after an outcome of the reg event.
type reaction int

const (
	reactNone     reaction = iota // keep on
	reactRegister                 // register again now
	reactEnd                      // the upkeep ends
	reactFlow                     // the keep-alive found the flow broken: the upkeep counts it (flowFailed)
)

// react acts on the outcome of the reg event, or of the keep-alive, that waits. halt stops the keep-alive; every outcome that
// registers again or ends the registration calls it first. With reactFlow it returns the failure of the flow, which changes no
// state yet.
func (p *Phone) react(ctx context.Context, l *link, w *regWatch, sub *subscription, halt func()) (reaction, *FlowError) {
	o, sent := w.takeOutcome()
	cause := &NetworkDeregistered{Event: o.event, RetryAfter: o.retryAfter}
	switch o.kind {
	case outcomeNone:
		return reactNone, nil
	case outcomeShortened:
		p.cfg.Log.Info("phone: the network shortened the registration", "expires", o.expires)
		p.shorten(o.expires)
		return reactNone, nil
	}
	halt()
	switch o.kind {
	case outcomeFlow: // register again, as Recovering, counted in a row of flow failures (RFC 5626 4.4.2, 4.5)
		return reactFlow, &FlowError{Reason: o.event}
	case outcomeProbation, outcomeDeactivated:
		p.cfg.Log.Warn("phone: the network took the registration back; registering again", "event", o.event, "retry_after", o.retryAfter)
		p.regMu.Lock()
		if ctx.Err() != nil {
			p.regMu.Unlock()
			return reactEnd, nil
		}
		r := p.reg
		r.State, r.Err = Recovering, cause
		p.setRegistration(r, 0)
		p.regMu.Unlock()
		if o.retryAfter > 0 && p.wait(ctx, o.retryAfter) != nil {
			return reactEnd, nil
		}
		return reactRegister, nil
	}
	p.cfg.Log.Warn("phone: the network ended the registration", "event", o.event)
	sub.stop()
	w.drop()
	l.setWatch(nil, w)
	t := time.NewTimer(answerWait)
	defer t.Stop()
	select { // the 200 to the NOTIFY goes out before the socket closes
	case <-sent:
	case <-t.C:
	case <-ctx.Done():
	}
	p.regMu.Lock()
	if ctx.Err() != nil || p.registering { // Unregister or Close has taken over
		p.regMu.Unlock()
		return reactEnd, nil
	}
	p.setRegistration(Registration{State: Failed, Err: cause}, 0)
	released := p.regLink
	p.regLink = nil
	p.note.end()
	p.regMu.Unlock()
	if c := l.current(); c != nil && o.kind == outcomeRejected {
		p.cfg.Log.Info("phone: ending the call of the rejected registration", "call_id", c.id)
		c.finish(cause)
	}
	if released != nil {
		p.release(released)
	}
	return reactEnd, nil
}

// shorten brings the refresh forward to the time of a binding that the network shortened to expires from now, when that is
// earlier than planned (TS 24.229 5.1.1.5A).
func (p *Phone) shorten(expires time.Duration) {
	at := refreshAfter(expires)
	p.regMu.Lock()
	defer p.regMu.Unlock()
	if at < p.dueLocked() {
		p.refreshBy = p.mono() + at
	}
}

// refreshed takes the outcome of a refresh, unless ctx has ended: then Unregister or Close has taken over, and the outcome does
// not count. It reports whether it took it. A refresh that failed keeps the fields of the last grant while Recovering.
func (p *Phone) refreshed(ctx context.Context, state RegistrationState, reg Registration, granted time.Duration, err error) bool {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	switch state {
	case Registered:
		p.setRegistration(reg, granted)
	case Recovering:
		r := p.reg
		r.State, r.Err = Recovering, err
		p.setRegistration(r, 0)
	default:
		p.setRegistration(Registration{State: Failed, Err: err}, 0)
	}
	return true
}

// retryable reports whether a refresh that failed with err may succeed later, and the Retry-After of the answer. No final
// answer, a REGISTER that could not be sent (a transport error counts as a 503, RFC 3261 8.1.3.1), 403, 408, 480 and every 5xx
// may pass; everything else fails the registration: a failed authentication of either side, an unchallenged 200 or one that
// grants no time, a challenge that came again or a third 401, a REGISTER too large to send, 400, 401 after the answer, any other
// 3xx or 4xx, and 6xx. A retry goes out from the same SIP socket: a phone whose address changed keeps failing until the
// registration is Failed.
func retryable(err error) (bool, time.Duration) {
	var re *RegisterError
	switch {
	case errors.Is(err, errSend):
		return true, 0
	case !errors.As(err, &re):
		return false, 0
	case re.Unknown:
		return true, 0
	case re.Status == 403, re.Status == 408, re.Status == 480, re.Status >= 500 && re.Status < 600:
		return true, re.retryAfter
	}
	return false, 0
}

// backoff is the wait after the failures-th failure in a row: a random time between 50 and 100 % of
// W = min(maxBackoff, baseBackoff * 2^failures) (RFC 5626 4.5), and at least the Retry-After of the answer.
func (p *Phone) backoff(failures int, retryAfter time.Duration) time.Duration {
	w := min(maxBackoff, baseBackoff<<min(failures, 6)) // 30 s * 2^6 is past maxBackoff already
	return max(w/2+time.Duration(p.random()*float64(w/2)), retryAfter)
}

// sleep waits for d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("softphone: wait: %w", context.Cause(ctx))
	}
}

// notifier tells the Listener of each registration from a goroutine of its own, one call at a time, never under a lock of the
// phone. It keeps only the latest registration that was not told yet: one that changes again while the Listener still runs
// replaces the one before, so an intermediate state may be skipped, and the latest is always told.
type notifier struct {
	wake chan struct{} // capacity 1: something is pending or the goroutine should end

	mu      sync.Mutex
	latest  Registration
	pending bool // latest was not told yet
	running bool // the goroutine runs
	ending  bool // the goroutine ends once nothing is pending
}

// start starts the goroutine if it does not run, and keeps it running if it was about to end.
func (n *notifier) start(l Listener) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ending = false
	if n.running {
		return
	}
	n.running = true
	go n.run(l)
}

// publish hands on r, which the caller does not change any more. It never waits.
func (n *notifier) publish(r Registration) {
	n.mu.Lock()
	n.latest, n.pending = r, true
	n.mu.Unlock()
	n.signal()
}

// end lets the goroutine end once it has told what is pending. It never waits.
func (n *notifier) end() {
	n.mu.Lock()
	n.ending = true
	n.mu.Unlock()
	n.signal()
}

func (n *notifier) signal() {
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

func (n *notifier) run(l Listener) {
	for {
		n.mu.Lock()
		if !n.pending {
			if n.ending {
				n.running = false
				n.mu.Unlock()
				return
			}
			n.mu.Unlock()
			<-n.wake
			continue
		}
		r := n.latest
		n.pending = false
		n.mu.Unlock()
		l.RegistrationChanged(r)
	}
}
