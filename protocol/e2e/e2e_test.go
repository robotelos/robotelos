// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package e2e runs the same end-to-end scenarios over every transport: a real
// server, a real client and a mocked agent. A new transport binding must pass
// them unchanged.
package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/conformance"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/faulttest"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/grpcbind"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/protocol/transport/lane/lanetest"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

var (
	alice = server.Principal{ID: "par_alice", Account: "acct_1", Display: "Alice", Via: server.ViaDirect}
	bob   = server.Principal{ID: "par_bob", Account: "acct_2", Display: "Bob", Via: server.ViaDirect}
)

var tokens = func() map[string]server.Principal {
	m := map[string]server.Principal{"tok-alice": alice, "tok-bob": bob}
	for _, p := range conformance.Principals {
		m["tok-"+p.ID] = p
	}
	return m
}()

func tokenFor(p server.Principal) string {
	switch p.ID {
	case alice.ID:
		return "tok-alice"
	case bob.ID:
		return "tok-bob"
	}
	return "tok-" + p.ID
}

type dialer func(t *testing.T, p server.Principal) *client.Client

type binding struct {
	name  string
	setup func(t *testing.T, srv *server.Server) dialer
}

var bindings = []binding{
	{"inmemory", func(_ *testing.T, srv *server.Server) dialer {
		return func(t *testing.T, p server.Principal) *client.Client {
			t.Helper()
			a, b := transport.Pipe()
			go func() { _ = srv.Serve(context.Background(), b, p) }()
			c := client.New(a)
			t.Cleanup(func() { _ = c.Close() })
			return c
		}
	}},
	{"httpsse", func(t *testing.T, srv *server.Server) dialer {
		t.Helper()
		ts := httptest.NewServer(httpsse.NewHandler(srv, httpsse.BearerTokens(tokens)))
		t.Cleanup(ts.Close)
		return func(t *testing.T, p server.Principal) *client.Client {
			t.Helper()
			conn, err := httpsse.Dial(t.Context(), ts.URL, tokenFor(p), nil)
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			c := client.New(conn)
			t.Cleanup(func() { _ = c.Close() })
			return c
		}
	}},
	{"websocket", func(t *testing.T, srv *server.Server) dialer {
		t.Helper()
		auth := func(r *http.Request) (server.Principal, bool) {
			p, ok := tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
			return p, ok
		}
		ts := httptest.NewServer(websocket.Handler(srv, auth))
		t.Cleanup(ts.Close)
		return func(t *testing.T, p server.Principal) *client.Client {
			t.Helper()
			conn, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(ts.URL, "http"), tokenFor(p))
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			c := client.New(conn)
			t.Cleanup(func() { _ = c.Close() })
			return c
		}
	}},
	// The data lane of a WebRTC room: packets of a LiveKit data channel are small (15 KiB; the lane
	// here carries 1,200 bytes, so that the larger events are split) and a lost packet breaks the
	// connection. The peer identity is bound at the server side (the room's token), as in the
	// other bindings.
	{"lane", func(t *testing.T, srv *server.Server) dialer {
		t.Helper()
		return func(t *testing.T, p server.Principal) *client.Client {
			t.Helper()
			la, lb := lanetest.Pair(1200)
			a, b := lane.New(la, lane.Options{}), lane.New(lb, lane.Options{})
			go func() { _ = srv.Serve(context.Background(), b, p) }()
			c := client.New(a)
			t.Cleanup(func() { _ = c.Close() })
			return c
		}
	}},
	{"grpc", func(t *testing.T, srv *server.Server) dialer {
		t.Helper()
		lis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		gs := grpc.NewServer(grpcbind.ServerOptions(srv)...)
		grpcbind.Register(gs, srv, grpcbind.BearerTokens(tokens))
		go func() { _ = gs.Serve(lis) }()
		t.Cleanup(gs.Stop)
		return func(t *testing.T, p server.Principal) *client.Client {
			t.Helper()
			conn, err := grpcbind.Dial(t.Context(), lis.Addr().String(), tokenFor(p))
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			c := client.New(conn)
			t.Cleanup(func() { _ = c.Close() })
			return c
		}
	}},
}

func forEachBinding(t *testing.T, fn func(t *testing.T, srv *server.Server, dial dialer)) {
	t.Helper()
	for _, b := range bindings {
		t.Run(b.name, func(t *testing.T) {
			srv, err := server.New(server.Config{
				MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, // the tests drive one principal hard
				Agents: []server.AgentSpec{
					{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}},
					{ID: "slow", Version: "1", Display: "Slow", Agent: mockagent.Agent{Delay: 200 * time.Millisecond}},
					{ID: "flaky", Version: "1", Display: "Flaky", Agent: mockagent.Agent{FailOn: "boom"}},
					{ID: "binder", Version: "1", Display: "Binder", Agent: bindingAgent{}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(srv.Close)
			fn(t, srv, b.setup(t, srv))
		})
	}
}

func ctx(tb testing.TB) context.Context {
	tb.Helper()
	c, cancel := context.WithTimeout(tb.Context(), 10*time.Second)
	tb.Cleanup(cancel)
	return c
}

func start(tb testing.TB, c *client.Client) {
	tb.Helper()
	res, err := c.Initialize(ctx(tb), protocol.InitializeRequest{
		Client: protocol.ClientInfo{Name: "e2e", Kind: "adapter"},
	})
	if err != nil {
		tb.Fatalf("initialize: %v", err)
	}
	if res.ProtocolVersion != protocol.Version || res.Capabilities.Limits.MaxEventBytes == 0 {
		tb.Fatalf("unexpected initialize result: %+v", res)
	}
}

func newConversation(tb testing.TB, c *client.Client, agent string) string {
	tb.Helper()
	r, err := c.CreateConversation(ctx(tb), "create-"+agent, agent, "test")
	if err != nil || r.Disposition != protocol.Accepted || r.ConversationID == "" {
		tb.Fatalf("create conversation: %+v, %v", r, err)
	}
	return r.ConversationID
}

func nextMessage(t *testing.T, sub *client.Subscription, want func(protocol.Event) bool) protocol.Event {
	t.Helper()
	for {
		f, err := sub.Next(ctx(t))
		if err != nil {
			t.Fatalf("next frame: %v", err)
		}
		if want(f.Event) {
			return f.Event
		}
	}
}

func text(t *testing.T, e protocol.Event) string {
	t.Helper()
	var mc protocol.MessageContent
	if err := json.Unmarshal(e.Content, &mc); err != nil || len(mc.Parts) == 0 || mc.Parts[0].Text == nil {
		t.Fatalf("not a text message: %s", e.Content)
	}
	return *mc.Parts[0].Text
}

func isMessage(e protocol.Event) bool { return e.Type == protocol.TypeMessage }

func TestRoundTripWithMockAgent(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")

		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		v := sub.View()
		if len(v.State) != 3 { // conversation + two participants
			t.Fatalf("snapshot state has %d events, want 3", len(v.State))
		}
		if v.Cursor.Sequence != 3 || len(v.Timeline) != 0 {
			t.Fatalf("snapshot cursor/timeline wrong: %+v", v.Cursor)
		}

		rcp, err := c.SendText(ctx(t), conv, "msg-1", "hello")
		if err != nil || rcp.Disposition != protocol.Accepted || len(rcp.Events) != 1 {
			t.Fatalf("send: %+v, %v", rcp, err)
		}

		mine := nextMessage(t, sub, isMessage)
		if mine.EventID != rcp.Events[0] || mine.Sender != alice.ID || text(t, mine) != "hello" {
			t.Fatalf("own message wrong: %+v", mine)
		}
		if mine.Unsigned == nil || mine.Unsigned.CommandID != "msg-1" {
			t.Fatalf("own message lacks the command_id echo: %+v", mine.Unsigned)
		}

		reply := nextMessage(t, sub, isMessage)
		if text(t, reply) != "You said: hello" {
			t.Fatalf("agent reply = %q", text(t, reply))
		}
		if reply.Sender == alice.ID || reply.Unsigned != nil {
			t.Fatalf("agent reply has the wrong sender or echo: %+v", reply)
		}
		if len(reply.Relations) != 1 || reply.Relations[0].EventID != mine.EventID || reply.Relations[0].RelType != protocol.RelReply {
			t.Fatalf("reply relation wrong: %+v", reply.Relations)
		}
		var mc protocol.MessageContent
		_ = json.Unmarshal(reply.Content, &mc)
		if mc.Agent == nil || mc.Agent.AgentID != "mock" {
			t.Fatalf("agent attribution missing: %s", reply.Content)
		}

		v = sub.View()
		if len(v.Timeline) != 2 || v.Cursor.Sequence != 5 {
			t.Fatalf("view after round trip: %d timeline events, cursor %d", len(v.Timeline), v.Cursor.Sequence)
		}
	})
}

func TestCommandIdempotencyAndConflict(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")

		first, err := c.SendText(ctx(t), conv, "dup", "once")
		if err != nil || first.Disposition != protocol.Accepted {
			t.Fatalf("first: %+v, %v", first, err)
		}
		again, err := c.SendText(ctx(t), conv, "dup", "once")
		if err != nil || again.ReceiptID != first.ReceiptID || again.Disposition != protocol.Accepted {
			t.Fatalf("retry must return the original receipt: %+v, %v", again, err)
		}
		other, err := c.SendText(ctx(t), conv, "dup", "something else")
		if err != nil || other.Disposition != protocol.Conflict || other.Error == nil || other.Error.Code != protocol.CodeCommandConflict {
			t.Fatalf("reuse with another payload must conflict: %+v, %v", other, err)
		}

		// A lost response is recoverable with get_receipt.
		cmd := protocol.Command{
			CommandID: "dup", Type: protocol.CmdSubmitMessage, ConversationID: conv,
			Content: json.RawMessage(`{"parts":[{"text":"once"}]}`),
		}
		got, err := c.GetReceipt(ctx(t), cmd)
		if err != nil || got.ReceiptID != first.ReceiptID {
			t.Fatalf("get_receipt: %+v, %v", got, err)
		}

		// Only one message was committed.
		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for len(sub.View().Timeline) < 2 && time.Now().Before(deadline) {
			nextMessage(t, sub, isMessage)
		}
		if n := countMessages(sub.View(), "once"); n != 1 {
			t.Fatalf("the message was committed %d times", n)
		}
	})
}

func countMessages(v protocol.View, body string) int {
	n := 0
	for _, e := range v.Timeline {
		var mc protocol.MessageContent
		if json.Unmarshal(e.Content, &mc) == nil && len(mc.Parts) > 0 && mc.Parts[0].Text != nil && *mc.Parts[0].Text == body {
			n++
		}
	}
	return n
}

func TestResumeAfterDisconnect(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c1 := dial(t, alice)
		start(t, c1)
		conv := newConversation(t, c1, "mock")
		sub1, err := c1.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c1.SendText(ctx(t), conv, "m1", "one"); err != nil {
			t.Fatal(err)
		}
		nextMessage(t, sub1, func(e protocol.Event) bool { return isMessage(e) && e.Sender != alice.ID })
		prior := sub1.View()
		_ = c1.Close()

		// While the first connection is gone, the same principal keeps talking.
		c2 := dial(t, alice)
		start(t, c2)
		if _, err := c2.SendText(ctx(t), conv, "m2", "two"); err != nil {
			t.Fatal(err)
		}
		sub2, err := c2.Subscribe(ctx(t), conv, &prior)
		if err != nil {
			t.Fatal(err)
		}
		if sub2.View().Cursor.Sequence != prior.Cursor.Sequence {
			t.Fatalf("resume must keep the cursor, got %d want %d", sub2.View().Cursor.Sequence, prior.Cursor.Sequence)
		}
		// The missed frames arrive through the resumed subscription, in order.
		nextMessage(t, sub2, func(e protocol.Event) bool {
			return isMessage(e) && e.Sender != alice.ID && text(t, e) == "You said: two"
		})

		fresh, err := c2.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		resumed, snapshot := sub2.View(), fresh.View()
		if len(resumed.Timeline) != len(snapshot.Timeline) || len(resumed.State) != len(snapshot.State) {
			t.Fatalf("resumed view diverges from a fresh snapshot: %d/%d vs %d/%d",
				len(resumed.Timeline), len(resumed.State), len(snapshot.Timeline), len(snapshot.State))
		}

		// read_after returns the same frames without subscribing.
		ra, err := c2.ReadAfter(ctx(t), conv, prior.Cursor, 50)
		if err != nil || len(ra.Frames) == 0 || ra.Frames[0].Cursor.Sequence != prior.Cursor.Sequence+1 {
			t.Fatalf("read_after: %+v, %v", ra, err)
		}

		// A cursor from the future cannot be resumed.
		future := prior.Cursor
		future.Sequence += 1000
		ra, err = c2.ReadAfter(ctx(t), conv, future, 50)
		if err != nil || ra.ResnapshotReason != protocol.CodeCursorExpired {
			t.Fatalf("a future cursor must demand a resnapshot: %+v, %v", ra, err)
		}
	})
}

func TestDisconnectDoesNotCancelTheAgent(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c1 := dial(t, alice)
		start(t, c1)
		conv := newConversation(t, c1, "slow")
		if _, err := c1.SendText(ctx(t), conv, "m1", "take your time"); err != nil {
			t.Fatal(err)
		}
		_ = c1.Close() // INV-08: a disconnect cancels nothing

		c2 := dial(t, alice)
		start(t, c2)
		sub, err := c2.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		if countFrom(sub.View(), "You said: take your time") == 0 {
			nextMessage(t, sub, func(e protocol.Event) bool { return isMessage(e) && text(t, e) == "You said: take your time" })
		}
	})
}

func countFrom(v protocol.View, body string) int { return countMessages(v, body) }

func TestAgentFailureBecomesAFailedOutcome(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "flaky")
		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		rcp, err := c.SendText(ctx(t), conv, "m1", "boom")
		if err != nil {
			t.Fatal(err)
		}
		out := nextMessage(t, sub, func(e protocol.Event) bool { return e.Type == protocol.TypeOutcome })
		var oc protocol.OutcomeContent
		_ = json.Unmarshal(out.Content, &oc)
		if oc.Status != "failed" || len(out.Relations) != 1 || out.Relations[0].EventID != rcp.Events[0] || out.Relations[0].RelType != protocol.RelCause {
			t.Fatalf("outcome wrong: %s %+v", out.Content, out.Relations)
		}
	})
}

func TestNonMemberSeesNothing(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		a := dial(t, alice)
		start(t, a)
		conv := newConversation(t, a, "mock")

		b := dial(t, bob)
		start(t, b)
		_, err := b.Subscribe(ctx(t), conv, nil)
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Code != protocol.CodeUnknownConversation {
			t.Fatalf("subscribe by a non-member: %v", err)
		}
		rcp, err := b.SendText(ctx(t), conv, "x", "let me in")
		if err != nil || rcp.Disposition != protocol.Rejected || rcp.Error.Code != protocol.CodeUnknownConversation {
			t.Fatalf("submit by a non-member: %+v, %v", rcp, err)
		}
	})
}

func TestValidationAndNegotiation(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)

		// Nothing works before initialize.
		_, err := c.SendText(ctx(t), "conv_x", "c0", "hi")
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidCommand {
			t.Fatalf("command before initialize: %v", err)
		}
		// An unsupported version is refused.
		_, err = c.Initialize(ctx(t), protocol.InitializeRequest{ProtocolVersions: []string{"99"}})
		if !errors.As(err, &pe) || pe.Code != protocol.CodeUnsupportedVersion {
			t.Fatalf("unsupported version: %v", err)
		}
		start(t, c)

		conv := newConversation(t, c, "mock")
		for name, content := range map[string]string{
			"no parts":      `{"parts":[]}`,
			"two fields":    `{"parts":[{"text":"a","url":"http://x"}]}`,
			"unknown field": `{"parts":[{"text":"a"}],"sender":"par_bob"}`,
			"bad relation":  `{"parts":[{"text":"a"}],"relations":[{"event_id":"evt_nope","rel_type":"robotelos.reply"}]}`,
			"bad mention":   `{"parts":[{"text":"a"}],"mentions":["par_nobody"]}`,
			"empty command": ``,
		} {
			r, err := c.Command(ctx(t), protocol.Command{
				CommandID: "v-" + name, Type: protocol.CmdSubmitMessage,
				ConversationID: conv, Content: json.RawMessage(content),
			})
			if err != nil || r.Disposition != protocol.Rejected {
				t.Errorf("%s: want REJECTED, got %+v, %v", name, r, err)
			}
		}
		r, err := c.CreateConversation(ctx(t), "c-unknown-agent", "nobody", "")
		if err != nil || r.Disposition != protocol.Rejected || r.Error.Code != protocol.CodeUnknownTarget {
			t.Errorf("unknown agent: %+v, %v", r, err)
		}
	})
}

// Every transport binding passes the conformance suite.
func TestConformanceOnEveryTransport(t *testing.T) {
	for _, b := range bindings {
		t.Run(b.name, func(t *testing.T) {
			conformance.Run(t, func(t *testing.T) conformance.Target {
				t.Helper()
				faults := faulttest.New(memstore.New()) // the fault scenarios of the suite break this store
				srv, err := server.New(server.Config{
					Store:                      faults,
					MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, // the suite bursts commands as one principal
					Agents: []server.AgentSpec{
						{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}},
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(srv.Close)
				dial := b.setup(t, srv)
				return conformance.Target{Faults: faults, Connect: func(tb testing.TB, p server.Principal) *robotelos.Client {
					tb.Helper()
					tt, _ := tb.(*testing.T)
					c, err := robotelos.Wrap(ctx(tb), dial(tt, p))
					if err != nil {
						tb.Fatal(err)
					}
					return c
				}}
			})
		})
	}
}
