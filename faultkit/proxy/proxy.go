// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package proxy is a TCP proxy for fault-injection tests. It sits between a
// client and a server and breaks the path on command: it cuts every connection,
// refuses new ones for a while, adds latency, or drops only the server's replies
// (the client's bytes still arrive, so a request is applied and its answer is
// lost). Production code never imports it; it uses the standard library only so
// that every top-level package may use it in tests (see
// docs/architecture/fault-injection-strategy.md).
package proxy

import (
	"bytes"
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Proxy forwards TCP connections to a target address.
type Proxy struct {
	ln     net.Listener
	target string

	mu    sync.Mutex
	conns map[net.Conn]*atomic.Bool // the flag of a connection, shared by its two ends: set once it is stalled
	down  bool

	trigger   *trigger // armed by CutAfterClientBytes; guarded by mu
	triggered atomic.Int32

	dropReplies atomic.Bool
	dropGen     atomic.Int64
	latency     atomic.Int64 // nanoseconds added to every chunk, both directions
	wg          sync.WaitGroup
}

// New starts a proxy on a free local port that forwards to target (host:port).
// It is closed when the test ends.
func New(tb testing.TB, target string) *Proxy {
	tb.Helper()
	ln, err := (&net.ListenConfig{}).Listen(tb.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	p := &Proxy{ln: ln, target: target, conns: map[net.Conn]*atomic.Bool{}}
	p.wg.Add(1)
	go p.accept()
	tb.Cleanup(p.Close)
	return p
}

// Addr is the address clients connect to.
func (p *Proxy) Addr() string { return p.ln.Addr().String() }

// Close stops the proxy and waits for its goroutines.
func (p *Proxy) Close() {
	_ = p.ln.Close()
	p.closeAll()
	p.wg.Wait()
}

// Cut drops every connection now and refuses new ones for d, as a network
// failure or a database restart would, while the address stays the same.
func (p *Proxy) Cut(d time.Duration) {
	p.mu.Lock()
	p.down = true
	p.mu.Unlock()
	p.closeAll()
	time.AfterFunc(d, func() {
		p.mu.Lock()
		p.down = false
		p.mu.Unlock()
	})
}

// DropReplies turns the one-way cut on or off. While on, bytes from the server
// are discarded and the connections stay open; bytes from the client still
// reach the server. A request sent now is applied, and its answer never
// arrives: the caller cannot tell whether it took effect.
func (p *Proxy) DropReplies(on bool) {
	p.dropGen.Add(1)
	p.dropReplies.Store(on)
}

// DropRepliesFor drops replies for d and then stops by itself, so a forgotten
// fault cannot outlive its step. A later DropReplies or DropRepliesFor call
// replaces the earlier one.
func (p *Proxy) DropRepliesFor(d time.Duration) {
	gen := p.dropGen.Add(1)
	p.dropReplies.Store(true)
	time.AfterFunc(d, func() {
		if p.dropGen.Load() == gen {
			p.dropReplies.Store(false)
		}
	})
}

// Active reports whether any fault is still in force: replies are being
// dropped, latency is added, connections are refused, or a trigger is armed and
// has not fired. A fault test checks that it is false before it asserts
// invariants, the way Chaos Mesh reports AllRecovered (and a fault that never
// fired shows as an armed trigger).
func (p *Proxy) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dropReplies.Load() || p.latency.Load() > 0 || p.down || p.trigger != nil
}

// Stall silences every connection that is open now, in both directions and for good: bytes are discarded and nothing is
// closed, not even when one side gives up, as when a phone leaves the network. New connections work normally. Active does
// not report it, because a stalled connection never recovers.
func (p *Proxy) Stall() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, stalled := range p.conns {
		stalled.Store(true)
	}
}

// SetLatency delays every forwarded chunk by d, in both directions. Zero turns
// it off.
func (p *Proxy) SetLatency(d time.Duration) { p.latency.Store(int64(d)) }

type trigger struct {
	after []byte // lower case; nil when any connection may fire
	match []byte // lower case
	delay time.Duration
}

