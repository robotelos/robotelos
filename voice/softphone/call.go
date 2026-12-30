// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emiago/sipgo/sip"

	"github.com/robotelos/robotelos/voice/rtp/rtcp"
)

// writeBuffer is how many frames Write holds before ErrBufferFull: 200 ms.
const writeBuffer = 10

// Call is one call that the far end answered. Its methods are safe for concurrent use.
type Call struct {
	phone                     *Phone
	cfg                       Config
	target                    string
	id, fromTag, inviteBranch string
	link                      *link // the SIP socket, transport and transactions; held while the call lasts
	media                     *net.UDPConn
	running                   sync.WaitGroup // the goroutines that teardown waits for
	over                      chan struct{}  // closed when the call has ended: nothing is sent or handed on from then on
	done                      chan struct{}  // closed when the call has been torn down
	alive                     chan struct{}  // gets a signal for each accepted packet of the far end
	rtcpReceived              atomic.Uint32  // RTCP packets parsed from accepted addresses
	live                      chan []byte    // the frames of Write, in the codec of the answer
	playing, keying           chan struct{}  // one Play and one SendDTMF at a time
	inviteLimit, byeLimit     time.Duration
	writing                   sync.Mutex         // one ACK at a time: sipgo notes the address on the request it sends
	forks                     sync.WaitGroup     // the BYEs to other forks; teardown waits for them
	arrived                   chan *sip.Response // the 1xx and the first 2xx to the INVITE, in the order of arrival
	offered                   []MediaSection     // fixed by Dial
	sections                  []AnsweredSection  // the answer to offered; fixed before Dial returns
	stats                     *rtcp.Stats        // what was received and sent; set by dial before anything is
	ssrc                      uint32             // of our stream, in RTP and RTCP
	cname                     string             // the random CNAME of the call; it does not tell who calls
	reported                  chan struct{}      // closed when the last RTCP was sent; nil when the call sends none

	mu       sync.Mutex
	dialog   *dialog         // nil until the far end answered
	ack      *sip.Request    // what answers a repeated 200
	pending  []*sip.Response // 2xx that came again before the dialog was open
	answered bool            // heard has passed on the first 2xx
	hungUp   map[string]bool // the tags of other forks that got a BYE
	clients  []*sip.ClientTx // the INVITE and CANCEL transactions, which teardown terminates
	torn     bool            // teardown has begun: no BYE to another fork starts any more
	events   int             // the payload type of telephone-event in the answer; -1: none
	codec    codec           // the audio format of the answer; set before Answered is told
	mux      bool            // the audio section of the answer carried a=rtcp-mux; set with codec
	reason   error           // why the call ended; set once, when over is closed
	err      error           // what Err reports: reason, joined with a failed BYE; set before done is closed
	clean    bool            // the call ended by a hang-up of either side, and a BYE that was owed was answered
	byeOwed  bool            // the dialog opened after the call had ended, so even a hang-up of the far end leaves a BYE owed
	queue    [][]byte
	played   chan struct{} // closed when the last frame of queue has been sent
	keys     []byte
	keyed    chan struct{} // closed when the last of keys has been sent
}

// dialog is what the 200 of the far end fixes for every later request.
type dialog struct {
	target, to, tag string
	routes          []string
}

