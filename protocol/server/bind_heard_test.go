// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// heardBinder raises a choice on "pick", binds "forge" to the first option of the first open
// choice, and answers every other message with "You said: <text>".
type heardBinder struct{}

func (heardBinder) Reply(ctx context.Context, history []protocol.Event) (protocol.AgentTurn, error) {
	var mc protocol.MessageContent
	_ = json.Unmarshal(history[len(history)-1].Content, &mc)
	said := protocol.MessageText(mc.Parts)
	switch cs := OpenChoices(ctx); {
	case said == "pick":
		return protocol.AgentTurn{
			Parts:  []protocol.Part{protocol.TextPart("Which one do you want?")},
			Choice: &protocol.ChoiceRequest{Options: []protocol.Option{{ID: "tea", Label: "Tea"}, {ID: "coffee", Label: "Coffee"}}},
		}, nil
	case said == "forge" && len(cs) > 0:
		return protocol.AgentTurn{Answers: &protocol.AnswerEffect{ObligationID: cs[0].ObligationID, Version: cs[0].Version, OptionID: "tea"}}, nil
	}
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("You said: " + said)}}, nil
}

func (heardBinder) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

var errRerun = errors.New("injected: run the transaction again")

// rerunStore runs every transaction function twice once armed: the first run is rolled back, as a
// store that retries a serialization failure would do. Work done after the commit must happen once.
type rerunStore struct {
	*memstore.Store
	armed  atomic.Bool
	reruns atomic.Int32
	// failAppend, when above 0, makes the failAppend-th Append from now fail once with errAppend.
	failAppend atomic.Int32
}

var errAppend = errors.New("injected: append failed")

// failingTx fails the Append its store was told to fail.
type failingTx struct {
	store.Tx
	st *rerunStore
}

func (f failingTx) Append(origin, commandID string, events []protocol.Event) ([]store.StoredEvent, error) {
	if n := f.st.failAppend.Load(); n > 0 {
		f.st.failAppend.Store(n - 1)
		if n == 1 {
			return nil, errAppend
		}
	}
	return f.Tx.Append(origin, commandID, events)
}

func (r *rerunStore) Update(ctx context.Context, id string, fn func(store.Tx) error) error {
	if r.failAppend.Load() > 0 {
		inner := fn
		fn = func(tx store.Tx) error { return inner(failingTx{Tx: tx, st: r}) }
	}
	if r.armed.Load() {
		err := r.Store.Update(ctx, id, func(tx store.Tx) error {
			if err := fn(tx); err != nil {
				return err
			}
			return errRerun
		})
		if errors.Is(err, errRerun) {
			r.reruns.Add(1)
		}
	}
	return r.Store.Update(ctx, id, fn)
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type bindRefusalRig struct {
	t      *testing.T
	st     *rerunStore
	srv    *Server
	reader *sdkmetric.ManualReader
	logs   *syncBuffer
	voice  *client.Client
	conv   string
	obl    string
}

func newBindRefusalRig(t *testing.T) *bindRefusalRig {
	t.Helper()
	return newChoiceRig(t, heardBinder{}, nil)
}

// newChoiceRig starts a server with the agent, opens a conversation from a voice connection and
// says "pick", so the agent raises a choice. tweak, when set, adjusts the configuration first.
func newChoiceRig(t *testing.T, agent Agent, tweak func(*Config)) *bindRefusalRig {
	t.Helper()
	r := &bindRefusalRig{t: t, st: &rerunStore{Store: memstore.New()}, reader: sdkmetric.NewManualReader(), logs: &syncBuffer{}}
	cfg := Config{
		Store: r.st, CommandRate: -1, TurnPoll: 10 * time.Millisecond,
		MeterProvider: sdkmetric.NewMeterProvider(sdkmetric.WithReader(r.reader)),
		Logger:        slog.New(slog.NewJSONHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Agents:        []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: agent}},
	}
	if tweak != nil {
		tweak(&cfg)
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	r.srv = srv
	r.voice = dialKind(t, srv, testPrincipal, protocol.ModalityVoice)
	rc, err := r.voice.CreateConversation(context.Background(), "create", "mock", "bind")
	if err != nil || rc.ConversationID == "" {
		t.Fatalf("create: %+v %v", rc, err)
	}
	r.conv = rc.ConversationID
	r.say(r.voice, "pick")
	r.waitFor(func(rd store.Reader) bool {
		r.obl = ""
		for _, se := range rd.State() {
			if se.Event.Type == protocol.TypeObligation {
				r.obl = *se.Event.StateKey
			}
		}
		return r.obl != ""
	})
	return r
}

func (r *bindRefusalRig) say(c *client.Client, text string) {
	r.t.Helper()
	if rc, err := c.SendText(context.Background(), r.conv, protocol.NewID("cmd"), text); err != nil || rc.Disposition != protocol.Accepted {
		r.t.Fatalf("send %q: %+v %v", text, rc, err)
	}
}

func (r *bindRefusalRig) waitFor(cond func(store.Reader) bool) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ok := false
		if err := r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error { ok = cond(rd); return nil }); err != nil {
			r.t.Fatal(err)
		}
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatal("timed out")
}

