// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// The bind rule of ADR 0038 M8 (issue #200): a spoken answer binds to a choice only if the person
// who spoke has a heard marker of the question with played_ms above 0, committed before the answer.
// A tap and a typed answer bind as before.

// heardBindRig is a conversation of alice with the forging agent: "pick Tea,Coffee" raises a
// choice, and "forge" makes the agent bind the message to the first option (tea).
type heardBindRig struct {
	t        *testing.T
	st       *memstore.Store
	dial     dialer
	voice    *client.Client
	sub      *client.Subscription
	conv     string
	obl      string
	question string
	mu       sync.Mutex
	onBind   func() // runs inside the agent call, after the spoken message is committed
}

func newHeardBindRig(t *testing.T) *heardBindRig {
	t.Helper()
	r := &heardBindRig{t: t, st: memstore.New()}
	ag := forgingAgent{hook: func() {
		r.mu.Lock()
		h := r.onBind
		r.mu.Unlock()
		if h != nil {
			h()
		}
	}}
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Store:  r.st,
		Agents: []server.AgentSpec{{ID: "forger", Version: "1", Display: "Forger", Agent: ag}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	r.dial = bindings[0].setup(t, srv)
	r.voice = r.dial(t, alice)
	startAs(t, r.voice, protocol.ModalityVoice)
	r.conv = newConversation(t, r.voice, "forger")
	r.sub, err = r.voice.Subscribe(ctx(t), r.conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.obl = startChoice(t, r.voice, r.sub, r.conv, "Tea,Coffee")
	oc, _ := r.sub.View().Obligation(r.obl)
	if oc.QuestionEventID == "" {
		t.Fatal("the choice names no question")
	}
	r.question = oc.QuestionEventID
	return r
}

func played(ms int) protocol.HeardContent {
	return protocol.HeardContent{Interrupted: ms < 1000, PlayedMs: ms, TotalMs: 1000, Method: protocol.HeardMethodEstimate}
}

// mark records a heard marker of target from c and wants it accepted.
func (r *heardBindRig) mark(c *client.Client, target string, in protocol.HeardContent) {
	r.t.Helper()
	if rc := markHeard(r.t, c, r.conv, protocol.NewID("cmd"), target, in); rc.Disposition != protocol.Accepted {
		r.t.Fatalf("marker: %+v", rc)
	}
}

// join puts another principal into the conversation with a role, by writing its participant event,
// and returns a connection of that principal.
func (r *heardBindRig) join(p server.Principal, role string) *client.Client {
	r.t.Helper()
	id := p.ID
	e := protocol.Event{EventID: protocol.NewID("evt"), ConversationID: r.conv, Type: protocol.TypeParticipant, Sender: alice.ID, CreatedAt: "2026-01-01T00:00:00Z", StateKey: &id}
	e.Content, _ = json.Marshal(protocol.ParticipantContent{Kind: "member", Role: role, Membership: "join", Verification: "authenticated"})
	if err := r.st.Update(store.WithAccount(context.Background(), alice.Account), r.conv, func(tx store.Tx) error {
		_, err := tx.Append(alice.ID, "x", []protocol.Event{e})
		return err
	}); err != nil {
		r.t.Fatal(err)
	}
	c := r.dial(r.t, p)
	startAs(r.t, c, protocol.ModalityVoice)
	return c
}

// say sends "forge" from c and returns the id of the message.
func (r *heardBindRig) say(c *client.Client) string {
	r.t.Helper()
	rc, err := c.SendText(ctx(r.t), r.conv, protocol.NewID("cmd"), "forge")
	if err != nil || rc.Disposition != protocol.Accepted {
		r.t.Fatalf("say: %+v %v", rc, err)
	}
	return rc.Events[0]
}

// wantRefused waits for the agent's normal reply to the message and checks that the choice is
// still open at version 1 with no answer.
func (r *heardBindRig) wantRefused() {
	r.t.Helper()
	nextMessage(r.t, r.sub, func(e protocol.Event) bool {
		return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(r.t, e), "You said: forge")
	})
	oc, _ := r.sub.View().Obligation(r.obl)
	if oc.Status != protocol.ObligationOpen || oc.Version != 1 || oc.Answer != nil {
		r.t.Fatalf("the spoken answer was bound: %+v", oc)
	}
	for _, e := range r.sub.View().Timeline {
		if e.Type == protocol.TypeObligation && strings.Contains(string(e.Content), `"answered"`) {
			r.t.Fatalf("an answer was written: %s", e.Content)
		}
	}
}

// wantBound waits for the answered choice and checks the answer.
func (r *heardBindRig) wantBound(source, via string) {
	r.t.Helper()
	nextMessage(r.t, r.sub, answered)
	oc, _ := r.sub.View().Obligation(r.obl)
	if oc.Status != protocol.ObligationAnswered || oc.Version != 2 || oc.Answer == nil ||
		oc.Answer.OptionID != "tea" || oc.Answer.Source != source || oc.Answer.ViaEvent != via {
		r.t.Fatalf("answer %+v, want tea from %s via %q", oc.Answer, source, via)
	}
}

func TestASpokenAnswerWithoutAHeardMarkerIsNotBoundAndTheMessageIsAnswered(t *testing.T) {
	r := newHeardBindRig(t)
	r.say(r.voice)
	r.wantRefused()
}

func TestASpokenAnswerBindsWhenTheSpeakerHeardTheQuestion(t *testing.T) {
	r := newHeardBindRig(t)
	r.mark(r.voice, r.question, played(400))
	r.wantBound("voice", r.say(r.voice))
}

// A later marker with played_ms 0 (playback resumed and was cut at once) does not hide the
// earlier one that shows the question was heard (ADR 0038 M4).
func TestALaterSilentMarkerDoesNotHideAnEarlierHeardOne(t *testing.T) {
	r := newHeardBindRig(t)
	r.mark(r.voice, r.question, played(400))
	r.mark(r.voice, r.question, played(0))
	r.wantBound("voice", r.say(r.voice))
}

func TestASpokenAnswerIsNotBoundWhenNothingOfTheQuestionWasPlayed(t *testing.T) {
	r := newHeardBindRig(t)
	r.mark(r.voice, r.question, played(0))
	r.say(r.voice)
	r.wantRefused()
}

// One person's marker never lets another person's spoken answer bind (M3): neither a member's
// nor an observer's.
func TestAMarkerOfAnotherParticipantDoesNotLetASpokenAnswerBind(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    server.Principal
		role string
	}{
		{"member", server.Principal{ID: "par_carol", Account: alice.Account, Display: "Carol", Via: server.ViaDirect}, "member"},
		{"observer", server.Principal{ID: "par_watch", Account: alice.Account, Display: "Watch", Via: server.ViaDirect}, "observer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newHeardBindRig(t)
			other := r.join(tc.p, tc.role)
			r.mark(other, r.question, played(900))
			r.say(r.voice)
			r.wantRefused()
		})
	}
}

