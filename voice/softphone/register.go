// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"crypto/md5" //nolint:gosec // HTTP digest (RFC 2617) with IMS AKA (RFC 3310) is defined over MD5
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emiago/sipgo/sip"
)

const (
	// defaultExpires is the registration time a phone asks for when Subscriber.ExpiresSeconds is zero (TS 24.229 5.1.1.2.1).
	defaultExpires = 600000
	// maxRegisters is the most REGISTER requests that one exchange sends: the empty first form, an answer with AUTS, and an
	// answer with RES. A 423 answered once with its Min-Expires (bindAsked) starts another exchange, so one Register sends up
	// to six.
	maxRegisters = 3
	akaAlgorithm = "AKAv1-MD5"

	// A registration is refreshed refreshMargin before it ends when more than twice that was granted, else at half the time
	// granted (TS 24.229 5.1.1.4.1).
	refreshMargin = 600 * time.Second
	// upkeepTick is the longest the upkeep waits before it reads the clocks again, so that a jump of the wall clock (a device
	// that slept) brings the refresh forward.
	upkeepTick = time.Minute
	// After a failed refresh the phone waits a random time between 50 and 100 % of min(maxBackoff, baseBackoff * 2^failures)
	// (RFC 5626 4.5, with the base time of a phone whose only flow failed), and at least the Retry-After of the answer, up to
	// maxBackoff.
	baseBackoff = 30 * time.Second
	maxBackoff  = 1800 * time.Second
	// maxRecoveries is how many refreshes after the first failed one may fail before the registration is Failed.
	maxRecoveries = 5
	// statusIntervalTooBrief is answered once more with the Min-Expires of the answer (RFC 3261 10.2.8, TS 24.229 5.1.1.2.1).
	statusIntervalTooBrief = 423
)

var (
	// ErrNotRegistered is returned by Dial of a phone with a Subscriber that has no live registration, and by Unregister of a
	// phone that is not registered.
	ErrNotRegistered = errors.New("softphone: the phone is not registered")
	// ErrRegistered is returned by Register when the phone is registered already, or recovering its registration.
	ErrRegistered = errors.New("softphone: the phone is registered already")
	// ErrRegistering is returned by Register, Unregister, Dial and Close while a Register, Unregister or Close is under way. A
	// refresh is not one of them: Dial works during it, and Unregister and Close stop it.
	ErrRegistering = errors.New("softphone: a registration or deregistration is under way")

	errNoSubscriber = errors.New("softphone: the phone has no Subscriber; its registration is made elsewhere")
	// errSend wraps every error of starting the transaction of a REGISTER, which writes it for the first time: the REGISTER
	// may not have left. RFC 3261 8.1.3.1 counts a transport error as a 503.
	errSend = errors.New("softphone: send SIP")
)

// Subscriber is the IMS subscription a phone registers with itself (TS 24.229 5.1.1.2, IMS AKA of TS 33.203).
type Subscriber struct {
	// IMPI is the private user identity, for example "alice@ims.example". It is the username of the digest.
	IMPI string
	// IMPU is the public user identity that is registered, a sip: or sips: URI such as "sip:alice@ims.example". Its host is
	// the home domain: the Request-URI of REGISTER and the realm of the first one.
	IMPU string
	// AKA answers the challenges of the network, for example a *Milenage.
	AKA AKA
	// ExpiresSeconds is the registration time asked for; zero asks for 600000 s. The network may grant less.
	ExpiresSeconds int
}

// RegistrationState is where the registration of a phone stands.
type RegistrationState int

const (
	// Unregistered: no registration was made, or Unregister ended it.
	Unregistered RegistrationState = iota
	// Registered: the network took the registration. Registration.Expires says until when; the phone refreshes it before then.
	Registered
	// Recovering: a refresh failed in a way that may pass (no answer, a REGISTER that could not be sent, or 403, 408, 480 or
	// 5xx). The phone sends it again after a backoff from the same SIP socket, and returns to Registered when the network takes
	// it, or goes to Failed when it fails for good; a phone whose address changed does not recover. Dial fails with
	// ErrNotRegistered meanwhile, Register with ErrRegistered; Unregister and Close are allowed. The binding of the last grant
	// stays in the network until Registration.Expires.
	Recovering
	// Failed: the last Register or Unregister failed, or its outcome is unknown, or a refresh failed for good. A binding may
	// exist in the network, so the phone keeps its SIP socket and Unregister and Register are allowed. Close releases the socket
	// even then; a binding that Close could not remove stays in the network until it expires, and a later Register may bind
	// another port.
	Failed
)

