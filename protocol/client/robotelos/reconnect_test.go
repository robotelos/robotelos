// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

// Bob shares Alice's account: a principal of another account cannot join her conversations.
var bob = server.Principal{ID: "par_bob", Account: "acct_1", Display: "Bob", Via: server.ViaDirect}

// cutter is a TCP proxy whose connections can all be cut at once, which is what
// a lost network looks like to a client.
type cutter struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
	down  bool
	drop  bool // the next client bytes reach the server, its answer never reaches the client
	fired bool // the cut that follows a dropped answer is already scheduled
	nconn int  // connections accepted so far
}

func newCutter(t *testing.T, upstream string) *cutter {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &cutter{ln: ln}
	t.Cleanup(func() { _ = ln.Close(); c.cut() })
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			c.mu.Lock()
			if c.down {
				c.mu.Unlock()
				_ = in.Close()
				continue
			}
			out, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", upstream)
			if err != nil {
				c.mu.Unlock()
				_ = in.Close()
				continue
			}
			c.conns = append(c.conns, in, out)
			c.nconn++
			c.mu.Unlock()
			go func() { c.copyUp(out, in); _ = out.Close() }()
			go func() { c.copyDown(in, out); _ = in.Close() }()
		}
	}()
	return c
}

func (c *cutter) addr() string { return c.ln.Addr().String() }

func (c *cutter) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range c.conns {
		_ = k.Close()
	}
	c.conns = nil
}

// setDown makes new connections fail until it is set back.
func (c *cutter) setDown(v bool) { c.mu.Lock(); c.down = v; c.mu.Unlock() }

func wsOptions(c *cutter) robotelos.Options {
	return robotelos.Options{
		Transport: dial.WebSocket, URL: "ws://" + c.addr() + "/v1/ws", Token: "tok",
		Reconnect: robotelos.Reconnect{Backoff: 10 * time.Millisecond, MaxBackoff: 50 * time.Millisecond},
	}
}

func listenTwo(t *testing.T) *serve.Listener {
	t.Helper()
	return listen(t, serve.Config{Tokens: map[string]server.Principal{"tok-bob": bob}})
}

// The connection is cut while someone else writes; the next call connects again
// and the conversation continues without losing or repeating a message.
func TestConversationResumesAfterTheConnectionIsCut(t *testing.T) {
	l := listenTwo(t)
	cut := newCutter(t, strings.TrimPrefix(strings.Split(l.WebSocketURL, "/v1")[0], "ws://"))
	c, err := robotelos.Connect(ctx(t), wsOptions(cut))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	conv, err := c.StartGroup(ctx(t), "team")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Invite(ctx(t), bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	b, err := robotelos.Connect(ctx(t), robotelos.Options{Transport: dial.WebSocket, URL: l.WebSocketURL, Token: "tok-bob"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	bconv, err := b.Join(ctx(t), conv.ID())
	if err != nil {
		t.Fatal(err)
	}

	cut.cut() // alice's network drops
	for _, text := range []string{"one", "two", "three"} {
		if err := bconv.Send(ctx(t), text); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for len(got) < 3 {
		m, err := conv.Next(ctx(t))
		if err != nil {
			t.Fatalf("after %v: %v", got, err)
		}
		if !m.Mine {
			got = append(got, m.Text)
		}
	}
	if strings.Join(got, ",") != "one,two,three" {
		t.Fatalf("messages after the reconnect: %v", got)
	}
}

// A command sent on a dead connection is sent again on a new one, once.
func TestSendReconnectsAndDoesNotDuplicate(t *testing.T) {
	l := listenTwo(t)
	cut := newCutter(t, strings.TrimPrefix(strings.Split(l.WebSocketURL, "/v1")[0], "ws://"))
	c, err := robotelos.Connect(ctx(t), wsOptions(cut))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	cut.cut()
	reply, err := conv.Ask(ctx(t), "after the cut")
	if err != nil || !strings.Contains(reply.Text, "after the cut") {
		t.Fatalf("%+v %v", reply, err)
	}
	n := 0
	for _, p := range conv.Subscription().View().Timeline {
		if strings.Contains(string(p.Content), `"after the cut"`) && p.Sender == c.Principal() {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the message was stored %d times, want 1", n)
	}
}

// While the network is down the client keeps trying within its policy and then
// says so; when it comes back, the client works again.
func TestReconnectGivesUpAndRecovers(t *testing.T) {
	l := listenTwo(t)
	cut := newCutter(t, strings.TrimPrefix(strings.Split(l.WebSocketURL, "/v1")[0], "ws://"))
	o := wsOptions(cut)
	o.Reconnect.MaxAttempts = 3
	c, err := robotelos.Connect(ctx(t), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	cut.setDown(true)
	cut.cut()
	if err := conv.Send(ctx(t), "while down"); err == nil {
		t.Fatal("a send with no network must fail once the attempts are used")
	}
	cut.setDown(false)
	if _, err := conv.Ask(ctx(t), "back again"); err != nil {
		t.Fatalf("the client should work again when the network is back: %v", err)
	}
}

func TestReconnectCanBeDisabled(t *testing.T) {
	l := listenTwo(t)
	cut := newCutter(t, strings.TrimPrefix(strings.Split(l.WebSocketURL, "/v1")[0], "ws://"))
	o := wsOptions(cut)
	o.Reconnect.Disabled = true
	c, err := robotelos.Connect(ctx(t), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	cut.cut()
	if err := conv.Send(ctx(t), "x"); err == nil {
		t.Fatal("with reconnect disabled the loss must reach the caller")
	}
}

func TestAClosedClientDoesNotReconnect(t *testing.T) {
	l := listenTwo(t)
	c, err := robotelos.Connect(ctx(t), robotelos.Options{Transport: dial.WebSocket, URL: l.WebSocketURL, Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if err := conv.Send(ctx(t), "x"); err == nil {
		t.Fatal("a closed client must not come back")
	}
}

// dropNextResponse arms the cutter: the next bytes the client sends reach the server, the
// server's answer is thrown away, and shortly after both sockets are closed. The client sees a
// lost response for a command the server has already handled.
func (c *cutter) dropNextResponse() { c.mu.Lock(); c.drop = true; c.mu.Unlock() }

func (c *cutter) dropping() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.drop }

func (c *cutter) accepted() int { c.mu.Lock(); defer c.mu.Unlock(); return c.nconn }

// scheduleCut reports true once per armed drop: the caller then cuts after a pause.
func (c *cutter) scheduleCut() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.drop || c.fired {
		return false
	}
	c.fired = true
	return true
}

// copyUp copies client bytes to the server; the first chunk sent while armed starts the cut.
func (c *cutter) copyUp(dst, src net.Conn) {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			_, _ = dst.Write(buf[:n])
			if c.scheduleCut() {
				go func() {
					time.Sleep(150 * time.Millisecond)
					c.mu.Lock()
					c.drop, c.fired = false, false
					c.mu.Unlock()
					c.cut()
				}()
			}
		}
		if err != nil {
			return
		}
	}
}

// copyDown copies server bytes to the client and discards them while armed.
func (c *cutter) copyDown(dst, src net.Conn) {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 && !c.dropping() {
			_, _ = dst.Write(buf[:n])
		}
		if err != nil {
			return
		}
	}
}
