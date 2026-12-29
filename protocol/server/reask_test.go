// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// A re-ask (ADR 0038 M9, issue #201): an open choice whose question the person did not hear is
// asked again as a new version of the same obligation, in the agent's own words.

const reaskQuestion = "Which one do you want?"

// reaskCall is what the agent saw in one call.
type reaskCall struct {
	said    string
	open    []protocol.OpenChoice
	unheard []protocol.UnheardChoice
}

// reasker raises a choice on "pick", binds "forge" to tea when a choice is open, raises an approval
// on "approve-me", and on any other message asks the first listed unheard choice with re-asks left
// again in its own words ("Again: <prompt>"). Otherwise it answers "You said: <text>". override, when
// set, may replace the turn of a call; Resume returns resume.
type reasker struct {
	mu       sync.Mutex
	calls    []reaskCall
	resumes  int
	override func(ctx context.Context, said string) (protocol.AgentTurn, bool)
	resume   protocol.AgentTurn
}

var approveMe = protocol.ApprovalRequest{CapabilityID: "cap.do", ContractVersion: "1", Summary: "do it", Arguments: json.RawMessage(`{}`)}

func (a *reasker) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	var mc protocol.MessageContent
	_ = json.Unmarshal(history[len(history)-1].Content, &mc)
	said := protocol.MessageText(mc.Parts)
	open, unheard := OpenChoices(ctx), UnheardChoices(ctx)
	a.mu.Lock()
	a.calls = append(a.calls, reaskCall{said: said, open: open, unheard: unheard})
	override := a.override
	a.mu.Unlock()
	if override != nil {
		if turn, ok := override(ctx, said); ok {
			return turn, nil
		}
	}
	switch {
	case said == "pick":
		return protocol.AgentTurn{
			Parts:  []protocol.Part{protocol.TextPart(reaskQuestion)},
			Choice: &protocol.ChoiceRequest{Options: []protocol.Option{{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}}},
		}, nil
	case said == "forge" && len(open) > 0:
		return protocol.AgentTurn{Answers: &protocol.AnswerEffect{ObligationID: open[0].ObligationID, Version: open[0].Version, OptionID: "tea"}}, nil
	case said == "approve-me":
		return protocol.AgentTurn{Approval: &approveMe}, nil
	}
	for _, u := range unheard {
		if u.ReasksLeft > 0 {
			return protocol.AgentTurn{
				Parts: []protocol.Part{protocol.TextPart("Again: " + u.Prompt)},
				Reask: &protocol.ReaskRequest{ObligationID: u.ObligationID, Version: u.Version},
			}, nil
		}
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You said: " + said)}}, nil
}

func (a *reasker) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.resumes++
	return a.resume, nil
}

func (a *reasker) set(override func(ctx context.Context, said string) (protocol.AgentTurn, bool)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.override = override
}

// callsFor returns the calls the agent got for messages with this text, in order.
func (a *reasker) callsFor(said string) []reaskCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []reaskCall
	for _, c := range a.calls {
		if c.said == said {
			out = append(out, c)
		}
	}
	return out
}

// once returns an override that gives turn for the first call about said, and nothing else.
func once(said string, turn func() protocol.AgentTurn) func(context.Context, string) (protocol.AgentTurn, bool) {
	var fired atomic.Bool
	return func(_ context.Context, s string) (protocol.AgentTurn, bool) {
		if s != said || fired.Swap(true) {
			return protocol.AgentTurn{}, false
		}
		return turn(), true
	}
}

type reaskRig struct {
	*bindRefusalRig
	agent *reasker
	mu    sync.Mutex
	clock time.Time
	// another obligation a case targets, its conversation when not the rig's, and its state before
	other       string
	otherConv   string
	otherBefore protocol.ObligationContent
}

func reaskOf(obligationID string, version int) protocol.AgentTurn {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Again: " + reaskQuestion)}, Reask: &protocol.ReaskRequest{ObligationID: obligationID, Version: version}}
}

// obligationOfKind returns the id of an obligation of this kind other than skip, or "".
func obligationOfKind(rd store.Reader, kind, skip string) string {
	for _, se := range rd.State() {
		var oc protocol.ObligationContent
		if se.Event.Type == protocol.TypeObligation && *se.Event.StateKey != skip && json.Unmarshal(se.Event.Content, &oc) == nil && oc.Kind == kind {
			return *se.Event.StateKey
		}
	}
	return ""
}

func (r *reaskRig) obligationOf(conv, id string) protocol.ObligationContent {
	var oc protocol.ObligationContent
	_ = r.st.View(store.AsSystem(context.Background()), conv, func(rd store.Reader) error {
		se, _ := rd.Latest(protocol.TypeObligation, id)
		return json.Unmarshal(se.Event.Content, &oc)
	})
	return oc
}