func (s RegistrationState) String() string {
	switch s {
	case Unregistered:
		return "unregistered"
	case Registered:
		return "registered"
	case Recovering:
		return "recovering"
	case Failed:
		return "failed"
	}
	return "RegistrationState(" + strconv.Itoa(int(s)) + ")"
}

// Registration is what the network granted. When State is Registered, the fields are those of the last 200, of the Register or
// of the latest refresh. When it is Recovering, they stay those of the last grant and Err says why the refresh failed. When it
// is Failed, only State and Err are set; when it is Unregistered, only State.
type Registration struct {
	State          RegistrationState
	Identity       string   // the first P-Associated-URI of the 200, else the IMPU
	AssociatedURIs []string // the P-Associated-URI of the 200, in order, without angle brackets
	ServiceRoute   []string // the Service-Route of the 200, each entry as received; the route of the calls
	// Expires is when the binding of the last grant ends, on the wall clock at the grant. Dial fails from then on, and so it
	// does once that much time has passed on the monotonic clock, whichever comes first: a wall clock set back does not extend
	// a registration. The phone refreshes it before then.
	Expires time.Time
	// Err is why the registration is Failed or Recovering, for example a *RegisterError, ErrNetworkAuthentication, or a
	// *NetworkDeregistered when the network ended or took back the registration, or a *FlowError when the keep-alive found the flow
	// to the proxy broken (also Failed, after maxRecoveries+1 flow failures in a row, although the last REGISTER got a 200); nil in
	// the other states. It holds no secret:
	// no nonce, digest answer, RES or key.
	Err error

	flow flowTerms // what the 200 said about the keep-alive and the public address
}

// clone returns r with lists of its own.
func (r Registration) clone() Registration {
	r.AssociatedURIs, r.ServiceRoute = slices.Clone(r.AssociatedURIs), slices.Clone(r.ServiceRoute)
	return r
}

// RegisterError is returned by Register and Unregister when the network refused, or when the outcome is not known.
type RegisterError struct {
	Status  int    // the final answer, for example 403; 0 when Unknown
	Reason  string // the reason phrase as sent, or why the phone refused the answer
	Unknown bool   // no final answer came: the registration may or may not have changed in the network
	err     error

	retryAfter time.Duration // the Retry-After of a refusal, in seconds only, at most maxBackoff; 0 when none was readable
	minExpires int           // the Min-Expires of a 423; 0 when none was readable
}

func (e *RegisterError) Error() string {
	if e.Unknown {
		return fmt.Sprintf("softphone: the outcome of the registration is unknown: %s: %v", e.Reason, e.err)
	}
	return fmt.Sprintf("softphone: the registration was refused: %d %s", e.Status, e.Reason)
}

func (e *RegisterError) Unwrap() error { return e.err }

