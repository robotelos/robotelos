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

// A release pinned without an effective revision (an old pin, an old control plane) cannot reach an MCP server: the
// call is settled here, holds no pin and no revision, and so cannot be sent (ADR 0049).
func TestAToolCallWithoutARevisionIsSettledAndNeverSendable(t *testing.T) {
	bare := spec
	bare.EffectiveRevision = ""
	got := Next(steps.Ledger{Ops: []steps.Op{model("m1", requests(call("c1", "add")))}}, bare)
	want := steps.Invoke{
		Key: "m1/t0", Tool: steps.ToolKindMCP,
		Input: json.RawMessage(`{"tool":{"kind":"","server_id":"","server_version_id":"","server":"","name":"add","tool_version_id":""},` +
			`"read_only":false,"timeout_ms":0,"agent_id":"agent-1","release_digest":"sha256:r","arguments":{"a":2,"b":3},"call_id":"c1"}`),
		Local: &steps.Settled{State: steps.StateFailed, Reason: steps.ReasonNoRevision},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Next = %#v, want %#v", got, want)
	}
}

// A tool that is not in the release is not_linked whether or not the pin has a revision.
func TestAnUnlistedToolWithoutARevisionIsStillNotLinked(t *testing.T) {
	bare := spec
	bare.EffectiveRevision = ""
	got, ok := Next(steps.Ledger{Ops: []steps.Op{model("m1", requests(call("c1", "drop")))}}, bare).(steps.Invoke)
	if !ok || got.Local == nil || got.Local.Reason != steps.ReasonNotLinked {
		t.Errorf("Next = %#v, want a not_linked settlement", got)
	}
}

// The revision comes from the pin through the engine, never from an encoded spec.
func TestTheRevisionIsNotPartOfTheEncodedSpec(t *testing.T) {
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "sha256:rev") {
		t.Errorf("the spec encodes its revision: %s", raw)
	}
	var back Spec
	if err := json.Unmarshal([]byte(`{"EffectiveRevision":"sha256:x","effective_revision":"sha256:y"}`), &back); err != nil || back.EffectiveRevision != "" {
		t.Errorf("decoded revision %q, %v; want none", back.EffectiveRevision, err)
	}
}