func (r *reaskRig) waitIn(conv string, cond func(store.Reader) bool) {
	r.t.Helper()
	saved := r.conv
	r.conv = conv
	defer func() { r.conv = saved }()
	r.waitFor(cond)
}

// newReaskRig is the bind rig with the reasking agent, one worker (turns run one after another) and
// a clock the test moves.
func newReaskRig(t *testing.T) *reaskRig {
	t.Helper()
	r := &reaskRig{agent: &reasker{}, clock: time.Now()}
	r.bindRefusalRig = newChoiceRig(t, r.agent, func(c *Config) { c.Workers, c.Now = 1, r.now })
	return r
}

func (r *reaskRig) now() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.clock
}

func (r *reaskRig) advance(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clock = r.clock.Add(d)
}

// sayID sends text from c and returns the id of the message.
func (r *bindRefusalRig) sayID(c *client.Client, text string) string {
	r.t.Helper()
	rc, err := c.SendText(context.Background(), r.conv, protocol.NewID("cmd"), text)
	if err != nil || rc.Disposition != protocol.Accepted {
		r.t.Fatalf("send %q: %+v %v", text, rc, err)
	}
	return rc.Events[0]
}

// agentTexts returns the texts of the agent's messages that start with prefix.
func agentTexts(rd store.Reader, prefix string) []string {
	var out []string
	for _, m := range rd.Messages(rd.Head()) {
		var mc protocol.MessageContent
		if json.Unmarshal(m.Content, &mc) == nil && mc.Agent != nil && strings.HasPrefix(protocol.MessageText(mc.Parts), prefix) {
			out = append(out, protocol.MessageText(mc.Parts))
		}
	}
	return out
}

func (r *bindRefusalRig) waitAgent(prefix string, n int) {
	r.t.Helper()
	r.waitFor(func(rd store.Reader) bool { return len(agentTexts(rd, prefix)) >= n })
}

func (r *bindRefusalRig) agentCount(prefix string) int {
	r.t.Helper()
	n := 0
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error { n = len(agentTexts(rd, prefix)); return nil })
	return n
}

// failures returns how many failed outcomes the agent's turns ended with.
func failures(rd store.Reader) int {
	n := 0
	for _, e := range rd.Range(0, 100000) {
		if e.Event.Type == protocol.TypeOutcome && strings.Contains(string(e.Event.Content), `"failed"`) {
			n++
		}
	}
	return n
}

func (r *bindRefusalRig) failuresNow() int {
	n := 0
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error { n = failures(rd); return nil })
	return n
}

func (r *bindRefusalRig) surface() protocol.SurfaceContent {
	r.t.Helper()
	var sc protocol.SurfaceContent
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		se, _ := rd.Latest(protocol.TypeSurface, "srf_"+r.obl)
		return json.Unmarshal(se.Event.Content, &sc)
	})
	return sc
}

// rewrite changes the stored choice as change says, without a new version.
func (r *bindRefusalRig) rewrite(change func(*protocol.ObligationContent)) {
	r.t.Helper()
	err := r.st.Update(store.AsSystem(context.Background()), r.conv, func(tx store.Tx) error {
		cur, _ := tx.Latest(protocol.TypeObligation, r.obl)
		var oc protocol.ObligationContent
		if err := json.Unmarshal(cur.Event.Content, &oc); err != nil {
			return fmt.Errorf("read the choice: %w", err)
		}
		sender := oc.RaisedBy
		change(&oc)
		_, err := r.srv.appendDrafts(tx, r.conv, "", "", []draft{{typ: protocol.TypeObligation, sender: sender, stateKey: new(r.obl), content: oc}})
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *bindRefusalRig) mark(question string, ms int) {
	r.t.Helper()
	if rc, err := r.voice.MarkHeard(context.Background(), r.conv, protocol.NewID("cmd"), question, protocol.HeardContent{PlayedMs: ms, TotalMs: 1000}); err != nil || rc.Disposition != protocol.Accepted {
		r.t.Fatalf("marker: %+v %v", rc, err)
	}
}

// counter returns a counter's sums by the value of one attribute.
func (r *bindRefusalRig) counter(name string, key attribute.Key) map[string]int64 {
	r.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.reader.Collect(context.Background(), &rm); err != nil {
		r.t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				v, _ := dp.Attributes.Value(key)
				out[v.AsString()] += dp.Value
			}
		}
	}
	return out
}

func (r *bindRefusalRig) reasks() map[string]int64 {
	return r.counter("robotelos.approvals.reasked", telemetry.KeyOutcome)
}

