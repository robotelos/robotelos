//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const (
	sayAgent = "concierge"
	sayEvent = "evt_say_1"
	sayText  = "zebra-quartz-7391"
)

func sayStore(t *testing.T) (*postgres.Store, *obstest.Observer) {
	t.Helper()
	sch := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	obs := obstest.New(t)
	st := postgres.New(pgtest.OpenDB(t, sch.App, 4), postgres.WithTelemetry(obs.Providers.Meter, obs.Providers.Tracer))
	t.Cleanup(func() { _ = st.Close() })
	return st, obs
}

// saySeed creates a conversation of account with an owner and the agent.
func saySeed(t *testing.T, st store.Store, account, id string) {
	t.Helper()
	ev := func(eventID, typ, stateKey string, content any) protocol.Event {
		raw, err := json.Marshal(content)
		if err != nil {
			t.Fatal(err)
		}
		return protocol.Event{
			EventID: eventID, ConversationID: id, Type: typ, Sender: "par_owner",
			CreatedAt: "2026-01-01T00:00:00Z", Content: raw, StateKey: &stateKey,
		}
	}
	key := store.ReceiptKey{Sender: "par_owner", CommandID: "create-" + id}
	existing, err := st.Create(store.WithAccount(t.Context(), account), key, id, func(tx store.Tx) error {
		_, err := tx.Append("par_owner", key.CommandID, []protocol.Event{
			ev(id+"_c", protocol.TypeConversation, "", protocol.ConversationContent{Kind: "direct", ConversationVersion: 1, HomeAccount: account}),
			ev(id+"_o", protocol.TypeParticipant, "par_owner", protocol.ParticipantContent{Kind: "member", Role: "owner", Membership: "join", Verification: "authenticated"}),
			ev(id+"_a", protocol.TypeParticipant, "par_agent", protocol.ParticipantContent{
				Kind: "agent", Role: "participant", Membership: "join", Verification: "authenticated",
				Agent: &protocol.AgentRef{AgentID: sayAgent},
			}),
		})
		return err
	})
	if err != nil || existing != nil {
		t.Fatalf("seed %s: %v %v", id, existing, err)
	}
}

