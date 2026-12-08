// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
)

// startChoice sends "pick <options>" and returns the open obligation's id.
func startChoice(t *testing.T, c *client.Client, sub *client.Subscription, conv, options string) string {
	t.Helper()
	if _, err := c.SendText(ctx(t), conv, protocol.NewID("cmd"), "pick "+options); err != nil {
		t.Fatal(err)
	}
	return *nextMessage(t, sub, isType(protocol.TypeObligation)).StateKey
}

func TestChoiceIsRaisedWithADerivedSurfaceAndAFallback(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startChoice(t, c, sub, conv, "Tea,Coffee,Water")

		srf := nextMessage(t, sub, isType(protocol.TypeSurface))
		var sc protocol.SurfaceContent
		if err := json.Unmarshal(srf.Content, &sc); err != nil {
			t.Fatal(err)
		}
		if sc.ObligationID != oblID || sc.Format != "a2ui/1.0" || len(sc.Fallback) == 0 {
			t.Fatalf("surface: %+v", sc)
		}
		// The buttons carry the obligation and the option id, and nothing else.
		for _, want := range []string{`"option_id":"tea"`, `"option_id":"coffee"`, `"option_id":"water"`, oblID} {
			if !strings.Contains(string(sc.Messages[1]), want) {
				t.Errorf("surface lacks %s: %s", want, sc.Messages[1])
			}
		}
		// The fallback numbers the options for a client that cannot render the surface.
		if f := *sc.Fallback[0].Text; !strings.Contains(f, "1. Tea") || !strings.Contains(f, "3. Water") {
			t.Errorf("fallback %q", f)
		}
		oc, _ := sub.View().Obligation(oblID)
		if oc.Kind != protocol.ObligationKindChoice || len(oc.Options) != 3 || oc.Status != protocol.ObligationOpen {
			t.Fatalf("obligation %+v", oc)
		}
		// The agent question is an ordinary message, committed before the obligation.
		asked := false
		for _, e := range sub.View().Timeline {
			asked = asked || (isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "Which one"))
		}
		if !asked {
			t.Error("the question is not in the timeline")
		}
	})
}

func TestChoiceAnsweredByTapIsCanonicalAndASecondAnswerIsStale(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		phone, laptop := dial(t, alice), dial(t, alice)
		start(t, phone)
		start(t, laptop)
		conv := newConversation(t, phone, "mock")
		subP, _ := phone.Subscribe(ctx(t), conv, nil)
		subL, _ := laptop.Subscribe(ctx(t), conv, nil)
		oblID := startChoice(t, phone, subP, conv, "Tea,Coffee")
		nextMessage(t, subL, isType(protocol.TypeObligation))

		if r, err := phone.SelectOption(ctx(t), subP, oblID, "coffee"); err != nil || r.Disposition != protocol.Accepted {
			t.Fatalf("tap: %+v %v", r, err)
		}
		nextMessage(t, subL, func(e protocol.Event) bool {
			return e.Type == protocol.TypeObligation && strings.Contains(string(e.Content), `"answered"`)
		})
		// The laptop still holds version 1 in its command: stale, nothing changes.
		target, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: oblID, ExpectedVersion: 1})
		body, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerSelect, OptionID: "tea"}})
		r, err := laptop.Command(ctx(t), protocol.Command{CommandID: "late", Type: protocol.CmdAnswerObligation, ConversationID: conv, Target: target, Content: body})
		if err != nil || r.Disposition != protocol.Stale {
			t.Fatalf("second answer: %+v %v", r, err)
		}
		nextMessage(t, subP, func(e protocol.Event) bool {
			return e.Type == protocol.TypeObligation && strings.Contains(string(e.Content), `"answered"`)
		})
		got, _ := subP.View().Obligation(oblID)
		if got.Status != protocol.ObligationAnswered || got.Answer.OptionID != "coffee" || got.Answer.Source != "ui" || got.Version != 2 {
			t.Fatalf("obligation %+v", got)
		}
		// The surface now shows the selection and has no buttons.
		nextMessage(t, subP, func(e protocol.Event) bool {
			return e.Type == protocol.TypeSurface && strings.Contains(string(e.Content), "Chosen")
		})
		sc := subP.View().State[protocol.StateKey{Type: protocol.TypeSurface, Key: "srf_" + oblID}]
		if !strings.Contains(string(sc.Content), "Chosen: Coffee") || strings.Contains(string(sc.Content), "option_id") {
			t.Errorf("answered surface: %s", sc.Content)
		}
	})
}