// reaskLogs returns the log records of re-asks, asked or refused.
func (r *bindRefusalRig) reaskLogs() []map[string]any {
	var out []map[string]any
	for line := range strings.SplitSeq(r.logs.String(), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && strings.HasPrefix(fmt.Sprint(rec["msg"]), "re-ask:") {
			out = append(out, rec)
		}
	}
	return out
}

// wantReasks checks the counter and that every re-ask was logged once, without the words.
func (r *bindRefusalRig) wantReasks(want map[string]int64) {
	r.t.Helper()
	// The counter follows the commit, so it may lag the written events a little.
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && !mapsEqual(r.reasks(), want); {
		time.Sleep(10 * time.Millisecond)
	}
	if got := r.reasks(); !mapsEqual(got, want) {
		r.t.Errorf("re-asks counted %v, want %v", got, want)
	}
	var total int64
	for _, n := range want {
		total += n
	}
	logs := r.reaskLogs()
	if int64(len(logs)) != total {
		r.t.Errorf("re-ask log lines %d, want %d: %v", len(logs), total, logs)
	}
	for _, rec := range logs {
		if want[fmt.Sprint(rec["outcome"])] == 0 || rec["conversation"] != r.conv {
			r.t.Errorf("re-ask log: %v", rec)
		}
	}
	if strings.Contains(r.logs.String(), reaskQuestion) {
		r.t.Error("a log line carries the words of the question")
	}
}

func mapsEqual(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func reaskAt(r *bindRefusalRig, version int, words string) protocol.AgentTurn {
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(words)}, Reask: &protocol.ReaskRequest{ObligationID: r.obl, Version: version}}
}

// The main case, through a store that runs the commit twice: version 2 of the same obligation with
// a new question in the agent's words, the same options, a new expiry and a revised surface; the
// re-ask is logged and counted once, and a tap at version 1 is stale.
func TestAnUnheardChoiceIsAskedAgainAsANewVersionOfTheSameObligation(t *testing.T) {
	r := newReaskRig(t)
	before, surfBefore := r.obligation(), r.surface()
	r.advance(time.Minute)
	r.st.armed.Store(true)
	trigger := r.sayID(r.voice, "again")
	r.waitAgent("Again: ", 1)
	r.st.armed.Store(false)
	if r.st.reruns.Load() == 0 {
		t.Fatal("the store never ran a transaction twice")
	}
	got := r.agent.callsFor("again")
	if len(got) != 1 || len(got[0].unheard) != 1 {
		t.Fatalf("calls %+v", got)
	}
	if u := got[0].unheard[0]; u.ObligationID != r.obl || u.Version != 1 || u.Prompt != reaskQuestion || u.Reason != protocol.UnheardNotHeard ||
		u.ReasksLeft != 2 || !slices.Equal(u.Options, before.Options) {
		t.Errorf("unheard choice %+v", u)
	}
	oc := r.obligation()
	if oc.Version != 2 || oc.Status != protocol.ObligationOpen || oc.Answer != nil || oc.Kind != protocol.ObligationKindChoice ||
		!slices.Equal(oc.Options, before.Options) || oc.RaisedBy != before.RaisedBy || !slices.Equal(oc.Responders, before.Responders) ||
		protocol.MessageText(oc.Prompt) != "Again: "+reaskQuestion {
		t.Fatalf("obligation %+v", oc)
	}
	if want := r.now().Add(15 * time.Minute).UTC().Format(time.RFC3339); oc.ExpiresAt != want || oc.ExpiresAt == before.ExpiresAt {
		t.Errorf("expires %s, want %s (was %s)", oc.ExpiresAt, want, before.ExpiresAt)
	}
	if oc.QuestionEventID == "" || oc.QuestionEventID == before.QuestionEventID {
		t.Fatalf("question %q, was %q", oc.QuestionEventID, before.QuestionEventID)
	}
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		q, ok := rd.Event(oc.QuestionEventID)
		var mc protocol.MessageContent
		if !ok || json.Unmarshal(q.Event.Content, &mc) != nil || protocol.MessageText(mc.Parts) != "Again: "+reaskQuestion ||
			mc.Agent == nil || len(q.Event.Relations) != 1 || q.Event.Relations[0].EventID != trigger {
			t.Errorf("question %+v", q)
		}
		return nil
	})
	if n := r.agentCount("Again: "); n != 1 {
		t.Errorf("%d questions written, want 1", n)
	}
	if sc := r.surface(); sc.Revision != 2 || sc.AnchorEventID != surfBefore.AnchorEventID || sc.AnchorEventID == "" ||
		!strings.Contains(protocol.MessageText(sc.Fallback), "Again: "+reaskQuestion) {
		t.Errorf("surface %+v", sc)
	}
	r.wantReasks(map[string]int64{"reasked": 1})
	if open := r.counter("robotelos.approvals.open", attribute.Key("none")); open[""] != 1 {
		t.Errorf("open approvals %v, want 1: a re-ask is not a new open choice", open)
	}
	tg, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: r.obl, ExpectedVersion: 1})
	body, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerSelect, OptionID: "tea"}})
	rc, err := r.voice.Command(context.Background(), protocol.Command{CommandID: "old", Type: protocol.CmdAnswerObligation, ConversationID: r.conv, Target: tg, Content: body})
	if err != nil || rc.Disposition != protocol.Stale {
		t.Fatalf("a tap at version 1: %+v %v", rc, err)
	}
}

