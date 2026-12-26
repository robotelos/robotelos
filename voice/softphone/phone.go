// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package softphone is a SIP phone in pure Go. It places outgoing calls over UDP, one at a time, and talks G.711 (PCMU or PCMA) at 8 kHz.
//
// A phone either registers itself or is handed a registration made elsewhere. With Config.Subscriber it registers with IMS AKA
// over UDP (Register, Unregister; TS 24.229 5.1.1.2, RFC 3310), calls over the Service-Route of its registration and keeps the SIP
// socket of the registration until Unregister or Close. A goroutine of the registration refreshes it before it ends (TS 24.229
// 5.1.1.4.1) and, after a refresh that failed in a way that may pass, sends it again after a backoff (RFC 5626 4.5) as
// Recovering; Listener.RegistrationChanged hears of each change. Calls go on during a refresh.
//
// Once registered, the phone subscribes to the reg event package of its default public identity (RFC 3680, TS 24.229 5.1.1.3)
// and refreshes the subscription before it ends. What the NOTIFY requests say of its own contact counts: a shortened binding
// brings the refresh forward (5.1.1.5A); a contact deactivated, or on probation after its retry-after, registers again as
// Recovering; a registration that the network ended otherwise is Failed, and a rejected one also ends the call (5.1.1.7). In each
// case Registration.Err is a *NetworkDeregistered, and a Failed one has released the SIP socket: Unregister and Close then succeed
// without sending anything. A SUBSCRIBE that fails never fails the registration: the phone logs it once and then learns of the
// registration only at its next refresh, as before. Unregister and Close end the subscription locally, without a SUBSCRIBE of
// Expires 0.
//
// Config.FeatureTag adds one feature tag to the Contact of every REGISTER (RFC 3840); no other request carries it. New refuses a
// Value without a Name, a tag without a Subscriber, and a Name or Value with characters outside the ones FeatureTag names.
//
// Every REGISTER offers keep-alives (a bare keep in its Via, RFC 6223). When the 200 of a REGISTER answers with keep=N, the phone
// sends STUN Binding requests from its SIP socket to the P-CSCF every 80 to 100 % of N seconds (24 to 29 s for keep=0) while it
// is Registered, and stops when a later 200 carries no value; it never sends STUN that was not negotiated. No response after the
// retransmissions of RFC 5389, an error response, or a public address (XOR-MAPPED-ADDRESS) other than the one in the Via of the
// 200 makes it register again, as Recovering with a *FlowError (RFC 5626 4.4): at once after the first such failure, after the
// backoff of a failed refresh after the next ones in a row, and Failed with the *FlowError after the sixth, even though the last
// REGISTER got a 200. The count starts again once a probe of a registration passed (RFC 5626 4.5). Config.OptionsKeepAlive turns on a
// keep-alive of SIP OPTIONS instead, which is not standard, for a P-CSCF that negotiates none; Config.OptionsKeepAliveTarget
// addresses those OPTIONS to the P-CSCF's own address when the phone reaches it through one it does not own (a published port,
// a NAT), while they still go to the Proxy. The keep-alive stops before every
// REGISTER and when the socket is released. Every STUN datagram that arrives is taken by the phone and never logged. It sets up
// no IPsec security association (sec-agree), so a P-CSCF that requires one refuses it. Without a
// Subscriber the address it binds and the Service-Route it uses come from a registration made elsewhere, for example by SIPp in
// the IMS lab. A call goes like this:
//
//	phone, err := softphone.New(softphone.Config{Bind: contact, Proxy: pcscf, Identity: "sip:alice@ims.example", Route: route})
//	call, err := phone.Dial(ctx, "sip:room@ims.example") // returns once the far end has answered
//	err = call.Write(frame)                               // live audio: one 20 ms frame, never waits
//	err = call.Play(ctx, utterance)                       // or a whole utterance: returns when it was sent
//	err = call.SendDTMF(ctx, "12#")
//	err = call.Hangup(ctx)
//
// What the far end sends arrives at the [Listener]. However a call ends, it tears itself down (sockets and goroutines), then
// [Call.Done] is closed and [Call.Err] says why.
//
// While a call lasts, the phone sends one RTP packet every 20 ms. Each time it takes the first of: the next packet of a key press
// (SendDTMF), the next frame of Play, the next frame given to Write, or silence.
//
// Every 5 seconds the phone sends an RTCP report with the loss and jitter of what it receives, and a last one with a BYE when the call
// ends, before the SIP BYE. [Call.MediaStats] returns them over the whole stream. It offers rtcp-mux (RFC 5761); without it in the answer the
// reports go to the a=rtcp port of the audio section, or to the port above the audio, still from the audio socket, and reports that
// the far end sends to the port above that socket are not received. An answer without either line and with audio port 65535 gets no
// RTCP.
//
// The phone trusts little. It takes SIP only from the IP of the proxy and audio only from the address in the answer of the far end.
// RTCP may also come from the RTCP address of the answer.
// Targets, the identity and the routes are refused when they hold characters that could add SIP headers.
//
// A call may offer further media sections after its audio (WithMediaSections); the phone negotiates them and carries none of their
// data. A section is refused at once when it names audio, has no port or no format, holds a media, protocol or format that is not
// an SDP token (a protocol may hold "/"), or an attribute that is empty or holds a control character. An answer to such an offer
// ends the call before it is answered when its audio is not first, it has more sections than offered, a section differs in media
// or protocol or is malformed, or an accepted section has no usable IPv4 address.
//
// The SIP transport and transactions are those of the package sip of sipgo (ADR 0051): it reads and writes the SIP socket of
// the call, repeats requests, acknowledges refusals and keeps the timers. The phone writes INVITE, ACK, CANCEL and BYE itself and
// owns its dialog: a repeated 2xx gets the same ACK again, a 2xx of another fork gets an ACK and a BYE of its own, and a 2xx that
// crosses the CANCEL opens the dialog that the phone then ends. An INVITE larger than 1300 bytes is refused before it is sent,
// since sipgo sends no larger SIP message over UDP.
package softphone

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	mrand "math/rand/v2"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emiago/sipgo/sip"
)

