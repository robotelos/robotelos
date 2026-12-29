//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/mcpmock"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpcapability"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

// A capability of the product catalog may be carried out by a tool that the release pins (ADR 0058, robotelos/robotelos#954). The
// scenarios run the plan of PA-J08 (a quote, the busy times of the day, the appointment) with calendar.busy carried by a tool of the
// MCP mock. Two servers that have nothing in common, with another tool name and other fields, run the same plan unchanged, so what
// they show is the mapping of the pin and not one server.

// carriedServer is one outside calendar: its tool, how the pin maps the contract to it, and what it answers for the Tuesday.
type carriedServer struct {
	name, tool    string
	input, output map[string]string
	arguments     string
	answer        any
}

func carriedServers() []carriedServer {
	return []carriedServer{{
		name: "agenda", tool: "agenda_occupied",
		input:     map[string]string{"from": "start", "to": "end"},
		output:    map[string]string{"busy": "slots", "busy.start": "slots.begins", "busy.end": "slots.ends"},
		arguments: `{"start":"2026-12-01T00:00:00+01:00","end":"2026-12-02T00:00:00+01:00"}`,
		answer:    map[string]any{"slots": []any{map[string]any{"begins": "2026-12-01T09:30:00+01:00", "ends": "2026-12-01T11:00:00+01:00"}}},
	}, {
		name: "freebusy", tool: "freebusy.query",
		input:     map[string]string{"from": "timeMin", "to": "timeMax"},
		output:    map[string]string{"busy": "calendars.primary.busy", "busy.start": "calendars.primary.busy.start", "busy.end": "calendars.primary.busy.end"},
		arguments: `{"timeMin":"2026-12-01T00:00:00+01:00","timeMax":"2026-12-02T00:00:00+01:00"}`,
		answer: map[string]any{"kind": "freeBusy", "calendars": map[string]any{"primary": map[string]any{
			"busy": []any{map[string]any{"start": "2026-12-01T08:30:00Z", "end": "2026-12-01T10:00:00Z"}},
		}}},
	}}
}

func (s carriedServer) pin() engine.Pin {
	return engine.Pin{Capability: capabilities.CalendarBusy, ContractVersion: "1", ServerID: mcpServerID, Tool: s.tool, Access: "read", ReadOnlyHint: true, Input: s.input, Output: s.output}
}

// carriedAgent is a release of the concierge that pins the given capabilities.
func carriedAgent(pins ...engine.Pin) *fakeAgents {
	return &fakeAgents{agent: engine.Agent{Digest: "sha256:rel", EffectiveRevision: reactRevision, Capabilities: pins}}
}

// carriedWorld is the world of the boiler case of PA-J08, with calendar.busy carried by the tool of s, which answers with answer.
func carriedWorld(t *testing.T, s carriedServer, answer any) (*world, *mcpmock.Counts) {
	t.Helper()
	ac := appointmentCases()[1]
	w := appointmentWorld(t, ac, &playedCalendar{})
	fixtures := mcpmock.NewMemoryFixtures()
	if err := fixtures.Add(s.tool, json.RawMessage(s.arguments), mcpmock.Fixture{Behavior: mcpmock.Result, Text: "ok", StructuredContent: answer}); err != nil {
		t.Fatal(err)
	}
	handler, counts, err := mcpmock.FixtureHandler(fixtures, []string{s.tool})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	w.providers[capabilities.CalendarBusy] = carrierOver(t, mcpconn.NewRunner(carriedConnections(server.URL), carriedClient(t)))
	return w, counts
}

func carriedConnections(url string) mcpconn.Static {
	key := mcpconn.Key{AccountID: alice.Account, AgentID: "concierge", Environment: "test", ReleaseDigest: "sha256:rel", ServerID: mcpServerID, EffectiveRevision: reactRevision}
	return mcpconn.Static{key: {URL: url + "/mcp", Transport: mcpclient.TransportStreamableHTTP}}
}

func carriedClient(t *testing.T) *mcpclient.Client {
	t.Helper()
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	return mcpclient.New(policy, mcpclient.Limits{Connect: 2 * time.Second, Operation: 5 * time.Second, Call: 5 * time.Second, MaxBytes: 1 << 20, MaxTools: 100})
}