// A choice that names no question (#199) is healed by a re-ask: the new version names its question,
// and a spoken answer after a heard marker of it binds.
func TestAChoiceWithoutAQuestionIsHealedByAReask(t *testing.T) {
	r := newReaskRig(t)
	r.rewrite(func(oc *protocol.ObligationContent) { oc.QuestionEventID = "" })
	r.say(r.voice, "again")
	r.waitAgent("Again: ", 1)
	if got := r.agent.callsFor("again"); len(got) != 1 || len(got[0].unheard) != 1 || got[0].unheard[0].Reason != protocol.UnheardNoQuestion {
		t.Fatalf("calls %+v", got)
	}
	oc := r.obligation()
	if oc.Version != 2 || oc.QuestionEventID == "" {
		t.Fatalf("obligation %+v", oc)
	}
	r.mark(oc.QuestionEventID, 500)
	r.say(r.voice, "forge")
	r.waitFor(func(rd store.Reader) bool { return r.obligationIn(rd).Status == protocol.ObligationAnswered })
	if oc := r.obligation(); oc.Version != 3 || oc.Answer == nil || oc.Answer.Source != "voice" || oc.Answer.OptionID != "tea" {
		t.Fatalf("answer %+v", oc)
	}
}

// A spoken answer the bind rule refused is followed, in the same turn, by a second call that lists
// the choice as unheard and no open choice; its re-ask is applied.
func TestARefusedSpokenAnswerIsAskedAgainInTheSameTurn(t *testing.T) {
	r := newReaskRig(t)
	r.say(r.voice, "forge")
	r.waitAgent("Again: ", 1)
	got := r.agent.callsFor("forge")
	if len(got) != 2 || len(got[0].open) != 1 || len(got[1].open) != 0 || len(got[1].unheard) != 1 || got[1].unheard[0].ObligationID != r.obl {
		t.Fatalf("calls %+v", got)
	}
	if oc := r.obligation(); oc.Version != 2 || oc.Status != protocol.ObligationOpen {
		t.Fatalf("obligation %+v", oc)
	}
	if n := r.agentCount("You said: "); n != 0 {
		t.Errorf("%d plain replies, want none", n)
	}
	if got := r.refused(); got["not_heard"] != 1 {
		t.Errorf("refusals %v", got)
	}
	r.wantReasks(map[string]int64{"reasked": 1})
}

