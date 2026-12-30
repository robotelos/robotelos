// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseagent

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// The model note of ADR 0038 A8 (issue #202): a reply the person did not hear in full is followed,
// in the model input only, by one system-written line.

func noteHistory() []protocol.Event {
	return []protocol.Event{
		msg("alice", "hi", false),
		msg("agent-1", "Hello there. How can I help you today?", true),
		msg("alice", "what now?", false),
	}
}

func todayMessages() []models.Message {
	return []models.Message{
		{Role: models.RoleUser, Text: "hi"},
		{Role: models.RoleModel, Text: "Hello there. How can I help you today?"},
		{Role: models.RoleUser, Text: "what now?"},
	}
}

func withNote(note string) []models.Message {
	m := todayMessages()
	return []models.Message{m[0], m[1], {Role: models.RoleUser, Text: note}, m[2]}
}

func TestTheNoteFollowsAReplyThatWasNotHeardInFull(t *testing.T) {
	reply := "e-Hello there. How can I help you today?"
	cases := []struct {
		name  string
		heard server.HeardReply
		want  []models.Message
	}{
		{
			name:  "cut short with the heard text",
			heard: server.HeardReply{EventID: reply, Interrupted: true, PlayedMs: 3000, TotalMs: 9000, HeardText: "Hello there."},
			want:  withNote(`[System note] The person heard only: "Hello there." (about 3 of 9 s). The rest was not heard.`),
		},
		{
			name:  "nothing heard",
			heard: server.HeardReply{EventID: reply, TotalMs: 9000},
			want:  withNote(`[System note] The person heard nothing of this message.`),
		},
		{
			name:  "cut with no known text",
			heard: server.HeardReply{EventID: reply, Interrupted: true, PlayedMs: 2600, TotalMs: 8400},
			want:  withNote(`[System note] This message was cut off, the heard part is unknown (about 3 of 8 s).`),
		},
		{
			name:  "under half a second played still reads as about 1 s",
			heard: server.HeardReply{EventID: reply, Interrupted: true, PlayedMs: 200, TotalMs: 9000, HeardText: "Hello"},
			want:  withNote(`[System note] The person heard only: "Hello" (about 1 of 9 s). The rest was not heard.`),
		},
		{
			name:  "quotes and line breaks in the heard text are escaped",
			heard: server.HeardReply{EventID: reply, Interrupted: true, PlayedMs: 3000, TotalMs: 9000, HeardText: "Say \"yes\"\nnow"},
			want:  withNote(`[System note] The person heard only: "Say \"yes\"\nnow" (about 3 of 9 s). The rest was not heard.`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := modelMessages(noteHistory(), []server.HeardReply{tc.heard})
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q,\nwant %q", got, tc.want)
			}
		})
	}
}

// With no heard entries, or entries for messages that are not in the model input, the input is
// exactly today's.
func TestWithoutHeardEntriesTheInputIsUnchanged(t *testing.T) {
	if got := modelMessages(noteHistory(), nil); !reflect.DeepEqual(got, todayMessages()) {
		t.Fatalf("golden: got %q", got)
	}
	empty, _ := json.Marshal(protocol.MessageContent{Agent: &protocol.AgentRef{AgentID: "agent-1"}})
	noText := protocol.Event{EventID: "e-empty", ConversationID: convID, Type: protocol.TypeMessage, Sender: "agent-1", Content: empty}
	failed, _ := json.Marshal(protocol.OutcomeContent{Status: "failed", Parts: []protocol.Part{protocol.TextPart("The agent could not answer.")}})
	outcome := protocol.Event{EventID: "e-failed", ConversationID: convID, Type: protocol.TypeOutcome, Sender: "agent-1", Content: failed}
	h := noteHistory()
	h = append([]protocol.Event{h[0], noText, outcome}, h[1:]...)
	heard := []server.HeardReply{
		{EventID: "e-empty", Interrupted: true, PlayedMs: 100, TotalMs: 2000},
		{EventID: "e-failed", TotalMs: 2000},
		{EventID: "e-hi", TotalMs: 2000}, // a person's message: the server never lists it, the agent ignores it
		{EventID: "e-unknown", TotalMs: 2000},
	}
	if got := modelMessages(h, heard); !reflect.DeepEqual(got, todayMessages()) {
		t.Fatalf("a message left out of the input got a note: %q", got)
	}
}