// The audio of a call: G.711 (PCMU or PCMA, as the answer chose) at 8 kHz, in frames of 20 ms.
const (
	SampleRate    = 8000 // samples per second
	FrameSamples  = SampleRate / 50
	FrameDuration = 20 * time.Millisecond
)

var (
	// ErrBusy is returned by Dial while the phone is in a call.
	ErrBusy = errors.New("softphone: the phone is in a call")
	// ErrHungUp is why a call ended that this side ended with End or Hangup.
	ErrHungUp = errors.New("softphone: hung up")
	// ErrRemoteHangup is why a call ended that the far end ended with BYE.
	ErrRemoteHangup = errors.New("softphone: the far end hung up")
	// ErrMediaInactive is wrapped by the reason of a call that the phone ended because the far end sent no audio for
	// Config.MediaTimeout.
	ErrMediaInactive = errors.New("softphone: no media from the far end")
	// ErrEnded is returned by Write, Play and SendDTMF once the call has ended.
	ErrEnded = errors.New("softphone: the call has ended")
	// ErrBufferFull is returned by Write when the frames written before have not been sent yet.
	ErrBufferFull = errors.New("softphone: the send buffer is full")
	// ErrNoTelephoneEvent is returned by SendDTMF when the answer of the far end has no telephone-event (RFC 4733).
	ErrNoTelephoneEvent = errors.New("softphone: the far end accepts no telephone-event")
)

// RefusedError is returned by Dial when the far end refused the call with a final answer of 300 or above.
type RefusedError struct {
	Status int    // for example 486
	Reason string // the reason phrase as sent, for example "Busy Here"
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("softphone: the call was refused: %d %s", e.Status, e.Reason)
}

// DialError is returned by Dial when a call that had a Call-ID failed. Its text is the one of Err.
type DialError struct {
	CallID string // the SIP Call-ID of the call that failed
	Err    error  // why it failed, for example a *RefusedError or the error of ctx
}

func (e *DialError) Error() string { return e.Err.Error() }

func (e *DialError) Unwrap() error { return e.Err }

