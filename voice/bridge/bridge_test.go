// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package bridge_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/protocol/transport/lane/lanetest"
	"github.com/robotelos/robotelos/voice/bridge"
)

func TestMessagesTravelUnchangedInBothDirections(t *testing.T) {
	custA, custB := transport.Pipe()
	upA, upB := transport.Pipe()
	done := make(chan error, 1)
	go func() { done <- bridge.Run(t.Context(), custB, upA) }()

	send := func(c transport.Conn, m string) {
		t.Helper()
		if err := c.Send(t.Context(), []byte(m)); err != nil {
			t.Fatal(err)
		}
	}
	recv := func(c transport.Conn) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		m, err := c.Recv(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return string(m)
	}
	for i := range 20 {
		send(custA, fmt.Sprintf("request %d", i))
		send(upB, fmt.Sprintf("frame %d", i))
	}
	for i := range 20 {
		if got := recv(upB); got != fmt.Sprintf("request %d", i) {
			t.Fatalf("upstream got %q", got)
		}
		if got := recv(custA); got != fmt.Sprintf("frame %d", i) {
			t.Fatalf("customer got %q", got)
		}
	}
	_ = custA.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not end when the customer left")
	}
}

func TestWhenOneSideEndsTheOtherIsClosedToo(t *testing.T) {
	for name, endFirst := range map[string]func(cust, up transport.Conn){
		"the customer leaves": func(cust, _ transport.Conn) { _ = cust.Close() },
		"the server closes":   func(_, up transport.Conn) { _ = up.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			custA, custB := transport.Pipe()
			upA, upB := transport.Pipe()
			done := make(chan error, 1)
			go func() { done <- bridge.Run(t.Context(), custB, upA) }()
			endFirst(custA, upB)
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Run = %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Run did not end")
			}
			// The side that did not end is closed by the bridge: a reader sees the end.
			other, label := upB, "upstream"
			if name == "the server closes" {
				other, label = custA, "customer"
			}
			if _, err := other.Recv(t.Context()); !errors.Is(err, transport.ErrClosed) {
				t.Errorf("the %s side after the end: %v", label, err)
			}
		})
	}
}

func TestRunEndsWhenItsContextEnds(t *testing.T) {
	_, custB := transport.Pipe()
	upA, _ := transport.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- bridge.Run(ctx, custB, upA) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not end with its context")
	}
}

// A customer who has only the data lane talks to a real protocol server through the bridge, and
// sees what a customer on a WebSocket sees: it creates a conversation, writes, and the agent's answer
// and the widget of a choice come back, and a tap answers it.
func TestACustomerOnTheLaneUsesTheProtocolThroughTheBridge(t *testing.T) {
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")

	la, lb := lanetest.Pair(1200)
	up, serverSide := transport.Pipe() // the bridge's connection to the server, as the person
	go func() { _ = env.Server().Serve(env.Context(), serverSide, person) }()
	go func() { _ = bridge.Run(t.Context(), lane.New(lb, lane.Options{}), up) }()
	c := client.New(lane.New(la, lane.Options{}))
	t.Cleanup(func() { _ = c.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "lane", Kind: "web"}}); err != nil {
		t.Fatal(err)
	}
	r, err := c.CreateConversation(ctx, "make", "mock", "Lane")
	if err != nil || r.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v, %v", r, err)
	}
	sub, err := c.Subscribe(ctx, r.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(ctx, r.ConversationID, "ask", "pick tea,coffee"); err != nil {
		t.Fatal(err)
	}
	var obl string
	var surface bool
	for obl == "" || !surface {
		f, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for the widget: %v", err)
		}
		switch f.Event.Type {
		case protocol.TypeObligation:
			obl = *f.Event.StateKey
		case protocol.TypeSurface:
			surface = true
		}
	}
	if rc, err := c.SelectOption(ctx, sub, obl, "coffee"); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("tap over the lane: %+v, %v", rc, err)
	}
}

func TestTheServerIsDialledOnlyWhenTheCustomerSpeaksAndGetsTheFirstMessage(t *testing.T) {
	custA, custB := transport.Pipe()
	upA, upB := transport.Pipe()
	dials := make(chan struct{}, 4)
	done := make(chan error, 1)
	go func() {
		done <- bridge.RunLazy(t.Context(), custB, func(context.Context) (transport.Conn, error) { dials <- struct{}{}; return upA, nil })
	}()
	select {
	case <-dials:
		t.Fatal("the server was dialled before the customer said anything")
	case <-time.After(150 * time.Millisecond):
	}
	if err := custA.Send(t.Context(), []byte("initialize")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	m, err := upB.Recv(ctx)
	if err != nil || string(m) != "initialize" {
		t.Fatalf("the server got %q, %v: the first message must not be lost", m, err)
	}
	if err := upB.Send(t.Context(), []byte("result")); err != nil {
		t.Fatal(err)
	}
	if m, err := custA.Recv(ctx); err != nil || string(m) != "result" {
		t.Fatalf("the customer got %q, %v", m, err)
	}
	if len(dials) != 1 {
		t.Errorf("the server was dialled %d times", len(dials))
	}
	_ = custA.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("RunLazy = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunLazy did not end when the customer left")
	}
}

func TestACustomerWhoNeverSpeaksCostsNoServerConnection(t *testing.T) {
	custA, custB := transport.Pipe()
	dialled := false
	done := make(chan error, 1)
	go func() {
		done <- bridge.RunLazy(t.Context(), custB, func(context.Context) (transport.Conn, error) { dialled = true; return nil, errors.New("no") })
	}()
	_ = custA.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("RunLazy = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunLazy did not end")
	}
	if dialled {
		t.Error("the server was dialled for a customer who never spoke")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := bridge.RunLazy(ctx, custB, func(context.Context) (transport.Conn, error) { dialled = true; return nil, nil }); err != nil || dialled {
		t.Errorf("a cancelled context: err %v, dialled %v", err, dialled)
	}
}

func TestAServerThatCannotBeReachedEndsTheCustomersConnection(t *testing.T) {
	custA, custB := transport.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- bridge.RunLazy(t.Context(), custB, func(context.Context) (transport.Conn, error) { return nil, errors.New("connection refused") })
	}()
	if err := custA.Send(t.Context(), []byte("initialize")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "connection refused") {
			t.Errorf("RunLazy = %v, want the reason", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunLazy did not end")
	}
	// The customer is told by the end of its connection, and resumes later.
	if _, err := custA.Recv(t.Context()); !errors.Is(err, transport.ErrClosed) {
		t.Errorf("the customer's connection after the failure: %v", err)
	}
}