// Register registers the Subscriber with IMS AKA and returns once the network took it. The first REGISTER binds the SIP socket,
// which the phone keeps until Unregister succeeds or Close: calls go out from the registered contact.
//
// It fails with ErrRegistered when the phone is registered, with ErrRegistering while another Register or Unregister runs, with
// ErrNetworkAuthentication when the network failed authentication, with a *RegisterError when the network refused or no final
// answer came (ctx ended or Timer F), and with other errors, for example a REGISTER too large for UDP or one that could not be
// sent. A 423 is answered once more with its Min-Expires when that asks for more. Every failure after the
// SIP socket was bound leaves the state Failed and the socket held. It fails with ErrRegistered also while the phone recovers
// its registration.
//
// Once the network took it, the phone keeps the registration up in a goroutine of its own until Unregister or Close: it
// refreshes it before it ends and recovers it after a refresh that failed in a way that may pass (see Recovering). Each change
// of the registration is told to Listener.RegistrationChanged.
func (p *Phone) Register(ctx context.Context) error {
	if p.cfg.Subscriber == nil {
		return errNoSubscriber
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("softphone: register: %w", err)
	}
	p.regMu.Lock()
	switch {
	case p.registering:
		p.regMu.Unlock()
		return ErrRegistering
	case p.reg.State == Registered, p.reg.State == Recovering:
		p.regMu.Unlock()
		return ErrRegistered
	}
	p.registering = true
	p.regMu.Unlock()
	p.stopUpkeep() // an upkeep that ended in Failed may still be returning
	p.regMu.Lock()
	p.minExpires = 0 // a new registration asks for the Subscriber's time again
	p.regMu.Unlock()
	p.note.start(p.cfg.Listener)

	l, err := p.holdRegistration()
	if err != nil {
		p.endOperation(nil, 0, nil)
		return err
	}
	reg, granted, err := p.bindAsked(ctx, l)
	if err != nil {
		p.cfg.Log.Warn("phone: registration failed", "error", err)
		p.endOperation(&Registration{State: Failed, Err: err}, 0, nil)
		return err
	}
	p.cfg.Log.Info("phone: registered", "granted", granted, "service_routes", len(reg.ServiceRoute))
	p.endOperation(&reg, granted, l)
	return nil
}

// bindAsked binds with the registration time asked for, and once more with the Min-Expires of a 423 that asks for more than was
// asked (TS 24.229 5.1.1.2.1, RFC 3261 10.2.8). The phone keeps that Min-Expires and asks for it in every later refresh of the
// registration, so that a refresh costs no 423 again. Register and the upkeep use it.
func (p *Phone) bindAsked(ctx context.Context, l *link) (Registration, time.Duration, error) {
	expires := p.requestedExpires()
	reg, granted, err := p.bind(ctx, l, expires)
	var re *RegisterError
	if errors.As(err, &re) && re.Status == statusIntervalTooBrief && re.minExpires > expires {
		p.regMu.Lock()
		p.minExpires = re.minExpires
		p.regMu.Unlock()
		reg, granted, err = p.bind(ctx, l, re.minExpires)
	}
	return reg, granted, err
}

// bind sends REGISTER with expires until a final answer and reads the 200. An unchallenged 200 is refused: nothing proved that
// the network is the home network.
func (p *Phone) bind(ctx context.Context, l *link, expires int) (Registration, time.Duration, error) {
	res, challenged, err := p.exchange(ctx, l, expires)
	if err == nil && !challenged {
		err = &RegisterError{Status: res.StatusCode, Reason: "unauthenticated"}
	}
	if err != nil {
		return Registration{}, 0, err
	}
	return p.registrationOf(res)
}

// Unregister ends the registration with a REGISTER of Expires 0, challenged and answered like Register, and releases the SIP
// socket once the network took it. It is allowed when the phone is registered, recovers its registration, or its last
// registration failed. It first stops the upkeep of the registration and waits for it, which ends a refresh under way (its
// outcome is then not known, and does not matter: the de-REGISTER follows). It returns ErrBusy without sending anything while a
// call lasts (TS 24.229 5.1.1.6.1), ErrNotRegistered when nothing is registered, and fails like Register otherwise; a failed
// Unregister leaves the state Failed and the socket held. It may be called from Listener.RegistrationChanged.
func (p *Phone) Unregister(ctx context.Context) error {
	if p.cfg.Subscriber == nil {
		return errNoSubscriber
	}
	p.regMu.Lock()
	switch {
	case p.registering:
		p.regMu.Unlock()
		return ErrRegistering
	case p.busy.Load():
		p.regMu.Unlock()
		return ErrBusy
	case p.reg.State == Unregistered:
		p.regMu.Unlock()
		return ErrNotRegistered
	}
	p.registering = true
	ended := p.regLink == nil // the network ended the registration and the socket is released: nothing to remove
	p.regMu.Unlock()
	p.stopUpkeep()
	p.note.start(p.cfg.Listener)
	if ended {
		p.endOperation(&Registration{State: Unregistered}, 0, nil)
		return nil
	}
	return p.deregister(ctx, false)
}

