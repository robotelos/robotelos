// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo/sip"
)

const (
	// maxReginfo is the largest reginfo body that the phone reads. Over UDP no larger SIP message arrives anyway.
	maxReginfo = 64 << 10
	// subscribeExpires is the time a SUBSCRIBE to the reg event asks for (TS 24.229 5.1.1.3).
	subscribeExpires = 600000
	// maxSubscribeTries is how many SUBSCRIBE in a row may fail in a way that may pass before the phone gives the subscription
	// up; the registration does not depend on it.
	maxSubscribeTries = 3
	// maxResubscribes is how many times in a row one subscription is made again after the notifier ended it (RFC 6665 4.1.3).
	maxResubscribes = 3
	// resubscribeReset is how long a subscription stays up before the count of maxResubscribes starts again.
	resubscribeReset = time.Minute
	// verdictWait is how long the answer to a NOTIFY waits for the verdict of the read loop, which sees it first in order.
	verdictWait = 2 * time.Second
	// verdictKeep is how many verdicts of NOTIFY transactions the link remembers for their answers.
	verdictKeep = 32
	// answerWait is how long the upkeep waits for the 200 to the NOTIFY that ended the registration before it closes the socket.
	answerWait = time.Second
)

// NetworkDeregistered is Registration.Err, and the reason of a call that ended with it, when the network ended or took back the
// registration with a NOTIFY of the reg event package (RFC 3680, TS 24.229 5.1.1.7). It holds only what the NOTIFY said of the
// contact of the phone, no secret.
type NetworkDeregistered struct {
	// Event is the event of the contact of the phone: "deactivated" or "probation" (the phone registers again and is Recovering
	// meanwhile), "rejected" (Failed; the phone ends its call), "unregistered" or "expired" (Failed), or "terminated" when the
	// registration ended without naming the contact or with another event.
	Event string
	// RetryAfter is the retry-after of a probation, at most 30 minutes: the phone registers again after it. 0 otherwise.
	RetryAfter time.Duration
}

func (e *NetworkDeregistered) Error() string {
	return "softphone: the network ended the registration: " + e.Event
}

// outcomeKind is what a NOTIFY, or the keep-alive, means for the registration, from least to most severe. What the network said
// outranks a failure of the flow that the phone found itself.
type outcomeKind int

const (
	outcomeNone        outcomeKind = iota // the binding of the phone is unchanged (registered, created, refreshed, ...)
	outcomeShortened                      // the binding ends earlier (TS 24.229 5.1.1.5A)
	outcomeFlow                           // the keep-alive found the flow to the proxy broken: register again now (RFC 5626 4.4)
	outcomeProbation                      // the binding was removed; register again after retry-after (RFC 3680 4.7.1 and 5.1)
	outcomeDeactivated                    // the binding was removed; register again now (TS 24.229 5.1.1.7)
	outcomeEnded                          // the binding was removed: unregistered, expired, or the registration terminated
	outcomeRejected                       // the binding was removed; release the dialogs (TS 24.229 5.1.1.7)
)

// regOutcome is what a NOTIFY means for the registration of the phone.
type regOutcome struct {
	kind       outcomeKind
	event      string        // the event, one of contactEvents or "terminated"
	expires    time.Duration // the new expiry of a shortened binding
	retryAfter time.Duration // the retry-after of a probation, at most maxBackoff
}

// worse returns the more severe of o and n; of two shortenings, the shorter.
func (o regOutcome) worse(n regOutcome) regOutcome {
	if n.kind > o.kind || (o.kind == outcomeShortened && n.kind == outcomeShortened && n.expires < o.expires) {
		return n
	}
	return o
}

// reginfo is an application/reginfo+xml document (RFC 3680 section 5).
type reginfo struct {
	XMLName       xml.Name              `xml:"reginfo"`
	VersionAttr   string                `xml:"version,attr"`
	State         string                `xml:"state,attr"` // full or partial
	Registrations []reginfoRegistration `xml:"registration"`
	Version       int64                 `xml:"-"`
}

type reginfoRegistration struct {
	AOR      string           `xml:"aor,attr"`
	State    string           `xml:"state,attr"` // init, active or terminated
	Contacts []reginfoContact `xml:"contact"`
}

type reginfoContact struct {
	State      string `xml:"state,attr"` // active or terminated
	Event      string `xml:"event,attr"`
	Expires    string `xml:"expires,attr"`
	RetryAfter string `xml:"retry-after,attr"`
	URI        string `xml:"uri"`
}

