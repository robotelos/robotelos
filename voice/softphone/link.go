// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/emiago/sipgo/sip"
)

// link is the SIP socket of the phone with the transport and transactions of sipgo on it. The phone owns it and counts its
// holders: a call holds it while it lasts, and the last release closes it. It routes what arrives by Call-ID to the current call
// and answers requests that belong to no call itself.
type link struct {
	log          *slog.Logger
	conn         *net.UDPConn
	local        netip.AddrPort        // the SIP address of the phone, as bound
	proxy        netip.AddrPort        // the address of the proxy, the only source of a STUN response
	transport    *sip.TransportLayer   // sipgo reads and writes signaling
	transactions *sip.TransactionLayer // sipgo repeats requests and answers and keeps the timers
	reading      sync.WaitGroup        // the read loop of sipgo
	holders      int                   // guarded by the mu of the phone

	mu           sync.Mutex
	call         *Call               // the call that gets what arrives with its Call-ID; nil between calls
	watch        *regWatch           // takes the NOTIFY of the reg event; nil while the phone subscribes to none
	verdicts     map[string]*verdict // the answers to the latest NOTIFY transactions, by Call-ID, CSeq and branch
	verdictOrder []string            // their keys, oldest first; at most verdictKeep
	stun         *stunWaiter         // the Binding request of the keep-alive that waits for its response; nil: none
}

// verdict is the answer to one NOTIFY transaction. The read loop decides it in the order the NOTIFY requests arrived; the
// goroutine that sipgo starts for the request may get there first and waits for it.
type verdict struct {
	ready, sent chan struct{} // closed once code is set; closed once the answer was sent
	decided     bool          // the read loop decides it or has decided it; guarded by the mu of the link
	sentOnce    sync.Once
	code        int
	reason      string
}

// verdictOf returns the verdict of the NOTIFY transaction key, and the watch of the link. decide claims the decision: it reports
// whether the caller is the one to decide.
func (l *link) verdictOf(key string, decide bool) (*verdict, *regWatch, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	v := l.verdicts[key]
	if v == nil {
		v = &verdict{ready: make(chan struct{}), sent: make(chan struct{})}
		if l.verdicts == nil {
			l.verdicts = map[string]*verdict{}
		}
		l.verdicts[key] = v
		l.verdictOrder = append(l.verdictOrder, key)
		if len(l.verdictOrder) > verdictKeep {
			delete(l.verdicts, l.verdictOrder[0])
			l.verdictOrder = l.verdictOrder[1:]
		}
	}
	mine := decide && !v.decided
	if mine {
		v.decided = true
	}
	return v, l.watch, mine
}

// setWatch makes w the watch that takes the NOTIFY of the reg event. Setting nil clears only the watch old.
func (l *link) setWatch(w, old *regWatch) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w != nil || l.watch == old {
		l.watch = w
	}
}

// current returns the current call, nil between calls.
func (l *link) current() *Call {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.call
}

func notifyKey(req *sip.Request) string {
	key := ""
	if id := req.CallID(); id != nil {
		key = string(*id)
	}
	if c := req.CSeq(); c != nil {
		key += " " + strconv.FormatUint(uint64(c.SeqNo), 10)
	}
	if via := req.Via(); via != nil {
		branch, _ := via.Params.Get("branch")
		key += " " + branch
	}
	return key
}

// heardNotify decides the answer to a NOTIFY, once per transaction, in the order of arrival. A repeat of one that was decided
// changes nothing; sipgo answers it again.
func (l *link) heardNotify(req *sip.Request) {
	v, w, mine := l.verdictOf(notifyKey(req), true)
	if !mine {
		return
	}
	code, reason := 481, "Call/Transaction Does Not Exist"
	if w != nil {
		code, reason = w.take(req, v.sent)
	}
	v.code, v.reason = code, reason
	close(v.ready)
}

// hold returns the link of the phone and counts one more holder; it binds the SIP address when nobody holds the link.
func (p *Phone) hold() (*link, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.link == nil {
		l, err := openLink(p.cfg)
		if err != nil {
			return nil, err
		}
		p.link = l
	}
	p.link.holders++
	return p.link, nil
}

// release counts one holder less. The last one closes the link and returns once its socket and its read loop are gone.
func (p *Phone) release(l *link) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l.holders--
	if l.holders > 0 {
		return
	}
	if p.link == l {
		p.link = nil
	}
	l.close()
}