// Close unregisters a phone that holds its SIP socket for a registration, within a short limit of its own, and releases the
// socket even when the de-REGISTER failed; it returns that failure. Like Unregister it first stops the upkeep of the
// registration. It returns ErrBusy while a call lasts and ErrRegistering while a Register or Unregister runs, and then releases
// nothing. A phone without a registration has nothing to close. Once Close has returned, no goroutine of the registration is
// left, except the one that tells the Listener the final Unregistered or Failed, which ends when that callback returns. The phone
// may register again after Close. It may be called from Listener.RegistrationChanged.
func (p *Phone) Close() error {
	p.regMu.Lock()
	switch {
	case p.busy.Load():
		p.regMu.Unlock()
		return ErrBusy
	case p.registering:
		p.regMu.Unlock()
		return ErrRegistering
	case p.regLink == nil:
		p.regMu.Unlock()
		p.stopUpkeep() // one that ended the registration for the network may still be returning
		return nil
	}
	p.registering = true
	p.regMu.Unlock()
	p.stopUpkeep()
	p.note.start(p.cfg.Listener)
	ctx, cancel := context.WithTimeout(context.Background(), p.closeLimit)
	defer cancel()
	return p.deregister(ctx, true)
}

// Registration returns where the registration stands. A registration past its Expires stays Registered until its refresh has an
// outcome, with the deadline that has passed.
func (p *Phone) Registration() Registration {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	return p.reg.clone()
}

// deregister sends the de-REGISTER and ends the operation. The socket is released when the network took it, or always.
func (p *Phone) deregister(ctx context.Context, always bool) error {
	l, err := p.holdRegistration()
	if err != nil {
		p.endOperation(nil, 0, nil)
		return err
	}
	_, _, err = p.exchange(ctx, l, 0)
	next := Registration{State: Unregistered}
	if err != nil {
		p.cfg.Log.Warn("phone: deregistration failed", "error", err)
		next = Registration{State: Failed, Err: err}
	} else {
		p.cfg.Log.Info("phone: unregistered")
	}
	p.regMu.Lock()
	var released *link
	if err == nil || always {
		released, p.regLink = p.regLink, nil
	}
	p.regMu.Unlock()
	if released != nil {
		p.release(released)
	}
	p.endOperation(&next, 0, nil)
	return err
}

// endOperation ends a Register, Unregister or Close. It sets the registration, if reg is not nil, with the time granted; a
// registration that was granted starts its upkeep on l. Once the registration holds no socket, the notifier ends after it has
// told the last state.
func (p *Phone) endOperation(reg *Registration, granted time.Duration, l *link) {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	if reg != nil {
		p.setRegistration(*reg, granted)
	}
	if reg != nil && reg.State == Registered {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		p.upkeepCancel, p.upkeepDone = cancel, done
		go func() {
			defer close(done)
			p.upkeep(ctx, l)
		}()
	}
	if p.regLink == nil {
		p.note.end()
	}
	p.registering = false
}

// setRegistration sets the registration and tells the Listener, under regMu. A granted time starts the clocks of the grant:
// Expires is the wall clock now plus granted.
func (p *Phone) setRegistration(r Registration, granted time.Duration) {
	if granted > 0 {
		p.granted, p.grantWall, p.grantMono, p.refreshBy = granted, p.now(), p.mono(), 0
		r.Expires = p.grantWall.Add(granted)
	}
	p.reg = r
	p.note.publish(r.clone())
}

// sinceGrant is how long ago the last grant was, under regMu: the longer of the time on the wall clock and on the monotonic
// clock. A wall clock that jumps forward (a device that slept) shortens what is left; one set back does not lengthen it.
func (p *Phone) sinceGrant() time.Duration {
	return max(p.now().Sub(p.grantWall), p.mono()-p.grantMono)
}