// readReginfo reads a reginfo body of at most maxReginfo bytes. The decoder is strict and knows only the five entities of XML:
// a DOCTYPE is skipped, so no entity of it and nothing external is ever resolved.
func readReginfo(body []byte) (reginfo, error) {
	if len(body) > maxReginfo {
		return reginfo{}, fmt.Errorf("softphone: the reginfo has %d bytes, more than %d", len(body), maxReginfo)
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = true
	var ri reginfo
	if err := d.Decode(&ri); err != nil {
		return reginfo{}, fmt.Errorf("softphone: read the reginfo: %w", err)
	}
	if ri.State != "full" && ri.State != "partial" {
		return reginfo{}, errors.New("softphone: the reginfo is neither full nor partial")
	}
	v, err := strconv.ParseInt(strings.TrimSpace(ri.VersionAttr), 10, 64)
	if err != nil || v < 0 {
		return reginfo{}, errors.New("softphone: the reginfo has no version")
	}
	ri.Version = v
	return ri, nil
}

// outcome is what the reginfo means for the contact of the phone (contactUser in the user part of its URI) in the registrations
// of the public identities aors. Registrations of other identities do not count.
func (ri reginfo) outcome(aors []string, contactUser string) regOutcome {
	var o regOutcome
	for _, r := range ri.Registrations {
		if !slices.ContainsFunc(aors, func(a string) bool { return strings.EqualFold(strings.TrimSpace(r.AOR), a) }) {
			continue
		}
		mine := false
		for _, c := range r.Contacts {
			uri := strings.TrimSpace(c.URI)
			if len(uri) < 4 || !strings.EqualFold(uri[:4], "sip:") || !strings.HasPrefix(uri[4:], contactUser+"@") {
				continue
			}
			mine = true
			switch {
			case c.State == "terminated" || r.State == "terminated":
				o = o.worse(removed(c))
			case c.Event == "shortened":
				if e, ok := seconds(c.Expires); ok {
					o = o.worse(regOutcome{kind: outcomeShortened, event: "shortened", expires: e})
				}
			}
		}
		if !mine && r.State == "terminated" {
			o = o.worse(regOutcome{kind: outcomeEnded, event: "terminated"})
		}
	}
	return o
}

// removed is the outcome of a contact of the phone that the network removed.
func removed(c reginfoContact) regOutcome {
	switch c.Event {
	case "rejected":
		return regOutcome{kind: outcomeRejected, event: c.Event}
	case "deactivated":
		return regOutcome{kind: outcomeDeactivated, event: c.Event}
	case "probation":
		after, _ := seconds(c.RetryAfter)
		return regOutcome{kind: outcomeProbation, event: c.Event, retryAfter: min(after, maxBackoff)}
	case "unregistered", "expired":
		return regOutcome{kind: outcomeEnded, event: c.Event}
	}
	return regOutcome{kind: outcomeEnded, event: "terminated"}
}

// seconds reads a count of seconds of at most 32 bits.
func seconds(s string) (time.Duration, bool) {
	n, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
	if err != nil {
		return 0, false
	}
	return time.Duration(n) * time.Second, true
}

// regWatch takes the NOTIFY requests of the reg event for the upkeep of one registration, and hands the upkeep what they mean.
// The link calls take from its read loop, in the order the NOTIFY requests arrived; mu is taken under no other lock and takes none.
type regWatch struct {
	wake    chan struct{} // capacity 1: an outcome waits for the upkeep
	renewal chan struct{} // capacity 1: the notifier ended the subscription; subscribe again

	mu          sync.Mutex
	dropped     bool            // Unregister, Close or the end of the registration dropped the subscription
	aors        []string        // the public identities whose registration counts
	contactUser string          // the user part of the contact of the phone
	d           *subDialog      // the dialog of the subscription; nil before the first SUBSCRIBE and after it was forgotten
	pending     regOutcome      // what the NOTIFY requests meant that the upkeep has not taken yet
	pendingSent <-chan struct{} // closed once the NOTIFY of pending was answered
	ended       termination     // what the NOTIFY that ended the subscription said, until keepSubscribed takes it
	warned      bool            // the failure of a subscription was logged as a warning
}

// termination is what a NOTIFY with Subscription-State terminated said (RFC 6665 4.1.3).
type termination struct {
	reason        string        // the reason, in lower case; "" when none was given
	retryAfter    time.Duration // the retry-after; 0 when none was given
	hasRetryAfter bool
}

// resubscribe reports whether the subscription is made again after the notifier ended it, and the least time to wait first, per
// RFC 6665 4.1.3. rejected, noresource, invariant and a reason the phone does not know: never, until the next registration.
// deactivated and timeout: after the backoff. probation, giveup and no reason: after the backoff, and at least the retry-after in
// full when one was given; a retry-after above maxBackoff is not waited for by timer: never. keepSubscribed bounds the times in a
// row (maxResubscribes).
func (t termination) resubscribe() (bool, time.Duration) {
	switch t.reason {
	case "deactivated", "timeout":
		return true, 0
	case "probation", "giveup", "":
		if t.hasRetryAfter && t.retryAfter > maxBackoff {
			return false, 0
		}
		return true, t.retryAfter
	}
	return false, 0
}

// readTermination reads the parameters of a Subscription-State terminated.
func readTermination(params string) termination {
	var t termination
	for param := range strings.SplitSeq(params, ";") {
		name, v, _ := strings.Cut(strings.TrimSpace(param), "=")
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "reason":
			t.reason = strings.ToLower(v)
		case "retry-after":
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil && !errors.Is(err, strconv.ErrRange) {
				continue // not a number: as if none was given
			}
			t.retryAfter, t.hasRetryAfter = time.Duration(n)*time.Second, true // ErrRange sets n to the largest uint32
		}
	}
	return t
}