func TestChoiceRejectsAnUnknownOptionAndAnApprovalAnswer(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startChoice(t, c, sub, conv, "Tea,Coffee")

		target, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: oblID, ExpectedVersion: 1})
		for name, a := range map[string]protocol.Answer{
			"unknown option":      {Kind: protocol.AnswerSelect, OptionID: "juice"},
			"approve a choice":    {Kind: protocol.AnswerApprove},
			"select without name": {Kind: protocol.AnswerSelect},
		} {
			body, _ := json.Marshal(protocol.AnswerObligationContent{Answer: a})
			r, err := c.Command(ctx(t), protocol.Command{CommandID: protocol.NewID("cmd"), Type: protocol.CmdAnswerObligation, ConversationID: conv, Target: target, Content: body})
			if err != nil || r.Disposition != protocol.Rejected {
				t.Errorf("%s: %+v %v", name, r, err)
			}
		}
		if oc, _ := sub.View().Obligation(oblID); oc.Status != protocol.ObligationOpen || oc.Version != 1 {
			t.Fatalf("a rejected answer must not change the obligation: %+v", oc)
		}
	})
}

func TestChoiceCannotBeAnsweredByAnotherPerson(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startChoice(t, c, sub, conv, "Tea,Coffee")

		b := dial(t, bob)
		start(t, b)
		target, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: oblID, ExpectedVersion: 1})
		body, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerSelect, OptionID: "tea"}})
		r, err := b.Command(ctx(t), protocol.Command{CommandID: "x", Type: protocol.CmdAnswerObligation, ConversationID: conv, Target: target, Content: body})
		if err == nil && r.Disposition == protocol.Accepted {
			t.Fatalf("a stranger answered: %+v", r)
		}
		if oc, _ := sub.View().Obligation(oblID); oc.Status != protocol.ObligationOpen {
			t.Fatal("the obligation changed")
		}
	})
}

// A choice names the question message it belongs to, so a reader never has to guess it from the
// order of messages. The id is the one the journal shows for that message.
func TestChoiceObligationNamesTheQuestionMessage(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startChoice(t, c, sub, conv, "Tea,Coffee")
		oc, _ := sub.View().Obligation(oblID)

		var question protocol.Event
		for _, e := range sub.View().Timeline {
			if isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "Which one") {
				question = e
			}
		}
		if question.EventID == "" {
			t.Fatal("the question is not in the timeline")
		}
		if oc.QuestionEventID != question.EventID {
			t.Errorf("question_event_id = %q, the journal shows the question as %q", oc.QuestionEventID, question.EventID)
		}
		if pv := client.Project(conv, alice.ID, sub.View()); len(pv.Obligations) != 1 || pv.Obligations[0].QuestionEventID != question.EventID {
			t.Errorf("projection: %+v", pv.Obligations)
		}
	})
}

func TestApprovalObligationHasNoQuestionEventID(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startApproval(t, c, sub, conv, "ls -la")
		oc, _ := sub.View().Obligation(oblID)
		if oc.Kind == protocol.ObligationKindChoice || oc.QuestionEventID != "" {
			t.Errorf("approval obligation %+v", oc)
		}
		ev := sub.View().State[protocol.StateKey{Type: protocol.TypeObligation, Key: oblID}]
		if strings.Contains(string(ev.Content), "question_event_id") {
			t.Errorf("approval content carries question_event_id: %s", ev.Content)
		}
	})
}