// openLink binds the SIP address and hands the socket to the transport of sipgo, which takes SIP only from the IP of the proxy;
// STUN goes to the keep-alive instead.
// It returns once sipgo sends from that socket: before, sipgo would bind the address a second time.
func openLink(cfg Config) (*link, error) {
	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(cfg.Bind))
	if err != nil {
		return nil, fmt.Errorf("softphone: bind the SIP address of the phone: %w", err)
	}
	l := &link{log: cfg.Log, conn: conn, local: localAddress(conn), proxy: unmapped(cfg.Proxy)}
	quiet := slog.New(sipgoHandler{cfg.Log.Handler()})
	l.transport = sip.NewTransportLayer(net.DefaultResolver, sipParser, nil, sip.WithTransportLayerLogger(quiet))
	l.transactions = sip.NewTransactionLayer(l.transport, sip.WithTransactionLayerLogger(quiet),
		sip.WithTransactionLayerUnhandledResponseHandler(func(*sip.Response) {})) // heard has seen it
	l.transactions.OnRequest(l.answer)
	l.transport.OnMessage(l.heard)
	l.reading.Go(func() {
		_ = l.transport.ServeUDP(proxyOnly{UDPConn: conn, proxy: cfg.Proxy.Addr().Unmap(), stun: l.heardStun})
	})
	for deadline := time.Now().Add(time.Second); ; time.Sleep(time.Millisecond) {
		if served, err := l.transport.GetConnection("udp", l.local.String()); err == nil {
			_, _ = served.TryClose() // GetConnection counted a reference
			return l, nil
		}
		if time.Now().After(deadline) {
			l.close()
			return nil, errors.New("softphone: the SIP transport did not start")
		}
	}
}

// close ends the transactions that are left, closes the transport and the socket, and waits for the read loop.
func (l *link) close() {
	l.transactions.Close()
	_ = l.transport.Close()
	_ = l.conn.Close()
	l.reading.Wait()
}

// attach makes c the call that gets what arrives with its Call-ID.
func (l *link) attach(c *Call) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.call = c
}

// detach ends the routing to c, if c is still the current call.
func (l *link) detach(c *Call) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.call == c {
		l.call = nil
	}
}

// route returns the current call when m carries its Call-ID, and nil otherwise.
func (l *link) route(m sip.Message) *Call {
	id := m.CallID()
	if id == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.call != nil && l.call.id == string(*id) {
		return l.call
	}
	return nil
}

// heard sees every SIP message in the order it arrived and hands it to the call it belongs to; it decides the answer to a NOTIFY
// of the reg event. A message of no current call, such as a 2xx of a call that has ended, is dropped. It must not wait: the
// transport reads no more meanwhile.
func (l *link) heard(msg sip.Message) {
	if req, ok := msg.(*sip.Request); ok && req.Method == sip.NOTIFY {
		l.heardNotify(req)
		return
	}
	if c := l.route(msg); c != nil {
		c.heard(msg)
	}
}

// answer answers a request of the far end or of the core, to the address it came from. A BYE of the current call ends it; any
// other request gets the same answer whether it belongs to a call or not.
func (l *link) answer(req *sip.Request, tx *sip.ServerTx) {
	if req.IsAck() {
		tx.Terminate()
		return
	}
	c := l.route(req)
	code, reason := 501, "Not Implemented"
	var v *verdict
	switch req.Method {
	case sip.NOTIFY: // decided by heard, in the order of arrival
		v, _, _ = l.verdictOf(notifyKey(req), false)
		defer v.sentOnce.Do(func() { close(v.sent) })
		code, reason = 500, "Server Internal Error"
		select {
		case <-v.ready:
			code, reason = v.code, v.reason
		case <-time.After(verdictWait):
		}
	case sip.OPTIONS:
		code, reason = 200, "OK"
	case sip.INVITE:
		code, reason = 488, "Not Acceptable Here"
	case sip.BYE:
		code, reason = 481, "Call/Transaction Does Not Exist"
		if c != nil {
			code, reason = 200, "OK"
			l.log.Info("phone: the far end hung up", "call_id", c.id)
			defer c.finish(ErrRemoteHangup) // after the answer: the teardown may close the socket
		}
	}
	l.log.Debug("phone: request of the far end", "method", string(req.Method), "ours", c != nil, "answered", code)
	res := sip.NewResponseFromRequest(req, code, reason, nil)
	res.SetDestination(req.Source()) // where it came from, not the port in its Via
	if err := tx.Respond(res); err != nil {
		l.log.Debug("phone: answer not sent", "method", string(req.Method), "error", err)
	}
}

// sipgoSafe are the attributes of sipgo's log records that hold no SIP text: transaction keys, states and addresses.
var sipgoSafe = map[string]bool{"tx": true, "key": true, "state": true, "input": true, "network": true, "laddr": true, "raddr": true, "addr": true, "dur": true}

// sipgoHandler is the log of sipgo. sipgo logs a datagram it cannot parse whole, and errors and start lines that quote what it
// read; a REGISTER exchange carries the nonce, the digest answer and, in a 401 from some cores, CK and IK. Only the message of a
// record and the attributes in sipgoSafe pass.
type sipgoHandler struct{ next slog.Handler }

func (h sipgoHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h sipgoHandler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		if sipgoSafe[a.Key] {
			out.AddAttrs(a)
		}
		return true
	})
	if err := h.next.Handle(ctx, out); err != nil {
		return fmt.Errorf("softphone: log of sipgo: %w", err)
	}
	return nil
}

func (h sipgoHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	var safe []slog.Attr
	for _, a := range attrs {
		if sipgoSafe[a.Key] {
			safe = append(safe, a)
		}
	}
	return sipgoHandler{h.next.WithAttrs(safe)}
}

func (h sipgoHandler) WithGroup(name string) slog.Handler {
	return sipgoHandler{h.next.WithGroup(name)}
}
