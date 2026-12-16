// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The design is DESIGN-TASK-CONTRACT.md, section 2: an answer is checked against the current
// obligation, and a valid answer fills the slots it names, validated by the capability's own
// input contract.

var obligationNow = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

func createDraftDef() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: "agent.create_draft",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":     map[string]any{"type": "string", "minLength": float64(1)},
				"model_id": map[string]any{"type": "string", "enum": []any{"small", "large"}},
			},
			"required":             []any{"name", "model_id"},
			"additionalProperties": false,
		},
	}
}

func modelObligation() Obligation {
	return Obligation{
		ID: "obl_1", Version: 1, Kind: ObligationInformation, Task: "m1",
		Asks:       []taskplanner.Ask{{Capability: "agent.create_draft", Field: "model_id", Reason: taskplanner.AskMissing}},
		ExpiresAt:  obligationNow.Add(30 * time.Minute),
		Responders: []string{"par_1"}, // the principal that started the run
	}
}

func answerOf(o Obligation, responder string, values map[string]string) ObligationAnswer {
	a := ObligationAnswer{CommandID: "cmd_1", ObligationID: o.ID, Version: o.Version, Responder: responder, Values: map[string]json.RawMessage{}}
	for k, v := range values {
		a.Values[k], _ = json.Marshal(v)
	}
	return a
}

func TestAValidAnswerIsAcceptedOnce(t *testing.T) {
	o := modelObligation()
	if err := o.Accept(answerOf(o, "par_1", map[string]string{"model_id": "small"}), obligationNow); err != nil {
		t.Fatalf("a valid answer was refused: %v", err)
	}
}

func TestAnAnswerThatCannotAdvanceTheWorkIsRefusedWithItsOwnReason(t *testing.T) {
	cases := []struct {
		name   string
		change func(o *Obligation, a *ObligationAnswer)
		now    time.Time
		want   error
	}{
		{"an older version of the question", func(o *Obligation, _ *ObligationAnswer) { o.Version = 2 }, obligationNow, ErrObligationStale},
		{"another question", func(_ *Obligation, a *ObligationAnswer) { a.ObligationID = "obl_2" }, obligationNow, ErrObligationStale},
		{"after the expiry", func(*Obligation, *ObligationAnswer) {}, obligationNow.Add(31 * time.Minute), ErrObligationExpired},
		{"a question that was already resolved", func(o *Obligation, _ *ObligationAnswer) { o.Resolved = true }, obligationNow, ErrObligationClosed},
		{"a responder who may not answer", func(o *Obligation, _ *ObligationAnswer) { o.Responders = []string{"par_boss"} }, obligationNow, ErrWrongResponder},
		{"no value for an asked field", func(_ *Obligation, a *ObligationAnswer) { a.Values = nil }, obligationNow, ErrAnswerIncomplete},
		{"a value for a field that was not asked", func(_ *Obligation, a *ObligationAnswer) {
			a.Values["name"] = json.RawMessage(`"x"`)
		}, obligationNow, ErrAnswerIncomplete},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := modelObligation()
			a := answerOf(o, "par_1", map[string]string{"model_id": "small"})
			tc.change(&o, &a)
			if err := o.Accept(a, tc.now); !errors.Is(err, tc.want) {
				t.Fatalf("Accept = %v, want %v", err, tc.want)
			}
		})
	}
}

// Only a named responder answers; a question that names no one is answered by no one (starter_test.go).
func TestOnlyTheNamedResponderMayAnswer(t *testing.T) {
	o := modelObligation()
	if err := o.Accept(answerOf(o, "par_anyone", map[string]string{"model_id": "large"}), obligationNow); !errors.Is(err, ErrWrongResponder) {
		t.Fatalf("another member = %v, want ErrWrongResponder", err)
	}
	if err := o.Accept(answerOf(o, "par_1", map[string]string{"model_id": "large"}), obligationNow); err != nil {
		t.Fatalf("the named responder was refused: %v", err)
	}
}

func TestAnAnswerFillsTheSlotAndKeepsWhatWasGiven(t *testing.T) {
	o := modelObligation()
	got, err := o.Fill(answerOf(o, "par_1", map[string]string{"model_id": "small"}), createDraftDef(), json.RawMessage(`{"name":"Billing"}`))
	if err != nil {
		t.Fatalf("Fill: %v", err)
	}
	var in map[string]string
	if err := json.Unmarshal(got, &in); err != nil {
		t.Fatalf("the filled input is not an object: %v", err)
	}
	if in["name"] != "Billing" || in["model_id"] != "small" {
		t.Fatalf("filled input = %s, want name kept and model_id set", got)
	}
}

func TestAValueOutsideTheCapabilitysContractDoesNotFillTheSlot(t *testing.T) {
	o := modelObligation()
	_, err := o.Fill(answerOf(o, "par_1", map[string]string{"model_id": "gigantic"}), createDraftDef(), json.RawMessage(`{"name":"Billing"}`))
	if !errors.Is(err, ErrAnswerInvalid) {
		t.Fatalf("Fill = %v, want ErrAnswerInvalid: the contract allows only small and large", err)
	}
}

