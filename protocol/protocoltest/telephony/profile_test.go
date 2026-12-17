// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// summary prints the status and every list that is not empty.
func summary(v ProfileVerdict) string {
	var blockers []string
	for _, deviation := range v.FullProfileBlockedBy {
		blockers = append(blockers, deviation.Case)
	}
	parts := []string{string(v.Status())}
	for _, list := range []struct {
		name string
		ids  []string
	}{
		{"pass", v.Pass},
		{"fail", v.Fail},
		{"open", v.Open},
		{"blocked", v.Blocked},
		{"missing", v.Missing},
		{"stale", v.StaleDeviations},
		{"unverified", v.Unverified},
		{"blockers", blockers},
	} {
		if len(list.ids) > 0 {
			parts = append(parts, fmt.Sprintf("%s=%s", list.name, strings.Join(list.ids, ",")))
		}
	}
	return strings.Join(parts, " ")
}

func TestGradeProfile(t *testing.T) {
	type change func(*testing.T, *Run, *Catalog)
	set := func(id string, results ...Result) change {
		return func(t *testing.T, r *Run, _ *Catalog) {
			t.Helper()
			delete(r.Cases, id)
			for _, result := range results {
				if err := r.Record(id, result); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	in := func(environment Environment) change {
		return func(_ *testing.T, r *Run, _ *Catalog) {
			r.Environment = environment
			if environment == IMSLab {
				r.IMSRun = labRun().IMSRun
			}
		}
	}
	unverified := func(index int) change {
		return func(_ *testing.T, _ *Run, c *Catalog) { c.Cases[index].Source = "new-doc" }
	}
	noDeviation := func(_ *testing.T, _ *Run, c *Catalog) { c.Deviations = nil }
	noResults := func(_ *testing.T, r *Run, _ *Catalog) { clear(r.Cases) }
	pass := Result{Outcome: Pass}
	known := Result{Outcome: Fail, Observation: "passes-on"}
	other := Result{Outcome: Fail, Observation: "no-answer"}
	open := Result{Outcome: Open, Reason: "not explained"}
	blocked := Result{Outcome: Blocked, Reason: "no host"}

	for _, test := range []struct {
		name    string
		changes []change
		want    string
	}{
		{"known deviation", nil, "pass pass=forward,hints,options fail=reject blockers=reject"},
		{"known deviation in another lab", []change{in(IMSLab)}, "pass pass=forward,hints,options fail=reject blockers=reject"},
		{"all pass without deviation", []change{noDeviation, set("reject", pass)}, "pass pass=forward,hints,options,reject"},
		{"operator, all pass", []change{in(Operator), noDeviation, set("reject", pass)}, "pass pass=forward,hints,options,reject"},
		{"operator, known deviation", []change{in(Operator)}, "failed pass=forward,hints,options fail=reject"},
		{"operator, stale deviation", []change{in(Operator), set("reject", pass)}, "failed pass=forward,hints,options,reject stale=reject"},
		{"stale deviation", []change{set("reject", pass)}, "failed pass=forward,hints,options,reject stale=reject"},
		{"other observation", []change{set("reject", other)}, "failed pass=forward,hints,options fail=reject"},
		{"known and other fail", []change{set("reject", known, other)}, "failed pass=forward,hints,options fail=reject"},
		{"pass and known fail", []change{set("reject", pass, known)}, "failed pass=forward,hints,options fail=reject"},
		{"known fail and open", []change{set("reject", known, open)}, "failed pass=forward,hints,options fail=reject"},
		{"known fail recorded twice", []change{set("reject", known, known)}, "pass pass=forward,hints,options fail=reject blockers=reject"},
		{"case with deviation is open", []change{set("reject", open)}, "incomplete pass=forward,hints,options open=reject"},
		{"case with deviation is blocked", []change{set("reject", blocked)}, "incomplete pass=forward,hints,options blocked=reject"},
		{"case with deviation is missing", []change{set("reject")}, "incomplete pass=forward,hints,options missing=reject"},
		{"mandatory fail without deviation", []change{set("forward", known)}, "failed pass=hints,options fail=forward,reject blockers=reject"},
		{"mandatory open", []change{set("forward", open)}, "incomplete pass=hints,options fail=reject open=forward blockers=reject"},
		{"mandatory blocked", []change{set("forward", blocked)}, "incomplete pass=hints,options fail=reject blocked=forward blockers=reject"},
		{"mandatory missing", []change{set("forward")}, "incomplete pass=hints,options fail=reject missing=forward blockers=reject"},
		{"recommended fail", []change{set("options", other)}, "failed pass=forward,hints fail=options,reject blockers=reject"},
		{"optional fail", []change{set("hints", other)}, "failed pass=forward,options fail=hints,reject blockers=reject"},
		{"recommended open", []change{set("options", open)}, "incomplete pass=forward,hints fail=reject open=options blockers=reject"},
		{"optional open", []change{set("hints", open)}, "incomplete pass=forward,options fail=reject open=hints blockers=reject"},
		{"known fail in one case, open in another", []change{set("reject", other), set("forward", open)}, "failed pass=hints,options fail=reject open=forward"},
		{"recommended blocked, optional missing", []change{set("options", blocked), set("hints")}, "pass pass=forward fail=reject blocked=options missing=hints blockers=reject"},
		{"unverified mandatory pass", []change{unverified(0)}, "incomplete pass=forward,hints,options fail=reject unverified=forward blockers=reject"},
		{"unverified mandatory missing", []change{unverified(0), set("forward")}, "incomplete pass=hints,options fail=reject missing=forward unverified=forward blockers=reject"},
		{"unverified tolerated fail", []change{unverified(1)}, "incomplete pass=forward,hints,options fail=reject unverified=reject blockers=reject"},
		{"unverified recommended pass", []change{unverified(2)}, "incomplete pass=forward,hints,options fail=reject unverified=options blockers=reject"},
		{"unverified optional pass", []change{unverified(3)}, "incomplete pass=forward,hints,options fail=reject unverified=hints blockers=reject"},
		{"unverified optional fail", []change{unverified(3), set("hints", other)}, "failed pass=forward,options fail=hints,reject unverified=hints blockers=reject"},
		{"unverified optional missing", []change{unverified(3), set("hints")}, "incomplete pass=forward,options fail=reject missing=hints unverified=hints blockers=reject"},
		{"unverified case of another profile", []change{unverified(4)}, "pass pass=forward,hints,options fail=reject blockers=reject"},
		{"failed beats incomplete", []change{unverified(0), set("options", other), set("forward")}, "failed pass=hints fail=options,reject missing=forward unverified=forward blockers=reject"},
		{"result of another profile", []change{set("audio", other)}, "pass pass=forward,hints,options fail=reject blockers=reject"},
		{"no results", []change{noResults}, "incomplete missing=forward,hints,options,reject"},
	} {
		t.Run(test.name, func(t *testing.T) {
			run, catalog := testRun(), testCatalog()
			for _, change := range test.changes {
				change(t, &run, &catalog)
			}
			got, err := GradeProfile(run, catalog, "proxy")
			if err != nil {
				t.Fatal(err)
			}
			if summary(got) != test.want {
				t.Errorf("got  %s\nwant %s", summary(got), test.want)
			}
			if got.Passed() != strings.HasPrefix(test.want, "pass ") {
				t.Errorf("passed = %t with status %q", got.Passed(), got.Status())
			}
			if (len(got.IncompleteBecause) > 0) != (got.Status() == StatusIncomplete) {
				t.Errorf("incomplete because %q with status %q", got.IncompleteBecause, got.Status())
			}
			if got.Restricted != (run.Environment != Operator) {
				t.Errorf("restricted = %t in %q", got.Restricted, run.Environment)
			}
		})
	}
}

func TestVerdictSaysWhyItIsIncomplete(t *testing.T) {
	open := Result{Outcome: Open, Reason: "not explained"}
	blocked := Result{Outcome: Blocked, Reason: "no host"}
	fail := Result{Outcome: Fail, Observation: "no-answer"}
	for _, test := range []struct {
		name    string
		results map[string]Result // without an outcome the case is missing
		source  string            // of the case "forward"
		status  Status
		want    string
	}{
		{"nothing is wrong", nil, "read-doc", StatusPass, ""},
		{"open", map[string]Result{"forward": open}, "read-doc", StatusIncomplete, "open"},
		{"recommended case open", map[string]Result{"options": open}, "read-doc", StatusIncomplete, "open"},
		{"blocked", map[string]Result{"forward": blocked}, "read-doc", StatusIncomplete, "blocked"},
		{"missing", map[string]Result{"forward": {}}, "read-doc", StatusIncomplete, "missing"},
		{"unverified", nil, "new-doc", StatusIncomplete, "unverified"},
		{"open and missing", map[string]Result{"forward": {}, "reject": open}, "read-doc", StatusIncomplete, "open,missing"},
		{"open, optional case missing", map[string]Result{"forward": open, "hints": {}}, "read-doc", StatusIncomplete, "open"},
		{"two open", map[string]Result{"forward": open, "reject": open}, "read-doc", StatusIncomplete, "open"},
		{"all", map[string]Result{"forward": {}, "reject": blocked, "hints": open}, "new-doc", StatusIncomplete, "open,blocked,missing,unverified"},
		{"open and failed", map[string]Result{"forward": open, "reject": fail}, "read-doc", StatusFailed, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			run, catalog := testRun(), testCatalog()
			catalog.Cases[0].Source = test.source
			for id, result := range test.results {
				run.Cases[id] = result
				if result.Outcome == "" {
					delete(run.Cases, id)
				}
			}
			got, err := GradeProfile(run, catalog, "proxy")
			if err != nil {
				t.Fatal(err)
			}
			var reasons []string
			for _, reason := range got.IncompleteBecause {
				reasons = append(reasons, string(reason))
			}
			if got.Status() != test.status || strings.Join(reasons, ",") != test.want {
				t.Errorf("status %q because %q, want %q because %q", got.Status(), reasons, test.status, test.want)
			}
			if listed := strings.Contains(encode(t, got), `"incomplete_because":["`); listed != (test.want != "") {
				t.Errorf("JSON = %s", encode(t, got))
			}
		})
	}
}

func TestGradeProfileRefusesARunThatDoesNotBelong(t *testing.T) {
	for _, test := range []struct {
		name    string
		profile string
		change  func(*Run)
		want    string
	}{
		{"newer catalog", "proxy", func(r *Run) { r.Catalog = 4 }, "run is for catalog version 4, not 3"},
		{"older catalog", "proxy", func(r *Run) { r.Catalog = 2 }, "run is for catalog version 2, not 3"},
		{"unknown case", "proxy", func(r *Run) { r.Cases["none"] = Result{Outcome: Pass} }, `run has the unknown case "none"`},
		{"unknown profile", "none", func(*Run) {}, `unknown profile "none"`},
		{"environment", "proxy", func(r *Run) { r.Environment = NativeLab }, `profile "proxy" does not allow the environment "native-lab"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := testRun()
			test.change(&run)
			verdict, err := GradeProfile(run, testCatalog(), test.profile)
			wantError(t, err, test.want)
			if verdict.Passed() || verdict.Status() == StatusPass {
				t.Error("an error comes with a passed verdict")
			}
		})
	}
}

func TestVerdictReportsTheDeviationAndTheDeclaredValues(t *testing.T) {
	run := testRun()
	got, err := GradeProfile(run, testCatalog(), "proxy")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"status":"pass","passed":true,"profile":"proxy","restricted":true,` +
		`"declared":{"environment":"standalone","commit":"` + run.Info.Commit + `","program_sha256":"` + run.Info.ProgramSHA256 +
		`","driver":"driver-1","fixture":"fixture-1"},` +
		`"full_profile_blocked_by":[{"case":"reject","clause":"16.3 item 5","issue":"example/repo#7","observation":"passes-on"}],` +
		`"pass":["forward","hints","options"],"fail":["reject"]}`
	if encode(t, got) != want {
		t.Errorf("got  %s\nwant %s", encode(t, got), want)
	}
}

func TestVerdictDeclaresTheIMSRun(t *testing.T) {
	got, err := GradeProfile(labRun(), testCatalog(), "proxy")
	if err != nil {
		t.Fatal(err)
	}
	want := `"fixture":"fixture-1","ims_run":{"core":"core-1","core_commit":"` + strings.Repeat("c", 40) +
		`","lab_sources_sha256":"sha256:` + strings.Repeat("d", 64) + `"}},`
	if raw := encode(t, got); !strings.Contains(raw, want) {
		t.Errorf("JSON = %s, want %s in it", raw, want)
	}
}

func TestVerdictWritesItsStatusInJSON(t *testing.T) {
	failed, incomplete := testRun(), testRun()
	failed.Cases["forward"] = Result{Outcome: Fail, Observation: "no-answer"}
	delete(incomplete.Cases, "forward")
	for want, run := range map[string]Run{
		`"status":"pass","passed":true`:        testRun(),
		`"status":"failed","passed":false`:     failed,
		`"status":"incomplete","passed":false`: incomplete,
	} {
		graded, err := GradeProfile(run, testCatalog(), "proxy")
		if err != nil {
			t.Fatal(err)
		}
		if raw := encode(t, graded); !strings.HasPrefix(raw, "{"+want+",") {
			t.Errorf("JSON = %s, want it to start with %s", raw, want)
		}
	}
}

func TestZeroVerdictIsIncomplete(t *testing.T) {
	var zero ProfileVerdict
	if zero.Status() != StatusIncomplete || zero.Passed() {
		t.Errorf("status = %q, passed = %t", zero.Status(), zero.Passed())
	}
	if raw := encode(t, zero); !strings.Contains(raw, `"status":"incomplete","passed":false`) {
		t.Errorf("JSON = %s", raw)
	}
}

// Only grading makes a verdict. A file that says "pass" must not become one.
func TestVerdictIsNeverReadBack(t *testing.T) {
	graded, err := GradeProfile(testRun(), testCatalog(), "proxy")
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		encode(t, graded),
		`{"status":"pass","passed":true}`,
		`{"status":"pass","passed":true,"fail":["forward"]}`,
		`{"status":"failed","passed":false,"fail":["forward"],"Status":"pass","PASSED":true}`,
		`{}`,
	} {
		verdict := graded
		wantError(t, json.Unmarshal([]byte(raw), &verdict), "cannot be read back")
		if verdict.Passed() || verdict.Status() != StatusIncomplete {
			t.Errorf("%s: status = %q after the refusal", raw, verdict.Status())
		}
	}
}
