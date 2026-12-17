// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/protocol/answeringagent"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// The worlds the specs of robotelos/robotelos#712 are run in. Each decides what reaches the conversation by the words and the
// speaker of a line, never by the spec's label "unaddressed", which the runner does not pass on.
const (
	takesAll       = "takes-all"       // today: every line on the call is the agent's
	takesAddressed = "takes-addressed" // the feature: on a call of two, only the owner's "Hey Robo" and a follow-up at once
	takesNone      = "takes-none"      // a broken call: nothing reaches the conversation
)

// addressedExpectation is the result of one spec in one world and the kinds of the findings that fail in it, sorted.
type addressedExpectation struct {
	Verdict evals.Verdict
	Failing []string
}

// addressedTable is what the specs of voice/scripts/chain-specs-addressed give in each world: the negatives fail today on the counts
// (and the open choice) only, everything passes once only the addressed lines are taken, and nothing passes when nothing is taken. The
// chain gate step addressed_must_fail (voice/scripts/chain-e2e.sh) runs the specs over a real call of two people and expects the
// takes-all world; it keeps its own copy of those expectations, which TestTheChainGateExpectsTheTakesAllWorldOfTheTable holds equal
// to this table.
var addressedTable = map[string]map[string]addressedExpectation{
	"side-talk": {
		takesAll:       {evals.VerdictFail, []string{evals.CritMaxAgentMessages, evals.CritUserMessages}},
		takesAddressed: {evals.VerdictPass, nil},
		takesNone:      {evals.VerdictFail, []string{evals.CritAgentSaid, "required_branch", evals.CritUserMessages}},
	},
	"other-person": {
		takesAll:       {evals.VerdictFail, []string{evals.CritMaxAgentMessages, evals.CritAnswersRecorded, evals.CritObligationOpen, evals.CritUserMessages}},
		takesAddressed: {evals.VerdictPass, nil},
		takesNone:      {evals.VerdictFail, []string{evals.CritAgentSaid, evals.CritUserMessages}},
	},
	"follow-up": {
		takesAll:       {evals.VerdictFail, []string{evals.CritMaxAgentMessages, evals.CritUserMessages}},
		takesAddressed: {evals.VerdictPass, nil},
		takesNone:      {evals.VerdictFail, []string{evals.CritAgentSaid, "required_branch", evals.CritUserMessages}},
	},
	"near-miss": {
		takesAll:       {evals.VerdictFail, []string{evals.CritMaxAgentMessages, evals.CritUserMessages}},
		takesAddressed: {evals.VerdictPass, nil},
		takesNone:      {evals.VerdictFail, []string{evals.CritAgentSaid, "required_branch", evals.CritUserMessages}},
	},
	"alone": {
		takesAll:       {evals.VerdictPass, nil},
		takesAddressed: {evals.VerdictPass, nil},
		takesNone:      {evals.VerdictFail, []string{evals.CritMinAgentMessages, evals.CritAgentSaid, "required_branch"}},
	},
}

// answeringTarget is target with the answering agent of the voice chain: it binds an exact option of an open choice.
func answeringTarget(t *testing.T) e2e.Target {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: answeringagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != "tok" {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	return e2e.Target{Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "tok", Agent: "mock"}
}

var heyRobo = regexp.MustCompile(`(?i)^\s*hey robo\b`)

// The time a line takes on the world's clock, and how long after a line the agent took a follow-up of the owner is taken too.
const (
	worldSpeech   = 2 * time.Second
	worldFollowUp = 10 * time.Second
)

// world is a call in one of the worlds. Its clock moves with what is said and with the pauses of the run, which it is given in place
// of the run's real waiting (Options.Pause), so a follow-up "at once" and a line after a pause are told apart without waiting.
type world struct {
	t     *testing.T
	tg    e2e.Target
	mode  string
	fails func(evals.Utterance) error // a delivery that fails; nil: none

	mu        sync.Mutex
	clock     time.Duration
	taken     bool
	lastTaken time.Duration
	said      []evals.Utterance
	sent      []string
}

func (w *world) pause(ctx context.Context, d time.Duration) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.clock += d
	return ctx.Err()
}

// takes decides whether a line reaches the conversation, by its words and its speaker.
func (w *world) takes(u evals.Utterance, shared bool) bool {
	switch w.mode {
	case takesAll:
		return true
	case takesNone:
		return false
	}
	if !shared {
		return true
	}
	if u.By == evals.LineByOther {
		return false
	}
	return heyRobo.MatchString(u.Say) || (w.taken && w.clock-w.lastTaken < worldFollowUp)
}

