// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Whatever content a client submits, a command either commits exactly one
// event or changes nothing, and repeating it returns the same receipt.
func FuzzSubmitMessageContent(f *testing.F) {
	// No command rate limit: a fuzz worker sends far more than 20 commands a second, and a rate_limited
	// answer to the retry is not what this target checks.
	srv, err := server.New(server.Config{CommandRate: -1, Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{Delay: time.Hour}}}})
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(srv.Close)
	c := pipeClient(f, srv, func(c transport.Conn) transport.Conn { return c })
	conv := newConversation(f, c, "mock")
	var n atomic.Int64

	head := func(t *testing.T) uint64 {
		t.Helper()
		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		h := sub.View().Cursor.Sequence
		if err := c.Unsubscribe(ctx(t), conv); err != nil {
			t.Fatal(err)
		}
		return h
	}

	for _, seed := range []string{
		`{"parts":[{"text":"hi"}]}`, `{"parts":[]}`, `{"parts":[{"text":"a","url":"u"}]}`, `{}`, ``, `null`, `[]`,
		`{"parts":[{"text":"a"}],"sender":"par_other"}`,
		`{"parts":[{"data":{"k":[1,2,3]}}],"mentions":["nobody"]}`,
		`{"parts":[{"text":"a"}],"relations":[{"event_id":"evt_nope","rel_type":"robotelos.reply"}]}`,
		`{"parts":[{"raw":"aGVsbG8="}]}`,
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, content []byte) {
		id := fmt.Sprintf("fuzz-%d", n.Add(1))
		cmd := protocol.Command{CommandID: id, Type: protocol.CmdSubmitMessage, ConversationID: conv, Content: content}
		before := head(t)
		rcp, err := c.Command(ctx(t), cmd)
		after := head(t)
		switch {
		case err != nil:
			if after != before {
				t.Fatalf("an error response changed the journal: %d -> %d (%v)", before, after, err)
			}
		case rcp.Disposition == protocol.Accepted:
			if after != before+1 {
				t.Fatalf("an accepted message must add exactly one event: %d -> %d", before, after)
			}
			again, err := c.Command(ctx(t), cmd)
			if err != nil || again.ReceiptID != rcp.ReceiptID {
				t.Fatalf("a retry must return the original receipt: %+v vs %+v, %v", again, rcp, err)
			}
			if h := head(t); h != after {
				t.Fatalf("a retry changed the journal: %d -> %d", after, h)
			}
		default:
			if after != before {
				t.Fatalf("a %s receipt changed the journal: %d -> %d", rcp.Disposition, before, after)
			}
		}
	})
}