// Listener gets what happens in a call and to the registration. The phone calls it from its own goroutines: Ringing and Answered
// from the one of Dial, Audio from the one that plays out the jitter buffer, Digit from the one that receives, Sent from the one that
// sends. Audio and Digit never run at the same time, a lock keeps them apart; Sent may run beside them. Ended comes last, once per Dial
// that started, after every other callback of that call has returned; a Dial that failed ends without Answered.
//
// Each call method must return quickly, since it holds up the audio of the call. It may call End and Write of a Call that Dial has
// returned. It must not call Hangup, Play or SendDTMF, which wait for the call. The Call exists only once Dial has returned it: a
// call that still rings is cancelled with the ctx of Dial, not with End.
//
// RegistrationChanged comes from a goroutine of the registration's own, one call at a time, which a phone with a Subscriber
// starts with its first Register. It gets the latest registration only: when the registration changes again while the method
// still runs, the states between may be skipped, and the latest is always told. After Unregister or Close it gets the final state
// (Unregistered, or Failed when the de-REGISTER failed), and then the goroutine ends. It may call Register, Unregister, Close
// and Dial; a slow method delays only the next RegistrationChanged.
type Listener interface {
	Ringing()                           // the far end rings (180)
	Answered()                          // the far end answered; Dial is about to return the call
	Audio(at time.Time, pcm []int16)    // one frame of 20 ms from the far end
	Sent(at time.Time, pcm []int16)     // one frame of 20 ms that went out, silence included, key presses not
	Digit(at time.Time, digit string)   // the far end pressed a key (0-9, *, #, A-D); once per press, never given to Audio
	Ended(err error)                    // the call is over and torn down; err is what Call.Err reports
	RegistrationChanged(r Registration) // the registration of a phone with a Subscriber changed; r is a copy
}

// NopListener does nothing. Embed it to implement only some of Listener.
type NopListener struct{}

func (NopListener) Ringing()                 {}
func (NopListener) Answered()                {}
func (NopListener) Audio(time.Time, []int16) {}
func (NopListener) Sent(time.Time, []int16)  {}
func (NopListener) Digit(time.Time, string)  {}
func (NopListener) Ended(error)              {}

func (NopListener) RegistrationChanged(Registration) {}

// Config is what a phone needs to call.
type Config struct {
	// Bind is the local SIP address, the contact that was registered. IPv4 only. The audio binds a free port on the same IP.
	Bind netip.AddrPort
	// Proxy is the outbound proxy, the P-CSCF in IMS. Every SIP request goes there, and SIP is taken only from its IP.
	Proxy netip.AddrPort
	// Identity is the SIP URI of the caller, sent in From and P-Preferred-Identity. With a Subscriber it is the IMPU: empty
	// means the IMPU, and any other value is refused.
	Identity string
	// Route is the Service-Route of a registration made elsewhere, its entries in order and each as received, for example
	// "<sip:orig@pcscf.ims.example;lr>". The INVITE carries it as its Route. It is handed in, never discovered. With a
	// Subscriber it must be empty: the route is the Service-Route of the phone's own registration.
	Route []string
	// MediaTimeout ends a call when no RTP packet of the far end was accepted for so long, counted from the answer. Repeated and
	// late packets do not count. Zero: never.
	MediaTimeout time.Duration
	// Subscriber makes the phone register itself (Register, Unregister): Dial then needs a live registration. Nil: the
	// registration is made elsewhere and handed in with Bind, Identity and Route.
	Subscriber *Subscriber
	// OptionsKeepAlive turns on a keep-alive of SIP OPTIONS to the Proxy, at a random interval of 80 to 100 % of it, for example
	// DefaultOptionsKeepAlive; zero: off. It is not standard: it runs only when the 200 of a REGISTER negotiated no STUN
	// keep-alive (RFC 6223), for a proxy that answers OPTIONS but not STUN. Three probes in a row without a final answer within
	// 4 s, or an answer whose Via shows another public address, make the phone register again. It needs a Subscriber.
	OptionsKeepAlive time.Duration
	// OptionsKeepAliveTarget is the host, or host:port, that the OPTIONS keep-alive is addressed to: its Request-URI and To. The
	// datagrams still go to the Proxy. Empty: the Proxy. Not standard: it is for a P-CSCF reached through an address it does not
	// own (a published container port, a NAT, a proxy in front), which forwards an OPTIONS to that address instead of answering
	// it. Only an IPv4 address or a DNS name of letters, digits, dots and hyphens is taken, with an optional port of 1 to 65535.
	// It needs OptionsKeepAlive.
	OptionsKeepAliveTarget string
	// FeatureTag is a feature tag that every REGISTER carries as a parameter of its Contact, after the ">"; no other request
	// does. The zero value: none. It needs a Subscriber. It counts towards the 1300-byte limit of a REGISTER, so a long tag can
	// make the authenticated REGISTER too large only after the challenge. Comma lists, <...> strings, "!" and ":" in a value are
	// refused; a ":" must be given percent-encoded.
	FeatureTag FeatureTag
	Log        *slog.Logger // nil: nothing is logged
	Listener   Listener     // nil: NopListener
}

