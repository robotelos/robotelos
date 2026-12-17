// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// talkingCaller is a caller service that carries what is said into the conversation, as the voice gateway does, so that the
// agent answers and the next step of the spec is taken.
type talkingCaller struct {
	mu   sync.Mutex
	conv *robotelos.Conversation
	said []map[string]any
	// over is the answer to a say that talks over the agent; overStatus above zero answers with that status instead.
	over       map[string]float64
	overStatus int
	// timeline is the answer to a read of the timeline; timelineStatus above zero answers with that status instead.
	timeline       string
	timelineStatus int
	timelineReads  []string
	// mark is the answer to a mark; markStatus above zero answers with that status instead.
	mark       string
	markStatus int
	marks      []string
	// dismissStatus above zero is the answer to a dismissal.
	dismissStatus int
	// split sends the first thing said as two messages, as a recognizer does that ends a turn in a pause of the sentence.
	split bool
	// started is the body of the last start of a call; requests are the method and the path of every request, in order.
	started  map[string]any
	requests []string
}

func (c *talkingCaller) start(t *testing.T, tg e2e.Target) *e2e.HTTPChannel {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/calls", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		id, _ := b["conversation_id"].(string)
		cl, err := robotelos.Connect(t.Context(), robotelos.Options{Transport: tg.Transport, URL: tg.URL, Token: tg.Token, ClientName: "fake-call", Reconnect: robotelos.Reconnect{Disabled: true}})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		t.Cleanup(func() { _ = cl.Close() })
		// The conversation outlives the request that starts the call.
		conv, err := cl.Open(context.WithoutCancel(r.Context()), id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		c.mu.Lock()
		c.conv, c.started = conv, b
		c.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "call-1"})
	})
	mux.HandleFunc("POST /v1/calls/{id}/say", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		c.mu.Lock()
		c.said = append(c.said, b)
		conv, split := c.conv, c.split && len(c.said) == 1
		c.mu.Unlock()
		metrics := map[string]float64{"speech_ms": 900}
		if _, noise := b["noise_ms"]; noise {
			_ = json.NewEncoder(w).Encode(metrics) // a noise is not heard as words
			return
		}
		if _, over := b["talk_over_ms"]; over {
			if c.overStatus > 0 {
				w.WriteHeader(c.overStatus)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "caller: the agent did not speak"})
				return
			}
			metrics = c.over
		}
		text, _ := b["text"].(string)
		if first, rest, ok := strings.Cut(text, ","); split && ok {
			if err := conv.Send(r.Context(), first); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			text = strings.TrimSpace(rest)
		}
		if err := conv.Send(r.Context(), text); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(metrics)
	})
	mux.HandleFunc("POST /v1/calls/{id}/mark", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.marks = append(c.marks, r.PathValue("id")+" "+strings.TrimSpace(string(body))+" "+r.Header.Get("Authorization"))
		if c.markStatus > 0 {
			http.Error(w, `{"error":"caller: the agent did not speak"}`, c.markStatus)
			return
		}
		_, _ = w.Write([]byte(c.mark))
	})
	mux.HandleFunc("GET /v1/calls/{id}/timeline", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.timelineReads = append(c.timelineReads, r.PathValue("id")+" "+r.URL.RawQuery+" "+r.Header.Get("Authorization"))
		if c.timelineStatus > 0 {
			http.Error(w, `{"error":"caller: no timeline"}`, c.timelineStatus)
			return
		}
		_, _ = w.Write([]byte(c.timeline))
	})
	mux.HandleFunc("POST /v1/calls/{id}/dismiss", func(w http.ResponseWriter, _ *http.Request) {
		if c.dismissStatus > 0 {
			http.Error(w, `{"error":"caller: the assistant could not be removed"}`, c.dismissStatus)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /v1/calls/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.requests = append(c.requests, r.Method+" "+r.URL.Path)
		c.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return &e2e.HTTPChannel{BaseURL: srv.URL, Token: "secret", RobotelosToken: "t", ListenFor: 8 * time.Second}
}

// bargeIn says hello and then talks over the answer to it.
func bargeIn(crit ...evals.Criterion) evals.Spec {
	s := spec("barge", "hello", crit...)
	s.Branches = []evals.Branch{{ID: "cut", When: evals.Condition{AfterAgentMessage: 1}, Then: evals.Utterance{Say: "stop", Intent: evals.IntentCancel, Over: &evals.TalkOver{AfterMS: 4000}}}}
	s.Stop = evals.Stop{MaxTurns: 3, MaxSeconds: 10}
	return s
}

var quietWithin = evals.Criterion{Kind: evals.CritAgentQuietWithinMS, N: 500}

func TestTheHTTPChannelTalksOverAndOtherwiseLeavesTheRequestAsItWas(t *testing.T) {
	fc := &fakeCaller{}
	srv := httptest.NewServer(fc.handler())
	t.Cleanup(srv.Close)
	side, err := (&e2e.HTTPChannel{BaseURL: srv.URL, RobotelosToken: "t", Language: "de", ListenFor: 8 * time.Second}).Open(t.Context(), "c", e2e.Cast{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = side.Close() }()
	for _, u := range []evals.Utterance{
		{Say: "plain"},
		{Say: "before", NoListen: true},
		{Say: "over", Over: &evals.TalkOver{AfterMS: 4000}},
		{Say: "at once", Over: &evals.TalkOver{}},
	} {
		if _, err := side.Say(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	want := []map[string]any{
		{"text": "plain", "language": "de", "listen_ms": 8000.0},
		{"text": "before", "language": "de", "listen_ms": 0.0},
		{"text": "over", "language": "de", "listen_ms": 8000.0, "talk_over_ms": 4000.0},
		{"text": "at once", "language": "de", "listen_ms": 8000.0, "talk_over_ms": 0.0},
	}
	if !reflect.DeepEqual(fc.said, want) {
		t.Errorf("requests = %v\nwant %v", fc.said, want)
	}
}

func TestARunThatTalksOverTheAgentIsJudgedByHowFastItWentQuiet(t *testing.T) {
	for name, tc := range map[string]struct {
		metrics map[string]float64
		verdict evals.Verdict
	}{
		"quick":        {map[string]float64{"speech_ms": 900, "quiet_after_onset_ms": 300}, evals.VerdictPass},
		"slow":         {map[string]float64{"speech_ms": 900, "quiet_after_onset_ms": 700}, evals.VerdictFail},
		"not measured": {map[string]float64{"speech_ms": 900}, evals.VerdictFail},
	} {
		t.Run(name, func(t *testing.T) {
			tg := target(t)
			c := &talkingCaller{over: tc.metrics}
			o := fast
			o.Channel = c.start(t, tg)
			run := runChecked(t, tg, []evals.Spec{bargeIn(quietWithin)}, o).Specs[0].Runs[0]
			if run.Verdict != tc.verdict || len(run.Findings) != 1 {
				t.Fatalf("run = %+v, want %s", run, tc.verdict)
			}
			if len(c.said) != 2 || c.said[0]["listen_ms"] != 0.0 || c.said[0]["talk_over_ms"] != nil || c.said[1]["talk_over_ms"] != 4000.0 || c.said[1]["listen_ms"] != 8000.0 {
				t.Errorf("requests = %v", c.said)
			}
			spoken := run.Record.Input.Facts.Facts.Spoken
			if len(spoken) != 2 || spoken[0].Over || spoken[0].QuietAfterOnsetMS != nil || !spoken[1].Over {
				t.Fatalf("spoken facts = %+v", spoken)
			}
			want, measured := tc.metrics["quiet_after_onset_ms"]
			if got := spoken[1].QuietAfterOnsetMS; (got != nil) != measured || (measured && *got != want) {
				t.Errorf("quiet = %v, want %v (measured %v)", got, want, measured)
			}
		})
	}
}

// An agent that never speaks cannot be talked over: the caller says so, and the run could not be made.
func TestAnAgentThatIsSilentWhenToBeTalkedOverIsATechnicalErrorNotAFailedCriterion(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{overStatus: http.StatusBadGateway}
	o := fast
	o.Channel = c.start(t, tg)
	run := runChecked(t, tg, []evals.Spec{bargeIn(quietWithin)}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictTechnicalError || len(run.Findings) != 0 || !strings.Contains(run.Error, "502") || !strings.Contains(run.Error, "did not speak") {
		t.Errorf("run = %+v, want a technical error with the caller's message and no finding", run)
	}
}

func TestInASpecThatTalksOverTheStepsOfARaceDoNotListenEither(t *testing.T) {
	tg := target(t)
	c := &talkingCaller{over: map[string]float64{"quiet_after_onset_ms": 100}}
	o := fast
	o.Channel = c.start(t, tg)
	s := bargeIn(quietWithin)
	s.Start = evals.Utterance{Race: []evals.RaceStep{{Say: "one"}, {Say: "two", AfterMS: 50}}, Intent: evals.IntentChat}
	run := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(c.said) != 3 {
		t.Fatalf("run = %+v, requests = %v", run, c.said)
	}
	if slices.ContainsFunc(c.said[:2], func(b map[string]any) bool { return b["listen_ms"] != 0.0 }) {
		t.Errorf("a step of the race listened: %v", c.said)
	}
}

func TestOverTextAnOverStepIsSentPlainlyAndTheQuietCriterionIsNotApplicable(t *testing.T) {
	tg := target(t)
	s := bargeIn(quietWithin, evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said: stop"})
	run := runChecked(t, tg, []evals.Spec{s}, fast).Specs[0].Runs[0]
	if run.Verdict != evals.VerdictPass || len(run.NotApplicable) != 1 || run.NotApplicable[0].Kind != evals.CritAgentQuietWithinMS {
		t.Errorf("run = %+v", run)
	}
}

func TestAQuietCriterionWhoseFactsWereNotReadIsNotJudged(t *testing.T) {
	in := input()
	in.Voice, in.Facts = true, e2e.FactsInput{}
	g := e2e.Grade(spec("q", "hi", quietWithin), in)
	if g.Verdict != evals.VerdictIncomplete || len(g.Skipped) != 1 || len(g.Findings) != 0 {
		t.Errorf("not read: %+v", g)
	}
}