// subDialog is the dialog of one subscription (RFC 6665).
type subDialog struct {
	callID, fromTag, remoteTag string
	identity                   string   // the default public identity, in From and To
	target                     string   // the Request-URI: the identity, then the Contact of the 2xx
	routes                     []string // the Route: the Service-Route, then the Record-Route of the 2xx in reverse
	cseq                       uint32   // of the last SUBSCRIBE
	expiresAt                  time.Duration
	notifyExpires              int // the expires of the Subscription-State of a NOTIFY since the last SUBSCRIBE; 0: none

	notified             bool // a NOTIFY was taken
	lastCSeq             uint32
	lastBranch           string
	lastCode             int
	lastReason           string
	version              int64 // of the last reginfo
	versioned, endedByUA bool  // a reginfo was read; the notifier ended the subscription
}

func newRegWatch(contactUser string) *regWatch {
	return &regWatch{wake: make(chan struct{}, 1), renewal: make(chan struct{}, 1), contactUser: contactUser}
}

// open starts a new dialog for the identity, over routes.
func (w *regWatch) open(identity, impu string, routes []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.aors = []string{identity, impu}
	w.d = &subDialog{callID: rand.Text() + "@robotelos-softphone", fromTag: rand.Text(), identity: identity, target: identity, routes: routes}
}

// forget ends the dialog locally: a later NOTIFY of it gets 481. The next subscription starts afresh: an end of this one that
// was not taken is cleared.
func (w *regWatch) forget() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.d, w.ended = nil, termination{}
	select {
	case <-w.renewal:
	default:
	}
}

// takeTermination returns what the NOTIFY that ended the subscription said, and clears it.
func (w *regWatch) takeTermination() termination {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.ended
	w.ended = termination{}
	return t
}

// drop ends the dialog locally for good.
func (w *regWatch) drop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.d, w.dropped = nil, true
}

// warnOnce reports whether this is the first failure to be logged as a warning.
func (w *regWatch) warnOnce() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	first := !w.warned
	w.warned = true
	return first
}

// takeOutcome returns the outcome that waits and when its NOTIFY was answered, and clears it.
func (w *regWatch) takeOutcome() (regOutcome, <-chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	o, sent := w.pending, w.pendingSent
	w.pending, w.pendingSent = regOutcome{}, nil
	return o, sent
}

// expired reports whether the subscription of the dialog has ended at now, on the monotonic clock.
func (w *regWatch) expired(now time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.d == nil || now >= w.d.expiresAt
}