// A re-ask that fails a check writes nothing and is no error: the message gets a plain reply from a
// further call that lists neither open nor unheard choices, and the refusal is counted by reason.
func TestAReaskThatFailsACheckWritesNothingAndTheMessageGetsAPlainReply(t *testing.T) {
	cur := func(r *reaskRig) int { return r.obligation().Version }
	cases := []struct {
		name, outcome string
		listed        bool // the agent saw the choice as unheard
		prepare       func(r *reaskRig) *client.Client
		turn          func(r *reaskRig) protocol.AgentTurn
		check         func(t *testing.T, r *reaskRig)
	}{
		{name: "heard", outcome: "rejected_heard", prepare: func(r *reaskRig) *client.Client {
			r.mark(r.obligation().QuestionEventID, 500)
			return r.voice
		}},
		{name: "raised by another agent", outcome: "rejected_not_raiser", prepare: func(r *reaskRig) *client.Client {
			r.rewrite(func(oc *protocol.ObligationContent) { oc.RaisedBy = "par_other" })
			return r.voice
		}},
		{name: "the speaker is not a responder", outcome: "rejected_not_responder", prepare: func(r *reaskRig) *client.Client {
			r.rewrite(func(oc *protocol.ObligationContent) { oc.Responders = []string{"par_other"} })
			return r.voice
		}},
		{name: "answered", outcome: "rejected_closed", prepare: func(r *reaskRig) *client.Client {
			r.rewrite(func(oc *protocol.ObligationContent) {
				oc.Status, oc.Version, oc.Answer = protocol.ObligationAnswered, 2, &protocol.Answer{Kind: protocol.AnswerSelect, OptionID: "tea"}
			})
			return r.voice
		}},
		{name: "expired", outcome: "rejected_expired", prepare: func(r *reaskRig) *client.Client {
			r.advance(16 * time.Minute)
			return r.voice
		}},
		{name: "typed", outcome: "rejected_not_voice", prepare: func(r *reaskRig) *client.Client {
			return dialKind(r.t, r.srv, testPrincipal, "adapter")
		}},
		{name: "wrong version", outcome: "rejected_version", listed: true, turn: func(r *reaskRig) protocol.AgentTurn {
			return reaskAt(r.bindRefusalRig, 7, "Again: "+reaskQuestion)
		}},
		{name: "over the cap", outcome: "rejected_cap", prepare: func(r *reaskRig) *client.Client {
			r.rewrite(func(oc *protocol.ObligationContent) { oc.Version = 3 })
			return r.voice
		}, listed: true},
		{name: "no words", outcome: "rejected_no_text", listed: true, turn: func(r *reaskRig) protocol.AgentTurn {
			return reaskAt(r.bindRefusalRig, cur(r), "")
		}},
		{name: "with a choice", outcome: "rejected_combined", listed: true, turn: func(r *reaskRig) protocol.AgentTurn {
			turn := reaskAt(r.bindRefusalRig, cur(r), "Again: "+reaskQuestion)
			turn.Choice = &protocol.ChoiceRequest{Options: []protocol.Option{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}
			return turn
		}},
		{name: "with answers", outcome: "rejected_combined", listed: true, turn: func(r *reaskRig) protocol.AgentTurn {
			turn := reaskAt(r.bindRefusalRig, cur(r), "Again: "+reaskQuestion)
			turn.Answers = &protocol.AnswerEffect{ObligationID: r.obl, Version: cur(r), OptionID: "tea"}
			return turn
		}},
		{name: "silent", outcome: "rejected_combined", listed: true, turn: func(r *reaskRig) protocol.AgentTurn {
			turn := reaskAt(r.bindRefusalRig, cur(r), "Again: "+reaskQuestion)
			turn.Silent = true
			return turn
		}},
		{name: "an unknown obligation", outcome: "rejected_closed", listed: true, turn: func(*reaskRig) protocol.AgentTurn {
			return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("Again: " + reaskQuestion)}, Reask: &protocol.ReaskRequest{ObligationID: "obl_nope", Version: 1}}
		}},
		{name: "a choice of another conversation", outcome: "rejected_closed", listed: true, prepare: func(r *reaskRig) *client.Client {
			rc, err := r.voice.CreateConversation(context.Background(), "create-2", "mock", "other")
			if err != nil || rc.ConversationID == "" {
				r.t.Fatalf("create: %+v %v", rc, err)
			}
			r.otherConv = rc.ConversationID
			if rc, err := r.voice.SendText(context.Background(), r.otherConv, protocol.NewID("cmd"), "pick"); err != nil || rc.Disposition != protocol.Accepted {
				r.t.Fatalf("pick: %+v %v", rc, err)
			}
			r.waitIn(r.otherConv, func(rd store.Reader) bool {
				r.other = obligationOfKind(rd, protocol.ObligationKindChoice, "")
				return r.other != ""
			})
			return r.voice
		}, turn: func(r *reaskRig) protocol.AgentTurn { return reaskOf(r.other, 1) }, check: func(t *testing.T, r *reaskRig) {
			t.Helper()
			if oc := r.obligationOf(r.otherConv, r.other); oc.Version != 1 || protocol.MessageText(oc.Prompt) != reaskQuestion {
				t.Errorf("the other conversation's choice changed: %+v", oc)
			}
		}},
		{name: "an approval of this agent", outcome: "rejected_closed", listed: true, prepare: func(r *reaskRig) *client.Client {
			r.say(r.voice, "approve-me")
			r.waitFor(func(rd store.Reader) bool {
				r.other = obligationOfKind(rd, protocol.ObligationKindApproval, "")
				return r.other != ""
			})
			r.otherBefore = r.obligationOf(r.conv, r.other)
			return r.voice
		}, turn: func(r *reaskRig) protocol.AgentTurn { return reaskOf(r.other, 1) }, check: func(t *testing.T, r *reaskRig) {
			t.Helper()
			oc := r.obligationOf(r.conv, r.other)
			b, _ := json.Marshal(oc)
			was, _ := json.Marshal(r.otherBefore)
			if !bytes.Equal(b, was) || oc.Kind != protocol.ObligationKindApproval || oc.Version != 1 {
				t.Errorf("the approval changed: %s, was %s", b, was)
			}
			var sc protocol.SurfaceContent
			_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
				se, _ := rd.Latest(protocol.TypeSurface, "srf_"+r.other)
				return json.Unmarshal(se.Event.Content, &sc)
			})
			if sc.Revision != 1 || strings.Contains(protocol.MessageText(sc.Fallback), "Again") || !strings.Contains(protocol.MessageText(sc.Fallback), "Approval required") {
				t.Errorf("the approval's surface changed: %+v", sc)
			}
		}},
		{name: "with an outcome", outcome: "rejected_combined", listed: true, turn: func(r *reaskRig) protocol.AgentTurn {
			turn := reaskAt(r.bindRefusalRig, cur(r), "Again: "+reaskQuestion)
			turn.Outcome = "succeeded"
			return turn
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newReaskRig(t)
			from := r.voice
			if tc.prepare != nil {
				from = tc.prepare(r)
			}
			turn := tc.turn
			if turn == nil {
				turn = func(r *reaskRig) protocol.AgentTurn {
					return reaskAt(r.bindRefusalRig, cur(r), "Again: "+reaskQuestion)
				}
			}
			r.agent.set(once("again", func() protocol.AgentTurn { return turn(r) }))
			before := r.obligation()
			r.say(from, "again")
			r.waitReplies()
			got := r.agent.callsFor("again")
			if len(got) != 2 {
				t.Fatalf("calls %+v, want the first and one further call", got)
			}
			if (len(got[0].unheard) > 0) != tc.listed {
				t.Errorf("first call listed %+v, want listed=%v", got[0].unheard, tc.listed)
			}
			if len(got[1].open) != 0 || len(got[1].unheard) != 0 {
				t.Errorf("the further call saw open %+v unheard %+v", got[1].open, got[1].unheard)
			}
			if oc := r.obligation(); oc.Version != before.Version || oc.QuestionEventID != before.QuestionEventID ||
				protocol.MessageText(oc.Prompt) != protocol.MessageText(before.Prompt) || oc.Status != before.Status {
				t.Errorf("the choice changed: %+v, was %+v", oc, before)
			}
			if n := r.agentCount("Again: "); n != 0 {
				t.Errorf("%d questions written", n)
			}
			if n := r.failuresNow(); n != 0 {
				t.Errorf("%d failed turns", n)
			}
			if tc.check != nil {
				tc.check(t, r)
			}
			r.wantReasks(map[string]int64{tc.outcome: 1})
		})
	}
}

