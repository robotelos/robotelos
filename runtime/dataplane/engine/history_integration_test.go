//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

func historyRequest(trigger string, h []HistoryItem) Request {
	return Request{AgentID: "agent", Origin: Origin{Principal: "par_test"}, AccountID: "acct_1", ConversationID: "conv_history", TriggerEventID: trigger, Text: "and now?", History: h}
}

func TestSubmitKeepsOnlyTheLast20HistoryItems(t *testing.T) {
	r := newStaleRig(t)
	var h []HistoryItem
	for i := range 23 {
		h = append(h, HistoryItem{Role: HistoryRolePerson, Text: strconv.Itoa(i)})
	}
	id, _, err := Submit(r.ctx, r.admin, historyRequest("evt_long", h))
	if err != nil {
		t.Fatal(err)
	}
	r.runID = id
	var stored Request
	if err := json.Unmarshal([]byte(r.str(`SELECT request::text FROM robotelos_engine_runs WHERE run_id = $1`)), &stored); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stored.History, h[3:]) {
		t.Errorf("stored %d items %v, want the last 20", len(stored.History), stored.History)
	}
}

func TestSubmitRefusesAHistoryRoleOutsideTheClosedSet(t *testing.T) {
	r := newStaleRig(t)
	for _, role := range []string{"system", "assistant", ""} {
		// The bad item is older than the 20 that are kept: it is refused all the same.
		h := []HistoryItem{{Role: role, Text: "x"}}
		for range 20 {
			h = append(h, HistoryItem{Role: HistoryRoleAgent, Text: "y"})
		}
		if _, created, err := Submit(r.ctx, r.admin, historyRequest("evt_"+role, h)); err == nil || created {
			t.Errorf("role %q was accepted (%v)", role, err)
		}
	}
}

type recordingStepModel struct{ got []StepRequest }

func (m *recordingStepModel) Step(_ context.Context, req StepRequest) (StepResult, error) {
	m.got = append(m.got, req)
	return StepResult{Text: "answer"}, nil
}

func TestAModelStepIsGivenTheHistoryOfTheRequest(t *testing.T) {
	r := newStaleRig(t)
	h := []HistoryItem{{Role: HistoryRolePerson, Text: "earlier"}, {Role: HistoryRoleAgent, Text: "reply"}}
	body, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	r.exec(`UPDATE robotelos_engine_runs SET request = jsonb_set(jsonb_set(request::jsonb, '{strategy}', to_jsonb($2::text)), '{history}', $3::jsonb)::json WHERE run_id = $1`,
		r.runID, steps.StrategyReact, string(body))
	m := &recordingStepModel{}
	r.e.cfg.StepModel, r.e.cfg.Agents = m, reactAdmitter{}
	if _, err := r.e.RunOnce(r.ctx); err != nil {
		t.Fatal(err)
	}
	if len(m.got) != 1 || !slices.Equal(m.got[0].History, h) {
		t.Errorf("the model step got %+v, want the history %v", m.got, h)
	}
}