// waitReplies waits until the agent has written a message that start with "You said: ".
func (r *bindRefusalRig) waitReplies() {
	r.t.Helper()
	r.waitFor(func(rd store.Reader) bool {
		got := 0
		for _, m := range rd.Messages(rd.Head()) {
			var mc protocol.MessageContent
			if json.Unmarshal(m.Content, &mc) == nil && mc.Agent != nil && strings.HasPrefix(protocol.MessageText(mc.Parts), "You said: ") {
				got++
			}
		}
		return got >= 1
	})
}

func (r *bindRefusalRig) obligation() protocol.ObligationContent {
	r.t.Helper()
	var oc protocol.ObligationContent
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		se, _ := rd.Latest(protocol.TypeObligation, r.obl)
		return json.Unmarshal(se.Event.Content, &oc)
	})
	return oc
}

// refused returns the refusal counter by reason.
func (r *bindRefusalRig) refused() map[string]int64 {
	r.t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.reader.Collect(context.Background(), &rm); err != nil {
		r.t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "robotelos.approvals.bind.refused" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				v, _ := dp.Attributes.Value(telemetry.KeyReason)
				out[v.AsString()] += dp.Value
			}
		}
	}
	return out
}

// refusalLogs returns the log records of refused spoken answers.
func (r *bindRefusalRig) refusalLogs() []map[string]any {
	var out []map[string]any
	for line := range strings.SplitSeq(r.logs.String(), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && rec["msg"] == "a spoken answer was not bound: no heard evidence" {
			out = append(out, rec)
		}
	}
	return out
}

func (r *bindRefusalRig) wantOneRefusal(reason string) {
	r.t.Helper()
	if got := r.refused(); len(got) != 1 || got[reason] != 1 {
		r.t.Errorf("refusals counted %v, want one %s", got, reason)
	}
	logs := r.refusalLogs()
	if len(logs) != 1 {
		r.t.Fatalf("refusal log lines: %v\n%s", logs, r.logs.String())
	}
	rec := logs[0]
	if rec["level"] != "WARN" || rec["reason"] != reason || rec["conversation"] != r.conv || rec["obligation"] != r.obl || rec["version"] != float64(1) {
		r.t.Errorf("refusal log: %v", rec)
	}
	if strings.Contains(r.logs.String(), "forge") {
		r.t.Error("a log line carries the text of the message")
	}
}

// A spoken answer without a heard marker is refused: nothing is written, the choice stays open at
// its version, the message gets its normal reply, and the refusal is logged and counted once,
// after the commit, even though the store ran the transaction twice.
func TestASpokenAnswerThatIsRefusedIsLoggedAndCountedOnceAfterTheCommit(t *testing.T) {
	r := newBindRefusalRig(t)
	r.st.armed.Store(true)
	r.say(r.voice, "forge")
	r.waitReplies()
	r.st.armed.Store(false)
	if r.st.reruns.Load() == 0 {
		t.Fatal("the store never ran a transaction twice")
	}
	if oc := r.obligation(); oc.Status != protocol.ObligationOpen || oc.Version != 1 || oc.Answer != nil {
		t.Fatalf("obligation %+v", oc)
	}
	r.wantOneRefusal("not_heard")
}