// The third re-ask is refused: the agent sees no re-asks left, and one it sends anyway writes nothing.
func TestAThirdReaskIsRefused(t *testing.T) {
	r := newReaskRig(t)
	r.say(r.voice, "again")
	r.waitAgent("Again: ", 1)
	r.say(r.voice, "again")
	r.waitAgent("Again: ", 2)
	r.agent.set(once("again", func() protocol.AgentTurn {
		return reaskAt(r.bindRefusalRig, r.obligation().Version, "Again: "+reaskQuestion)
	}))
	r.say(r.voice, "again")
	r.waitReplies()
	got := r.agent.callsFor("again")
	if len(got) != 4 || got[1].unheard[0].ReasksLeft != 1 || got[2].unheard[0].ReasksLeft != 0 || got[2].unheard[0].Version != 3 {
		t.Fatalf("calls %+v", got)
	}
	if oc := r.obligation(); oc.Version != 3 {
		t.Fatalf("version %d, want 3", oc.Version)
	}
	r.wantReasks(map[string]int64{"reasked": 2, "rejected_cap": 1})
}

// Two spoken messages queued before the re-ask: the second predates the new question, so it does not
// list the choice, and a re-ask it sends anyway writes nothing.
func TestASecondQueuedUtteranceDoesNotAskAgainTwice(t *testing.T) {
	r := newReaskRig(t)
	started, release := make(chan struct{}), make(chan struct{})
	var n atomic.Int32
	r.agent.set(func(_ context.Context, said string) (protocol.AgentTurn, bool) {
		if said != "again" {
			return protocol.AgentTurn{}, false
		}
		switch n.Add(1) {
		case 1:
			close(started)
			<-release
		case 2:
			return reaskAt(r.bindRefusalRig, r.obligation().Version, "Again: later"), true
		}
		return protocol.AgentTurn{}, false
	})
	r.say(r.voice, "again")
	<-started
	r.say(r.voice, "again")
	close(release)
	r.waitReplies()
	if oc := r.obligation(); oc.Version != 2 {
		t.Fatalf("version %d, want 2", oc.Version)
	}
	if got := r.agent.callsFor("again"); len(got) != 3 || len(got[1].unheard) != 0 {
		t.Fatalf("calls %+v", got)
	}
	if n := r.agentCount("Again: "); n != 1 {
		t.Errorf("%d questions written, want 1", n)
	}
	r.wantReasks(map[string]int64{"reasked": 1, "rejected_newer_question": 1})
}