func newCall(p *Phone, target string) *Call {
	return &Call{
		phone: p, cfg: p.cfg, target: target,
		id: rand.Text() + "@robotelos-softphone", fromTag: rand.Text(), inviteBranch: newBranch(),
		arrived: make(chan *sip.Response, 32), over: make(chan struct{}), done: make(chan struct{}), alive: make(chan struct{}, 1),
		live: make(chan []byte, writeBuffer), playing: make(chan struct{}, 1), keying: make(chan struct{}, 1),
		inviteLimit: p.inviteLimit, byeLimit: p.byeLimit, events: -1, codec: pcmu, hungUp: map[string]bool{},
		ssrc: mrand.Uint32(), cname: rand.Text(), //nolint:gosec // an SSRC is no secret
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
	if c.stats, err = newMediaStats(); err != nil {
		return err
	}
	if c.link, err = c.phone.hold(); err != nil {
		return err
	}
	c.link.attach(c)
	if c.media, err = net.ListenUDP("udp4", &net.UDPAddr{IP: c.cfg.Bind.Addr().AsSlice()}); err != nil {
		return fmt.Errorf("softphone: bind the audio address of the phone: %w", err)
	}
	answer, err := c.invite(ctx)
	if err != nil {
		return err
	}
	audio, err := sdpPeer(string(answer.Body()))
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.events, c.codec, c.mux = audio.events, audio.codec, audio.mux
	c.mu.Unlock()
	c.cfg.Log.Info("phone: answer media", "call_id", c.id, "codec", audio.codec.name, "rtcp_mux", audio.mux, "audio", audio.peer.String())
	if len(c.offered) > 0 { // without sections, nothing more of the answer is read
		if c.sections, err = answeredSections(string(answer.Body()), c.offered); err != nil {
			return err
		}
	}
	c.cfg.Listener.Answered()
	c.running.Go(func() { c.receiveAudio(audio.peer, audio.rtcp, audio.events, audio.codec) })
	c.running.Go(func() { c.sendAudio(audio.peer, audio.events, audio.codec) })
	if audio.rtcp.IsValid() {
		sent := make(chan struct{})
		c.reported = sent
		c.running.Go(func() { c.sendReports(audio.rtcp, sent) })
	}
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

// teardown waits for the last RTCP, sends the BYE that is owed, waits for the BYEs to other forks, stops taking SIP of the link,
// terminates its own transactions, closes the audio socket, waits for the goroutines, releases the link (the last release closes it),
// tells the Listener and frees the phone. The BYE has a limit of its own and no context: whoever ended the call may have given up
// already.
func (c *Call) teardown() {
	c.mu.Lock()
	d, reason, owed := c.dialog, c.reason, c.byeOwed
	c.mu.Unlock()
	if c.reported != nil {
		<-c.reported // the RTCP BYE goes out before the SIP BYE, and before the socket closes
	}
	var byeErr error
	if d != nil && (owed || !errors.Is(reason, ErrRemoteHangup)) {
		byeErr = c.bye(d)
	}
	c.mu.Lock()
	c.torn = true
	c.mu.Unlock()
	c.forks.Wait()
	if c.link != nil {
		c.link.detach(c)
	}
	// No transaction of the call starts any more: the INVITE ran in dial, the BYEs ended above. Terminating them ends the
	// goroutines that take their answers, also an INVITE that keeps its 2xx for Timer M.
	c.mu.Lock()
	clients := c.clients
	c.clients = nil
	c.mu.Unlock()
	for _, tx := range clients {
		tx.Terminate()
	}
	if c.media != nil {
		_ = c.media.Close()
	}
	c.running.Wait()
	if c.link != nil {
		c.phone.release(c.link) // the last holder closes the socket and its read loop here, before the phone is free
	}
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

// invite sends the INVITE until it has a final answer; sipgo repeats it and acknowledges a refusal. When ctx ends or the far end
// hangs up first it cancels the call and still waits for the final answer; an answer that crosses the CANCEL still opens the
// dialog, so that teardown ends it.
func (c *Call) invite(ctx context.Context) (*sip.Response, error) {
	invite, err := c.request(sip.INVITE, 1, c.inviteBranch, nil, sdpOffer(localAddress(c.media), c.offered...))
	if err != nil {
		return nil, err
	}
	if size := len(invite.String()); size > maxUDPMessage {
		return nil, fmt.Errorf("softphone: the INVITE has %d bytes, more than the %d bytes that SIP sends over UDP", size, maxUDPMessage)
	}
	tx, err := c.link.transactions.NewClientTransaction(context.Background(), invite)
	if err != nil {
		return nil, fmt.Errorf("softphone: send SIP: %w", err)
	}
	c.track(tx)
	defer c.running.Go(func() { drain(tx) }) // sipgo hands the transaction its answers until it ends
	if err := tx.Init(); err != nil {
		tx.Terminate()
		return nil, fmt.Errorf("softphone: send SIP: %w", err)
	}
	c.cfg.Log.Info("phone: dialing", "call_id", c.id, "target", c.target)
	limit := time.NewTimer(c.inviteLimit)
	defer limit.Stop()
	var givenUp error
	var over <-chan struct{} = c.over
	provisional, rang, done := false, false, ctx.Done()
	giveUp := func(cause error) {
		givenUp, done, over = cause, nil, nil
		limit.Reset(c.byeLimit)
		if provisional {
			c.cancel()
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
				return nil, givenUp
			}
			giveUp(errors.New("softphone: the far end did not answer the call"))
		case <-tx.Done(): // no answer at all within 64*T1, or the transport failed
			if givenUp != nil {
				return nil, givenUp
			}
			return nil, fmt.Errorf("softphone: the far end did not answer the call: %w", tx.Err())
		case m := <-tx.Responses(): // a refusal comes from here, once sipgo has acknowledged it
			if m.StatusCode < 300 {
				continue // 1xx and 2xx come in the order of arrival from heard
			}
			c.cfg.Log.Info("phone: answer to INVITE", "call_id", c.id, "status", m.StartLine())
			if givenUp != nil {
				return nil, givenUp
			}
			return nil, &RefusedError{Status: m.StatusCode, Reason: m.Reason}
		case m := <-c.arrived:
			c.cfg.Log.Info("phone: answer to INVITE", "call_id", c.id, "status", m.StartLine())
			switch {
			case m.StatusCode < 200:
				if givenUp != nil && !provisional {
					c.cancel()
				}
				provisional = true
				if m.StatusCode == 180 && !rang {
					rang = true
					c.cfg.Listener.Ringing()
				}
			default: // heard passes on only the first 2xx
				if err := c.establish(m); err != nil {
					return nil, err
				}
				return m, givenUp
			}
		}
	}
}

// track notes a transaction of the call that teardown terminates.
func (c *Call) track(tx *sip.ClientTx) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clients = append(c.clients, tx)
}

// drain takes the answers that sipgo hands to the INVITE transaction after invite has returned, until the transaction ends.
func drain(tx *sip.ClientTx) {
	for {
		select {
		case <-tx.Responses():
		case <-tx.Done():
			return
		}
	}
}

// heard gets every SIP message of the call from the link, in the order it arrived, before the transactions of sipgo see it, which
// take each in a goroutine of its own. It passes on the 1xx and the first 2xx to the INVITE, so that Ringing comes before Answered
// and the first answer of several forks is the one kept, and handles every later 2xx itself, also those after the INVITE
// transaction has ended. It must not wait: the transport reads no more meanwhile.
func (c *Call) heard(msg sip.Message) {
	res, ok := msg.(*sip.Response)
	if !ok || res.StatusCode >= 300 || !isFirstInvite(res, c.id) {
		return
	}
	if res.IsSuccess() {
		c.mu.Lock()
		first := !c.answered
		c.answered = true
		c.mu.Unlock()
		if !first {
			c.answeredAgain(res)
			return
		}
	}
	select {
	case c.arrived <- res:
	default: // nobody reads any more, or the far end sends too much; it repeats what matters
	}
}

// cancel sends the CANCEL of the INVITE. sipgo repeats it until it is answered; a goroutine takes the answers.
func (c *Call) cancel() {
	req, err := c.request(sip.CANCEL, 1, c.inviteBranch, nil, "")
	if err != nil {
		return
	}
	tx, err := c.link.transactions.Request(context.Background(), req)
	if err != nil {
		c.cfg.Log.Warn("phone: CANCEL not sent", "call_id", c.id, "error", err)
		return
	}
	c.track(tx)
	c.running.Go(func() {
		defer tx.Terminate()
		for {
			select {
			case m := <-tx.Responses():
				if m.StatusCode >= 200 {
					return
				}
			case <-tx.Done():
				return
			}
		}
	})
}

// dialogOf reads the dialog that a 2xx opens: the Contact, the To with its tag, and the route set in reverse order.
func dialogOf(answer *sip.Response) (*dialog, error) {
	d := &dialog{tag: toTag(answer), routes: routeEntries(headerValues(answer, "Record-Route"))}
	if contacts := headerValues(answer, "Contact", "m"); len(contacts) > 0 {
		d.target = contactURI(contacts[0])
	}
	if to := answer.To(); to != nil {
		d.to = to.Value()
	}
	if d.target == "" || d.tag == "" {
		return nil, errors.New("softphone: the SIP answer has no Contact or no dialog tag")
	}
	slices.Reverse(d.routes)
	return d, nil
}

// establish opens the dialog of the first 2xx and acknowledges it. 2xx that came again in the meantime are handled after.
func (c *Call) establish(answer *sip.Response) error {
	d, err := dialogOf(answer)
	if err != nil {
		return err
	}
	ack, err := c.request(sip.ACK, 1, newBranch(), d, "")
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.dialog, c.ack = d, ack
	c.byeOwed = c.reason != nil // a far end that hung up before it answered has not hung up the dialog that its answer opens
	pending := c.pending
	c.pending = nil
	c.mu.Unlock()
	err = c.sendACK(ack)
	for _, again := range pending {
		c.answeredAgain(again)
	}
	return err
}

// answeredAgain handles a 2xx to the INVITE after the first. The same dialog gets the same ACK again. Another fork gets an ACK
// and a BYE of its own: the phone keeps the first answer.
func (c *Call) answeredAgain(res *sip.Response) {
	if !res.IsSuccess() {
		return
	}
	c.mu.Lock()
	d, ack := c.dialog, c.ack
	if d == nil {
		c.pending = append(c.pending, res)
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	if toTag(res) == d.tag {
		_ = c.sendACK(ack)
		return
	}
	c.hangUpFork(res)
}

// hangUpFork acknowledges the 2xx of another fork and ends its dialog with a BYE, once per fork.
func (c *Call) hangUpFork(res *sip.Response) {
	d, err := dialogOf(res)
	if err != nil {
		c.cfg.Log.Warn("phone: an answer of another fork", "call_id", c.id, "error", err)
		return
	}
	ack, err := c.request(sip.ACK, 1, newBranch(), d, "")
	if err != nil {
		c.cfg.Log.Warn("phone: an answer of another fork", "call_id", c.id, "error", err)
		return
	}
	_ = c.sendACK(ack)
	c.mu.Lock()
	if c.torn || c.hungUp[d.tag] {
		c.mu.Unlock()
		return
	}
	c.hungUp[d.tag] = true
	c.forks.Add(1)
	c.mu.Unlock()
	c.cfg.Log.Info("phone: hanging up another fork", "call_id", c.id, "tag", d.tag)
	go func() {
		defer c.forks.Done()
		if err := c.bye(d); err != nil {
			c.cfg.Log.Warn("phone: hanging up another fork", "call_id", c.id, "tag", d.tag, "error", err)
		}
	}()
}

// sendACK sends the ACK to a 2xx, which is outside any transaction.
func (c *Call) sendACK(req *sip.Request) error {
	c.writing.Lock()
	defer c.writing.Unlock()
	if err := c.link.transport.WriteMsg(req); err != nil {
		return fmt.Errorf("softphone: send SIP: %w", err)
	}
	return nil
}

// request writes a request of the phone. Without a dialog it goes to the target over the route of the registration. Every
// request goes to the proxy, over UDP, from the SIP socket of the call.
func (c *Call) request(method sip.RequestMethod, seq uint32, branch string, d *dialog, body string) (*sip.Request, error) {
	if d == nil {
		d = &dialog{target: c.target, to: "<" + c.target + ">", routes: c.cfg.Route}
	}
	var uri sip.Uri
	if err := sip.ParseUri(d.target, &uri); err != nil {
		return nil, fmt.Errorf("softphone: read the SIP URI %q: %w", d.target, err)
	}
	req := sip.NewRequest(method, uri)
	via := &sip.ViaHeader{ProtocolName: "SIP", ProtocolVersion: "2.0", Transport: "UDP", Host: c.link.local.Addr().String(), Port: int(c.link.local.Port()), Params: sip.NewParams()}
	via.Params.Add("rport", "")
	via.Params.Add("branch", branch)
	maxForwards, callID := sip.MaxForwardsHeader(70), sip.CallIDHeader(c.id)
	req.AppendHeader(via)
	req.AppendHeader(&maxForwards)
	if route := strings.Join(d.routes, ", "); route != "" {
		req.AppendHeader(sip.NewHeader("Route", route))
	}
	req.AppendHeader(sip.NewHeader("From", fmt.Sprintf("<%s>;tag=%s", c.cfg.Identity, c.fromTag)))
	req.AppendHeader(sip.NewHeader("To", d.to))
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: seq, MethodName: method})
	// The user part of the Contact is the one that was registered: the token of a phone that registers itself, "lab" for the
	// registration of the lab; the core routes by the address.
	req.AppendHeader(sip.NewHeader("Contact", "<sip:"+c.phone.contactUser+"@"+c.link.local.String()+">"))
	if method == sip.INVITE {
		req.AppendHeader(sip.NewHeader("P-Preferred-Identity", "<"+c.cfg.Identity+">"))
		req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	}
	if body != "" {
		req.SetBody([]byte(body))
	} else {
		req.SetBody(nil)
	}
	req.SetTransport("UDP")
	req.SetDestination(c.cfg.Proxy.String())
	req.Laddr = sip.Addr{IP: c.link.local.Addr().AsSlice(), Port: int(c.link.local.Port())}
	// sipgo parses these headers on first use, also from its own goroutines; parse them here, once.
	_, _, _ = req.From(), req.To(), req.Contact()
	return req, nil
}

