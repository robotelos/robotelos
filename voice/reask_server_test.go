// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voice

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// A re-asked question through the gateway against the real in-process server (ADR 0038 M8, M9, M12; issue #432, A7b).

// reaskingAgent is a test agent, not a shipped one: it raises choices like the mock agent, binds a spoken option of the first open
// choice, and otherwise asks the first unheard choice with re-asks left again in its own words, as ADR 0038 M9 lets an agent do.
type reaskingAgent struct{ mockagent.Agent }

func (a reaskingAgent) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	said := strings.ToLower(strings.TrimRight(messageText(history[len(history)-1]), ".!? "))
	for _, c := range server.OpenChoices(ctx) {
		for _, o := range c.Options {
			if o.ID == said {
				return protocol.AgentTurn{Answers: &protocol.AnswerEffect{ObligationID: c.ObligationID, Version: c.Version, OptionID: o.ID}}, nil
			}
		}
	}
	for _, u := range server.UnheardChoices(ctx) {
		if u.ReasksLeft > 0 {
			return protocol.AgentTurn{
				Parts: []protocol.Part{protocol.TextPart("Again: " + u.Prompt)},
				Reask: &protocol.ReaskRequest{ObligationID: u.ObligationID, Version: u.Version},
			}, nil
		}
	}
	return a.Agent.Reply(ctx, history)
}

// heldMarks keeps the first hold mark_heard frames from the server until the test releases them: the gateway's marker then waits for
// its receipt until its limit, and the server commits the marker only when the test says, after the answer.
type heldMarks struct {
	transport.Conn

	mu   sync.Mutex
	hold int
	held [][]byte
}

func (c *heldMarks) Send(ctx context.Context, msg []byte) error {
	if bytes.Contains(msg, []byte(protocol.CmdMarkHeard)) {
		c.mu.Lock()
		if c.hold > 0 {
			c.hold--
			c.held = append(c.held, msg)
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
	}
	return c.Conn.Send(ctx, msg)
}

func (c *heldMarks) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.held)
}

// release hands the i-th held frame to the server.
func (c *heldMarks) release(ctx context.Context, i int) error {
	c.mu.Lock()
	msg := c.held[i]
	c.mu.Unlock()
	return c.Conn.Send(ctx, msg)
}

// reaskCall is a call with the re-asking agent; the person's choice question is asked and spoken.
type reaskCall struct {
	*served
	stt        *scriptSTT
	marks      *heldMarks
	obligation string
}

func startReaskCall(t *testing.T, hold int) *reaskCall {
	t.Helper()
	env := protocoltest.Start(t, protocoltest.WithAgent("reasker", reaskingAgent{}))
	marks := &heldMarks{hold: hold}
	conv, err := dialAs(t, env, aliceCall, func(c transport.Conn) transport.Conn {
		marks.Conn = c
		return marks
	}).Start(env.Context(), "reasker", "Call")
	if err != nil {
		t.Fatal(err)
	}
	text, err := env.Connect(aliceCall).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	stt := &scriptSTT{ch: make(chan Transcript)}
	call := &serverCall{done: make(chan struct{})}
	s := &Session{
		Conversation: conv, STT: stt, TTS: shortSpeech{call}, Transport: call, BargeIn: true, Quiet: 50 * time.Millisecond,
		Log: slog.New(slog.DiscardHandler),
	}
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the session ended with %v", err)
		}
	})
	r := &reaskCall{served: &served{t: t, env: env, s: s, call: call, voice: conv, text: text}, stt: stt, marks: marks}
	r.typed("pick tea,coffee")
	r.spoke(question)
	await(t, "the choice in the text client", func() bool {
		for k := range r.view().State {
			if k.Type == protocol.TypeObligation {
				r.obligation = k.Key
				return true
			}
		}
		return false
	})
	return r
}

// view is the text client's view after taking what the server pushed.
func (r *reaskCall) view() protocol.View {
	nctx, ncancel := context.WithTimeout(r.env.Context(), 50*time.Millisecond)
	defer ncancel()
	_, _ = r.text.Subscription().Next(nctx)
	return r.text.Subscription().View()
}

func (r *reaskCall) choice() protocol.ObligationContent {
	oc, _ := r.view().Obligation(r.obligation)
	return oc
}

func (r *reaskCall) say(words string) {
	r.stt.ch <- Transcript{Text: words, Final: true}
}

// awaitHeld waits until n markers are held back.
func (r *reaskCall) awaitHeld(n int) {
	r.t.Helper()
	await(r.t, "the question's marker on its way", func() bool { return r.marks.count() == n })
}

