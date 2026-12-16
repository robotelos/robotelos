// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package react

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

func no() *bool { b := false; return &b }

func yes() *bool { b := true; return &b }

// specWith is spec with its one tool changed by change.
func specWith(change func(*Tool)) Spec {
	s := spec
	s.Tools = append([]Tool(nil), spec.Tools...)
	change(&s.Tools[0])
	return s
}

func firstCall(t *testing.T, s Spec) steps.Invoke {
	t.Helper()
	got, ok := Next(steps.Ledger{Ops: []steps.Op{model("m1", requests(call("c1", "add")))}}, s).(steps.Invoke)
	if !ok {
		t.Fatalf("Next did not invoke a tool")
	}
	return got
}

// A tool that needs an approval, or does not say that it needs none, is settled and never sent: the
// approval flow does not exist yet, so such a call fails closed.
func TestAToolThatMayNeedAnApprovalIsSettledNotSent(t *testing.T) {
	for name, flag := range map[string]*bool{"omitted": nil, "true": yes()} {
		got := firstCall(t, specWith(func(tool *Tool) { tool.NeedsApproval = flag }))
		if got.Local == nil || got.Local.State != steps.StateFailed || got.Local.Reason != steps.ReasonNeedsApproval {
			t.Errorf("needs_approval %s: Next = %#v, want a call settled as %s", name, got, steps.ReasonNeedsApproval)
		}
	}
}

// A tool that forwards the user's token is settled and never sent: no token is forwarded yet.
func TestAToolThatForwardsTheUserTokenIsSettledNotSent(t *testing.T) {
	got := firstCall(t, specWith(func(tool *Tool) { tool.ForwardsUserToken = true }))
	if got.Local == nil || got.Local.State != steps.StateFailed || got.Local.Reason != steps.ReasonUserToken {
		t.Errorf("Next = %#v, want a call settled as %s", got, steps.ReasonUserToken)
	}
}

// A call that may be sent carries both flags in its stored input, so the engine checks them again when it
// sends, also after a restart.
func TestACallThatMayBeSentCarriesItsSendFlags(t *testing.T) {
	got := firstCall(t, spec)
	if got.Local != nil {
		t.Fatalf("the call was settled: %#v", got.Local)
	}
	in, err := steps.DecodeToolInput(got.Input)
	if err != nil {
		t.Fatal(err)
	}
	if in.NeedsApproval == nil || *in.NeedsApproval || in.ForwardsUserToken {
		t.Errorf("flags = %v, %v; want an explicit no approval and no user token", in.NeedsApproval, in.ForwardsUserToken)
	}
}

// A settled call names the agent and the release it was made for, so the record of a refusal is complete.
func TestASettledCallNamesItsAgentAndRelease(t *testing.T) {
	for name, s := range map[string]Spec{
		"not linked":     specWith(func(tool *Tool) { tool.Name = "other" }),
		"needs approval": specWith(func(tool *Tool) { tool.NeedsApproval = nil }),
	} {
		got := firstCall(t, s)
		in, err := steps.DecodeToolInput(got.Input)
		if err != nil {
			t.Fatal(err)
		}
		if got.Local == nil || in.AgentID != spec.AgentID || in.ReleaseDigest != spec.ReleaseDigest {
			t.Errorf("%s: settled %v, agent %q, release %q", name, got.Local, in.AgentID, in.ReleaseDigest)
		}
	}
}