// FeatureTag is one feature tag of a Contact (RFC 3840).
type FeatureTag struct {
	Name  string // "+" and an ASCII letter, then ASCII letters, digits and ! ' . % -
	Value string // empty: the tag has no value; else ASCII letters, digits and - . % * _ + ` ' ~, sent quoted
}

// Phone places calls with one Config, one call at a time and any number in a row. Without a Subscriber it holds no socket
// between calls; with one, the registration holds the SIP socket from the first Register until Unregister succeeds or Close.
type Phone struct {
	cfg  Config
	busy atomic.Bool // true from the start of a Dial until its call has ended
	mu   sync.Mutex  // guards link and the count of its holders
	link *link       // the SIP socket while somebody holds it; a call and a registration hold it

	// Fixed by New: the home domain, and the Call-ID, From tag and Contact user of every REGISTER and INVITE contact.
	domain, regCallID, fromTag, contactUser string

	regMu        sync.Mutex // guards what follows; Dial and Unregister decide under it
	reg          Registration
	registering  bool               // a Register, Unregister or Close is under way
	regLink      *link              // the link that the registration holds
	minExpires   int                // the Min-Expires of a 423 to this registration; 0 until one came, and again at Register
	cseq         uint32             // the CSeq of the last REGISTER
	realm        string             // the realm of the last challenge
	granted      time.Duration      // the time of the last grant
	grantWall    time.Time          // the wall clock at the last grant
	grantMono    time.Duration      // the monotonic clock at the last grant
	refreshBy    time.Duration      // the monotonic clock by which a shortened binding is refreshed; 0: not shortened since the grant
	upkeepCancel context.CancelFunc // ends the upkeep of the registration; nil when none was started
	upkeepDone   chan struct{}      // closed when that upkeep has ended

	note notifier // tells the Listener of each registration

	inviteLimit, byeLimit time.Duration                                    // how long a call rings and a BYE is repeated; tests shorten them
	reportInterval        time.Duration                                    // how often a call sends RTCP; tests shorten it
	closeLimit            time.Duration                                    // how long Close waits for the de-REGISTER
	now                   func() time.Time                                 // the wall clock, without a monotonic reading; tests replace it
	mono                  func() time.Duration                             // the monotonic clock: the time since New; tests replace it
	wait                  func(ctx context.Context, d time.Duration) error // the waits of the upkeep; tests replace it
	random                func() float64                                   // in [0, 1), for the backoff; tests replace it
	subWait               func(ctx context.Context, d time.Duration) error // the waits of the reg event subscription; tests replace it
	keepWait              func(ctx context.Context, d time.Duration) error // the waits of the keep-alive; tests replace it
	keepRandom            func() float64                                   // in [0, 1), for the keep-alive interval; tests replace it
	// sendRegister starts the client transaction of a REGISTER, which writes it for the first time; tests replace it.
	sendRegister func(ctx context.Context, l *link, req *sip.Request) (*sip.ClientTx, error)
}