// stopUpkeep ends the upkeep of the registration, if one runs, and waits for it. The caller holds no lock.
func (p *Phone) stopUpkeep() {
	p.regMu.Lock()
	cancel, done := p.upkeepCancel, p.upkeepDone
	p.upkeepCancel, p.upkeepDone = nil, nil
	p.regMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// holdRegistration returns the link that the registration holds, and binds it on first use.
func (p *Phone) holdRegistration() (*link, error) {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	if p.regLink == nil {
		l, err := p.hold()
		if err != nil {
			return nil, err
		}
		p.regLink = l
	}
	return p.regLink, nil
}

// claim decides whether Dial may start a call, under the same lock as Unregister, so that no INVITE leaves while a de-REGISTER
// runs. A refresh does not stop a call. It returns the route of the call.
func (p *Phone) claim() ([]string, error) {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	route := p.cfg.Route
	if p.cfg.Subscriber != nil {
		switch {
		case p.registering:
			return nil, ErrRegistering
		case p.reg.State != Registered, p.sinceGrant() >= p.granted:
			return nil, ErrNotRegistered
		}
		route = p.reg.ServiceRoute
	}
	if !p.busy.CompareAndSwap(false, true) {
		return nil, ErrBusy
	}
	return slices.Clone(route), nil
}

// requestedExpires is the registration time a REGISTER asks for: Subscriber.ExpiresSeconds or defaultExpires, and at least the
// Min-Expires that a 423 to this registration named. The caller holds no lock.
func (p *Phone) requestedExpires() int {
	s := p.cfg.Subscriber.ExpiresSeconds
	if s <= 0 {
		s = defaultExpires
	}
	p.regMu.Lock()
	defer p.regMu.Unlock()
	return max(s, p.minExpires)
}

// digestAnswer is what the Authorization header of a REGISTER carries.
type digestAnswer struct {
	realm, nonce, response string
	qop, nc, cnonce        string // empty without qop
	opaque, auts           string // empty when the challenge or the answer has none
}

// exchange sends REGISTER requests with expires until a final answer other than a challenge, and answers up to maxRegisters-1
// challenges with AKA. It reports whether a challenge was answered.
func (p *Phone) exchange(ctx context.Context, l *link, expires int) (*sip.Response, bool, error) {
	answer := digestAnswer{realm: p.lastRealm()} // the empty first form (TS 24.229 5.1.1.2.2)
	seen := map[string]bool{}
	challenged, macFailed := false, false
	for sent := 0; ; sent++ {
		req, err := p.registerRequest(l, expires, answer)
		if err != nil {
			return nil, challenged, err
		}
		res, err := p.transact(ctx, l, req)
		switch {
		case err != nil:
			return nil, challenged, err
		case macFailed: // the network has been told; whatever it answers, it did not authenticate
			return nil, challenged, ErrNetworkAuthentication
		case res.StatusCode >= 300 && res.StatusCode != sip.StatusUnauthorized:
			return nil, challenged, refusal(res)
		case res.StatusCode != sip.StatusUnauthorized:
			return res, challenged, nil
		case sent+1 == maxRegisters:
			return nil, challenged, &RegisterError{Status: res.StatusCode, Reason: res.Reason}
		}
		challenged = true
		ch, err := readChallenge(res)
		if err != nil {
			return nil, challenged, err
		}
		if seen[ch.nonce] {
			return nil, challenged, &RegisterError{Status: res.StatusCode, Reason: "the same challenge came again"}
		}
		seen[ch.nonce] = true
		p.regMu.Lock()
		p.realm = ch.realm
		p.regMu.Unlock()
		if answer, macFailed, err = p.answerChallenge(ch); err != nil {
			return nil, challenged, err
		}
	}
}

func (p *Phone) lastRealm() string {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	if p.realm != "" {
		return p.realm
	}
	return p.domain
}

// transact sends req and waits for its final answer. sipgo repeats the request and swallows repeated answers. Every error of
// starting the transaction wraps errSend: sipgo marks only some of them as transport errors, and none of them is an answer.
func (p *Phone) transact(ctx context.Context, l *link, req *sip.Request) (*sip.Response, error) {
	tx, err := p.sendRegister(context.Background(), l, req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errSend, err)
	}
	defer tx.Terminate() // the next REGISTER starts only after this one has ended
	for {
		select {
		case res := <-tx.Responses():
			if res.StatusCode < 200 {
				continue
			}
			p.cfg.Log.Info("phone: answer to REGISTER", "status", res.StartLine())
			return res, nil
		case <-tx.Done():
			return nil, &RegisterError{Unknown: true, Reason: "no final answer to REGISTER", err: tx.Err()}
		case <-ctx.Done():
			return nil, &RegisterError{Unknown: true, Reason: "stopped waiting for the answer to REGISTER", err: context.Cause(ctx)}
		}
	}
}