// messages returns the message events of a conversation.
func messages(t *testing.T, st store.Store, id string) []protocol.Event {
	t.Helper()
	var out []protocol.Event
	if err := st.View(store.AsSystem(context.Background()), id, func(r store.Reader) error {
		out = r.Messages(r.Head())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func sayCall(account, conversation, input string) engine.Call {
	return engine.Call{AccountID: account, ConversationID: conversation, Input: json.RawMessage(input)}
}

func sayInput(conversation, agent string) string {
	raw, _ := json.Marshal(map[string]string{"conversation_id": conversation, "agent_id": agent, "event_id": sayEvent, "text": sayText})
	return string(raw)
}

func TestSayPostsTheTextOnceWhenInvokedTwice(t *testing.T) {
	st, _ := sayStore(t)
	saySeed(t, st, "acct_a", "conv_a")
	s := goalagent.Sayer{Conversations: st}
	call := sayCall("acct_a", "conv_a", sayInput("conv_a", sayAgent))
	want := `{"event_id":"` + sayEvent + `"}`

	if _, found, err := s.Lookup(t.Context(), call); err != nil || found {
		t.Fatalf("lookup before: found=%v err=%v", found, err)
	}
	for i := range 2 {
		out, err := s.Invoke(t.Context(), call)
		if err != nil || string(out) != want {
			t.Fatalf("invoke %d: %s %v", i, out, err)
		}
	}
	out, found, err := s.Lookup(t.Context(), call)
	if err != nil || !found || string(out) != want {
		t.Fatalf("lookup after: %s found=%v err=%v", out, found, err)
	}

	got := messages(t, st, "conv_a")
	if len(got) != 1 {
		t.Fatalf("want one message, got %d", len(got))
	}
	if got[0].EventID != sayEvent || got[0].Sender != "par_agent" || got[0].Type != protocol.TypeMessage {
		t.Fatalf("message %+v", got[0])
	}
	var content protocol.MessageContent
	if err := json.Unmarshal(got[0].Content, &content); err != nil {
		t.Fatal(err)
	}
	if len(content.Parts) != 1 || content.Parts[0].Text == nil || *content.Parts[0].Text != sayText {
		t.Fatalf("parts %+v", content.Parts)
	}
	if content.Agent == nil || content.Agent.AgentID != sayAgent {
		t.Fatalf("agent %+v", content.Agent)
	}
}

func TestSayRefusesAnAgentThatIsNotAMember(t *testing.T) {
	st, _ := sayStore(t)
	saySeed(t, st, "acct_a", "conv_a")
	s := goalagent.Sayer{Conversations: st}
	call := sayCall("acct_a", "conv_a", sayInput("conv_a", "someone-else"))
	out, err := s.Invoke(t.Context(), call)
	if out != nil || !errors.Is(err, engine.ErrRefused) {
		t.Fatalf("want a refusal, got %s %v", out, err)
	}
	if strings.Contains(err.Error(), sayText) {
		t.Fatal("the error holds the text")
	}
	if out, found, err := s.Lookup(t.Context(), call); out != nil || found || err != nil {
		t.Fatalf("lookup: %s found=%v err=%v", out, found, err)
	}
	if n := len(messages(t, st, "conv_a")); n != 0 {
		t.Fatalf("%d messages posted", n)
	}
}

func TestSayRefusesAConversationThatDoesNotExist(t *testing.T) {
	st, _ := sayStore(t)
	s := goalagent.Sayer{Conversations: st}
	out, err := s.Invoke(t.Context(), sayCall("acct_a", "conv_gone", sayInput("conv_gone", sayAgent)))
	if out != nil || !errors.Is(err, engine.ErrRefused) || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want a refusal, got %s %v", out, err)
	}
	if strings.Contains(err.Error(), sayText) {
		t.Fatal("the error holds the text")
	}
}

var errLostRead = errors.New("read members: connection lost")

// lostMembers is a store whose read of the members fails. Like the PostgreSQL store, it answers
// with no members and reports the failure only if fn itself succeeds.
type lostMembers struct{ store.Store }

func (s lostMembers) Update(ctx context.Context, id string, fn func(store.Tx) error) error {
	return s.Store.Update(ctx, id, func(tx store.Tx) error {
		if err := fn(noMembers{tx}); err != nil {
			return err
		}
		return errLostRead
	})
}

type noMembers struct{ store.Tx }

func (noMembers) Members() map[string]store.Member { return map[string]store.Member{} }

func TestSayDoesNotRefuseWhenTheMembersCannotBeRead(t *testing.T) {
	st, _ := sayStore(t)
	saySeed(t, st, "acct_a", "conv_a")
	s := goalagent.Sayer{Conversations: lostMembers{st}}
	out, err := s.Invoke(t.Context(), sayCall("acct_a", "conv_a", sayInput("conv_a", sayAgent)))
	if out != nil || !errors.Is(err, errLostRead) || errors.Is(err, engine.ErrRefused) {
		t.Fatalf("want the read error and no refusal, got %s %v", out, err)
	}
}

func TestSayPostsOneMessageWhenInvokedConcurrently(t *testing.T) {
	st, _ := sayStore(t)
	saySeed(t, st, "acct_a", "conv_a")
	s := goalagent.Sayer{Conversations: st}
	call := sayCall("acct_a", "conv_a", sayInput("conv_a", sayAgent))
	want := `{"event_id":"` + sayEvent + `"}`
	const n = 8
	type answer struct {
		out json.RawMessage
		err error
	}
	answers := make(chan answer, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			<-start
			out, err := s.Invoke(t.Context(), call)
			answers <- answer{out, err}
		})
	}
	close(start)
	wg.Wait()
	close(answers)
	for a := range answers {
		if a.err != nil || string(a.out) != want {
			t.Errorf("invoke: %s %v", a.out, a.err)
		}
	}
	if got := len(messages(t, st, "conv_a")); got != 1 {
		t.Fatalf("want one message, got %d", got)
	}
	if out, found, err := s.Lookup(t.Context(), call); err != nil || !found || string(out) != want {
		t.Fatalf("lookup: %s found=%v err=%v", out, found, err)
	}
}

