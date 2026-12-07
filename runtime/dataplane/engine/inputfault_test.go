// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestAValueOutsideTheContractNamesTheFieldAndTheCode(t *testing.T) {
	o := modelObligation()
	_, err := o.Fill(answerOf(o, "par_1", map[string]string{"model_id": "huge"}), createDraftDef(), json.RawMessage(`{"name":"a"}`))
	var fault *InputError
	if !errors.As(err, &fault) || !errors.Is(err, ErrAnswerInvalid) {
		t.Fatalf("Fill = %v, want an InputError that is ErrAnswerInvalid", err)
	}
	want := FieldFault{Path: "/model_id", Code: "ENUM", Constraint: "one of small, large, required"}
	if len(fault.Faults) != 1 || fault.Faults[0] != want {
		t.Errorf("faults = %+v, want %+v", fault.Faults, want)
	}
}

func TestOnlyTheFailingAskIsAskedAsInvalid(t *testing.T) {
	asks := []taskplanner.Ask{
		{Capability: "agent.create_draft", Field: "name", Reason: taskplanner.AskMissing},
		{Capability: "agent.create_draft", Field: "model_id", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`"small"`)},
	}
	got := reaskEntries(asks, []FieldFault{{Path: "/model_id", Code: "ENUM", Constraint: "one of small, large"}})
	if got[0]["reason"] != taskplanner.AskMissing || got[0]["constraint"] != nil {
		t.Errorf("the field that was fine: %v", got[0])
	}
	if got[1]["reason"] != taskplanner.AskInvalid || got[1]["constraint"] != "one of small, large" || got[1]["assumed"] != "small" {
		t.Errorf("the failing field: %v", got[1])
	}
}