// New checks cfg and returns a phone that has not dialed.
func New(cfg Config) (*Phone, error) {
	cfg.Bind = netip.AddrPortFrom(cfg.Bind.Addr().Unmap(), cfg.Bind.Port())
	switch {
	case !cfg.Bind.Addr().Is4():
		return nil, fmt.Errorf("softphone: Bind %v is not an IPv4 address", cfg.Bind)
	case !cfg.Proxy.Addr().IsValid() || cfg.Proxy.Port() == 0:
		return nil, fmt.Errorf("softphone: Proxy %v is not an address with a port", cfg.Proxy)
	case cfg.MediaTimeout < 0:
		return nil, fmt.Errorf("softphone: MediaTimeout %v is negative", cfg.MediaTimeout)
	case cfg.OptionsKeepAlive < 0:
		return nil, fmt.Errorf("softphone: OptionsKeepAlive %v is negative", cfg.OptionsKeepAlive)
	case cfg.OptionsKeepAlive > 0 && cfg.Subscriber == nil:
		return nil, errors.New("softphone: OptionsKeepAlive needs a Subscriber: the phone keeps only its own registration alive")
	case cfg.OptionsKeepAliveTarget != "" && cfg.OptionsKeepAlive == 0:
		return nil, errors.New("softphone: OptionsKeepAliveTarget needs OptionsKeepAlive: it addresses only the OPTIONS keep-alive")
	case cfg.FeatureTag != FeatureTag{} && cfg.Subscriber == nil:
		return nil, errors.New("softphone: FeatureTag needs a Subscriber: only the phone's own REGISTER carries it")
	}
	if err := checkFeatureTag(cfg.FeatureTag); err != nil {
		return nil, err
	}
	if cfg.OptionsKeepAliveTarget != "" {
		if err := checkKeepAliveTarget(cfg.OptionsKeepAliveTarget); err != nil {
			return nil, err
		}
	}
	start := time.Now()
	p := &Phone{
		inviteLimit: 32 * time.Second, byeLimit: 10 * time.Second, closeLimit: 5 * time.Second, reportInterval: 5 * time.Second, contactUser: "lab",
		now:  func() time.Time { return time.Now().Round(0) }, // Round(0) drops the monotonic reading: Sub then counts the wall clock
		mono: func() time.Duration { return time.Since(start) },
		wait: sleep, subWait: sleep, keepWait: sleep, random: mrand.Float64, keepRandom: mrand.Float64, //nolint:gosec // spreads, not secrets
		sendRegister: func(ctx context.Context, l *link, req *sip.Request) (*sip.ClientTx, error) {
			return l.transactions.Request(ctx, req)
		},
	}
	p.note.wake = make(chan struct{}, 1)
	if cfg.Subscriber != nil {
		sub := *cfg.Subscriber
		domain, err := checkSubscriber(sub)
		if err != nil {
			return nil, err
		}
		switch {
		case len(cfg.Route) > 0:
			return nil, errors.New("softphone: a phone with a Subscriber takes the Service-Route of its registration, not a Route")
		case cfg.Identity == "":
			cfg.Identity = sub.IMPU
		case cfg.Identity != sub.IMPU:
			return nil, fmt.Errorf("softphone: Identity %q is not the IMPU of the Subscriber", cfg.Identity)
		}
		cfg.Subscriber = &sub
		p.domain, p.regCallID, p.fromTag, p.contactUser = domain, rand.Text()+"@robotelos-softphone", rand.Text(), rand.Text()
	}
	if err := checkURI("Identity", cfg.Identity); err != nil {
		return nil, err
	}
	for i, route := range cfg.Route {
		if route == "" || strings.ContainsFunc(route, isControl) {
			return nil, fmt.Errorf("softphone: Route[%d] %q is empty or holds a control character", i, route)
		}
	}
	cfg.Route = append([]string(nil), cfg.Route...)
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Listener == nil {
		cfg.Listener = NopListener{}
	}
	p.cfg = cfg
	return p, nil
}

// checkFeatureTag refuses a tag that could be more than one parameter of the Contact. The zero value is taken.
func checkFeatureTag(tag FeatureTag) error {
	switch {
	case tag == FeatureTag{}:
		return nil
	case len(tag.Name) < 2 || tag.Name[0] != '+' || !isLetter(rune(tag.Name[1])) || !lettersDigitsAnd(tag.Name[2:], "!'.%-"):
		return fmt.Errorf(`softphone: FeatureTag.Name %q is not "+", a letter and then letters, digits and ! ' . %% -`, tag.Name)
	case !lettersDigitsAnd(tag.Value, "-.%*_+`'~"):
		return fmt.Errorf("softphone: FeatureTag.Value %q holds a character other than letters, digits and - . %% * _ + ` ' ~", tag.Value)
	}
	return nil
}

