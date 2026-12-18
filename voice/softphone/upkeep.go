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
func (p *Phone) upkeep(ctx context.Context, l *link) {
	for failures := 0; ; {
		if failures == 0 {
			if due := p.untilRefresh(); due > 0 {
				if p.wait(ctx, min(due, upkeepTick)) != nil {
					return
				}
				continue // read the clocks again: the wall clock may have jumped meanwhile
			}
		}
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
		case Recovering:
			wait := p.backoff(failures, after)
			p.cfg.Log.Warn("phone: refresh failed, retrying", "error", err, "failures", failures, "wait", wait)
			if p.wait(ctx, wait) != nil {
				return
			}
		default:
			p.cfg.Log.Warn("phone: refresh failed, the registration has failed", "error", err, "failures", failures)
			return
		}
	}
}

// untilRefresh is how long it is until the registration is due for its refresh: 600 s before it ends when more than 1200 s were
// granted, else at half the time granted.
func (p *Phone) untilRefresh() time.Duration {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	at := p.granted / 2
	if p.granted > 2*refreshMargin {
		at = p.granted - refreshMargin
	}
	return at - p.sinceGrant()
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