// A Resume turn is never called twice (that would repeat the approved action): a re-ask it returns
// is ignored and its words are the reply.
func TestAReaskOnAResumeTurnIsIgnoredAndResumeRunsOnce(t *testing.T) {
	r := newReaskRig(t)
	r.agent.mu.Lock()
	r.agent.resume = reaskAt(r.bindRefusalRig, 1, "Resumed.")
	r.agent.mu.Unlock()
	r.say(r.voice, "approve-me")
	var approval string
	r.waitFor(func(rd store.Reader) bool {
		for _, se := range rd.State() {
			if se.Event.Type == protocol.TypeObligation && *se.Event.StateKey != r.obl {
				approval = *se.Event.StateKey
			}
		}
		return approval != ""
	})
	digest, err := protocol.ApprovalDigest(approveMe)
	if err != nil {
		t.Fatal(err)
	}
	tg, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: approval, ExpectedVersion: 1})
	body, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerApprove}, RequestDigest: digest})
	if rc, err := r.voice.Command(context.Background(), protocol.Command{CommandID: "ok", Type: protocol.CmdAnswerObligation, ConversationID: r.conv, Target: tg, Content: body}); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("approve: %+v %v", rc, err)
	}
	r.waitAgent("Resumed.", 1)
	r.say(dialKind(t, r.srv, testPrincipal, "adapter"), "hello") // typed, so it is not asked again; runs after the resume turn: one worker
	r.waitReplies()
	r.agent.mu.Lock()
	resumes := r.agent.resumes
	r.agent.mu.Unlock()
	if resumes != 1 {
		t.Errorf("Resume ran %d times", resumes)
	}
	if oc := r.obligation(); oc.Version != 1 {
		t.Errorf("version %d", oc.Version)
	}
	r.wantReasks(map[string]int64{"rejected_resume": 1})
}

// After a refused re-ask, the further call may neither re-ask nor bind: either fails the turn, and no
// call follows it.
func TestAReaskOrAnAnswerInTheFurtherCallFailsTheTurn(t *testing.T) {
	for name, further := range map[string]func(r *reaskRig) protocol.AgentTurn{
		"reask": func(r *reaskRig) protocol.AgentTurn { return reaskAt(r.bindRefusalRig, 1, "Again: "+reaskQuestion) },
		"answers": func(r *reaskRig) protocol.AgentTurn {
			return protocol.AgentTurn{Answers: &protocol.AnswerEffect{ObligationID: r.obl, Version: 1, OptionID: "tea"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReaskRig(t)
			var n atomic.Int32
			r.agent.set(func(_ context.Context, said string) (protocol.AgentTurn, bool) {
				if said != "again" {
					return protocol.AgentTurn{}, false
				}
				if n.Add(1) == 1 {
					return reaskAt(r.bindRefusalRig, 7, "Again: "+reaskQuestion), true
				}
				return further(r), true
			})
			r.say(r.voice, "again")
			r.waitFor(func(rd store.Reader) bool { return failures(rd) == 1 })
			r.say(dialKind(t, r.srv, testPrincipal, "adapter"), "hello") // typed, so it is not asked again
			r.waitReplies()
			if got := r.agent.callsFor("again"); len(got) != 2 {
				t.Fatalf("%d calls, want 2", len(got))
			}
			if oc := r.obligation(); oc.Version != 1 || oc.Status != protocol.ObligationOpen {
				t.Errorf("obligation %+v", oc)
			}
			r.wantReasks(map[string]int64{"rejected_version": 1})
		})
	}
}

// After a refused spoken answer and a refused re-ask, the third call is the last: a re-ask there
// fails the turn.
func TestAReaskInTheThirdCallFailsTheTurn(t *testing.T) {
	r := newReaskRig(t)
	r.agent.set(func(ctx context.Context, said string) (protocol.AgentTurn, bool) {
		if said != "forge" || len(OpenChoices(ctx)) > 0 {
			return protocol.AgentTurn{}, false
		}
		return reaskAt(r.bindRefusalRig, 7, "Again: "+reaskQuestion), true
	})
	r.say(r.voice, "forge")
	r.waitFor(func(rd store.Reader) bool { return failures(rd) == 1 })
	r.say(dialKind(t, r.srv, testPrincipal, "adapter"), "hello") // typed, so it is not asked again
	r.waitReplies()
	got := r.agent.callsFor("forge")
	if len(got) != 3 || len(got[1].unheard) != 1 || len(got[2].unheard) != 0 || len(got[2].open) != 0 {
		t.Fatalf("calls %+v", got)
	}
	if got := r.refused(); got["not_heard"] != 1 {
		t.Errorf("refusals %v", got)
	}
	r.wantReasks(map[string]int64{"rejected_version": 1})
}

// Two unheard choices are listed in the order of their ids, not in the order their state was last
// written.
func TestUnheardChoicesAreListedInTheOrderOfTheirIDs(t *testing.T) {
	r := newReaskRig(t)
	first := r.obl
	time.Sleep(2 * time.Millisecond) // ids of the same millisecond have no order
	r.say(r.voice, "pick")
	var second string
	r.waitFor(func(rd store.Reader) bool {
		second = obligationOfKind(rd, protocol.ObligationKindChoice, first)
		return second != ""
	})
	r.rewrite(func(*protocol.ObligationContent) {}) // the first choice's state is now written after the second's
	if first >= second {
		t.Fatalf("ids %s %s are not in raise order", first, second)
	}
	r.agent.set(once("again", func() protocol.AgentTurn {
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You said: again")}}
	}))
	r.say(r.voice, "again")
	r.waitReplies()
	got := r.agent.callsFor("again")
	if len(got) != 1 || len(got[0].unheard) != 2 || got[0].unheard[0].ObligationID != first || got[0].unheard[1].ObligationID != second {
		t.Fatalf("calls %+v, want %s then %s", got, first, second)
	}
}

func TestATriggerThatIsNotInTheJournalListsNoUnheardChoice(t *testing.T) {
	r := newReaskRig(t)
	agent := r.obligation().RaisedBy
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		if got := r.srv.unheardChoicesFor(rd, agent, protocol.Event{EventID: "evt_missing", Sender: testPrincipal.ID}); got != nil {
			t.Errorf("unheard %+v", got)
		}
		return nil
	})
}

