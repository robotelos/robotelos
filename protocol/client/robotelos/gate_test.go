// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// gate sits between a client and the real server and decides when the client is told that it is
// caught up, which on its own depends on how the server happens to batch its pushes.
type gate struct {
	transport.Conn

	mu         sync.Mutex
	hold       bool          // frame pushes are not up to date, except as mark and marker say
	mark       string        // a push containing this stays up to date
	marker     string        // after a push containing this comes an empty push that says up to date
	drop       string        // a frame containing this is lost
	slow       time.Duration // delay of the answer to a subscribe
	subscribes map[string]bool
	queued     []byte
	arriving   string          // the push of the Recv that just returned
	routed     strings.Builder // the pushes the client has put into its subscription queues
}

func (g *gate) set(f func(*gate)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f(g)
}

func (g *gate) Send(ctx context.Context, msg []byte) error {
	var req protocol.Request
	if json.Unmarshal(msg, &req) == nil && req.Op == protocol.OpSubscribe {
		g.set(func(g *gate) { g.subscribes[req.ID] = true })
	}
	return g.Conn.Send(ctx, msg)
}

func (g *gate) Recv(ctx context.Context) ([]byte, error) {
	g.mu.Lock()
	// The client reads again only after it has routed what it read before.
	g.routed.WriteString(g.arriving)
	g.arriving = ""
	if q := g.queued; q != nil {
		g.queued = nil
		g.arriving = "[mark]"
		g.mu.Unlock()
		return q, nil
	}
	g.mu.Unlock()
	raw, err := g.Conn.Recv(ctx)
	if err != nil {
		return nil, err
	}
	var env protocol.Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return raw, nil
	}
	g.mu.Lock()
	var wait time.Duration
	if env.Kind() == "response" && g.subscribes[env.ID] {
		wait = g.slow
	}
	if env.Push == protocol.PushFrames {
		raw = g.rewrite(env)
	}
	g.mu.Unlock()
	time.Sleep(wait)
	return raw, nil
}

// rewrite is called with g.mu held.
func (g *gate) rewrite(env protocol.Envelope) []byte {
	var fp protocol.FramesPush
	_ = json.Unmarshal(env.Body, &fp)
	has := func(s string) bool { return s != "" && strings.Contains(string(env.Body), s) }
	kept := fp.Frames[:0]
	for _, f := range fp.Frames {
		if g.drop == "" || !strings.Contains(string(f.Event.Content), g.drop) {
			kept = append(kept, f)
		}
	}
	fp.Frames = kept
	if g.hold {
		fp.UpToDate = has(g.mark)
	}
	push := func(p protocol.FramesPush) []byte {
		body, _ := json.Marshal(p)
		out, _ := json.Marshal(protocol.Push{Push: protocol.PushFrames, Body: body})
		return out
	}
	if has(g.marker) {
		g.queued = push(protocol.FramesPush{ConversationID: fp.ConversationID, Frames: []protocol.Frame{}, UpToDate: true})
	}
	g.arriving = string(env.Body)
	return push(fp)
}

// await blocks until the client has queued a frame with this message text.
func (g *gate) await(t *testing.T, text string) {
	t.Helper()
	g.awaitRaw(t, `"text":"`+text+`"`)
}

func (g *gate) awaitRaw(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		g.mu.Lock()
		ok := strings.Contains(g.routed.String(), want)
		g.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the client was never sent %s", want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// pipeTo makes a new gated connection to the server of env.
func pipeTo(env *protocoltest.Env, p server.Principal) *gate {
	a, b := transport.Pipe()
	go func() { _ = env.Server().Serve(context.Background(), b, p) }()
	return &gate{Conn: a, subscribes: map[string]bool{}}
}

func gated(t *testing.T, env *protocoltest.Env, p server.Principal, opts ...robotelos.ConnOption) (*robotelos.Client, *gate) {
	t.Helper()
	g := pipeTo(env, p)
	c, err := robotelos.FromConn(env.Context(), g, "gate", opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, g
}