func localAddress(conn *net.UDPConn) netip.AddrPort {
	return unmapped(conn.LocalAddr().(*net.UDPAddr).AddrPort())
}

func unmapped(a netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
}

// bye sends the BYE, which sipgo repeats, until it is answered or byeLimit has passed.
func (c *Call) bye(d *dialog) error {
	req, err := c.request(sip.BYE, 2, newBranch(), d, "")
	if err != nil {
		return err
	}
	tx, err := c.link.transactions.Request(context.Background(), req)
	if err != nil {
		return fmt.Errorf("softphone: send SIP: %w", err)
	}
	defer tx.Terminate()
	limit := time.NewTimer(c.byeLimit)
	defer limit.Stop()
	for {
		select {
		case m := <-tx.Responses():
			if m.StatusCode >= 200 {
				c.cfg.Log.Info("phone: answer to BYE", "call_id", c.id, "status", m.StartLine())
				return nil
			}
		case <-tx.Done():
			c.cfg.Log.Error("phone: no answer to BYE", "call_id", c.id, "error", tx.Err())
			return fmt.Errorf("softphone: the hang-up was not answered: %w", tx.Err())
		case <-limit.C:
			c.cfg.Log.Error("phone: no answer to BYE", "call_id", c.id)
			return errors.New("softphone: the hang-up was not answered")
		}
	}
}
