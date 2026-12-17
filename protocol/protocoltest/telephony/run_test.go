// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

// testRun passes the profile "proxy" of testCatalog in a restricted environment.
func testRun() Run {
	run := NewRun(3, Standalone, RunInfo{
		Commit:        strings.Repeat("a", 40),
		ProgramSHA256: "sha256:" + strings.Repeat("b", 64),
		Driver:        "driver-1",
		Fixture:       "fixture-1",
	})
	run.Cases["forward"] = Result{Outcome: Pass}
	run.Cases["reject"] = Result{Outcome: Fail, Observation: "passes-on"}
	run.Cases["options"] = Result{Outcome: Pass}
	run.Cases["hints"] = Result{Outcome: Pass}
	return run
}

// labRun is the same run, made in the IMS lab.
func labRun() Run {
	run := testRun()
	run.Environment = IMSLab
	run.IMSRun = &IMSRun{
		Core:             "core-1",
		CoreCommit:       strings.Repeat("c", 40),
		LabSourcesSHA256: "sha256:" + strings.Repeat("d", 64),
	}
	return run
}

func TestReadRunKeepsAValidRun(t *testing.T) {
	run := testRun()
	run.Cases["options"] = Result{Outcome: Open, Reason: "not explained yet"}
	run.Cases["hints"] = Result{Outcome: Blocked, Reason: "no second host"}
	want := encode(t, run)
	got, err := ReadRun(strings.NewReader(want))
	if err != nil || encode(t, got) != want {
		t.Fatalf("ReadRun = %+v, %v", got, err)
	}
}

// Each broken run is refused by the reader and by GradeProfile, which can get a
// run that no reader has seen.
func TestInvalidRunIsRefused(t *testing.T) {
	set := func(id string, result Result) func(*Run) {
		return func(r *Run) { r.Cases[id] = result }
	}
	for _, test := range []struct {
		name   string
		change func(*Run)
		want   string
	}{
		{"version", func(r *Run) { r.Version = 3 }, "unsupported version 3"},
		{"catalog", func(r *Run) { r.Catalog = 0 }, "catalog version must be a positive number"},
		{"environment", func(r *Run) { r.Environment = "laptop" }, `unknown environment "laptop"`},
		{"short commit", func(r *Run) { r.Info.Commit = "abc" }, `invalid commit "abc"`},
		{"upper-case commit", func(r *Run) { r.Info.Commit = strings.Repeat("A", 40) }, "invalid commit"},
		{"commit with 41 digits", func(r *Run) { r.Info.Commit += "a" }, "invalid commit"},
		{"commit with line end", func(r *Run) { r.Info.Commit += "\n" }, "invalid commit"},
		{"digest with 63 digits", func(r *Run) { r.Info.ProgramSHA256 = "sha256:" + strings.Repeat("b", 63) }, "invalid program_sha256"},
		{"digest with 65 digits", func(r *Run) { r.Info.ProgramSHA256 += "b" }, "invalid program_sha256"},
		{"upper-case digest", func(r *Run) { r.Info.ProgramSHA256 = "sha256:" + strings.Repeat("B", 64) }, "invalid program_sha256"},
		{"digest with line end", func(r *Run) { r.Info.ProgramSHA256 += "\n" }, "invalid program_sha256"},
		{"digest after other text", func(r *Run) { r.Info.ProgramSHA256 = "x" + r.Info.ProgramSHA256 }, "invalid program_sha256"},
		{"digest without prefix", func(r *Run) { r.Info.ProgramSHA256 = strings.Repeat("b", 64) }, "invalid program_sha256"},
		{"driver", func(r *Run) { r.Info.Driver = "Driver" }, `invalid driver "Driver"`},
		{"fixture", func(r *Run) { r.Info.Fixture = "a b" }, `invalid fixture "a b"`},
		{"case id", set("For", Result{Outcome: Pass}), `invalid case id "For"`},
		{"outcome", set("forward", Result{Outcome: "skipped"}), `case "forward" has the unknown outcome "skipped"`},
		{"outcome in upper case", set("forward", Result{Outcome: "Pass"}), `case "forward" has the unknown outcome "Pass"`},
		{"pass with observation", set("forward", Result{Outcome: Pass, Observation: "x"}), `case "forward" has the outcome "pass" and must not have an observation`},
		{"pass with reason", set("forward", Result{Outcome: Pass, Reason: "x"}), `case "forward" has the outcome "pass" and must not have a reason`},
		{"fail with reason", set("forward", Result{Outcome: Fail, Observation: "x", Reason: "x"}), `case "forward" has the outcome "fail" and must not have a reason`},
		{"fail without observation", set("forward", Result{Outcome: Fail}), `case "forward" has the invalid observation ""`},
		{"fail with bad observation", set("forward", Result{Outcome: Fail, Observation: "a b"}), `case "forward" has the invalid observation "a b"`},
		{"open with observation", set("forward", Result{Outcome: Open, Observation: "x", Reason: "x"}), `case "forward" has the outcome "open" and must not have an observation`},
		{"open without reason", set("forward", Result{Outcome: Open}), `case "forward" has the invalid reason ""`},
		{"blocked with observation", set("forward", Result{Outcome: Blocked, Observation: "x", Reason: "x"}), `case "forward" has the outcome "blocked" and must not have an observation`},
		{"blocked without reason", set("forward", Result{Outcome: Blocked}), `case "forward" has the invalid reason ""`},
		{"blank reason", set("forward", Result{Outcome: Blocked, Reason: "  "}), `case "forward" has the invalid reason "  "`},
		{"long reason", set("forward", Result{Outcome: Blocked, Reason: strings.Repeat("a", 201)}), `case "forward" has the invalid reason`},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := testRun()
			test.change(&run)
			_, err := ReadRun(strings.NewReader(encode(t, run)))
			wantError(t, err, test.want)
			_, err = GradeProfile(run, testCatalog(), "proxy")
			wantError(t, err, test.want)
		})
	}
}

