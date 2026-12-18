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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emiago/sipgo/sip"
)

const (
	// defaultExpires is the registration time a phone asks for when Subscriber.ExpiresSeconds is zero (TS 24.229 5.1.1.2.1).
	defaultExpires = 600000
	// maxRegisters is the most REGISTER requests that one Register or Unregister sends: the empty first form, an answer with
	// AUTS, and an answer with RES.
	maxRegisters = 3
	akaAlgorithm = "AKAv1-MD5"
)

var (
	// ErrNotRegistered is returned by Dial of a phone with a Subscriber that has no live registration, and by Unregister of a
	// phone that is not registered.
	ErrNotRegistered = errors.New("softphone: the phone is not registered")
	// ErrRegistered is returned by Register when the phone is registered already.
	ErrRegistered = errors.New("softphone: the phone is registered already")
	// ErrRegistering is returned by Register, Unregister, Dial and Close while a Register or Unregister is under way.
	ErrRegistering = errors.New("softphone: a registration or deregistration is under way")

	errNoSubscriber = errors.New("softphone: the phone has no Subscriber; its registration is made elsewhere")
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
	// Registered: the network took the registration. Registration.Expires says until when; the phone does not refresh it yet.
	Registered
	// Recovering is kept for the renewal of a registration that was lost. The phone does not enter it yet: it has no refresh.
	Recovering
	// Failed: the last Register or Unregister failed, or its outcome is unknown. A binding may exist in the network, so the
	// phone keeps its SIP socket and Unregister is allowed. Close releases the socket even then; a binding that Close could
	// not remove stays in the network until it expires, and a later Register may bind another port.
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

// Registration is what the network granted. Only State is set unless State is Registered.
type Registration struct {
	State          RegistrationState
	Identity       string    // the first P-Associated-URI of the 200, else the IMPU
	AssociatedURIs []string  // the P-Associated-URI of the 200, in order, without angle brackets
	ServiceRoute   []string  // the Service-Route of the 200, each entry as received; the route of the calls
	Expires        time.Time // when the registration ends; it is not refreshed, Dial fails from then on
}

// RegisterError is returned by Register and Unregister when the network refused, or when the outcome is not known.
type RegisterError struct {
	Status  int    // the final answer, for example 403; 0 when Unknown
	Reason  string // the reason phrase as sent, or why the phone refused the answer
	Unknown bool   // no final answer came: the registration may or may not have changed in the network
	err     error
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
// answer came (ctx ended or Timer F), and with other errors, for example a REGISTER too large for UDP. Every failure after the
// SIP socket was bound leaves the state Failed and the socket held.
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
	case p.reg.State == Registered:
		p.regMu.Unlock()
		return ErrRegistered
	}
	p.registering = true
	p.regMu.Unlock()

	l, err := p.holdRegistration()
	if err != nil {
		p.endOperation(nil)
		return err
	}
	res, challenged, err := p.exchange(ctx, l, p.requestedExpires())
	if err == nil && !challenged {
		err = &RegisterError{Status: res.StatusCode, Reason: "unauthenticated"} // nothing proved the network is the home network
	}
	var reg Registration
	if err == nil {
		reg, err = p.registrationOf(res)
	}
	if err != nil {
		p.cfg.Log.Warn("phone: registration failed", "error", err)
		p.endOperation(&Registration{State: Failed})
		return err
	}
	p.cfg.Log.Info("phone: registered", "expires", reg.Expires, "service_routes", len(reg.ServiceRoute))
	p.endOperation(&reg)
	return nil
}

// Unregister ends the registration with a REGISTER of Expires 0, challenged and answered like Register, and releases the SIP
// socket once the network took it. It is allowed when the phone is registered or its last registration failed. It returns
// ErrBusy without sending anything while a call lasts (TS 24.229 5.1.1.6.1), ErrNotRegistered when nothing is registered, and
// fails like Register otherwise; a failed Unregister leaves the state Failed and the socket held.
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
	p.regMu.Unlock()
	return p.deregister(ctx, false)
}