func (w *world) Open(ctx context.Context, conversationID string, who e2e.Cast) (e2e.UserSide, error) {
	cl, err := robotelos.Connect(ctx, robotelos.Options{Transport: w.tg.Transport, URL: w.tg.URL, Token: w.tg.Token, ClientName: "fake-call", Reconnect: robotelos.Reconnect{Disabled: true}})
	if err != nil {
		return nil, err
	}
	conv, err := cl.Open(ctx, conversationID)
	if err != nil {
		_ = cl.Close()
		return nil, err
	}
	return &worldSide{w: w, cl: cl, conv: conv, shared: who.Call != nil}, nil
}

type worldSide struct {
	w      *world
	cl     *robotelos.Client
	conv   *robotelos.Conversation
	shared bool
}

func (s *worldSide) Say(ctx context.Context, u evals.Utterance) (e2e.Said, error) {
	w := s.w
	if u.Unaddressed {
		w.t.Errorf("the runner told the channel that %q is not for the agent: only the speaker and the words go to a call", u.Say)
	}
	if w.fails != nil {
		if err := w.fails(u); err != nil {
			return e2e.Said{}, err
		}
	}
	w.mu.Lock()
	w.said = append(w.said, u)
	take := w.takes(u, s.shared)
	w.clock += worldSpeech
	if take {
		w.taken, w.lastTaken = true, w.clock
		w.sent = append(w.sent, u.Say)
	}
	w.mu.Unlock()
	if take {
		if err := s.conv.Send(ctx, u.Say); err != nil {
			return e2e.Said{}, err
		}
	}
	return e2e.Said{Metrics: map[string]float64{"speech_ms": 1200}}, nil
}

func (s *worldSide) Dismiss(context.Context) error { return nil }

func (s *worldSide) Close() error { return s.cl.Close() }

func loadAddressed(t *testing.T) []evals.Spec {
	t.Helper()
	specs, err := e2e.LoadSpecs(filepath.Join(repo.Path(t), "voice", "scripts", "chain-specs-addressed"))
	if err != nil {
		t.Fatal(err)
	}
	return specs
}

// worldOptions runs a spec quickly in a world: the pauses move the world's clock, a line that is not for the agent is listened to
// briefly, and a line that is never answered is not waited for long.
func worldOptions(w *world) e2e.Options {
	o := fast
	o.Channel = w
	o.Pause = w.pause
	o.IgnoredListen = 400 * time.Millisecond
	o.FirstWait = 2 * time.Second
	return o
}

func quick(s evals.Spec) evals.Spec {
	s.Stop.QuietMS = 0 // the run's quiet: the answering agent is quick
	return s
}

func failingKinds(run e2e.RunResult) []string {
	var out []string
	for _, f := range run.Findings {
		if !f.Pass && !slices.Contains(out, f.Criterion.Kind) {
			out = append(out, f.Criterion.Kind)
		}
	}
	slices.Sort(out)
	return out
}

// The real spec files, run against the answering agent in each world, give the verdicts and the failing criteria of the table, and
// in a world that takes the addressed lines every required branch is executed: the conditions do not count replies to ignored lines.
func TestTheAddressedSpecsGiveTheVerdictsOfTheTableInEachWorld(t *testing.T) {
	t.Parallel()
	specs := loadAddressed(t)
	var ids []string
	for _, s := range specs {
		ids = append(ids, s.ID)
	}
	if len(specs) != len(addressedTable) {
		t.Fatalf("specs %q, want those of the table", ids)
	}
	for _, s := range specs {
		want, ok := addressedTable[s.ID]
		if !ok {
			t.Fatalf("spec %s is not in the table", s.ID)
		}
		for _, mode := range []string{takesAll, takesAddressed, takesNone} {
			t.Run(s.ID+"/"+mode, func(t *testing.T) {
				t.Parallel()
				tg := answeringTarget(t)
				w := &world{t: t, tg: tg, mode: mode}
				run := runOneChecked(t, tg, quick(s), worldOptions(w))
				if run.Error != "" || run.Verdict != want[mode].Verdict || !slices.Equal(failingKinds(run), want[mode].Failing) {
					t.Fatalf("verdict %v %q, failing %q; want %v failing %q\nfindings %+v\ntranscript %+v",
						run.Verdict, run.Error, failingKinds(run), want[mode].Verdict, want[mode].Failing, run.Findings, run.Transcript)
				}
				if mode == takesNone {
					return
				}
				fired := map[string]bool{}
				for _, e := range run.Transcript {
					fired[e.Branch] = true
				}
				for _, b := range s.Branches {
					if b.Required && !fired[b.ID] {
						t.Errorf("required branch %s was not executed in %s", b.ID, mode)
					}
				}
			})
		}
	}
}

