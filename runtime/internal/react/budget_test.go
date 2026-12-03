// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package react

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/steps"
)

// finalModel is the succeeded model step m3 (the step after a limit of two) whose frozen input marked it as the final one.
func finalModel(result string) steps.Op {
	o := model("m3", result)
	o.Final = true
	return o
}

func toolDone(key string) steps.Op {
	return op(key, steps.ToolKindMCP, steps.StateSucceeded, `{"text":"5"}`)
}

func checkWith(t *testing.T, sp Spec, ops []steps.Op, want steps.Request) {
	t.Helper()
	if got := Next(steps.Ledger{Ops: ops}, sp); !reflect.DeepEqual(got, want) {
		t.Errorf("Next(%d ops, MaxSteps %d) = %#v, want %#v", len(ops), sp.MaxSteps, got, want)
	}
}

func limit(n int) Spec {
	s := spec
	s.MaxSteps = n
	return s
}

func TestBelowTheLimitTheNextStepOffersTools(t *testing.T) {
	ops := []steps.Op{model("m1", requests(call("c1", "add"))), toolDone("m1/t0")}
	checkWith(t, limit(2), ops, steps.Model{Key: "m2", Step: 2, Final: false})
}

func TestAtTheLimitTheNextStepIsFinal(t *testing.T) {
	ops := []steps.Op{
		model("m1", requests(call("c1", "add"))), toolDone("m1/t0"),
		model("m2", requests(call("c2", "add"))), toolDone("m2/t0"),
	}
	checkWith(t, limit(2), ops, steps.Model{Key: "m3", Step: 3, Final: true})
}

func TestAFinalStepThatAnswersIsEmittedAndCompletes(t *testing.T) {
	ops := []steps.Op{finalModel(`{"text":"enough"}`)}
	checkWith(t, limit(2), ops, steps.Emit{Key: "r/say/m3", Text: "enough"})
	ops = append(ops, op("r/say/m3", steps.CapSay, steps.StateSucceeded, `{}`))
	checkWith(t, limit(2), ops, steps.Done{})
}

func TestAFinalStepThatAsksForAToolStops(t *testing.T) {
	ops := []steps.Op{finalModel(requests(call("c3", "add")))}
	want := steps.Stop{Code: steps.StopInternal, Why: "max_steps"}
	checkWith(t, limit(2), ops, want)
	checkWith(t, limit(2), ops, want)
}

func TestAFinalStepWithTextAndRequestsEmitsTheText(t *testing.T) {
	ops := []steps.Op{finalModel(`{"text":"enough","requests":[` + call("c3", "add") + `]}`)}
	checkWith(t, limit(2), ops, steps.Emit{Key: "r/say/m3", Text: "enough"})
}

func TestTheFinalStepIsTheFrozenOneNotTheSpecs(t *testing.T) {
	// An ordinary step 5 under a lowered limit asks for a final step; it does not stop.
	ops := []steps.Op{model("m5", requests(call("c5", "add"))), toolDone("m5/t0")}
	checkWith(t, limit(2), ops, steps.Model{Key: "m6", Step: 6, Final: true})
	// A frozen final step stops even when the limit was raised afterwards.
	frozen := []steps.Op{finalModel(requests(call("c3", "add")))}
	checkWith(t, limit(50), frozen, steps.Stop{Code: steps.StopInternal, Why: "max_steps"})
}

func TestAPostedAnswerCompletesWithAnEmptySpec(t *testing.T) {
	ops := []steps.Op{model("m1", `{"text":"hi"}`), op("r/say/m1", steps.CapSay, steps.StateSucceeded, `{}`)}
	checkWith(t, Spec{}, ops, steps.Done{})
}

func TestAMaxStepsBelowOneStopsAsUnset(t *testing.T) {
	want := steps.Stop{Code: steps.StopInternal, Why: "max_steps_unset"}
	for _, n := range []int{0, -1} {
		checkWith(t, limit(n), nil, want)
		ops := []steps.Op{model("m1", requests(call("c1", "add"))), toolDone("m1/t0")}
		checkWith(t, limit(n), ops, want)
	}
}