// request writes the next SUBSCRIBE of the dialog.
func (w *regWatch) request(l *link, contactUser string, proxy string) (*sip.Request, error) {
	w.mu.Lock()
	d := w.d
	if d == nil {
		w.mu.Unlock()
		return nil, errors.New("softphone: the subscription has no dialog")
	}
	d.cseq++
	d.notifyExpires = 0
	seq, target, routes, identity, callID, fromTag, remoteTag := d.cseq, d.target, slices.Clone(d.routes), d.identity, d.callID, d.fromTag, d.remoteTag
	w.mu.Unlock()
	var uri sip.Uri
	if err := sip.ParseUri(target, &uri); err != nil {
		return nil, fmt.Errorf("softphone: read the SIP URI %q: %w", target, err)
	}
	req := sip.NewRequest(sip.SUBSCRIBE, uri)
	via := &sip.ViaHeader{ProtocolName: "SIP", ProtocolVersion: "2.0", Transport: "UDP", Host: l.local.Addr().String(), Port: int(l.local.Port()), Params: sip.NewParams()}
	via.Params.Add("rport", "")
	via.Params.Add("branch", newBranch())
	maxForwards, id := sip.MaxForwardsHeader(70), sip.CallIDHeader(callID)
	req.AppendHeader(via)
	req.AppendHeader(&maxForwards)
	if route := strings.Join(routes, ", "); route != "" {
		req.AppendHeader(sip.NewHeader("Route", route))
	}
	req.AppendHeader(sip.NewHeader("From", fmt.Sprintf("<%s>;tag=%s", identity, fromTag)))
	to := "<" + identity + ">"
	if remoteTag != "" {
		to += ";tag=" + remoteTag
	}
	req.AppendHeader(sip.NewHeader("To", to))
	req.AppendHeader(&id)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: seq, MethodName: sip.SUBSCRIBE})
	req.AppendHeader(sip.NewHeader("Contact", "<sip:"+contactUser+"@"+l.local.String()+">"))
	req.AppendHeader(sip.NewHeader("Event", "reg"))
	req.AppendHeader(sip.NewHeader("Accept", "application/reginfo+xml"))
	req.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(subscribeExpires)))
	req.SetBody(nil)
	req.SetTransport("UDP")
	req.SetDestination(proxy)
	req.Laddr = sip.Addr{IP: l.local.Addr().AsSlice(), Port: int(l.local.Port())}
	_, _, _ = req.From(), req.To(), req.Contact()
	if size := len(req.String()); size > maxUDPMessage {
		return nil, fmt.Errorf("softphone: the SUBSCRIBE has %d bytes, more than the %d bytes that SIP sends over UDP", size, maxUDPMessage)
	}
	return req, nil
}

// confirm takes the 2xx of a SUBSCRIBE at now on the monotonic clock: the tag, remote target and route set of the dialog, unless a
// NOTIFY set the tag first (RFC 6665 4.4.1), and the time of the subscription: that of a NOTIFY since the SUBSCRIBE, else the
// Expires of the 2xx (TS 24.229 5.1.1.3). It returns that time.
func (w *regWatch) confirm(res *sip.Response, now time.Duration) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	d := w.d
	if d == nil {
		return 0
	}
	if d.remoteTag == "" {
		d.remoteTag = toTag(res)
	}
	if contacts := routeEntries(headerValues(res, "Contact", "m")); len(contacts) > 0 {
		if target := contactURI(contacts[0]); checkURI("target", target) == nil && sip.ParseUri(target, &sip.Uri{}) == nil {
			routes := routeEntries(headerValues(res, "Record-Route"))
			slices.Reverse(routes)
			d.target, d.routes = target, routes
		}
	}
	granted := subscribeExpires
	if values := headerValues(res, "Expires"); len(values) > 0 {
		if v := atoiOr(values[0], -1); v > 0 {
			granted = min(v, subscribeExpires)
		}
	}
	if d.notifyExpires > 0 {
		granted = d.notifyExpires
	}
	life := time.Duration(granted) * time.Second
	d.expiresAt = now + life
	return life
}

// take decides the answer to a NOTIFY, in the order the NOTIFY requests arrived, and hands its meaning to the upkeep. sent is
// closed once the answer has been sent.
func (w *regWatch) take(req *sip.Request, sent <-chan struct{}) (int, string) {
	callID, cseq, branch := "", uint32(0), ""
	if id := req.CallID(); id != nil {
		callID = string(*id)
	}
	if c := req.CSeq(); c != nil {
		cseq = c.SeqNo
	}
	if via := req.Via(); via != nil {
		branch, _ = via.Params.Get("branch")
	}
	fromTag := ""
	if from := req.From(); from != nil {
		fromTag, _ = from.Params.Get("tag")
	}
	event, eventParams, _ := strings.Cut(requestHeader(req, "Event", "o"), ";")
	w.mu.Lock()
	defer w.mu.Unlock()
	d := w.d
	switch {
	case w.dropped || d == nil || callID != d.callID || toTag(req) != d.fromTag || (d.remoteTag != "" && fromTag != d.remoteTag),
		strings.Contains(strings.ToLower(eventParams), "id="): // the SUBSCRIBE carried no id
		return 481, "Call/Transaction Does Not Exist"
	case !strings.EqualFold(strings.TrimSpace(event), "reg"):
		return 489, "Bad Event"
	case d.notified && cseq == d.lastCSeq && branch == d.lastBranch: // a repeat
		return d.lastCode, d.lastReason
	case d.notified && cseq <= d.lastCSeq: // out of order (RFC 3261 12.2.2)
		return 500, "Server Internal Error"
	}
	code, reason := w.read(d, req, fromTag, sent)
	d.notified, d.lastCSeq, d.lastBranch, d.lastCode, d.lastReason = true, cseq, branch, code, reason
	return code, reason
}

