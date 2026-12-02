// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Garbage from the server, in any shape, must not crash the client or stop it
// from handling the next valid response.
func FuzzClientDecodesServerMessages(f *testing.F) {
	for _, seed := range []string{
		``, `{}`, `null`, `[]`, `"x"`, `{"push":"frames"}`, `{"push":"frames","body":{"conversation_id":"c","frames":[{}]}}`,
		`{"push":"frames","body":{"conversation_id":"c","frames":null,"up_to_date":true}}`,
		`{"id":"zzz","ok":true}`, `{"id":"r1","ok":false}`, `{"push":"resnapshot_required","body":null}`,
		`{"id":"r1","ok":true,"result":"not an object"}`, "\xff\x00",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, junk []byte) {
		a, b := transport.Pipe()
		c := New(a)
		defer func() { _ = c.Close() }()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		// A subscription that exists while the junk arrives.
		sub := &Subscription{conversationID: "c", sig: make(chan struct{}, 1), done: make(chan struct{}), limit: 8}
		c.mu.Lock()
		c.subs["c"] = sub
		c.mu.Unlock()

		// The second request is "r2". Junk that answers "r2" legitimately is not garbage.
		if bytes.Contains(junk, []byte("r2")) {
			t.Skip()
		}
		reply := func() bool {
			raw, err := b.Recv(ctx)
			if err != nil {
				return false
			}
			var req protocol.Request
			if json.Unmarshal(raw, &req) != nil {
				return false
			}
			res, _ := json.Marshal(protocol.InitializeResult{ProtocolVersion: "1"})
			out, _ := json.Marshal(protocol.Response{ID: req.ID, OK: true, Result: res})
			return b.Send(ctx, out) == nil
		}
		go func() {
			if !reply() { // request r1
				return
			}
			_ = b.Send(ctx, junk) // garbage arrives between two requests
			reply()               // request r2
		}()
		for i := 1; i <= 2; i++ {
			if _, err := c.Initialize(ctx, protocol.InitializeRequest{}); err != nil {
				t.Fatalf("request %d: a valid response around junk must still be handled: %v", i, err)
			}
		}
	})
}