// registerRequest writes the next REGISTER of the registration: same Call-ID, the next CSeq, a new branch.
func (p *Phone) registerRequest(l *link, expires int, a digestAnswer) (*sip.Request, error) {
	sub := p.cfg.Subscriber
	var uri sip.Uri
	if err := sip.ParseUri(p.requestURI(), &uri); err != nil {
		return nil, fmt.Errorf("softphone: read the SIP URI %q: %w", p.requestURI(), err)
	}
	p.regMu.Lock()
	p.cseq++
	seq := p.cseq
	p.regMu.Unlock()
	req := sip.NewRequest(sip.REGISTER, uri)
	via := &sip.ViaHeader{ProtocolName: "SIP", ProtocolVersion: "2.0", Transport: "UDP", Host: l.local.Addr().String(), Port: int(l.local.Port()), Params: sip.NewParams()}
	via.Params.Add("rport", "")
	via.Params.Add("branch", newBranch())
	via.Params.Add("keep", "") // the phone sends keep-alives when the proxy asks (TS 24.229 5.1.1.2.1, RFC 6223 4.2.1)
	maxForwards, callID := sip.MaxForwardsHeader(70), sip.CallIDHeader(p.regCallID)
	req.AppendHeader(via)
	req.AppendHeader(&maxForwards)
	req.AppendHeader(sip.NewHeader("From", fmt.Sprintf("<%s>;tag=%s", sub.IMPU, p.fromTag)))
	req.AppendHeader(sip.NewHeader("To", "<"+sub.IMPU+">"))
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: seq, MethodName: sip.REGISTER})
	req.AppendHeader(sip.NewHeader("Contact", "<"+p.contactURI(l)+">"+p.cfg.FeatureTag.parameter()))
	req.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(expires)))
	req.AppendHeader(sip.NewHeader("Supported", "path"))
	req.AppendHeader(sip.NewHeader("Authorization", p.authorization(a)))
	req.SetBody(nil)
	req.SetTransport("UDP")
	req.SetDestination(p.cfg.Proxy.String())
	req.Laddr = sip.Addr{IP: l.local.Addr().AsSlice(), Port: int(l.local.Port())}
	_, _, _ = req.From(), req.To(), req.Contact()
	if size := len(req.String()); size > maxUDPMessage {
		return nil, fmt.Errorf("softphone: the REGISTER has %d bytes, more than the %d bytes that SIP sends over UDP", size, maxUDPMessage)
	}
	return req, nil
}

func (p *Phone) requestURI() string { return "sip:" + p.domain }

// contactURI is the contact of the phone: the user token of the phone at the address of its SIP socket.
func (p *Phone) contactURI(l *link) string { return "sip:" + p.contactUser + "@" + l.local.String() }

// authorization writes the Authorization header of a (RFC 3310, TS 24.229 5.1.1.2.2).
func (p *Phone) authorization(a digestAnswer) string {
	var b strings.Builder
	fmt.Fprintf(&b, `Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s", algorithm=%s`,
		p.cfg.Subscriber.IMPI, a.realm, a.nonce, p.requestURI(), a.response, akaAlgorithm)
	if a.qop != "" {
		fmt.Fprintf(&b, `, qop=%s, nc=%s, cnonce="%s"`, a.qop, a.nc, a.cnonce)
	}
	if a.opaque != "" {
		fmt.Fprintf(&b, `, opaque="%s"`, a.opaque)
	}
	if a.auts != "" {
		fmt.Fprintf(&b, `, auts="%s"`, a.auts)
	}
	return b.String()
}

// akaChallenge is the AKAv1-MD5 challenge of a 401.
type akaChallenge struct {
	realm, nonce, opaque string
	qop                  string // "auth" or empty
}