// read reads a NOTIFY of the dialog d, under mu.
func (w *regWatch) read(d *subDialog, req *sip.Request, fromTag string, sent <-chan struct{}) (int, string) {
	if d.remoteTag == "" {
		d.remoteTag = fromTag // before the 2xx of the SUBSCRIBE (RFC 6665 4.4.1)
	}
	state, params, _ := strings.Cut(requestHeader(req, "Subscription-State"), ";")
	for param := range strings.SplitSeq(params, ";") {
		if name, v, ok := strings.Cut(strings.TrimSpace(param), "="); ok && strings.EqualFold(name, "expires") {
			if n := atoiOr(v, -1); n > 0 {
				d.notifyExpires = min(n, subscribeExpires)
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(state), "terminated") && !d.endedByUA {
		d.endedByUA = true
		w.ended = readTermination(params)
		signal(w.renewal)
	}
	body := req.Body()
	if len(body) == 0 {
		return 200, "OK"
	}
	if media, _, _ := strings.Cut(requestHeader(req, "Content-Type", "c"), ";"); !strings.EqualFold(strings.TrimSpace(media), "application/reginfo+xml") {
		return 415, "Unsupported Media Type"
	}
	ri, err := readReginfo(body)
	if err != nil {
		return 400, "Bad Request"
	}
	if d.versioned && ri.Version <= d.version {
		return 200, "OK" // older than what was read: it changes nothing
	}
	d.version, d.versioned = ri.Version, true
	o := ri.outcome(w.aors, w.contactUser)
	if o.kind != outcomeNone {
		if next := w.pending.worse(o); next != w.pending {
			w.pending, w.pendingSent = next, sent
		}
		signal(w.wake)
	}
	return 200, "OK"
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// requestHeader returns the value of the first header of req with one of the names.
func requestHeader(req *sip.Request, names ...string) string {
	for _, h := range req.Headers() {
		if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, h.Name()) }) {
			return h.Value()
		}
	}
	return ""
}

// subscription is the goroutine that keeps one subscription to the reg event.
type subscription struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// subscribe starts keeping a subscription to the reg event of the registration on l.
func (p *Phone) subscribe(ctx context.Context, l *link, w *regWatch) *subscription {
	ctx, cancel := context.WithCancel(ctx)
	s := &subscription{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		p.keepSubscribed(ctx, l, w)
	}()
	return s
}

// stop ends the goroutine and waits for it. It may be called more than once.
func (s *subscription) stop() {
	s.cancel()
	<-s.done
}

