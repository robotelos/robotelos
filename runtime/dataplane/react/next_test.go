// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package react

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

var spec = Spec{AgentID: "agent-1", ReleaseDigest: "sha256:r", EffectiveRevision: "sha256:rev", MaxSteps: 10, Tools: []Tool{{
	ServerID: "srv-1", ServerVersionID: "srv-v1", Server: "calc", Name: "add",
	ToolVersionID: "tool-v1", ReadOnly: true, TimeoutMS: 60000, NeedsApproval: no(),
}}}

func op(key, capability string, state steps.OpState, result string) steps.Op {
	o := steps.Op{Key: key, Capability: capability, State: state, Attempt: 1}
	if result != "" {
		o.Result = json.RawMessage(result)
	}
	return o
}

func model(key, result string) steps.Op {
	return op(key, steps.CapModelStep, steps.StateSucceeded, result)
}

func call(id, name string) string {
	return `{"call_id":"` + id + `","name":"` + name + `","input":{"a":2,"b":3}}`
}

func requests(calls ...string) string {
	return `{"requests":[` + strings.Join(calls, ",") + `]}`
}

func invoke(key, callID string) steps.Invoke {
	return steps.Invoke{Key: key, Tool: steps.ToolKindMCP, ReadOnly: true, Input: json.RawMessage(
		`{"tool":{"kind":"mcp","server_id":"srv-1","server_version_id":"srv-v1","server":"calc","name":"add","tool_version_id":"tool-v1"},` +
			`"read_only":true,"timeout_ms":60000,"agent_id":"agent-1","release_digest":"sha256:r","arguments":{"a":2,"b":3},"call_id":"` + callID + `","effective_revision":"sha256:rev","needs_approval":false}`)}
}

func check(t *testing.T, ops []steps.Op, want steps.Request) {
	t.Helper()
	if got := Next(steps.Ledger{Ops: ops}, spec); !reflect.DeepEqual(got, want) {
		t.Errorf("Next(%d ops) = %#v, want %#v", len(ops), got, want)
	}
}

func TestNextAsksTheModelThenRunsItsToolThenAsksAgainThenAnswers(t *testing.T) {
	var ops []steps.Op
	check(t, ops, steps.Model{Key: "m1", Step: 1})
	ops = append(ops, model("m1", requests(call("c1", "add"))))
	check(t, ops, invoke("m1/t0", "c1"))
	ops = append(ops, op("m1/t0", steps.ToolKindMCP, steps.StateSucceeded, `{"text":"5"}`))
	check(t, ops, steps.Model{Key: "m2", Step: 2})
	ops = append(ops, model("m2", `{"text":"five"}`))
	check(t, ops, steps.Emit{Key: "r/say/m2", Text: "five"})
	ops = append(ops, op("r/say/m2", steps.CapSay, steps.StateSucceeded, `{}`))
	check(t, ops, steps.Done{})
}

func TestStepTenComesAfterStepNine(t *testing.T) {
	ten := model("m10", `{"text":"ten"}`)
	nine := model("m9", `{"text":"nine"}`)
	for _, ops := range [][]steps.Op{{nine, ten}, {ten, nine}} {
		check(t, ops, steps.Emit{Key: "r/say/m10", Text: "ten"})
	}
}

func TestAnUnfinishedOperationIsAdvancedFirst(t *testing.T) {
	for _, state := range []steps.OpState{steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown} {
		check(t, []steps.Op{
			model("m1", requests(call("c1", "add"), call("c2", "add"))),
			op("m1/t0", steps.ToolKindMCP, state, ""),
		}, steps.Advance{Key: "m1/t0"})
		check(t, []steps.Op{op("m1", steps.CapModelStep, state, "")}, steps.Advance{Key: "m1"})
	}
}

func TestThePlannersOperationsAreIgnored(t *testing.T) {
	planner := op("m7", "planner", steps.StateFailed, "")
	check(t, []steps.Op{planner}, steps.Model{Key: "m1", Step: 1})
	check(t, []steps.Op{model("m1", `{"text":"one"}`), planner}, steps.Emit{Key: "r/say/m1", Text: "one"})
}

func TestTwoRequestsOfOneStepRunOneAfterTheOther(t *testing.T) {
	ops := []steps.Op{model("m1", requests(call("c1", "add"), call("c2", "add")))}
	check(t, ops, invoke("m1/t0", "c1"))
	ops = append(ops, op("m1/t0", steps.ToolKindMCP, steps.StateFailed, ""))
	check(t, ops, invoke("m1/t1", "c2"))
	ops = append(ops, op("m1/t1", steps.ToolKindMCP, steps.StateSucceeded, `{}`))
	check(t, ops, steps.Model{Key: "m2", Step: 2})
}

func TestAToolThatIsNotListedIsSettledAndNeverSendable(t *testing.T) {
	// The input holds what was asked for, so the settled Operation can show it; it holds no pin, so it cannot be sent.
	check(t, []steps.Op{model("m1", requests(call("c1", "drop")))}, steps.Invoke{
		Key: "m1/t0", Tool: steps.ToolKindMCP,
		Input: json.RawMessage(`{"tool":{"kind":"","server_id":"","server_version_id":"","server":"","name":"drop","tool_version_id":""},` +
			`"read_only":false,"timeout_ms":0,"agent_id":"agent-1","release_digest":"sha256:r","arguments":{"a":2,"b":3},"call_id":"c1"}`),
		Local: &steps.Settled{State: steps.StateFailed, Reason: steps.ReasonNotLinked},
	})
}