// The model text of a reply with several text parts stays byte-identical; the note is a separate
// message after it.
func TestTheReplyTextStaysAsItIs(t *testing.T) {
	two, _ := json.Marshal(protocol.MessageContent{
		Parts: []protocol.Part{protocol.TextPart("First line."), protocol.TextPart("Second\nline.")},
		Agent: &protocol.AgentRef{AgentID: "agent-1"},
	})
	reply := protocol.Event{EventID: "e-two", ConversationID: convID, Type: protocol.TypeMessage, Sender: "agent-1", Content: two}
	h := []protocol.Event{msg("alice", "hi", false), reply, msg("alice", "and?", false)}
	got := modelMessages(h, []server.HeardReply{{EventID: "e-two", Interrupted: true, PlayedMs: 1000, TotalMs: 5000, HeardText: "First line. Second"}})
	want := []models.Message{
		{Role: models.RoleUser, Text: "hi"},
		{Role: models.RoleModel, Text: "First line.\nSecond\nline."},
		{Role: models.RoleUser, Text: `[System note] The person heard only: "First line. Second" (about 1 of 5 s). The rest was not heard.`},
		{Role: models.RoleUser, Text: "and?"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q,\nwant %q", got, want)
	}
}

// recordingCompleter keeps the messages of every model request.
type recordingCompleter struct {
	mu   sync.Mutex
	reqs [][]models.Message
}

func (c *recordingCompleter) Complete(_ context.Context, _ string, _ models.Spec, _ string, messages []models.Message) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reqs = append(c.reqs, messages)
	return "Hello there. How can I help you today?", nil
}

func (c *recordingCompleter) requests() [][]models.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.reqs)
}

// Through the real server: a voice client cuts the release agent's reply short, and the model request
// of the next turn holds the reply unchanged and the note right after it (ADR 0038 A8, issue #202).
func TestTheModelRequestCarriesTheNoteThroughTheServer(t *testing.T) {
	st := memstore.New()
	co := &recordingCompleter{}
	a, err := New(Config{Admitter: &fakeAdmitter{adm: goodAdmission()}, Completer: co, Conversations: st, Environment: "dev", AgentID: "agent-1"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.Config{
		Store: st, CommandRate: -1, TurnPoll: 10 * time.Millisecond, Workers: 1,
		Agents: []server.AgentSpec{{ID: "agent-1", Version: "1", Display: "Release", Agent: a}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ctx := context.Background()
	near, far := transport.Pipe()
	go func() {
		_ = srv.Serve(ctx, far, server.Principal{ID: "par_alice", Account: account, Via: server.ViaDirect})
	}()
	c := client.New(near)
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t", Kind: protocol.ModalityVoice}}); err != nil {
		t.Fatal(err)
	}
	rc, err := c.CreateConversation(ctx, "create", "agent-1", "note")
	if err != nil || rc.ConversationID == "" {
		t.Fatalf("create: %+v %v", rc, err)
	}
	conv := rc.ConversationID
	waitRequests := func(n int) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); len(co.requests()) < n; {
			if time.Now().After(deadline) {
				t.Fatalf("model requests: %d, want %d", len(co.requests()), n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if _, err := c.SendText(ctx, conv, "m1", "hi"); err != nil {
		t.Fatal(err)
	}
	waitRequests(1)
	reply := ""
	for deadline := time.Now().Add(5 * time.Second); reply == "" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		_ = st.View(store.AsSystem(ctx), conv, func(r store.Reader) error {
			for _, m := range r.Messages(r.Head()) {
				var mc protocol.MessageContent
				if json.Unmarshal(m.Content, &mc) == nil && mc.Agent != nil {
					reply = m.EventID
				}
			}
			return nil
		})
	}
	if reply == "" {
		t.Fatal("the agent did not reply")
	}
	body, _ := json.Marshal(protocol.HeardContent{Interrupted: true, PlayedMs: 3000, TotalMs: 9000, HeardText: "Hello there.", Method: protocol.HeardMethodEstimate})
	tg, _ := json.Marshal(protocol.MarkHeardTarget{EventID: reply})
	if r, err := c.Command(ctx, protocol.Command{CommandID: "h1", Type: protocol.CmdMarkHeard, ConversationID: conv, Target: tg, Content: body}); err != nil || r.Disposition != protocol.Accepted {
		t.Fatalf("marker: %+v %v", r, err)
	}
	if _, err := c.SendText(ctx, conv, "m2", "what now?"); err != nil {
		t.Fatal(err)
	}
	waitRequests(2)
	want := withNote(`[System note] The person heard only: "Hello there." (about 3 of 9 s). The rest was not heard.`)
	if got := co.requests()[1]; !reflect.DeepEqual(got, want) {
		t.Fatalf("the second model request:\n got %q\nwant %q", got, want)
	}
}