func TestIMSRunBelongsToTheEnvironment(t *testing.T) {
	in := func(environment Environment) func(*Run) {
		return func(r *Run) { r.Environment = environment }
	}
	for _, test := range []struct {
		name   string
		change func(*Run)
		want   string // empty for a valid run
	}{
		{"lab", func(*Run) {}, ""},
		{"operator", in(Operator), ""},
		{"operator without it", func(r *Run) { r.Environment, r.IMSRun = Operator, nil }, ""},
		{"lab without it", func(r *Run) { r.IMSRun = nil }, `environment "ims-lab" needs ims_run`},
		{"standalone", in(Standalone), `environment "standalone" must not have ims_run`},
		{"native lab", in(NativeLab), `environment "native-lab" must not have ims_run`},
		{"core", func(r *Run) { r.IMSRun.Core = "Core 1" }, `invalid ims_run core "Core 1"`},
		{"latest", func(r *Run) { r.IMSRun.CoreCommit = "latest" }, `invalid ims_run core_commit "latest"`},
		{"version", func(r *Run) { r.IMSRun.CoreCommit = "6.1.2" }, `invalid ims_run core_commit "6.1.2"`},
		{"short commit", func(r *Run) { r.IMSRun.CoreCommit = "ccccccc" }, `invalid ims_run core_commit "ccccccc"`},
		{"digest", func(r *Run) { r.IMSRun.LabSourcesSHA256 = strings.Repeat("d", 64) }, "invalid ims_run lab_sources_sha256"},
		{"operator with a wrong one", func(r *Run) { r.Environment, r.IMSRun.CoreCommit = Operator, "latest" }, `invalid ims_run core_commit "latest"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := labRun()
			test.change(&run)
			got, err := ReadRun(strings.NewReader(encode(t, run)))
			if test.want != "" {
				wantError(t, err, test.want)
				_, err = GradeProfile(run, testCatalog(), "proxy")
				wantError(t, err, test.want)
				return
			}
			if err != nil || encode(t, got) != encode(t, run) {
				t.Errorf("ReadRun = %+v, %v", got, err)
			}
		})
	}
}

// In memory a missing commit or digest is an empty string and missing cases are nil.
func TestGradeProfileRefusesAnIncompleteRun(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Run)
		want   string
	}{
		{"no commit", func(r *Run) { r.Info.Commit = "" }, `invalid commit ""`},
		{"no digest", func(r *Run) { r.Info.ProgramSHA256 = "" }, `invalid program_sha256 ""`},
		{"no cases", func(r *Run) { r.Cases = nil }, "cases are missing"},
		{"empty ims_run", func(r *Run) { r.Environment, r.IMSRun = IMSLab, &IMSRun{} }, `invalid ims_run core ""`},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := testRun()
			test.change(&run)
			_, err := GradeProfile(run, testCatalog(), "proxy")
			wantError(t, err, test.want)
		})
	}
}

func TestReadRunIsStrict(t *testing.T) {
	valid := encode(t, testRun())
	// The object around the arrays is one more level.
	deep := func(arrays int) string {
		return strings.Replace(valid, `"cases"`, `"x":`+strings.Repeat("[", arrays)+strings.Repeat("]", arrays)+`,"cases"`, 1)
	}
	// Written in two parts so that the file holds a backslash and not the letter f.
	escaped := strings.Replace(valid, `"forward"`, `"`+"\\"+`u0066orward":{"outcome":"pass"},"forward"`, 1)
	if !strings.Contains(escaped, "{\"\\u0066orward\":") {
		t.Fatalf("the input has no escaped key: %s", escaped)
	}
	withoutCases, _, _ := strings.Cut(valid, `,"cases"`)
	for _, test := range []struct{ name, raw, want string }{
		{"empty", "", "read telephony run: decode JSON: EOF"},
		{"cut off", valid[:len(valid)-1], "decode JSON"},
		{"not an object", "7", "cannot unmarshal number"},
		{"unknown field", strings.Replace(valid, `"cases"`, `"raw_audio":"x","cases"`, 1), `unknown field "raw_audio"`},
		{"cases twice with other case", strings.Replace(valid, `"cases"`, `"Cases":{"forward":{"outcome":"pass"}},"cases"`, 1), `duplicate key "cases"`},
		{"the same case twice", strings.Replace(valid, `"forward"`, `"forward":{"outcome":"fail","observation":"x"},"forward"`, 1), `duplicate key "forward"`},
		{"escaped key", escaped, `duplicate key "forward"`},
		{"key that only folding makes equal", strings.Replace(valid, `"cases"`, "\"ca\u017fes\":{},\"cases\"", 1), `duplicate key "cases"`},
		{"outcome twice", strings.Replace(valid, `"outcome":"fail"`, `"outcome":"fail","OUTCOME":"pass"`, 1), `duplicate key "OUTCOME"`},
		{"no commit", strings.Replace(valid, `"commit":"`+strings.Repeat("a", 40)+`",`, "", 1), `invalid commit ""`},
		{"no cases", withoutCases + "}", "cases are missing"},
		{"null", strings.Replace(valid, `{"outcome":"pass"}`, "null", 1), "null and empty strings are not allowed"},
		{"empty field of another outcome", strings.Replace(valid, `{"outcome":"pass"}`, `{"outcome":"pass","reason":""}`, 1), "null and empty strings are not allowed"},
		{"8 levels", deep(7), `unknown field "x"`},
		{"9 levels", deep(8), "nested deeper than 8 levels"},
		{"trailing data", valid + " {}", "trailing data after the JSON object"},
		{"trailing brace", valid + "}", "trailing data after the JSON object"},
		{"too large", valid + strings.Repeat(" ", 64<<10), "input exceeds 65536 bytes"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := ReadRun(strings.NewReader(test.raw))
			wantError(t, err, test.want)
		})
	}
	if _, err := ReadRun(strings.NewReader(valid + strings.Repeat(" ", 64<<10-len(valid)))); err != nil {
		t.Errorf("a run of exactly 64 KiB is refused: %v", err)
	}
	broken := errors.New("disk error")
	if _, err := ReadRun(iotest.ErrReader(broken)); !errors.Is(err, broken) {
		t.Errorf("error = %v, want the error of the reader", err)
	}
}

func TestReadersRefuseTheOtherVersion(t *testing.T) {
	_, err := ReadRun(strings.NewReader(encode(t, NewEvidence(SIPLab))))
	wantError(t, err, `unknown field "profile"`)
	_, err = Read(strings.NewReader(encode(t, testRun())))
	wantError(t, err, `unknown field "catalog"`)
}

func TestRecordNeverImprovesACase(t *testing.T) {
	pass := Result{Outcome: Pass}
	failA := Result{Outcome: Fail, Observation: "a"}
	failB := Result{Outcome: Fail, Observation: "b"}
	conflict := Result{Outcome: Fail, Observation: "conflicting-records"}
	openA := Result{Outcome: Open, Reason: "a"}
	openB := Result{Outcome: Open, Reason: "b"}
	blockedA := Result{Outcome: Blocked, Reason: "a"}
	blockedB := Result{Outcome: Blocked, Reason: "b"}
	for _, test := range []struct {
		name         string
		first, other Result
		want         Result
	}{
		{"pass and pass", pass, pass, pass},
		{"same fail", failA, failA, failA},
		{"same open", openA, openA, openA},
		{"two fails", failA, failB, conflict},
		{"pass and fail", pass, failA, conflict},
		{"fail and open", failA, openA, conflict},
		{"fail and blocked", failA, blockedA, conflict},
		{"conflict and fail", conflict, failA, conflict},
		{"open and blocked", openA, blockedB, openA},
		{"open and pass", openA, pass, openA},
		{"blocked and pass", blockedA, pass, blockedA},
		{"two opens", openA, openB, Result{Outcome: Open, Reason: "conflicting records"}},
		{"two blocked", blockedA, blockedB, Result{Outcome: Blocked, Reason: "conflicting records"}},
	} {
		for _, order := range [][2]Result{{test.first, test.other}, {test.other, test.first}} {
			run := NewRun(3, Standalone, RunInfo{})
			for _, result := range order {
				if err := run.Record("forward", result); err != nil {
					t.Fatal(err)
				}
			}
			if got := run.Cases["forward"]; got != test.want {
				t.Errorf("%s: %+v gives %+v, want %+v", test.name, order, got, test.want)
			}
		}
	}
}

func TestRecordRefusesInvalidValues(t *testing.T) {
	run := NewRun(3, Standalone, RunInfo{})
	wantError(t, run.Record("For", Result{Outcome: Pass}), `invalid case id "For"`)
	wantError(t, run.Record("forward", Result{Outcome: "skipped"}), `unknown outcome "skipped"`)
	if len(run.Cases) != 0 {
		t.Errorf("a refused result was stored: %+v", run.Cases)
	}
	run.Cases["forward"] = Result{Outcome: "skipped"}
	wantError(t, run.Record("forward", Result{Outcome: Pass}), "stored telephony result")
}

func TestRecordWorksOnAZeroRun(t *testing.T) {
	var run Run
	if err := run.Record("forward", Result{Outcome: Pass}); err != nil || run.Cases["forward"].Outcome != Pass {
		t.Fatalf("cases = %+v, %v", run.Cases, err)
	}
}