func carrierOver(t *testing.T, caller mcpcapability.Caller) *mcpcapability.Carrier {
	t.Helper()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	c, err := mcpcapability.NewCarrier("test", berlin, caller)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// busyOp is the state of the Operation of calendar.busy, with its attempt and its outcome code.
func (w *world) busyOp() string {
	w.t.Helper()
	if w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1`, capabilities.CalendarBusy) == 0 {
		return ""
	}
	return w.str(`SELECT state || '/' || attempt || '/' || coalesce(outcome_code, '') FROM robotelos_engine_operations WHERE capability = $1`, capabilities.CalendarBusy)
}

// MC1: the tool is called once, and what it answers binds to the next step by type: the person is told that the offered time overlaps a
// busy one before they are asked. The same plan runs unchanged over a second, unrelated server.
func TestMC1_ACapabilityIsCarriedOutByAPinnedToolOfEitherServer(t *testing.T) {
	for _, s := range carriedServers() {
		t.Run(s.name, func(t *testing.T) {
			ac := appointmentCases()[1]
			w, counts := carriedWorld(t, s, s.answer)
			w.agents = carriedAgent(s.pin())
			w.start(w.engine("engine-1", engine.Hooks{}))
			asked := w.converse().say(ac.ask, "Shall I go ahead with this")
			if question := asked[len(asked)-1]; !strings.HasPrefix(question, ac.overlaps) {
				t.Errorf("the question %q does not say the overlap %q first", question, ac.overlaps)
			}
			if got := w.busyOp(); got != "SUCCEEDED/1/" {
				t.Errorf("calendar.busy is %s, want SUCCEEDED/1/", got)
			}
			if n := counts.Calls(s.tool); n != 1 {
				t.Errorf("the tool was called %d times, want once", n)
			}
			checkEngine(t, w.admin)
		})
	}
}

// MC2: an answer that arrives and does not fit the contract ends the step as unreadable. Nothing is guessed from it, the tool is not
// called again, and nobody is asked about an appointment.
func TestMC2_AnAnswerThatDoesNotFitEndsTheStepAsUnreadable(t *testing.T) {
	s := carriedServers()[0]
	for name, answer := range map[string]any{
		"no list":        map[string]any{"slots": "none"},
		"a time missing": map[string]any{"slots": []any{map[string]any{"begins": "2026-12-01T09:30:00+01:00"}}},
		"ends first":     map[string]any{"slots": []any{map[string]any{"begins": "2026-12-01T11:00:00+01:00", "ends": "2026-12-01T09:30:00+01:00"}}},
	} {
		t.Run(name, func(t *testing.T) {
			w, counts := carriedWorld(t, s, answer)
			w.agents = carriedAgent(s.pin())
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.converse().send(appointmentCases()[1].ask)
			w.eventually("the step to end as unreadable", func() bool { return w.busyOp() == "UNKNOWN/1/RESULT_UNREADABLE" })
			w.eventually("the run to stop", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status IN ('PENDING', 'RUNNING')`) == 0
			})
			if got := w.busyOp(); got != "UNKNOWN/1/RESULT_UNREADABLE" {
				t.Errorf("calendar.busy is %s after the run stopped", got)
			}
			if n := counts.Calls(s.tool); n != 1 {
				t.Errorf("the tool was called %d times, want once", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
				t.Errorf("%d approvals were asked for", n)
			}
		})
	}
}

// MC3: a tool the release does not pin cannot back the capability: it is not offered to the planner, so a proposal that names it anyway
// is not admitted and no Operation is made. A release that pins another capability only does not pin this one either.
func TestMC3_AToolTheReleaseDoesNotPinBacksNoCapability(t *testing.T) {
	s := carriedServers()[0]
	other := s.pin()
	other.Capability = "weather.read"
	for name, agents := range map[string]*fakeAgents{"no release": nil, "no pin": carriedAgent(), "another pin": carriedAgent(other)} {
		t.Run(name, func(t *testing.T) {
			w, counts := carriedWorld(t, s, s.answer)
			if agents != nil {
				w.agents = agents
			}
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.converse().send(appointmentCases()[1].ask)
			w.eventually("the run to stop", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs`) == 1 &&
					w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status IN ('PENDING', 'RUNNING')`) == 0
			})
			if got := w.busyOp(); got != "" {
				t.Errorf("calendar.busy became an Operation: %s", got)
			}
			if n := counts.Calls(s.tool); n != 0 {
				t.Errorf("the tool was called %d times, want never", n)
			}
		})
	}
}

// losingCaller is a connection that loses every answer after the call was sent.
type losingCaller struct{ calls atomic.Int64 }