// A choice raised before question_event_id existed (#199) names no question, so no marker can show
// that it was heard: a spoken answer is refused with its own reason, and the same answer typed binds.
func TestAChoiceWithoutAQuestionRefusesASpokenAnswerAndTakesATypedOne(t *testing.T) {
	r := newBindRefusalRig(t)
	// Rewrite the choice as one raised before #199: the same version, no question_event_id.
	err := r.st.Update(store.AsSystem(context.Background()), r.conv, func(tx store.Tx) error {
		cur, _ := tx.Latest(protocol.TypeObligation, r.obl)
		var oc protocol.ObligationContent
		if err := json.Unmarshal(cur.Event.Content, &oc); err != nil {
			return fmt.Errorf("read the choice: %w", err)
		}
		if oc.QuestionEventID == "" {
			t.Fatal("the choice names no question to remove")
		}
		// A marker of the question with audio played: it must not count for a choice that does not name it.
		if _, err := r.srv.appendDrafts(tx, r.conv, "", "", []draft{{
			typ: protocol.TypeHeard, sender: testPrincipal.ID, content: protocol.HeardContent{PlayedMs: 500, TotalMs: 1000, Method: protocol.HeardMethodEstimate},
			relations: []protocol.Relation{{EventID: oc.QuestionEventID, RelType: protocol.RelAnnotation}},
		}}); err != nil {
			return err
		}
		oc.QuestionEventID = ""
		_, err := r.srv.appendDrafts(tx, r.conv, "", "", []draft{{typ: protocol.TypeObligation, sender: oc.RaisedBy, stateKey: new(r.obl), content: oc}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r.say(r.voice, "forge")
	r.waitReplies()
	if oc := r.obligation(); oc.Status != protocol.ObligationOpen || oc.Version != 1 || oc.Answer != nil {
		t.Fatalf("a spoken answer bound a choice without a question: %+v", oc)
	}
	r.wantOneRefusal("no_question")

	typed := dialKind(t, r.srv, testPrincipal, "adapter")
	r.say(typed, "forge")
	r.waitFor(func(rd store.Reader) bool {
		se, _ := rd.Latest(protocol.TypeObligation, r.obl)
		return strings.Contains(string(se.Event.Content), `"answered"`)
	})
	if oc := r.obligation(); oc.Answer == nil || oc.Answer.Source != "text" || oc.Version != 2 {
		t.Fatalf("the typed answer: %+v", oc)
	}
	if got := r.refused(); len(got) != 1 || got["no_question"] != 1 {
		t.Errorf("a typed answer was counted as refused: %v", got)
	}
}

// A spoken answer the server binds is not counted as refused.
func TestABoundSpokenAnswerIsNotCountedAsRefused(t *testing.T) {
	r := newBindRefusalRig(t)
	var question string
	_ = r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		question = r.obligationIn(rd).QuestionEventID
		return nil
	})
	body, _ := json.Marshal(protocol.HeardContent{PlayedMs: 500, TotalMs: 1000, Method: protocol.HeardMethodEstimate})
	tg, _ := json.Marshal(protocol.MarkHeardTarget{EventID: question})
	if rc, err := r.voice.Command(context.Background(), protocol.Command{CommandID: "h", Type: protocol.CmdMarkHeard, ConversationID: r.conv, Target: tg, Content: body}); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("marker: %+v %v", rc, err)
	}
	r.say(r.voice, "forge")
	r.waitFor(func(rd store.Reader) bool { return r.obligationIn(rd).Status == protocol.ObligationAnswered })
	if oc := r.obligation(); oc.Answer == nil || oc.Answer.Source != "voice" {
		t.Fatalf("answer %+v", oc.Answer)
	}
	if got := r.refused(); len(got) != 0 || len(r.refusalLogs()) != 0 {
		t.Errorf("a bound answer was counted as refused: %v %v", got, r.refusalLogs())
	}
}

func (r *bindRefusalRig) obligationIn(rd store.Reader) protocol.ObligationContent {
	var oc protocol.ObligationContent
	se, _ := rd.Latest(protocol.TypeObligation, r.obl)
	_ = json.Unmarshal(se.Event.Content, &oc)
	return oc
}

// applyEarly runs applyAnswerEffect inside a transaction of the rig's conversation with a turn built
// by build from the conversation's messages, and returns what it reports and whether it wrote anything.
func (r *bindRefusalRig) applyEarly(build func(rd store.Reader, msgs []protocol.Event) store.Turn) (bool, *bindRefusal, uint64, uint64) {
	r.t.Helper()
	var applied bool
	var refusal *bindRefusal
	var before, after uint64
	err := r.st.Update(store.AsSystem(context.Background()), r.conv, func(tx store.Tx) error {
		msgs := tx.Messages(^uint64(0))
		before = uint64(len(tx.Messages(^uint64(0)))) + uint64(len(tx.HeardMarkersOf(msgs[0].EventID)))
		turn := build(tx, msgs)
		var err error
		applied, refusal, err = r.srv.applyAnswerEffect(tx, &turn, protocol.AnswerEffect{ObligationID: r.obl, Version: 1, OptionID: "tea"})
		after = uint64(len(tx.Messages(^uint64(0)))) + uint64(len(tx.HeardMarkersOf(msgs[0].EventID)))
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return applied, refusal, before, after
}

func TestAnAnswerEffectThatIsNotAboutTheTriggeringMessageAppliesNothing(t *testing.T) {
	r := newBindRefusalRig(t)
	agent := r.obligation().RaisedBy
	for name, build := range map[string]func(store.Reader, []protocol.Event) store.Turn{
		"no history yet": func(store.Reader, []protocol.Event) store.Turn {
			return store.Turn{ConversationID: r.conv, ParticipantID: agent, HistoryUpTo: 0}
		},
		"the history ends at the person's message but the turn names another": func(rd store.Reader, msgs []protocol.Event) store.Turn {
			first, _ := rd.Event(msgs[0].EventID)
			return store.Turn{ConversationID: r.conv, ParticipantID: agent, HistoryUpTo: first.Seq, TriggerEventID: "evt_not_the_last"}
		},
	} {
		applied, refusal, before, after := r.applyEarly(build)
		if applied || refusal != nil || before != after {
			t.Errorf("%s: applied=%v refusal=%+v written=%v, want nothing", name, applied, refusal, after-before)
		}
	}
	if got := r.obligation(); got.Status != protocol.ObligationOpen {
		t.Errorf("the choice must stay open, got %q", got.Status)
	}
}

func TestAMessageThatIsNotInTheJournalWasNotHeardBefore(t *testing.T) {
	r := newBindRefusalRig(t)
	err := r.st.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		if heardBefore(rd, "evt_question", protocol.Event{EventID: "evt_missing", Sender: testPrincipal.ID}) {
			t.Error("a trigger message that is not in the journal cannot have a marker before it")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