// readChallenge reads the first AKAv1-MD5 challenge of a 401. A 401 without one, or with values that cannot be sent back
// quoted, is refused.
func readChallenge(res *sip.Response) (akaChallenge, error) {
	refused := func(why string) error { return &RegisterError{Status: res.StatusCode, Reason: why} }
	for _, value := range headerValues(res, "WWW-Authenticate") {
		params, ok := authParams(value)
		if !ok || !strings.EqualFold(params["algorithm"], akaAlgorithm) {
			continue
		}
		ch := akaChallenge{realm: params["realm"], nonce: params["nonce"], opaque: params["opaque"]}
		for _, v := range []string{ch.realm, ch.nonce, ch.opaque} {
			if strings.ContainsFunc(v, func(r rune) bool { return isControl(r) || r == '"' || r == '\\' }) {
				return akaChallenge{}, refused("the challenge holds a value that cannot be sent back")
			}
		}
		if ch.realm == "" || ch.nonce == "" {
			return akaChallenge{}, refused("the challenge has no realm or no nonce")
		}
		if qop, ok := params["qop"]; ok {
			if !slices.ContainsFunc(strings.Split(qop, ","), func(q string) bool { return strings.TrimSpace(q) == "auth" }) {
				return akaChallenge{}, refused("the challenge offers no qop auth")
			}
			ch.qop = "auth"
		}
		return ch, nil
	}
	return akaChallenge{}, refused("the challenge is not " + akaAlgorithm)
}

// authParams reads the parameters of a Digest challenge; quoted values may hold commas and escaped characters (RFC 2617).
func authParams(value string) (map[string]string, bool) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(value), " ")
	if !strings.EqualFold(scheme, "Digest") {
		return nil, false
	}
	out := map[string]string{}
	for rest = strings.TrimSpace(rest); rest != ""; rest = strings.TrimSpace(rest) {
		name, after, ok := strings.Cut(rest, "=")
		if !ok {
			return nil, false
		}
		after = strings.TrimLeft(after, " \t")
		var v string
		if strings.HasPrefix(after, `"`) {
			var b strings.Builder
			i := 1
			for ; i < len(after) && after[i] != '"'; i++ {
				if after[i] == '\\' && i+1 < len(after) {
					i++
				}
				b.WriteByte(after[i])
			}
			if i >= len(after) {
				return nil, false
			}
			v, after = b.String(), strings.TrimLeft(after[i+1:], " \t")
			if after != "" && after[0] != ',' {
				return nil, false
			}
			after = strings.TrimPrefix(after, ",")
		} else {
			v, after, _ = strings.Cut(after, ",")
			v = strings.TrimSpace(v)
		}
		out[strings.ToLower(strings.TrimSpace(name))] = v
		rest = after
	}
	return out, true
}

// answerChallenge runs AKA once on the challenge and writes the answer: the digest with RES as the password, AUTS with the
// digest of an empty password (RFC 3310 3.4), or, when the network failed authentication, an empty response and no AUTS
// (TS 24.229 5.1.1.5.3). macFailed reports the last.
func (p *Phone) answerChallenge(ch akaChallenge) (a digestAnswer, macFailed bool, err error) {
	nonce, err := base64.StdEncoding.DecodeString(ch.nonce)
	if err != nil || len(nonce) < akaRANDLen+akaAUTNLen {
		return digestAnswer{}, false, &RegisterError{Status: 401, Reason: "the nonce holds no RAND and AUTN"}
	}
	a = digestAnswer{realm: ch.realm, nonce: ch.nonce, opaque: ch.opaque}
	result, err := p.cfg.Subscriber.AKA.Authenticate(nonce[:akaRANDLen], nonce[akaRANDLen:akaRANDLen+akaAUTNLen])
	defer clear(result.RES)
	switch {
	case errors.Is(err, ErrNetworkAuthentication):
		return a, true, nil
	case err != nil:
		return digestAnswer{}, false, fmt.Errorf("softphone: answer the AKA challenge: %w", err)
	case len(result.AUTS) > 0:
		a.auts = base64.StdEncoding.EncodeToString(result.AUTS)
	case len(result.RES) == 0:
		return digestAnswer{}, false, errors.New("softphone: the AKA gave neither RES nor AUTS")
	}
	if ch.qop != "" {
		a.qop, a.nc, a.cnonce = ch.qop, "00000001", rand.Text() // a nonce is answered once, so its count is 1
	}
	a.response = digestResponse(string(sip.REGISTER), p.requestURI(), p.cfg.Subscriber.IMPI, ch.realm, result.RES, ch.nonce, a.qop, a.nc, a.cnonce)
	return a, false, nil
}

