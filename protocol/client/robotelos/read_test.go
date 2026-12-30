// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// devices are two connections of one person to one server: a phone and a laptop.
func devices(t *testing.T, p server.Principal) (phone, laptop *robotelos.Client) {
	t.Helper()
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	dial := func(name string) *robotelos.Client {
		a, b := transport.Pipe()
		go func() { _ = srv.Serve(context.Background(), b, p) }()
		c, err := robotelos.FromConn(t.Context(), a, name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	return dial("phone"), dial("laptop")
}

// ADR 0053: what a person reads on one device is read on all of theirs. The laptop marks the agent's first answer read; the phone,
// which opens the conversation afterwards, sees the same read state, and only the later answer as unread. An older mark changes nothing.
func TestReadStateIsSharedByTheDevicesOfOnePerson(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	phone, laptop := devices(t, alice)
	onLaptop, err := laptop.Start(ctx, "mock", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	first, err := onLaptop.Ask(ctx, "hello")
	if err != nil {
		t.Fatal(err)
	}
	second, err := onLaptop.Ask(ctx, "again")
	if err != nil {
		t.Fatal(err)
	}
	if err := onLaptop.MarkRead(ctx, first.EventID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	onPhone, err := phone.Open(ctx, onLaptop.ID())
	if err != nil {
		t.Fatal(err)
	}
	unreadOn := func(v *robotelos.Conversation) map[string]bool {
		got := map[string]bool{}
		for _, m := range v.Projection().Messages {
			if m.Unread {
				got[m.EventID] = true
			}
		}
		return got
	}
	p := onPhone.Projection()
	if p.ReadUpTo != first.EventID {
		t.Fatalf("the phone reads up to %q, want the first answer %q", p.ReadUpTo, first.EventID)
	}
	if got := unreadOn(onPhone); len(got) != 1 || !got[second.EventID] {
		t.Fatalf("unread on the phone: %v, want only the second answer", got)
	}
	// The phone reads the rest; the laptop learns it from the stream.
	if err := onPhone.MarkRead(ctx, second.EventID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for onLaptop.Projection().ReadUpTo != second.EventID && time.Now().Before(deadline) {
		nctx, ncancel := context.WithTimeout(ctx, 100*time.Millisecond)
		_, _ = onLaptop.Next(nctx)
		ncancel()
	}
	if got := onLaptop.Projection().ReadUpTo; got != second.EventID {
		t.Fatalf("the laptop reads up to %q, want %q", got, second.EventID)
	}
	if got := unreadOn(onLaptop); len(got) != 0 {
		t.Fatalf("unread on the laptop: %v, want none", got)
	}
	// A device that was behind marks the first answer again: accepted, nothing is written, and the read state stays where it is.
	key := protocol.StateKey{Type: protocol.TypeRead, Key: alice.ID}
	before := onLaptop.Subscription().View().State[key].EventID
	if err := onLaptop.MarkRead(ctx, first.EventID); err != nil {
		t.Fatalf("an older mark is accepted: %v", err)
	}
	if after := onLaptop.Subscription().View().State[key].EventID; after != before {
		t.Fatalf("an older mark wrote a read event: %q, was %q", after, before)
	}
	if got := onLaptop.Projection().ReadUpTo; got != second.EventID {
		t.Fatalf("an older mark moved the read state back to %q", got)
	}
	for _, m := range onLaptop.Projection().Messages {
		if m.Type == protocol.TypeRead {
			t.Fatalf("a read event is shown as a message: %+v", m)
		}
	}
}

// A mark of an event the conversation does not have is refused.
func TestMarkReadOfAnUnknownEventIsRefused(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := connect(t)
	conv, err := c.Start(ctx, "mock", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	var ce *robotelos.CommandError
	if err := conv.MarkRead(ctx, "evt_nothing"); !errors.As(err, &ce) || ce.Receipt.Error == nil || ce.Receipt.Error.Code != protocol.CodeUnknownTarget {
		t.Fatalf("MarkRead of an unknown event: %v, want unknown_target", err)
	}
}
