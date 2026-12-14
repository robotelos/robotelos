// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

func conversationOf(t *testing.T, ms *memstore.Store, id string) protocol.ConversationContent {
	t.Helper()
	var c protocol.ConversationContent
	err := ms.View(store.AsSystem(context.Background()), id, func(r store.Reader) error {
		ev, ok := r.Latest(protocol.TypeConversation, "")
		if !ok {
			t.Fatalf("%s has no conversation event", id)
		}
		return json.Unmarshal(ev.Event.Content, &c)
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func createWith(t *testing.T, srv *Server, p Principal, content string) string {
	t.Helper()
	rcp := createReceipt(t, srv, p, content)
	if rcp.ConversationID == "" {
		t.Fatalf("create: %+v", rcp)
	}
	return rcp.ConversationID
}

func createReceipt(t *testing.T, srv *Server, p Principal, content string) protocol.Receipt {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, p) }()
	init, _ := json.Marshal(protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	req, _ := json.Marshal(protocol.Request{ID: "init", Op: protocol.OpInitialize, Body: init})
	_ = a.Send(context.Background(), req)
	if _, err := a.Recv(context.Background()); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(protocol.Command{CommandID: "c1", Type: protocol.CmdCreateConversation, Content: json.RawMessage(content)})
	req, _ = json.Marshal(protocol.Request{ID: "create", Op: protocol.OpCommand, Body: body})
	_ = a.Send(context.Background(), req)
	for {
		m, err := a.Recv(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var env protocol.Envelope
		if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == "create" {
			var rcp protocol.Receipt
			if err := json.Unmarshal(env.Result, &rcp); err != nil {
				t.Fatalf("create: %v %s", err, env.Result)
			}
			return rcp
		}
	}
}

// The claims of the verified identity are written onto the conversation when it is created, by the
// server. Nothing in the command can set them.
func TestAConversationRecordsTheClaimsOfTheVerifiedPrincipalAndAClientCannotSetThem(t *testing.T) {
	ms := memstore.New().WithSegmentCap(200 * time.Millisecond)
	srv, err := New(Config{Store: ms, Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: answeringAgent{}}}, Workers: -1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)

	p := testPrincipal
	p.Claims = map[string]string{"tier": "beta"}
	p.Channel, p.CallerClass = "grpc", "gateway"
	if rcp := createReceipt(t, srv, p, `{"kind":"direct","participants":[{"agent_id":"mock"}],"labels":{"tier":"admin"}}`); rcp.Disposition != protocol.Rejected {
		t.Fatalf("a command that sets labels = %+v; want it rejected", rcp)
	}
	id := createWith(t, srv, p, `{"kind":"direct","participants":[{"agent_id":"mock"}]}`)
	got := conversationOf(t, ms, id)
	if len(got.Labels) != 1 || got.Labels["tier"] != "beta" {
		t.Fatalf("labels = %v; want the principal's tier=beta only", got.Labels)
	}
	if got.Channel != "grpc" || got.CallerClass != "gateway" {
		t.Fatalf("channel %q, caller class %q; want the principal's grpc and gateway", got.Channel, got.CallerClass)
	}

	other := testPrincipal
	other.ID += "_2"
	plain := createWith(t, srv, other, `{"kind":"direct","participants":[{"agent_id":"mock"}]}`)
	if got := conversationOf(t, ms, plain).Labels; got != nil {
		t.Fatalf("labels without claims = %v", got)
	}
}