// parameter is the tag as it follows the ">" of a Contact; empty for no tag.
func (t FeatureTag) parameter() string {
	switch {
	case t.Name == "":
		return ""
	case t.Value == "":
		return ";" + t.Name
	}
	return ";" + t.Name + `="` + t.Value + `"`
}

// lettersDigitsAnd says whether s holds only ASCII letters, ASCII digits and the characters of others.
func lettersDigitsAnd(s, others string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !isLetter(r) && (r < '0' || r > '9') && !strings.ContainsRune(others, r) })
}

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

// checkSubscriber checks what goes into REGISTER and returns the home domain, the host of the IMPU.
func checkSubscriber(sub Subscriber) (string, error) {
	if sub.IMPI == "" || strings.ContainsFunc(sub.IMPI, func(r rune) bool { return isControl(r) || r == '"' || r == '\\' }) {
		return "", fmt.Errorf("softphone: IMPI %q is empty or holds a character that a quoted digest username may not hold", sub.IMPI)
	}
	if err := checkURI("IMPU", sub.IMPU); err != nil {
		return "", err
	}
	var uri sip.Uri
	scheme, _, _ := strings.Cut(strings.ToLower(sub.IMPU), ":")
	if err := sip.ParseUri(sub.IMPU, &uri); err != nil || (scheme != "sip" && scheme != "sips") || uri.Host == "" {
		return "", fmt.Errorf("softphone: IMPU %q is not a sip: or sips: URI with a host", sub.IMPU)
	}
	switch {
	case sub.AKA == nil:
		return "", errors.New("softphone: the Subscriber has no AKA")
	case sub.ExpiresSeconds < 0:
		return "", fmt.Errorf("softphone: ExpiresSeconds %d is negative", sub.ExpiresSeconds)
	}
	return uri.Host, nil
}

// Dial calls target, a SIP URI such as "sip:room@ims.example", and returns the call once the far end has answered and audio flows.
//
// With WithMediaSections it offers more than audio. The phone only negotiates those streams: the caller binds a socket of its own
// on the IP of Config.Bind for each Port, before Dial, and reads what the far end answered from Call.MediaSections.
//
// When it fails, Dial has cleaned up before it returns: a call that the far end answered while ctx ended is acknowledged and hung
// up, within a limit of its own. It then returns a nil Call and a *DialError with the Call-ID, which wraps why: *RefusedError when
// the far end refused, the error of ctx, ErrRemoteHangup when the far end hung up before it answered (the call is cancelled), or
// what else went wrong. ErrBusy, an invalid target and an invalid MediaSection fail at once, start nothing and are not wrapped, and
// so do, for a phone with a Subscriber, ErrNotRegistered (no registration, or one past its Expires) and ErrRegistering (an
// Unregister runs); every other Dial ends with Listener.Ended.
func (p *Phone) Dial(ctx context.Context, target string, opts ...DialOption) (*Call, error) {
	if err := checkURI("target", target); err != nil {
		return nil, err
	}
	var uri sip.Uri
	if err := sip.ParseUri(target, &uri); err != nil {
		return nil, fmt.Errorf("softphone: target %q is not a SIP URI: %w", target, err)
	}
	var o dialOptions
	for _, opt := range opts {
		opt(&o)
	}
	if err := checkSections(o.sections); err != nil {
		return nil, err
	}
	route, err := p.claim()
	if err != nil {
		return nil, err
	}
	c := newCall(p, target)
	c.cfg.Route, c.offered = route, o.sections
	if err := c.dial(ctx); err != nil {
		c.finish(err)
		c.teardown()
		return nil, &DialError{CallID: c.id, Err: c.err}
	}
	go c.supervise()
	return c, nil
}

// checkURI refuses a URI that could break out of its header: control characters, spaces and angle brackets.
func checkURI(what, uri string) error {
	if uri == "" || strings.ContainsFunc(uri, func(r rune) bool { return isControl(r) || r == ' ' || r == '<' || r == '>' }) {
		return fmt.Errorf("softphone: %s %q is empty or holds a character that a SIP URI may not hold here", what, uri)
	}
	return nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }
