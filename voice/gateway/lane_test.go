// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway_test

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/protocol/transport/lane/lanetest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

// laneCall is a call whose room also carries the data lane: Lane hands out the gateway's end of a
// fresh lane for a peer and keeps the customer's end for the test.
type laneCall struct {
	*call
	mu       sync.Mutex
	asked    []string
	customer chan *lanetest.Lane // the customer's end of each lane that was handed out
}

func newLaneCall() *laneCall {
	return &laneCall{call: &call{done: make(chan struct{})}, customer: make(chan *lanetest.Lane, 8)}
}

func (c *laneCall) Lane(peer string) lane.Lane {
	c.mu.Lock()
	c.asked = append(c.asked, peer)
	c.mu.Unlock()
	cust, gw := lanetest.PairSilent(1200)
	c.customer <- cust
	return gw
}

func (c *laneCall) peers() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.asked...)
}

type laneRig struct {
	g        *gateway.Gateway
	call     *laneCall
	env      *protocoltest.Env
	started  gateway.StartResponse
	dials    atomic.Int32
	upstream chan transport.Conn
}

func startLaneRig(t *testing.T, dialErr error) *laneRig {
	t.Helper()
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	rig := &laneRig{call: newLaneCall(), env: env, upstream: make(chan transport.Conn, 8)}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	conv, err := env.Connect(person).Start(env.Context(), "mock", "Lane")
	if err != nil {
		t.Fatal(err)
	}
	rig.g = gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: inf, TTS: inf,
		NewTransport: func(string) voice.Transport { return rig.call },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(person).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
		DialUpstream: func(_ context.Context, _ gateway.StartRequest) (transport.Conn, error) {
			rig.dials.Add(1)
			if dialErr != nil {
				return nil, dialErr
			}
			up, serverSide := transport.Pipe()
			go func() { _ = env.Server().Serve(env.Context(), serverSide, person) }()
			rig.upstream <- up
			return up, nil
		},
	})
	t.Cleanup(rig.g.Close)
	rig.started, err = rig.g.Start(env.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "tok", UserIdentity: "alice-app"})
	if err != nil {
		t.Fatal(err)
	}
	return rig
}

func (r *laneRig) customerClient(t *testing.T) *client.Client {
	t.Helper()
	select {
	case cust := <-r.call.customer:
		c := client.New(lane.New(cust, lane.Options{}))
		t.Cleanup(func() { _ = c.Close() })
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("the gateway offered no lane")
		return nil
	}
}

func TestTheCustomersLaneIsBoundToTheIdentityOfTheTokenAndCarriesTheProtocol(t *testing.T) {
	rig := startLaneRig(t, nil)
	c := rig.customerClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "room", Kind: "web"}}); err != nil {
		t.Fatalf("initialize over the lane: %v", err)
	}
	r, err := c.CreateConversation(ctx, "make", "mock", "Lane")
	if err != nil || r.Disposition != protocol.Accepted {
		t.Fatalf("create over the lane: %+v, %v", r, err)
	}
	v, err := auth.ParseAPIToken(rig.started.UserToken)
	if err != nil {
		t.Fatal(err)
	}
	if peers := rig.call.peers(); len(peers) != 1 || peers[0] != "alice-app" || v.Identity() != "alice-app" {
		t.Errorf("lanes were asked for %v, the token is for %q: only the identity of the user token may have a lane", peers, v.Identity())
	}
	if rig.dials.Load() != 1 {
		t.Errorf("the server was dialled %d times", rig.dials.Load())
	}
}

func TestTheServerIsNotDialledForARoomInWhichNobodySpeaksOnTheLane(t *testing.T) {
	rig := startLaneRig(t, nil)
	time.Sleep(300 * time.Millisecond)
	if rig.dials.Load() != 0 {
		t.Errorf("the server was dialled %d times for a customer who said nothing", rig.dials.Load())
	}
}

func TestACustomerWhoDropsAndComesBackGetsANewConnectionToTheServer(t *testing.T) {
	rig := startLaneRig(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	c1 := rig.customerClient(t)
	if _, err := c1.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "first", Kind: "web"}}); err != nil {
		t.Fatal(err)
	}
	r, err := c1.CreateConversation(ctx, "make", "mock", "Drop")
	if err != nil || r.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v, %v", r, err)
	}
	_ = c1.Close() // the customer leaves the lane

	c2 := rig.customerClient(t) // and comes back: the gateway offers the next lane
	if _, err := c2.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "second", Kind: "web"}}); err != nil {
		t.Fatalf("initialize after the return: %v", err)
	}
	if r2, err := c2.CreateConversation(ctx, "make", "mock", "Drop"); err != nil || r2.ConversationID != r.ConversationID {
		t.Errorf("the same command id after the return: %+v, %v", r2, err)
	}
	if rig.dials.Load() != 2 {
		t.Errorf("the server was dialled %d times, want one per connection of the customer", rig.dials.Load())
	}
}

func TestEndingTheSessionEndsTheCustomersConnectionToTheServer(t *testing.T) {
	rig := startLaneRig(t, nil)
	c := rig.customerClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "room", Kind: "web"}}); err != nil {
		t.Fatal(err)
	}
	up := <-rig.upstream
	rig.g.Close()
	if _, err := up.Recv(ctx); !errors.Is(err, transport.ErrClosed) {
		t.Errorf("the server side of the bridge after the session ended: %v", err)
	}
}

func TestAServerThatCannotBeReachedEndsTheCustomersConnectionAndNotTheCall(t *testing.T) {
	rig := startLaneRig(t, errors.New("connection refused"))
	c := rig.customerClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "room", Kind: "web"}}); err == nil {
		t.Fatal("initialize succeeded without a server")
	}
	if rig.g.Active() != 1 {
		t.Errorf("active = %d: speech must go on although the data lane has no server", rig.g.Active())
	}
}

func TestWithoutAnUpstreamNoLaneIsOffered(t *testing.T) {
	env := protocoltest.Start(t)
	conv, _ := env.Connect(protocoltest.NewPrincipal("par_alice", "acct_1")).Start(env.Context(), "mock", "NoLane")
	call := newLaneCall()
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	g := gateway.New(gateway.Config{
		LiveKitURL: "ws://livekit:7880", APIKey: "devkey", APISecret: "secret", STT: inf, TTS: inf,
		NewTransport: func(string) voice.Transport { return call },
		OpenConversation: func(_ context.Context, r gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			c, err := env.Connect(protocoltest.NewPrincipal("par_alice", "acct_1")).Open(env.Context(), r.ConversationID)
			return c, nopCloser{}, err
		},
	})
	t.Cleanup(g.Close)
	if _, err := g.Start(env.Context(), gateway.StartRequest{ConversationID: conv.ID(), RobotelosToken: "t"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if len(call.peers()) != 0 {
		t.Errorf("a lane was offered without an upstream: %v", call.peers())
	}
}

// The customer's lane is bridged to a raw protocol connection, which has no discovery: the
// transport is named, or follows from a WebSocket address.
func TestTheTransportOfTheUpstreamConnectionIsNamedOrFollowsFromTheAddress(t *testing.T) {
	for name, tc := range map[string]struct {
		url, transport, want string
		fail                 bool
	}{
		"named":             {"https://robotelos.example", "sse", "sse", false},
		"a websocket url":   {"wss://robotelos.example/v1/ws", "", "ws", false},
		"a plain ws url":    {"ws://robotelos:8788/v1/ws", "", "ws", false},
		"nothing to go by":  {"https://robotelos.example", "", "", true},
		"a host and a port": {"robotelos:8788", "", "", true},
	} {
		got, err := gateway.UpstreamTransport(tc.url, tc.transport)
		if (err != nil) != tc.fail || got != tc.want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