func TestAMarkerOfAnotherMessageDoesNotLetASpokenAnswerBind(t *testing.T) {
	r := newHeardBindRig(t)
	if _, err := r.voice.SendText(ctx(t), r.conv, "hi", "hello"); err != nil {
		t.Fatal(err)
	}
	reply := nextMessage(t, r.sub, func(e protocol.Event) bool {
		return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "You said: hello")
	})
	r.mark(r.voice, reply.EventID, played(900))
	r.say(r.voice)
	r.wantRefused()
}

// The gateway sends the marker before it forwards the utterance (M12). A marker committed after
// the spoken message, even before the server decides the bind, shows nothing about what the
// person had heard when it spoke.
func TestAMarkerCommittedAfterTheSpokenMessageDoesNotLetItBind(t *testing.T) {
	r := newHeardBindRig(t)
	marked := make(chan struct{})
	r.mu.Lock()
	r.onBind = func() {
		defer close(marked)
		if rc := markHeard(t, r.voice, r.conv, "late-marker", r.question, played(900)); rc.Disposition != protocol.Accepted {
			t.Errorf("late marker: %+v", rc)
		}
	}
	r.mu.Unlock()
	r.say(r.voice)
	<-marked
	r.wantRefused()
}

// A tap needs no marker, also from a voice connection: it is not a spoken answer.
func TestATapBindsWithoutAHeardMarker(t *testing.T) {
	r := newHeardBindRig(t)
	if rc, err := r.voice.SelectOption(ctx(t), r.sub, r.obl, "tea"); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("tap: %+v %v", rc, err)
	}
	r.wantBound("ui", "")
}

// A typed answer needs no marker: the rule asks only for spoken answers.
func TestATypedAnswerBindsWithoutAHeardMarker(t *testing.T) {
	r := newHeardBindRig(t)
	typed := r.dial(t, alice)
	startAs(t, typed, "adapter")
	r.wantBound("text", r.say(typed))
}

// An answer at an old version stays STALE, with or without a marker.
func TestAnAnswerAtAnOldVersionIsStillStale(t *testing.T) {
	r := newHeardBindRig(t)
	r.mark(r.voice, r.question, played(400))
	if rc, err := r.voice.SelectOption(ctx(t), r.sub, r.obl, "coffee"); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("tap: %+v %v", rc, err)
	}
	nextMessage(t, r.sub, answered)
	target, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: r.obl, ExpectedVersion: 1})
	body, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerSelect, OptionID: "tea"}})
	rc, err := r.voice.Command(ctx(t), protocol.Command{CommandID: "old", Type: protocol.CmdAnswerObligation, ConversationID: r.conv, Target: target, Content: body})
	if err != nil || rc.Disposition != protocol.Stale {
		t.Fatalf("an answer at version 1: %+v %v", rc, err)
	}
}