func (l *losingCaller) CallTool(context.Context, mcpconn.Key, string, map[string]any, string) (mcpclient.CallResult, error) {
	l.calls.Add(1)
	return mcpclient.CallResult{}, errors.New("the answer was lost")
}

// unsentCaller is a connection that cannot be opened: nothing is ever sent.
type unsentCaller struct{ calls atomic.Int64 }

func (u *unsentCaller) CallTool(context.Context, mcpconn.Key, string, map[string]any, string) (mcpclient.CallResult, error) {
	u.calls.Add(1)
	return mcpclient.CallResult{}, mcpconn.ErrNotSent
}

// MC4: a read whose answer is lost is tried three times and then fails: it only reads, so nothing was done. A call that was never
// sent fails at once and is not tried again.
func TestMC4_ALostAnswerIsTriedThreeTimesAndAnUnsentCallOnce(t *testing.T) {
	s := carriedServers()[0]
	t.Run("lost", func(t *testing.T) {
		w, _ := carriedWorld(t, s, s.answer)
		caller := &losingCaller{}
		w.providers[capabilities.CalendarBusy] = carrierOver(t, caller)
		w.agents = carriedAgent(s.pin())
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.converse().send(appointmentCases()[1].ask)
		w.eventually("the read to fail", func() bool { return strings.HasPrefix(w.busyOp(), "FAILED/") })
		if got := w.busyOp(); got != "FAILED/3/NOT_APPLIED" {
			t.Errorf("calendar.busy is %s, want FAILED/3/NOT_APPLIED", got)
		}
		if n := caller.calls.Load(); n != 3 {
			t.Errorf("the tool was called %d times, want 3", n)
		}
	})
	t.Run("not sent", func(t *testing.T) {
		w, _ := carriedWorld(t, s, s.answer)
		caller := &unsentCaller{}
		w.providers[capabilities.CalendarBusy] = carrierOver(t, caller)
		w.agents = carriedAgent(s.pin())
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.converse().send(appointmentCases()[1].ask)
		w.eventually("the read to fail", func() bool { return strings.HasPrefix(w.busyOp(), "FAILED/") })
		if got := w.busyOp(); got != "FAILED/1/" {
			t.Errorf("calendar.busy is %s, want FAILED/1/", got)
		}
		w.eventually("the run to stop", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status IN ('PENDING', 'RUNNING')`) == 0
		})
		if n := caller.calls.Load(); n != 1 {
			t.Errorf("the connection was asked %d times, want once", n)
		}
	})
}

// setAgent changes the release every later admission answers with.
func (f *fakeAgents) setAgent(a engine.Agent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agent = a
}

// MC5: the pin is read when the step is sent. A release that stopped pinning the capability after the plan was made sends nothing, and
// neither does an agent that is refused by then: the step fails once. A release that cannot be read is no answer: the step is tried
// three times like a lost answer, and the tool is never called.
func TestMC5_AStepIsNotSentWhenItsReleaseNoLongerPinsIt(t *testing.T) {
	s := carriedServers()[0]
	for name, c := range map[string]struct {
		change func(*fakeAgents)
		want   string
	}{
		"the pin is gone":         {func(f *fakeAgents) { f.setAgent(engine.Agent{Digest: "sha256:rel", EffectiveRevision: reactRevision}) }, "FAILED/1/"},
		"the agent is refused":    {func(f *fakeAgents) { f.setErr(fmt.Errorf("no active release: %w", engine.ErrRefused)) }, "FAILED/1/"},
		"the release is not read": {func(f *fakeAgents) { f.setErr(errors.New("the database is away")) }, "FAILED/3/NOT_APPLIED"},
	} {
		t.Run(name, func(t *testing.T) {
			w, counts := carriedWorld(t, s, s.answer)
			agents := carriedAgent(s.pin())
			w.agents = agents
			var once sync.Once
			// The first capability of the plan was sent: the plan is made, and calendar.busy is next.
			w.start(w.engine("engine-1", engine.Hooks{AfterDispatch: func(key string) error {
				if strings.Contains(key, "answer") {
					once.Do(func() { c.change(agents) })
				}
				return nil
			}}))
			w.converse().send(appointmentCases()[1].ask)
			w.eventually("the read to fail", func() bool { return strings.HasPrefix(w.busyOp(), "FAILED/") })
			if got := w.busyOp(); got != c.want {
				t.Errorf("calendar.busy is %s, want %s", got, c.want)
			}
			if n := counts.Calls(s.tool); n != 0 {
				t.Errorf("the tool was called %d times, want never", n)
			}
		})
	}
}