func TestSayRefusesBadInput(t *testing.T) {
	st, _ := sayStore(t)
	saySeed(t, st, "acct_a", "conv_a")
	s := goalagent.Sayer{Conversations: st}
	for name, input := range map[string]string{
		"not json":      `{`,
		"unknown field": `{"conversation_id":"conv_a","agent_id":"concierge","event_id":"e","text":"t","extra":1}`,
		"no agent":      `{"conversation_id":"conv_a","event_id":"e","text":"t"}`,
		"no event":      `{"conversation_id":"conv_a","agent_id":"concierge","text":"t"}`,
		"no text":       `{"conversation_id":"conv_a","agent_id":"concierge","event_id":"e"}`,
	} {
		t.Run(name, func(t *testing.T) {
			call := sayCall("acct_a", "conv_a", input)
			if _, err := s.Invoke(t.Context(), call); !errors.Is(err, engine.ErrRefused) {
				t.Fatalf("invoke: %v", err)
			}
			if _, found, err := s.Lookup(t.Context(), call); found || !errors.Is(err, engine.ErrRefused) {
				t.Fatalf("lookup: found=%v err=%v", found, err)
			}
		})
	}
	if n := len(messages(t, st, "conv_a")); n != 0 {
		t.Fatalf("%d messages posted", n)
	}
}

func TestSayRefusesAConversationThatIsNotTheCalls(t *testing.T) {
	st, _ := sayStore(t)
	saySeed(t, st, "acct_a", "conv_a")
	saySeed(t, st, "acct_b", "conv_b")
	s := goalagent.Sayer{Conversations: st}
	for name, call := range map[string]engine.Call{
		"another account's conversation": sayCall("acct_a", "conv_a", sayInput("conv_b", sayAgent)),
		"empty conversation_id":          sayCall("acct_a", "conv_a", sayInput("", sayAgent)),
		"both conversations empty":       sayCall("acct_a", "", sayInput("", sayAgent)),
		"empty account of the call":      sayCall("", "conv_a", sayInput("conv_a", sayAgent)),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := s.Invoke(t.Context(), call)
			if out != nil || !errors.Is(err, goalagent.ErrForeignConversation) || !errors.Is(err, engine.ErrRefused) {
				t.Fatalf("invoke: %s %v", out, err)
			}
			if out, found, err := s.Lookup(t.Context(), call); out != nil || found || err != nil {
				t.Fatalf("lookup: %s found=%v err=%v", out, found, err)
			}
			for _, id := range []string{"conv_a", "conv_b"} {
				if n := len(messages(t, st, id)); n != 0 {
					t.Fatalf("%d messages in %s", n, id)
				}
			}
		})
	}
}

// Lookup does not tell that an event exists in a conversation that is not the call's.
func TestSayLookupDoesNotReadAForeignConversation(t *testing.T) {
	st, _ := sayStore(t)
	saySeed(t, st, "acct_b", "conv_b")
	s := goalagent.Sayer{Conversations: st}
	if _, err := s.Invoke(t.Context(), sayCall("acct_b", "conv_b", sayInput("conv_b", sayAgent))); err != nil {
		t.Fatal(err)
	}
	out, found, err := s.Lookup(t.Context(), sayCall("acct_a", "conv_a", sayInput("conv_b", sayAgent)))
	if out != nil || found || err != nil {
		t.Fatalf("lookup: %s found=%v err=%v", out, found, err)
	}
}

func TestSayDoesNotLeakTheTextIntoTelemetry(t *testing.T) {
	st, obs := sayStore(t)
	saySeed(t, st, "acct_a", "conv_a")
	s := goalagent.Sayer{Conversations: st}
	call := sayCall("acct_a", "conv_a", sayInput("conv_a", sayAgent))

	// The engine calls a provider inside the span of the Operation.
	ctx, span := obs.Providers.Tracer.Tracer("test").Start(t.Context(), "operation")
	if _, err := s.Invoke(ctx, call); err != nil {
		t.Fatal(err)
	}
	if _, found, err := s.Lookup(ctx, call); err != nil || !found {
		t.Fatalf("lookup: found=%v err=%v", found, err)
	}
	span.End()

	if len(obs.SpansNamed("operation")) != 1 || len(obs.SpansNamed("robotelos.store.update")) == 0 {
		t.Fatal("the spans of the call were not recorded")
	}
	if leaks := obs.Leaks(sayText); len(leaks) != 0 {
		t.Fatalf("the text leaked: %v", leaks)
	}
}