// Close unregisters a phone that holds its SIP socket for a registration, within a short limit of its own, and releases the
// socket even when the de-REGISTER failed; it returns that failure. It returns ErrBusy while a call lasts and ErrRegistering
// while a Register or Unregister runs, and then releases nothing. A phone without a registration has nothing to close. The phone
// may register again after Close.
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
		return nil
	}
	p.registering = true
	p.regMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), p.closeLimit)
	defer cancel()
	return p.deregister(ctx, true)
}

// Registration returns where the registration stands. A registration past its Expires is still reported Registered, with the
// deadline that has passed.
func (p *Phone) Registration() Registration {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	r := p.reg
	r.AssociatedURIs, r.ServiceRoute = slices.Clone(r.AssociatedURIs), slices.Clone(r.ServiceRoute)
	return r
}

// deregister sends the de-REGISTER and ends the operation. The socket is released when the network took it, or always.
func (p *Phone) deregister(ctx context.Context, always bool) error {
	l, err := p.holdRegistration()
	if err != nil {
		p.endOperation(nil)
		return err
	}
	_, _, err = p.exchange(ctx, l, 0)
	next := Registration{State: Unregistered}
	if err != nil {
		p.cfg.Log.Warn("phone: deregistration failed", "error", err)
		next.State = Failed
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
	p.endOperation(&next)
	return err
}

// endOperation ends a Register or Unregister and sets the registration, if reg is not nil.
func (p *Phone) endOperation(reg *Registration) {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	if reg != nil {
		p.reg = *reg
	}
	p.registering = false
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
// runs. It returns the route of the call.
func (p *Phone) claim() ([]string, error) {
	p.regMu.Lock()
	defer p.regMu.Unlock()
	route := p.cfg.Route
	if p.cfg.Subscriber != nil {
		switch {
		case p.registering:
			return nil, ErrRegistering
		case p.reg.State != Registered, !p.now().Before(p.reg.Expires):
			return nil, ErrNotRegistered
		}
		route = p.reg.ServiceRoute
	}
	if !p.busy.CompareAndSwap(false, true) {
		return nil, ErrBusy
	}
	return slices.Clone(route), nil
}

func (p *Phone) requestedExpires() int {
	if s := p.cfg.Subscriber.ExpiresSeconds; s > 0 {
		return s
	}
	return defaultExpires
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
			return nil, challenged, &RegisterError{Status: res.StatusCode, Reason: res.Reason}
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

// transact sends req and waits for its final answer. sipgo repeats the request and swallows repeated answers.
func (p *Phone) transact(ctx context.Context, l *link, req *sip.Request) (*sip.Response, error) {
	tx, err := l.transactions.Request(context.Background(), req)
	if err != nil {
		return nil, fmt.Errorf("softphone: send SIP: %w", err)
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
	maxForwards, callID := sip.MaxForwardsHeader(70), sip.CallIDHeader(p.regCallID)
	req.AppendHeader(via)
	req.AppendHeader(&maxForwards)
	req.AppendHeader(sip.NewHeader("From", fmt.Sprintf("<%s>;tag=%s", sub.IMPU, p.fromTag)))
	req.AppendHeader(sip.NewHeader("To", "<"+sub.IMPU+">"))
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: seq, MethodName: sip.REGISTER})
	req.AppendHeader(sip.NewHeader("Contact", "<"+p.contactURI(l)+">"))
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

// registrationOf reads the 200 of a REGISTER: the time granted to the contact of the phone (else the Expires header), the
// P-Associated-URI and the Service-Route. A Security-Server header is not needed: the phone sets up no IPsec.
func (p *Phone) registrationOf(res *sip.Response) (Registration, error) {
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
		return Registration{}, &RegisterError{Status: res.StatusCode, Reason: "the answer grants the contact no time"}
	}
	r := Registration{
		State: Registered, Identity: p.cfg.Subscriber.IMPU, Expires: p.now().Add(time.Duration(granted) * time.Second),
		ServiceRoute: routeEntries(headerValues(res, "Service-Route")),
	}
	for _, uri := range routeEntries(headerValues(res, "P-Associated-URI")) {
		if uri = contactURI(uri); uri != "" {
			r.AssociatedURIs = append(r.AssociatedURIs, uri)
		}
	}
	if len(r.AssociatedURIs) > 0 {
		r.Identity = r.AssociatedURIs[0]
	}
	return r, nil
}

func atoiOr(s string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return fallback
	}
	return n
}