// digestResponse is the request-digest of RFC 2617 3.2.2.1 with algorithm MD5, as AKAv1-MD5 uses it with RES as the password
// (RFC 3310 3.3). Without qop it is the form of RFC 2069.
func digestResponse(method, uri, username, realm string, password []byte, nonce, qop, nc, cnonce string) string {
	h := func(parts ...[]byte) string {
		sum := md5.Sum(slices.Concat(parts...)) //nolint:gosec // required by the protocol
		return hex.EncodeToString(sum[:])
	}
	ha1 := h([]byte(username+":"+realm+":"), password)
	ha2 := h([]byte(method + ":" + uri))
	if qop == "" {
		return h([]byte(ha1 + ":" + nonce + ":" + ha2))
	}
	return h([]byte(ha1 + ":" + nonce + ":" + nc + ":" + cnonce + ":" + qop + ":" + ha2))
}

// refusal is the *RegisterError of a final answer of 300 or above other than 401, with its Retry-After and Min-Expires.
func refusal(res *sip.Response) *RegisterError {
	re := &RegisterError{Status: res.StatusCode, Reason: res.Reason}
	if values := headerValues(res, "Retry-After"); len(values) > 0 {
		re.retryAfter = retryAfterOf(values[0])
	}
	if values := headerValues(res, "Min-Expires"); len(values) > 0 {
		if v := atoiOr(values[0], 0); v > 0 && v <= math.MaxInt32 {
			re.minExpires = v
		}
	}
	return re
}

// retryAfterOf reads a Retry-After of delta-seconds, with or without a comment and parameters (RFC 3261 20.33), at most
// maxBackoff. Anything else, such as a date or a negative number, reads as 0.
func retryAfterOf(value string) time.Duration {
	value = strings.TrimSpace(value)
	digits := value
	if end := strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }); end >= 0 {
		rest := strings.TrimSpace(value[end:])
		if end == 0 || (rest[0] != ';' && rest[0] != '(') {
			return 0
		}
		digits = value[:end]
	}
	seconds, err := strconv.Atoi(digits)
	if err != nil {
		return 0
	}
	return time.Duration(min(seconds, int(maxBackoff/time.Second))) * time.Second
}

// registrationOf reads the 200 of a REGISTER: the time granted to the contact of the phone (else the Expires header), the
// P-Associated-URI and the Service-Route. A Security-Server header is not needed: the phone sets up no IPsec. Expires is set when
// the registration is taken.
func (p *Phone) registrationOf(res *sip.Response) (Registration, time.Duration, error) {
	granted, found := -1, false
	for _, contact := range routeEntries(headerValues(res, "Contact", "m")) {
		if !strings.HasPrefix(contactURI(contact), "sip:"+p.contactUser+"@") {
			continue
		}
		_, params, _ := strings.Cut(contact, ">")
		for param := range strings.SplitSeq(params, ";") {
			if name, v, ok := strings.Cut(strings.TrimSpace(param), "="); ok && strings.EqualFold(name, "expires") {
				granted, found = atoiOr(v, -1), true
			}
		}
	}
	if values := headerValues(res, "Expires"); !found && len(values) > 0 {
		granted, found = atoiOr(values[0], -1), true
	}
	if !found || granted <= 0 {
		return Registration{}, 0, &RegisterError{Status: res.StatusCode, Reason: "the answer grants the contact no time"}
	}
	r := Registration{
		State: Registered, Identity: p.cfg.Subscriber.IMPU, ServiceRoute: routeEntries(headerValues(res, "Service-Route")),
	}
	for _, uri := range routeEntries(headerValues(res, "P-Associated-URI")) {
		if uri = contactURI(uri); uri != "" {
			r.AssociatedURIs = append(r.AssociatedURIs, uri)
		}
	}
	if len(r.AssociatedURIs) > 0 {
		r.Identity = r.AssociatedURIs[0]
	}
	r.flow = flowOf(res)
	return r, time.Duration(min(granted, math.MaxInt32)) * time.Second, nil // no overflow of the clocks, whatever was granted
}

func atoiOr(s string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return fallback
	}
	return n
}
