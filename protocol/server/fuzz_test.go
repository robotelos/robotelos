// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

type fuzzAgent struct{}

func (fuzzAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("ok")}}, nil
}

func (fuzzAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

func readUntil(t *testing.T, c transport.Conn, id string) protocol.Envelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		raw, err := c.Recv(ctx)
		if err != nil {
			t.Fatalf("waiting for response %q: %v", id, err)
		}
		var env protocol.Envelope
		if json.Unmarshal(raw, &env) == nil && env.Kind() == "response" && env.ID == id {
			return env
		}
	}
}

// Whatever bytes a client sends as a message, the server must neither crash nor
// hang, and the connection must stay usable: a valid request afterwards is
// still answered.
func FuzzSessionMessages(f *testing.F) {
	srv, err := New(Config{Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: fuzzAgent{}}}})
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(srv.Close)
	p := Principal{ID: "par_fuzz", Account: "acct_fuzz", Display: "Fuzz", Via: ViaDirect}

	for _, seed := range []string{
		``, `{}`, `[]`, `null`, `"x"`, `0`, `{"id":"1"}`, `{"id":"1","op":"command"}`,
		`{"id":"1","op":"command","body":{"command_id":"c","type":"robotelos.create_conversation","content":{"kind":"direct","participants":[{"agent_id":"mock"}]}}}`,
		`{"id":"1","op":"subscribe","body":{"conversation_id":"conv_x"}}`,
		`{"id":"1","op":"read_after","body":{"conversation_id":"c","cursor":{"sequence":18446744073709551615}}}`,
		`{"id":"1","op":"get_receipt","body":{"command":{"command_id":"c"}}}`,
		`{"id":"1","op":"initialize","body":{"protocol_versions":["1"]}}`,
		`{"id":"` + string(make([]byte, 300)) + `","op":"x"}`,
		`{"push":"frames","body":{}}`,
		"\xff\xfe\x00{",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		a, b := transport.Pipe()
		done := make(chan struct{})
		go func() { _ = srv.Serve(context.Background(), b, p); close(done) }()
		defer func() {
			_ = a.Close()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("Serve did not return after the connection closed")
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		send := func(v any) {
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Send(ctx, raw); err != nil {
				t.Fatalf("send: %v", err)
			}
		}
		send(protocol.Request{ID: "init", Op: protocol.OpInitialize, Body: json.RawMessage(`{"protocol_versions":["1"]}`)})
		if env := readUntil(t, a, "init"); env.OK == nil || !*env.OK {
			t.Fatalf("initialize failed: %+v", env)
		}
		if err := a.Send(ctx, data); err != nil {
			t.Fatalf("send fuzz data: %v", err)
		}
		// The connection is still alive and answers a valid request.
		send(protocol.Request{ID: "probe", Op: protocol.OpGetReceipt, Body: json.RawMessage(`{"command":{"command_id":"probe"}}`)})
		readUntil(t, a, "probe")
	})
}