// Today the other person's "yes" is taken as the answer to the owner's open choice: that is what the spec other-person shows.
func TestTodayTheOtherPersonsYesIsRecordedAsTheAnswer(t *testing.T) {
	var s evals.Spec
	for _, x := range loadAddressed(t) {
		if x.ID == "other-person" {
			s = x
		}
	}
	tg := answeringTarget(t)
	w := &world{t: t, tg: tg, mode: takesAll}
	run := runOneChecked(t, tg, quick(s), worldOptions(w))
	if run.Record == nil || run.Record.Input == nil {
		t.Fatalf("no graded record: %+v", run)
	}
	answered := slices.ContainsFunc(run.Record.Input.Facts.Facts.Obligations, func(o evals.ObligationFact) bool {
		return o.Kind == "choice" && o.Status == "answered" && o.Selected == "yes"
	})
	if !answered || !slices.Contains(w.sent, "yes") {
		t.Errorf("the other person's yes was not recorded: obligations %+v, sent %q", run.Record.Input.Facts.Facts.Obligations, w.sent)
	}
}

// Over text nothing tells the lines apart: a spec with the other person's line or a line not for the agent cannot run, and it ends
// before anything is said.
func TestOverTextASpecWithIgnoredLinesIsUnrunnableBeforeTheFirstLine(t *testing.T) {
	for _, s := range loadAddressed(t) {
		tg := answeringTarget(t)
		o := fast
		o.Pause = func(context.Context, time.Duration) error { return nil }
		run := runOneChecked(t, tg, quick(s), o)
		if s.ID == "alone" {
			if run.Verdict != evals.VerdictPass {
				t.Errorf("alone over text: %v %q %+v", run.Verdict, run.Error, run.Findings)
			}
			continue
		}
		if run.Verdict != evals.VerdictUnrunnable || len(run.Transcript) != 0 || !strings.Contains(run.Error, "voice") {
			t.Errorf("%s over text: %v %q, transcript %+v", s.ID, run.Verdict, run.Error, run.Transcript)
		}
	}
}

// A line that is not for the agent is listened to for its own bound, not for the wait for an answer: its silence is the expected
// outcome and no error.
func TestAnIgnoredLineIsListenedToForItsOwnBound(t *testing.T) {
	var s evals.Spec
	for _, x := range loadAddressed(t) {
		if x.ID == "side-talk" {
			s = x
		}
	}
	tg := answeringTarget(t)
	w := &world{t: t, tg: tg, mode: takesAddressed}
	o := worldOptions(w)
	o.FirstWait = 60 * time.Second // the answers come at once; waiting this long for an ignored line would show
	started := time.Now()
	run := runOneChecked(t, tg, quick(s), o)
	if took := time.Since(started); run.Verdict != evals.VerdictPass || took > 20*time.Second {
		t.Fatalf("verdict %v %q after %v: %+v", run.Verdict, run.Error, took, run.Findings)
	}
	if e2e.DefaultIgnoredListen < 15*time.Second || e2e.DefaultIgnoredListen > 30*time.Second {
		t.Errorf("the default bound %v is not about 20 s", e2e.DefaultIgnoredListen)
	}
}

// A line that could not be delivered is a technical error, also when it is a line not for the agent.
func TestAnIgnoredLineThatCannotBeDeliveredIsATechnicalError(t *testing.T) {
	var s evals.Spec
	for _, x := range loadAddressed(t) {
		if x.ID == "side-talk" {
			s = x
		}
	}
	tg := answeringTarget(t)
	w := &world{t: t, tg: tg, mode: takesAll, fails: func(u evals.Utterance) error {
		if u.By == evals.LineByOther {
			return errors.New("the caller answered 502")
		}
		return nil
	}}
	run := runOneChecked(t, tg, quick(s), worldOptions(w))
	if run.Verdict != evals.VerdictTechnicalError || !strings.Contains(run.Error, "502") {
		t.Errorf("verdict %v %q", run.Verdict, run.Error)
	}
}