// keepSubscribed subscribes to the reg event of the default public identity (TS 24.229 5.1.1.3), refreshes the subscription
// before it ends, and subscribes again with a new dialog after a 481. It never fails the registration: a SUBSCRIBE that fails is
// logged, as a warning once, and sent again after a backoff when the failure may pass, at most maxSubscribeTries times in a row;
// the phone then learns of the registration only at its refresh.
//
// When the notifier ends the subscription, its reason decides (termination.resubscribe, RFC 6665 4.1.3): a new dialog after a
// backoff, or none. At most maxResubscribes ends in a row are followed by a new subscription; a 2xx alone does not reset that
// count, a subscription that stayed up resubscribeReset does. Once it gives up, the goroutine ends after one log line, the
// registration stays as it is, and only a registration made again (upkeep) starts a new subscription, with a new count.
func (p *Phone) keepSubscribed(ctx context.Context, l *link, w *regWatch) {
	p.regMu.Lock()
	identity, routes := p.reg.Identity, slices.Clone(p.reg.ServiceRoute)
	p.regMu.Unlock()
	impu := p.cfg.Subscriber.IMPU
	if scheme, _, _ := strings.Cut(strings.ToLower(identity), ":"); (scheme != "sip" && scheme != "sips") || checkURI("identity", identity) != nil ||
		sip.ParseUri(identity, &sip.Uri{}) != nil {
		identity = impu
	}
	fresh, tries, ends, upSince := true, 0, 0, time.Duration(-1)
	for {
		if fresh {
			w.open(identity, impu, routes)
			upSince = -1 // the new dialog is not up until its 2xx
		}
		res, err := p.subscribeOnce(ctx, l, w)
		if ctx.Err() != nil {
			return
		}
		status := 0
		if res != nil {
			status = res.StatusCode
		}
		var wait time.Duration
		failed := false
		switch {
		case err == nil && status < 300:
			if fresh {
				upSince = p.mono()
			}
			tries, fresh = 0, false
			life := w.confirm(res, p.mono())
			wait = life / 2
			if life > 2*refreshMargin {
				wait = life - refreshMargin
			}
			p.cfg.Log.Info("phone: subscribed to the reg event", "expires", life)
		case status == 481: // the dialog is gone: a new subscription (TS 24.229 5.1.1.3)
			tries++
			fresh = true
			if tries >= maxSubscribeTries {
				p.subscribeFailed(w, status, err, false)
				return
			}
			continue
		default:
			tries++
			retry := err != nil || slices.Contains([]int{408, 480, 500, 503, 504}, status)
			p.subscribeFailed(w, status, err, retry && tries < maxSubscribeTries)
			if !retry || tries >= maxSubscribeTries {
				return
			}
			wait, failed = p.backoff(tries, 0), true
		}
		woke, err := pause(ctx, p.subWait, wait, w.renewal)
		if !woke {
			if err != nil {
				return
			}
			// A failed refresh leaves the subscription until its expiry (RFC 6665 4.1.2.2), checked once the backoff has passed.
			fresh = fresh || (failed && w.expired(p.mono()))
			continue
		}
		t := w.takeTermination()
		if upSince >= 0 && p.mono()-upSince >= resubscribeReset {
			ends = 0
		}
		again, after := t.resubscribe()
		if !again || ends >= maxResubscribes {
			p.cfg.Log.Warn("phone: the notifier ended the subscription to the reg event; the registration is checked at its refresh",
				"reason", t.reason, "retry_after", t.retryAfter, "resubscribed", ends)
			return
		}
		ends++
		if p.subWait(ctx, p.backoff(ends, after)) != nil {
			return
		}
		fresh = true
	}
}

// subscribeFailed logs a SUBSCRIBE that failed: the first failure of the registration as a warning, the others for debugging.
func (p *Phone) subscribeFailed(w *regWatch, status int, err error, retry bool) {
	log := p.cfg.Log.Debug
	if w.warnOnce() {
		log = p.cfg.Log.Warn
	}
	log("phone: no subscription to the reg event; the registration is checked at its refresh", "status", status, "error", err, "retry", retry)
}

// subscribeOnce sends the next SUBSCRIBE of the dialog and waits for its final answer.
func (p *Phone) subscribeOnce(ctx context.Context, l *link, w *regWatch) (*sip.Response, error) {
	req, err := w.request(l, p.contactUser, p.cfg.Proxy.String())
	if err != nil {
		return nil, err
	}
	tx, err := l.transactions.Request(context.Background(), req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errSend, err)
	}
	defer tx.Terminate()
	for {
		select {
		case res := <-tx.Responses():
			if res.StatusCode < 200 {
				continue
			}
			return res, nil
		case <-tx.Done():
			return nil, fmt.Errorf("softphone: no final answer to SUBSCRIBE: %w", tx.Err())
		case <-ctx.Done():
			return nil, fmt.Errorf("softphone: stopped waiting for the answer to SUBSCRIBE: %w", context.Cause(ctx))
		}
	}
}

// pause waits for d with wait until ctx ends or wake signals. It reports whether wake signalled.
func pause(ctx context.Context, wait func(context.Context, time.Duration) error, d time.Duration, wake <-chan struct{}) (bool, error) {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop, woke := make(chan struct{}), make(chan bool, 1)
	go func() {
		select {
		case <-wake:
			cancel()
			woke <- true
		case <-stop:
			woke <- false
		}
	}()
	err := wait(wctx, d)
	close(stop)
	if <-woke {
		return true, nil
	}
	return false, err
}
