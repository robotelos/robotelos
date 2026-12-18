// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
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
	transport    *sip.TransportLayer   // sipgo reads and writes signaling
	transactions *sip.TransactionLayer // sipgo repeats requests and answers and keeps the timers
	reading      sync.WaitGroup        // the read loop of sipgo
	holders      int                   // guarded by the mu of the phone

	mu   sync.Mutex
	call *Call // the call that gets what arrives with its Call-ID; nil between calls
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

// openLink binds the SIP address and hands the socket to the transport of sipgo, which takes SIP only from the IP of the proxy.
// It returns once sipgo sends from that socket: before, sipgo would bind the address a second time.
func openLink(cfg Config) (*link, error) {
	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(cfg.Bind))
	if err != nil {
		return nil, fmt.Errorf("softphone: bind the SIP address of the phone: %w", err)
	}
	l := &link{log: cfg.Log, conn: conn, local: localAddress(conn)}
	l.transport = sip.NewTransportLayer(net.DefaultResolver, sipParser, nil, sip.WithTransportLayerLogger(cfg.Log))
	l.transactions = sip.NewTransactionLayer(l.transport, sip.WithTransactionLayerLogger(cfg.Log),
		sip.WithTransactionLayerUnhandledResponseHandler(func(*sip.Response) {})) // heard has seen it
	l.transactions.OnRequest(l.answer)
	l.transport.OnMessage(l.heard)
	l.reading.Go(func() { _ = l.transport.ServeUDP(proxyOnly{UDPConn: conn, proxy: cfg.Proxy.Addr().Unmap()}) })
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

// heard sees every SIP message in the order it arrived and hands it to the call it belongs to. A message of no current call, such
// as a 2xx of a call that has ended, is dropped. It must not wait: the transport reads no more meanwhile.
func (l *link) heard(msg sip.Message) {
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
	switch req.Method {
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