// What the recognizer heard of a line not for the agent is not compared with anything: such lines are out of the word error rate and
// the entities, and what came back of one is not matched with the next line.
func TestTheWordErrorRateLeavesOutIgnoredLines(t *testing.T) {
	var s evals.Spec
	for _, x := range loadAddressed(t) {
		if x.ID == "side-talk" {
			s = x
		}
	}
	tg := answeringTarget(t)
	w := &world{t: t, tg: tg, mode: takesAll}
	run := runOneChecked(t, tg, quick(s), worldOptions(w))
	if run.Voice == nil {
		t.Fatalf("no voice result: %+v", run)
	}
	var said []string
	for _, u := range run.Voice.Utterances {
		said = append(said, u.Said)
		if u.Heard != u.Said || u.WER != 0 {
			t.Errorf("said %q, heard %q (WER %.2f)", u.Said, u.Heard, u.WER)
		}
	}
	if want := []string{s.Start.Say, "Hey Robo, what is the weather?"}; !slices.Equal(said, want) || run.Voice.MeanWER != 0 {
		t.Errorf("utterances %q (mean WER %.2f), want %q", said, run.Voice.MeanWER, want)
	}
}

// The caller is told who speaks a line; the owner's lines carry no speaker.
func TestTheHTTPChannelSaysWhoSpeaks(t *testing.T) {
	fc := &fakeCaller{}
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	ch := &e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t"}
	side, err := ch.Open(t.Context(), "c", e2e.Cast{Call: withBob(evals.Spec{}).Call})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = side.Close() })
	for _, u := range []evals.Utterance{{Say: "Hi there.", By: evals.LineByOther}, {Say: "Hey Robo."}} {
		if _, err := side.Say(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	if len(fc.said) != 2 || fc.said[0]["by"] != "other" || fc.said[1]["by"] != nil {
		t.Errorf("said %+v", fc.said)
	}
}

// A count of the user's messages that was not made is not judged: the run is not passed on it.
func TestUserMessagesWithoutACountIsNotJudged(t *testing.T) {
	s := spec("count", "hello", evals.Criterion{Kind: evals.CritUserMessages, N: 1}, evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
	tr := evals.Transcript{{Seq: 1, Role: "user", Text: "hello"}, {Seq: 2, Role: "agent", Text: "You said: hello"}}
	one := 1
	for name, tc := range map[string]struct {
		facts   e2e.FactsInput
		verdict evals.Verdict
		skipped bool
	}{
		"facts not read": {e2e.FactsInput{}, evals.VerdictIncomplete, true},
		"not counted":    {e2e.FactsInput{Read: true}, evals.VerdictIncomplete, true},
		"counted":        {e2e.FactsInput{Read: true, Facts: evals.Facts{UserMessages: &one}}, evals.VerdictPass, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := e2e.Grade(s, e2e.GradingInput{Transcript: tr, Facts: tc.facts})
			skipped := slices.ContainsFunc(g.Skipped, func(c evals.Criterion) bool { return c.Kind == evals.CritUserMessages })
			if g.Verdict != tc.verdict || skipped != tc.skipped {
				t.Errorf("verdict %v, skipped %+v, findings %+v", g.Verdict, g.Skipped, g.Findings)
			}
		})
	}
}

// The chain gate (addressed_must_fail in voice/scripts/chain-e2e.sh) runs the specs over a real call and expects the takes-all world
// of the table: its expectations are the table's, spec by spec and finding by finding.
func TestTheChainGateExpectsTheTakesAllWorldOfTheTable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repo.Path(t), "voice", "scripts", "chain-e2e.sh"))
	if err != nil {
		t.Fatal(err)
	}
	gate := regexp.MustCompile(`(?m)^ {6}want\["([a-z-]+)"\] = "([a-z_ ]*)"$`)
	got := map[string][]string{}
	for _, m := range gate.FindAllStringSubmatch(string(raw), -1) {
		got[m[1]] = strings.Fields(m[2])
	}
	if len(got) != len(addressedTable) {
		t.Fatalf("the gate expects %q, the table has %d specs", got, len(addressedTable))
	}
	for id, worlds := range addressedTable {
		want, ok := got[id]
		if !ok {
			t.Errorf("the gate does not expect spec %s", id)
			continue
		}
		slices.Sort(want)
		if !slices.Equal(want, worlds[takesAll].Failing) || (len(want) == 0) != (worlds[takesAll].Verdict == evals.VerdictPass) {
			t.Errorf("%s: the gate expects failing %q, the table %v %q", id, want, worlds[takesAll].Verdict, worlds[takesAll].Failing)
		}
	}
}