func TestAnAnswerForAnotherCapabilityIsNotAppliedToThisOne(t *testing.T) {
	o := modelObligation()
	o.Asks[0].Capability = "reminder.create"
	_, err := o.Fill(answerOf(o, "par_1", map[string]string{"model_id": "small"}), createDraftDef(), json.RawMessage(`{"name":"Billing"}`))
	if !errors.Is(err, ErrAnswerIncomplete) {
		t.Fatalf("Fill = %v, want ErrAnswerIncomplete: the ask belongs to another capability", err)
	}
}

func reserveDef() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: "restaurant.reserve",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"time", "party_size"},
			"properties": map[string]any{
				"time":       map[string]any{"type": "string", "minLength": 5.0, "maxLength": 5.0},
				"party_size": map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0},
				"vip":        map[string]any{"type": "boolean"},
			},
		},
	}
}

func asksFor(fields ...string) []taskplanner.Ask {
	var out []taskplanner.Ask
	for _, f := range fields {
		out = append(out, taskplanner.Ask{Capability: "restaurant.reserve", Field: f, Reason: taskplanner.AskMissing})
	}
	return out
}

// The interpreter gives the values as the person said them, strings. The capability's contract says what type each is, and the
// engine turns the string into that type or refuses it: a model is never trusted to type a value.
func TestAnAnswerInDigitsFillsANumberField(t *testing.T) {
	o := modelObligation()
	o.Asks = asksFor("party_size")
	got, err := o.Fill(answerOf(o, "par_1", map[string]string{"party_size": "4"}), reserveDef(), json.RawMessage(`{"time":"19:00","party_size":1}`))
	if err != nil || string(got) != `{"party_size":4,"time":"19:00"}` {
		t.Fatalf("Fill = %s, %v: the string 4 must become the number 4", got, err)
	}
}

func TestAValueThatIsNotOfTheFieldsTypeDoesNotFillIt(t *testing.T) {
	for _, say := range []string{"four", "4.5", "", "99", "0", "-3", "4 people"} {
		o := modelObligation()
		o.Asks = asksFor("party_size")
		if _, err := o.Fill(answerOf(o, "par_1", map[string]string{"party_size": say}), reserveDef(), json.RawMessage(`{"time":"19:00","party_size":1}`)); !errors.Is(err, ErrAnswerInvalid) {
			t.Errorf("%q: Fill = %v, want ErrAnswerInvalid", say, err)
		}
	}
}

func TestAnAnswerFillsAStringFieldAsItWasSaid(t *testing.T) {
	o := modelObligation()
	o.Asks = asksFor("time")
	got, err := o.Fill(answerOf(o, "par_1", map[string]string{"time": "19:30"}), reserveDef(), json.RawMessage(`{"time":"00:00","party_size":2}`))
	if err != nil || string(got) != `{"party_size":2,"time":"19:30"}` {
		t.Fatalf("Fill = %s, %v", got, err)
	}
}

func TestAnAnswerFillsABooleanField(t *testing.T) {
	o := modelObligation()
	o.Asks = asksFor("vip")
	got, err := o.Fill(answerOf(o, "par_1", map[string]string{"vip": "true"}), reserveDef(), json.RawMessage(`{"time":"19:00","party_size":2}`))
	if err != nil || !strings.Contains(string(got), `"vip":true`) {
		t.Fatalf("Fill = %s, %v", got, err)
	}
	if _, err := o.Fill(answerOf(o, "par_1", map[string]string{"vip": "maybe"}), reserveDef(), json.RawMessage(`{}`)); !errors.Is(err, ErrAnswerInvalid) {
		t.Errorf("maybe is not a boolean: %v", err)
	}
}

func TestNothingIsFilledWhenNothingWasAskedOrTheInputIsNotAnObject(t *testing.T) {
	o := modelObligation()
	a := answerOf(o, "par_1", map[string]string{"model_id": "small"})
	if _, err := o.Fill(a, createDraftDef(), json.RawMessage(`["not","an","object"]`)); err == nil {
		t.Fatal("an input that is not an object was filled")
	}
	o.Asks = nil
	if _, err := o.Fill(a, createDraftDef(), json.RawMessage(`{"name":"Billing"}`)); !errors.Is(err, ErrAnswerIncomplete) {
		t.Fatalf("Fill without asks = %v, want ErrAnswerIncomplete", err)
	}
}

func TestAnEmptyInputIsFilledFromTheAnswerAlone(t *testing.T) {
	o := modelObligation()
	def := createDraftDef()
	def.InputSchema["required"] = []any{"model_id"}
	got, err := o.Fill(answerOf(o, "par_1", map[string]string{"model_id": "large"}), def, nil)
	if err != nil || string(got) != `{"model_id":"large"}` {
		t.Fatalf("Fill = %s, %v", got, err)
	}
}

func TestAGuessToConfirmIsFilledOnlyByAnExplicitValue(t *testing.T) {
	o := modelObligation()
	o.Asks[0] = taskplanner.Ask{Capability: "agent.create_draft", Field: "model_id", Reason: taskplanner.AskConfirm, Assumed: json.RawMessage(`"small"`)}
	a := answerOf(o, "par_1", nil)
	if err := o.Accept(a, obligationNow); !errors.Is(err, ErrAnswerIncomplete) {
		t.Fatalf("an answer without a value confirmed the guess: %v", err)
	}
	got, err := o.Fill(answerOf(o, "par_1", map[string]string{"model_id": "small"}), createDraftDef(), json.RawMessage(`{"name":"Billing"}`))
	if err != nil || len(got) == 0 {
		t.Fatalf("an explicit value for the guess was refused: %v", err)
	}
}
