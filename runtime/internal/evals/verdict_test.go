// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import "testing"

func fin(pass ...bool) []Finding {
	var out []Finding
	for _, p := range pass {
		out = append(out, Finding{Pass: p})
	}
	return out
}

func TestAVerdictIsComposedFromWhatWasJudged(t *testing.T) {
	tests := []struct {
		name      string
		technical bool
		findings  []Finding
		want      Verdict
	}{
		{"every judged criterion passed", false, fin(true, true), VerdictPass},
		{"one failed", false, fin(true, false, true), VerdictFail},
		{"nothing was judged: that is not a pass", false, nil, VerdictUnrunnable},
		{"the run could not be made", true, nil, VerdictTechnicalError},
		{"a technical error is not upgraded by findings", true, fin(true), VerdictTechnicalError},
		{"a technical error is not turned into a fail", true, fin(false), VerdictTechnicalError},
	}
	for _, tt := range tests {
		if got := Compose(tt.technical, tt.findings); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestOnlyAPassCountsAsPassed(t *testing.T) {
	for v, want := range map[Verdict]bool{VerdictPass: true, VerdictFail: false, VerdictUnrunnable: false, VerdictTechnicalError: false, "": false} {
		if got := v.Passed(); got != want {
			t.Errorf("%q.Passed() = %v", v, got)
		}
	}
}

func TestTheEvidenceLevelFollowsTheProfileUnlessSaidOtherwise(t *testing.T) {
	for profile, want := range map[string]Evidence{ProfileLive: EvidenceL3, ProfileScripted: EvidenceL2, "": ""} {
		if got := EvidenceFor(profile); got != want {
			t.Errorf("profile %q: %q, want %q", profile, got, want)
		}
	}
	for _, e := range []Evidence{EvidenceL0, EvidenceL1, EvidenceL2, EvidenceL3, EvidenceL4} {
		if !e.Valid() {
			t.Errorf("%q must be valid", e)
		}
	}
	if Evidence("L9").Valid() || Evidence("").Valid() {
		t.Error("an unknown level is not valid, and an empty one says nothing")
	}
}

func TestReportsOfDifferentEvidenceLevelsAreNotComparable(t *testing.T) {
	for _, tt := range []struct {
		a, b Evidence
		want bool
	}{
		{EvidenceL3, EvidenceL3, true}, {EvidenceL2, EvidenceL3, false}, {"", EvidenceL3, true}, {EvidenceL3, "", true},
	} {
		if got := Comparable(tt.a, tt.b); got != tt.want {
			t.Errorf("%q against %q: %v", tt.a, tt.b, got)
		}
	}
}

// ComposeRun: a criterion is required unless its spec says otherwise, and a required one that was
// not judged makes the run INCOMPLETE, never a pass.
func TestComposeRunWeighsRequiredCriteria(t *testing.T) {
	no := false
	optional := Criterion{Kind: CritAgentSaid, Value: "x", Required: &no}
	required := Criterion{Kind: CritStateEquals, Key: "k", Value: "1"}
	pass := func(c Criterion) Finding { return Finding{Criterion: c, Pass: true} }
	fail := func(c Criterion) Finding { return Finding{Criterion: c} }
	tests := []struct {
		name      string
		technical bool
		findings  []Finding
		notJudged []Criterion
		want      Verdict
	}{
		{"everything required was judged and passed", false, []Finding{pass(Criterion{}), pass(required)}, nil, VerdictPass},
		{"a required criterion was not judged", false, []Finding{pass(Criterion{})}, []Criterion{required}, VerdictIncomplete},
		{"a failed required finding beats a required criterion not judged", false, []Finding{fail(Criterion{})}, []Criterion{required}, VerdictFail},
		{"a failed finding that is not required does not fail the run", false, []Finding{pass(Criterion{}), fail(optional)}, nil, VerdictPass},
		{"a criterion not required that was not judged does not block a pass", false, []Finding{pass(Criterion{})}, []Criterion{optional}, VerdictPass},
		{"nothing was judged", false, nil, nil, VerdictIncomplete},
		{"only a finding that is not required was judged", false, []Finding{pass(optional)}, nil, VerdictIncomplete},
		{"a technical error wins", true, []Finding{fail(Criterion{})}, []Criterion{required}, VerdictTechnicalError},
		{"a finding of the runner carries a zero criterion and is required", false, []Finding{fail(Criterion{Kind: "required_branch"})}, nil, VerdictFail},
	}
	for _, tt := range tests {
		if got := ComposeRun(tt.technical, tt.findings, tt.notJudged); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, got, tt.want)
		}
	}
	if VerdictIncomplete.Passed() {
		t.Error("an incomplete run is not a pass")
	}
}

func TestACriterionIsRequiredUnlessItSaysOtherwise(t *testing.T) {
	const head = `{"id":"r","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},"start":{"say":"hi","intent":"chat"},"success_criteria":`
	const tail = `,"stop_conditions":{"max_turns":1,"max_seconds":5}}`
	s, err := Decode([]byte(head + `[{"kind":"agent_messages_at_least","n":1,"required":false},{"kind":"agent_messages_at_least","n":1},{"kind":"agent_messages_at_least","n":1,"required":true}]` + tail))
	if err != nil {
		t.Fatal(err)
	}
	got := []bool{s.Success[0].IsRequired(), s.Success[1].IsRequired(), s.Success[2].IsRequired()}
	if got[0] || !got[1] || !got[2] {
		t.Errorf("required: %v, want [false true true]", got)
	}
	if !(Criterion{}).IsRequired() {
		t.Error("a zero criterion is required")
	}
}