// awaitReasked waits for the choice at version and checks that it is the same choice with a new question, still open.
func (r *reaskCall) awaitReasked(version int, prev protocol.ObligationContent) protocol.ObligationContent {
	r.t.Helper()
	var oc protocol.ObligationContent
	await(r.t, "the choice asked again", func() bool {
		oc = r.choice()
		return oc.Version == version
	})
	if oc.Status != protocol.ObligationOpen || oc.Answer != nil || oc.QuestionEventID == "" || oc.QuestionEventID == prev.QuestionEventID ||
		protocol.MessageText(oc.Prompt) != "Again: "+protocol.MessageText(prev.Prompt) || len(oc.Options) != len(prev.Options) {
		r.t.Fatalf("re-asked choice %+v, was %+v", oc, prev)
	}
	return oc
}

// awaitMarker waits for a heard marker of the question in the journal.
func (r *reaskCall) awaitMarker(questionEventID string) {
	r.t.Helper()
	await(r.t, "the marker of "+questionEventID, func() bool {
		for _, e := range r.view().Timeline {
			if e.Type == protocol.TypeHeard && len(e.Relations) == 1 && e.Relations[0].EventID == questionEventID {
				return true
			}
		}
		return false
	})
}

// spokenAnswers are the event IDs of the person's spoken messages with the words, in the journal.
func (r *reaskCall) spokenAnswers(words string) []string {
	var ids []string
	for _, e := range r.view().Timeline {
		if e.Type == protocol.TypeMessage && e.Sender == aliceCall.ID && messageText(e) == words {
			ids = append(ids, e.EventID)
		}
	}
	return ids
}

// Issue #432, acceptance 1, 3 and 6: the question's marker does not reach the server within the wait; the early answer is forwarded
// all the same and refused, the agent asks again, the gateway speaks the new question and sends its marker, and the next answer binds.
func TestThroughTheGatewayAnUnheardQuestionIsAskedAgainAndTheNextAnswerBinds(t *testing.T) {
	r := startReaskCall(t, 1)
	r.awaitHeld(1) // the question was played; its marker does not reach the server
	v1 := r.choice()
	r.say("tea")
	v2 := r.awaitReasked(2, v1)
	if ids := r.spokenAnswers("tea"); len(ids) != 1 {
		t.Fatalf("spoken answers %q, want the early answer forwarded once", ids)
	}
	r.spoke("Again: " + question)
	r.awaitMarker(v2.QuestionEventID)
	r.say("coffee")
	var oc protocol.ObligationContent
	await(t, "the answer bound", func() bool {
		oc = r.choice()
		return oc.Status == protocol.ObligationAnswered
	})
	via := r.spokenAnswers("coffee")
	if oc.Answer == nil || oc.Answer.OptionID != "coffee" || oc.Answer.Source != "voice" || len(via) != 1 || oc.Answer.ViaEvent != via[0] ||
		oc.QuestionEventID != v2.QuestionEventID {
		t.Fatalf("choice %+v, want coffee bound by the spoken answer %q to the re-asked question", oc, via)
	}
}

// Issue #432, acceptance 4: the marker of the older question, committed before the next answer, neither holds nor satisfies it; a
// re-asked question that is again not heard is asked again up to the cap of 2, and then the answer gets a plain reply.
func TestThroughTheGatewayAnOldMarkerDoesNotCountAndReasksStopAtTheCap(t *testing.T) {
	r := startReaskCall(t, 3)
	r.awaitHeld(1)
	v1 := r.choice()
	r.say("tea")
	v2 := r.awaitReasked(2, v1)
	if err := r.marks.release(r.env.Context(), 0); err != nil {
		t.Fatal(err)
	}
	r.awaitMarker(v1.QuestionEventID) // the old question's marker is in the journal before the next answer
	r.spoke("Again: " + question)
	r.awaitHeld(2)
	r.say("tea")
	v3 := r.awaitReasked(3, v2)
	r.spoke("Again: Again: " + question)
	r.awaitHeld(3)
	r.say("tea")
	r.spoke("You said: tea")
	await(t, "all three spoken answers in the journal", func() bool { return len(r.spokenAnswers("tea")) == 3 })
	if oc := r.choice(); oc.Version != 3 || oc.Status != protocol.ObligationOpen || oc.Answer != nil || oc.QuestionEventID != v3.QuestionEventID {
		t.Fatalf("choice %+v, want it open at version 3", oc)
	}
}