// CutAfterClientBytes arms a one-shot fault. When a chunk from a client contains
// match (compared without regard to case), the proxy forwards it, drops every
// reply from then on, and cuts all connections after delay. Use it to lose the
// answer of one statement, for example "commit": the server applies the commit,
// the client sees a broken connection and cannot tell. It fires once; Triggered
// reports how often it did. After the cut, new connections work normally.
func (p *Proxy) CutAfterClientBytes(match string, delay time.Duration) {
	p.mu.Lock()
	p.trigger = &trigger{match: bytes.ToLower([]byte(match)), delay: delay}
	p.mu.Unlock()
}

// CutAfterClientBytesFollowing is CutAfterClientBytes for one connection of many: only a connection that sent after, once the fault was
// armed, can fire it with match. Use it when the client does other work at the same time, for example to lose the commit of the
// transaction that names a certain key, and not whichever commit comes next.
func (p *Proxy) CutAfterClientBytesFollowing(after, match string, delay time.Duration) {
	p.mu.Lock()
	p.trigger = &trigger{after: bytes.ToLower([]byte(after)), match: bytes.ToLower([]byte(match)), delay: delay}
	p.mu.Unlock()
}

// Triggered is how many times CutAfterClientBytes or CutAfterClientBytesFollowing has fired.
func (p *Proxy) Triggered() int { return int(p.triggered.Load()) }

// Heal stops dropping replies and ends a cut at once.
func (p *Proxy) Heal() {
	p.dropReplies.Store(false)
	p.mu.Lock()
	p.down = false
	p.mu.Unlock()
}

// watched is what the proxy remembers of the client side of one connection.
type watched struct {
	tail []byte   // the end of the previous chunk, so that a word split across two reads still matches
	seen *trigger // the armed trigger whose after this connection has sent
}

// fire checks a client chunk, with the end of the one before it, for the armed trigger.
func (p *Proxy) fire(w *watched, chunk []byte) {
	p.mu.Lock()
	tr := p.trigger
	if tr == nil {
		p.mu.Unlock()
		w.tail = nil
		return
	}
	text := bytes.ToLower(append(w.tail, chunk...))
	next := tr.match
	if len(tr.after) > 0 && w.seen != tr {
		next = tr.after
		if i := bytes.Index(text, tr.after); i >= 0 {
			w.seen, next, text = tr, tr.match, text[i+len(tr.after):]
		}
	}
	if (len(tr.after) > 0 && w.seen != tr) || !bytes.Contains(text, tr.match) {
		p.mu.Unlock()
		keep := min(len(next)-1, len(text))
		w.tail = append([]byte(nil), text[len(text)-keep:]...)
		return
	}
	w.tail = nil
	p.trigger = nil
	p.mu.Unlock()
	p.triggered.Add(1)
	p.dropReplies.Store(true)
	time.AfterFunc(tr.delay, func() {
		p.Cut(0) // closes every connection
		p.dropReplies.Store(false)
	})
}

func (p *Proxy) accept() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		down := p.down
		p.mu.Unlock()
		if down {
			_ = c.Close()
			continue
		}
		up, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(context.Background(), "tcp", p.target)
		if err != nil {
			_ = c.Close()
			continue
		}
		stalled := &atomic.Bool{}
		p.mu.Lock()
		p.conns[c], p.conns[up] = stalled, stalled
		p.mu.Unlock()
		p.wg.Add(2)
		go p.pipe(up, c, stalled, false)
		go p.pipe(c, up, stalled, true)
	}
}

// pipe copies src to dst. fromServer marks the reply direction.
func (p *Proxy) pipe(dst, src net.Conn, stalled *atomic.Bool, fromServer bool) {
	defer p.wg.Done()
	defer func() {
		_ = src.Close()
		if !stalled.Load() {
			_ = dst.Close()
		}
	}()
	buf := make([]byte, 32*1024)
	var client watched
	for {
		n, err := src.Read(buf)
		if n > 0 && !stalled.Load() {
			if d := time.Duration(p.latency.Load()); d > 0 {
				time.Sleep(d)
			}
			if !fromServer {
				// Arm the fault before the bytes go on: once the server has them its reply can come back at any moment,
				// and it must already be dropped by then.
				p.fire(&client, buf[:n])
			}
			if !fromServer || !p.dropReplies.Load() {
				if _, werr := dst.Write(buf[:n]); werr != nil {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (p *Proxy) closeAll() {
	p.mu.Lock()
	for c := range p.conns {
		_ = c.Close()
	}
	p.conns = map[net.Conn]*atomic.Bool{}
	p.mu.Unlock()
}