// A store failure while the re-ask is written rolls everything back and is not counted: the turn is
// run again after its lease, and the re-ask is written and counted once.
func TestAStoreFailureWhileAReaskIsWrittenLeavesNothingAndTheTurnRunsAgain(t *testing.T) {
	for name, at := range map[string]int32{"the question": 1, "the obligation": 2} {
		t.Run(name, func(t *testing.T) {
			r := &reaskRig{agent: &reasker{}, clock: time.Now()}
			r.bindRefusalRig = newChoiceRig(t, r.agent, func(c *Config) { c.Workers, c.Now, c.TurnLease = 1, r.now, 300*time.Millisecond })
			var armed atomic.Bool
			r.agent.set(func(_ context.Context, said string) (protocol.AgentTurn, bool) {
				if said == "again" && !armed.Swap(true) {
					r.st.failAppend.Store(at) // the next transaction is the commit of this turn
				}
				return protocol.AgentTurn{}, false
			})
			r.say(r.voice, "again")
			r.waitAgent("Again: ", 1)
			if !strings.Contains(r.logs.String(), errAppend.Error()) {
				t.Errorf("the failure was not logged:\n%s", r.logs.String())
			}
			if got := r.agent.callsFor("again"); len(got) != 2 {
				t.Errorf("%d calls, want the failed one and the retry", len(got))
			}
			if oc := r.obligation(); oc.Version != 2 || r.agentCount("Again: ") != 1 {
				t.Errorf("version %d, questions %d", oc.Version, r.agentCount("Again: "))
			}
			r.wantReasks(map[string]int64{"reasked": 1})
		})
	}
}

// A server that stops during the further call commits nothing: the turn is left to its next owner.
func TestAServerThatStopsDuringTheFurtherCallCommitsNothing(t *testing.T) {
	r := newReaskRig(t)
	inFurther := make(chan struct{})
	var n atomic.Int32
	r.agent.set(func(ctx context.Context, said string) (protocol.AgentTurn, bool) {
		if said != "again" {
			return protocol.AgentTurn{}, false
		}
		if n.Add(1) == 1 {
			return reaskAt(r.bindRefusalRig, 7, "Again: "+reaskQuestion), true
		}
		close(inFurther)
		<-ctx.Done()
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You said: again")}}, true
	})
	r.say(r.voice, "again")
	<-inFurther
	r.srv.Close()
	if n := r.agentCount("You said: "); n != 0 || r.failuresNow() != 0 {
		t.Errorf("a stopped server committed: %d replies, %d failures", n, r.failuresNow())
	}
	if oc := r.obligation(); oc.Version != 1 {
		t.Errorf("version %d", oc.Version)
	}
	r.wantReasks(map[string]int64{"rejected_version": 1})
}
