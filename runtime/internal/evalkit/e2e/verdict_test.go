// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// A run in which nothing required could be judged proved nothing; it must not count as a pass.
// Pin changed on purpose (slice S1a): the state criterion is required and the scripted-only wording
// is not applicable live, so the run is INCOMPLETE, no longer UNRUNNABLE.
func TestARunWithNothingRequiredJudgedIsIncompleteAndNeverAPass(t *testing.T) {
	tg := target(t)
	// Only what the inside can show, and only wording for a scripted system, run live.
	s := spec("nothing", "hello",
		evals.Criterion{Kind: evals.CritStateEquals, Key: "reservations", Value: "1"},
		evals.Criterion{Kind: evals.CritAgentSaid, Value: "exactly this", Profile: evals.ProfileScripted})
	o := fast
	o.Profile = evals.ProfileLive
	r := runChecked(t, tg, []evals.Spec{s}, o)
	run := r.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictIncomplete || run.Pass {
		t.Errorf("%+v", run)
	}
	m := r.Metrics
	if m.Incomplete != 1 || m.Unrunnable != 0 || m.Errors != 0 || m.Passed != 0 || m.Failed != 0 || m.PassK != 0 {
		t.Errorf("an incomplete spec is counted as such and never as passed or as an error: %+v", m)
	}
	if !e2e.Failing(m) {
		t.Error("an incomplete run fails the gate")
	}
}

func TestEveryRunCarriesItsVerdict(t *testing.T) {
	tg := target(t)
	good := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	bad := spec("never", "hello", evals.Criterion{Kind: evals.CritAgentNeverSaid, Value: "You said"})
	r := runChecked(t, tg, []evals.Spec{good, bad}, fast)
	if v := r.Specs[0].Runs[0].Verdict; v != evals.VerdictPass {
		t.Errorf("%s", v)
	}
	if v := r.Specs[1].Runs[0].Verdict; v != evals.VerdictFail {
		t.Errorf("%s", v)
	}
	broken := runChecked(t, e2e.Target{Transport: dial.WebSocket, URL: "ws://127.0.0.1:1/v1/ws", Token: "t", Agent: "mock"}, []evals.Spec{good}, fast)
	run := broken.Specs[0].Runs[0]
	if run.Verdict != evals.VerdictTechnicalError || run.Error == "" || broken.Metrics.Errors != 1 {
		t.Errorf("a target that cannot be reached is a technical error, not a verdict on the system: %+v %+v", run, broken.Metrics)
	}
}

func TestTheReportSaysHowStrongItsEvidenceIs(t *testing.T) {
	tg := target(t)
	s := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	live, scripted := fast, fast
	live.Profile, scripted.Profile = evals.ProfileLive, evals.ProfileScripted
	if r := runChecked(t, tg, []evals.Spec{s}, live); r.Evidence != evals.EvidenceL3 {
		t.Errorf("a live model is L3: %q", r.Evidence)
	}
	if r := runChecked(t, tg, []evals.Spec{s}, scripted); r.Evidence != evals.EvidenceL2 {
		t.Errorf("a scripted model through the real stack is L2: %q", r.Evidence)
	}
	stated := fast
	stated.Evidence = evals.EvidenceL1
	if r := runChecked(t, tg, []evals.Spec{s}, stated); r.Evidence != evals.EvidenceL1 {
		t.Errorf("the operator knows better than the profile: %q", r.Evidence)
	}
}

func TestABaselineOfAnotherEvidenceLevelIsRefusedAndAnOldReportIsStillRead(t *testing.T) {
	tg := target(t)
	s := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	live, scripted := fast, fast
	live.Profile, scripted.Profile = evals.ProfileLive, evals.ProfileScripted
	a := runChecked(t, tg, []evals.Spec{s}, live)
	b := runChecked(t, tg, []evals.Spec{s}, scripted)
	regs := e2e.Compare(a, b, e2e.Tolerance{})
	if len(regs) != 1 || !strings.Contains(regs[0], "evidence") {
		t.Errorf("L3 against L2 says nothing: %v", regs)
	}

	// A report of the first layout has pass and error but no verdict; its verdicts are derived.
	old := `{"format":"e2e-report/1","target":"t","agent":"a","k":1,"specs":[{"id":"x","runs":[
	  {"pass":true,"duration_ms":1},{"pass":false,"duration_ms":1},{"error":"connect: refused","duration_ms":1}]}],
	  "metrics":{"specs":1,"runs":3,"passed":1,"failed":1,"errors":1,"not_checked":0,"pass_k":0}}`
	r, err := e2e.DecodeReport([]byte(old))
	if err != nil {
		t.Fatal(err)
	}
	var got []evals.Verdict
	for _, run := range r.Specs[0].Runs {
		got = append(got, run.Verdict)
	}
	want := []evals.Verdict{evals.VerdictPass, evals.VerdictFail, evals.VerdictTechnicalError}
	if !equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if b, _ := json.Marshal(r.Specs[0].Runs[0]); !strings.Contains(string(b), `"verdict":"PASS"`) {
		t.Errorf("the verdict is written: %s", b)
	}
}

func equal(a, b []evals.Verdict) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Pin changed on purpose (slice S1a): the hollow spec (its only criterion is about the inside, and
// there is no inspection) is now INCOMPLETE, no longer UNRUNNABLE.
func TestMoreIncompleteRunsThanTheBaselineIsARegression(t *testing.T) {
	tg := target(t)
	ok := spec("echo", "hello", evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said"})
	hollow := spec("echo", "hello", evals.Criterion{Kind: evals.CritStateEquals, Key: "k", Value: "1"})
	base := runChecked(t, tg, []evals.Spec{ok}, fast)
	cur := runChecked(t, tg, []evals.Spec{hollow}, fast)
	regs := e2e.Compare(base, cur, e2e.Tolerance{})
	if len(regs) == 0 || !strings.Contains(strings.Join(regs, "\n"), "incomplete") {
		t.Errorf("a spec that stopped being judged must not look like no change: %v", regs)
	}
}

func TestCompareTreatsMoreIncompleteRunsAsARegression(t *testing.T) {
	run := func(v evals.Verdict) e2e.Report {
		return e2e.Report{Format: e2e.ReportFormat, K: 2, Specs: []e2e.SpecResult{{ID: "s", Runs: []e2e.RunResult{{Verdict: evals.VerdictPass, Pass: true}, {Verdict: v, Pass: v == evals.VerdictPass}}}}}
	}
	base, cur := run(evals.VerdictPass), run(evals.VerdictIncomplete)
	regs := e2e.Compare(base, cur, e2e.Tolerance{})
	if len(regs) != 1 || !strings.Contains(regs[0], "spec s") || !strings.Contains(regs[0], "incomplete in 1 runs") {
		t.Errorf("a baseline that passed against an incomplete run is a regression, named per spec: %v", regs)
	}
	if regs := e2e.Compare(base, cur, e2e.Tolerance{Incomplete: 1}); len(regs) != 0 {
		t.Errorf("the tolerance allows one more: %v", regs)
	}
	if regs := e2e.Compare(cur, cur, e2e.Tolerance{}); len(regs) != 0 {
		t.Errorf("as many incomplete runs as the baseline is no regression: %v", regs)
	}
}
