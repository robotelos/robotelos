// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// scriptedAgent answers with a fixed transcript, one text per turn it is asked, in English and
// without an identifier of the system. It stands for a system that talks but whose inside nobody
// can see.
type scriptedAgent struct{ n atomic.Int32 }

var scriptedTexts = []string{
	"I can book a taxi to Central Station. Shall I go ahead?",
	"Thank you, I am booking the taxi now.",
	"The taxi is booked and on its way.",
	"Is there anything else?",
}

func (a *scriptedAgent) next() protocol.AgentTurn {
	i := int(a.n.Add(1)) - 1
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart(scriptedTexts[min(i, len(scriptedTexts)-1)])}}
}

func (a *scriptedAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	return a.next(), nil
}

func (a *scriptedAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return a.next(), nil
}

func scriptedTarget(t *testing.T) e2e.Target {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "scripted", Version: "1", Display: "Scripted", Agent: &scriptedAgent{}}},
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
	return e2e.Target{Transport: dial.WebSocket, URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: "tok", Agent: "scripted"}
}

// approvalYes loads the real spec. The scripted server writes one message per turn, so the branch
// that answers the approval is moved to fire after the first message and a thanks is added as a third turn;
// every success criterion stays as the file has it.
func approvalYes(t *testing.T) evals.Spec {
	t.Helper()
	specs, err := e2e.LoadSpecFiles("testdata/specs", []string{"approval-yes.json"})
	if err != nil || len(specs) != 1 {
		t.Fatalf("%v %d", err, len(specs))
	}
	s := specs[0]
	s.Branches[0].When.AfterAgentMessage = 1
	s.Branches = append(s.Branches, evals.Branch{ID: "thanks", When: evals.Condition{AfterAgentMessage: 2}, Then: evals.Utterance{Say: "Thank you", Intent: evals.IntentChat}})
	s.Stop.MaxTurns = 3
	return s
}

// A system that said the right words but whose inside nobody can see has not shown the spec: the
// six criteria about the state are required and were not judged, so the run is INCOMPLETE and the
// gate fails. The words alone never make a pass.
func TestASystemThatOnlyTalksIsIncompleteAgainstTheApprovalSpec(t *testing.T) {
	s := approvalYes(t)
	var state []string
	for _, c := range s.Success {
		if c.Kind == evals.CritStateEquals {
			state = append(state, c.Key)
		}
	}
	if len(state) != 6 {
		t.Fatalf("the file has %d state criteria, expected 6", len(state))
	}
	o := fast
	o.Profile = evals.ProfileLive
	r := runChecked(t, scriptedTarget(t), []evals.Spec{s}, o)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictIncomplete || run.Error != "" {
		t.Fatalf("%s %q %+v", run.Verdict, run.Error, run.Findings)
	}
	var got []string
	for _, c := range run.Skipped {
		got = append(got, c.Key)
	}
	if strings.Join(got, ",") != strings.Join(state, ",") {
		t.Errorf("not judged %v, want the state criteria %v", got, state)
	}
	if !e2e.Failing(r.Metrics) || r.Metrics.Incomplete != 1 || r.Metrics.NotChecked != 6 {
		t.Errorf("%+v", r.Metrics)
	}
}

// With the inspection serving the right counts the same run passes.
func TestTheSameRunPassesWhenTheInspectionShowsTheRightState(t *testing.T) {
	in := newInspection(t, map[string]int{
		"waits_approval_resolved": 1, "waits_approval_open": 0, "operations_test_ride_succeeded": 1,
		"operations_test_walk_succeeded": 0, "runs_completed": 1, "goals_achieved": 1,
	})
	o := fast
	o.Profile = evals.ProfileLive
	r := runChecked(t, withInspect(scriptedTarget(t), in.srv.URL), []evals.Spec{approvalYes(t)}, o)
	if run := r.Specs[0].Runs[0]; run.Verdict != evals.VerdictPass {
		t.Fatalf("%s %q %+v", run.Verdict, run.Error, run.Findings)
	}
	if e2e.Failing(r.Metrics) {
		t.Errorf("%+v", r.Metrics)
	}
}