func TestANameThatTwoToolsShareIsNotGuessed(t *testing.T) {
	two := Spec{Tools: []Tool{spec.Tools[0], spec.Tools[0]}}
	two.Tools[1].ServerID = "srv-2"
	got, ok := Next(steps.Ledger{Ops: []steps.Op{model("m1", requests(call("c1", "add")))}}, two).(steps.Invoke)
	if !ok || got.Local == nil || got.Local.Reason != steps.ReasonNotLinked {
		t.Fatalf("Next = %#v, want a settled call", got)
	}
	in, err := steps.DecodeToolInput(got.Input)
	if err != nil || in.CallID != "c1" || in.Tool.Name != "add" || in.Tool.ServerID != "" || string(in.Arguments) != `{"a":2,"b":3}` {
		t.Errorf("input %+v, %v: want the request and no pin", in, err)
	}
}

func TestAFailedOrUnreadableModelStepStopsTheRun(t *testing.T) {
	failed := steps.Stop{Code: steps.StopInternal, Why: "model_step_failed"}
	unreadable := steps.Stop{Code: steps.StopInternal, Why: "model_step_unreadable"}
	check(t, []steps.Op{op("m1", steps.CapModelStep, steps.StateFailed, "")}, failed)
	check(t, []steps.Op{op("m1", steps.CapModelStep, "CANCELLED", "")}, failed)
	for _, result := range []string{"", "{", "null", "{}", `{"requests":[]}`, `{"text":""}`, `{"text":5}`} {
		check(t, []steps.Op{model("m1", result)}, unreadable)
	}
	check(t, []steps.Op{model("mx", `{"text":"a"}`)}, unreadable)
}

func TestAFailedAnswerStopsTheRun(t *testing.T) {
	check(t, []steps.Op{model("m1", `{"text":"a"}`), op("r/say/m1", steps.CapSay, steps.StateFailed, "")},
		steps.Stop{Code: steps.StopInternal, Why: "answer_failed"})
}

// A key is idempotent: issuing it again would loop, so a foreign Operation stops.
// check compares the whole request, so no Invoke or Emit comes back.
func TestAForeignOperationUnderAToolKeyStopsTheRun(t *testing.T) {
	for _, state := range []steps.OpState{steps.StateSucceeded, steps.StateFailed} {
		check(t, []steps.Op{
			model("m1", requests(call("c1", "add"))),
			op("m1/t0", "planner", state, ""),
		}, steps.Stop{Code: steps.StopInternal, Why: "operation_key_conflict"})
	}
}

func TestAForeignOperationUnderTheSayKeyStopsTheRun(t *testing.T) {
	for _, state := range []steps.OpState{steps.StateSucceeded, steps.StateFailed} {
		check(t, []steps.Op{
			model("m1", `{"text":"a"}`),
			op("r/say/m1", "planner", state, ""),
		}, steps.Stop{Code: steps.StopInternal, Why: "operation_key_conflict"})
	}
}

func TestTheFrozenPinsAreCopiedIntoTheInput(t *testing.T) {
	got, ok := Next(steps.Ledger{Ops: []steps.Op{model("m1", requests(call("c1", "add")))}}, spec).(steps.Invoke)
	if !ok {
		t.Fatalf("Next = %#v, want an Invoke", got)
	}
	in, err := steps.DecodeToolInput(got.Input)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	pins := spec.Tools[0]
	want := steps.ToolPin{
		Kind: "mcp", ServerID: pins.ServerID, ServerVersionID: pins.ServerVersionID,
		Server: pins.Server, Name: pins.Name, ToolVersionID: pins.ToolVersionID,
	}
	if in.Tool != want || in.ReadOnly != pins.ReadOnly || in.TimeoutMS != pins.TimeoutMS ||
		in.AgentID != spec.AgentID || in.ReleaseDigest != spec.ReleaseDigest || in.CallID != "c1" ||
		in.EffectiveRevision != spec.EffectiveRevision {
		t.Errorf("input = %+v, want the pins of %+v", in, pins)
	}
}

// The planner also writes m<n> keys: a next model step whose key is taken by another
// capability cannot be created, and asking for it again would loop.
func TestNextStopsWhenTheNextModelKeyBelongsToAnotherCapability(t *testing.T) {
	want := steps.Stop{Code: steps.StopInternal, Why: "operation_key_conflict"}
	afterTool := steps.Ledger{Ops: []steps.Op{
		model("m1", requests(call("c1", "add"))),
		op("m1/t0", steps.ToolKindMCP, steps.StateSucceeded, `{"text":"5"}`),
		op("m2", "restaurant.reserve", steps.StateSucceeded, `{}`),
	}}
	if got := Next(afterTool, spec); !reflect.DeepEqual(got, want) {
		t.Fatalf("Next = %#v, want %#v", got, want)
	}
	first := steps.Ledger{Ops: []steps.Op{op("m1", "restaurant.reserve", steps.StateFailed, "")}}
	if got := Next(first, spec); !reflect.DeepEqual(got, want) {
		t.Fatalf("Next on a foreign m1 = %#v, want %#v", got, want)
	}
}
