// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// A spec whose only criterion needs the inside of the system cannot be judged from outside: the
// run proves nothing, so the check is not green. Pin changed on purpose (slice S1a): the verdict is
// INCOMPLETE (a required criterion was not judged), no longer UNRUNNABLE.
func TestAnIncompleteRunFailsTheCommand(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	dir := t.TempDir()
	body := `{"id":"hollow","version":1,"use_case":"hollow","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"state_equals","key":"goals","value":"1"}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "hollow.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", dir)
	if code != 1 || !strings.Contains(out, "INCOMPLETE") || !strings.Contains(out, "1 incomplete") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestTheReportNamesItsEvidenceLevelAndAStatedLevelIsKept(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	out := filepath.Join(t.TempDir(), "r.json")
	code, text := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "nothing-said"),
		"--profile", "live", "--out", out)
	if code != 0 || !strings.Contains(text, "L3") {
		t.Errorf("a live profile is L3, shown in the report: exit %d\n%s", code, text)
	}
	raw, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(raw), `"evidence": "L3"`) || !strings.Contains(string(raw), `"verdict": "PASS"`) {
		t.Errorf("%v\n%s", err, raw)
	}
	_, text = exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "nothing-said"), "--evidence", "L1")
	if !strings.Contains(text, "L1") {
		t.Errorf("a stated level wins:\n%s", text)
	}
	if code, text := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--specs", specDir(t, "x"), "--evidence", "L9"); code != 2 || !strings.Contains(text, "--evidence") {
		t.Errorf("an unknown level is a usage mistake: exit %d\n%s", code, text)
	}
}

func TestTheWorstVerdictOfASpecIsShownAndAnUnknownOneIsNeverAPass(t *testing.T) {
	order := []evals.Verdict{evals.VerdictPass, evals.VerdictIncomplete, evals.VerdictUnrunnable, evals.VerdictFail, evals.VerdictTechnicalError, "SOMETHING_NEW"}
	for i := range order {
		for j := range order {
			want := order[max(i, j)]
			if got := worse(order[i], order[j]); got != want {
				t.Errorf("worse(%s, %s) = %s, want %s", order[i], order[j], got, want)
			}
		}
	}
	if got := worse(evals.VerdictPass, "SOMETHING_NEW"); got == evals.VerdictPass {
		t.Error("an unknown verdict must not rank as a pass")
	}
	for v, want := range map[evals.Verdict]string{evals.VerdictIncomplete: "INCOMPLETE", evals.VerdictTechnicalError: "ERROR", evals.VerdictPass: "PASS"} {
		if got := label(v); got != want {
			t.Errorf("label(%s) = %q, want %q", v, got, want)
		}
	}
}

func TestTheToleranceOfIncompleteRunsIsAFlag(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms"}
	dir := t.TempDir()
	pass := filepath.Join(dir, "pass.json")
	if code, out := exec(t, append(common, "--specs", specDir(t, "nothing-said"), "--out", pass)...); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	hollow := t.TempDir()
	body := `{"id":"echo","version":1,"use_case":"hollow","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"state_equals","key":"goals","value":"1"}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(hollow, "hollow.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := exec(t, append(common, "--specs", hollow, "--baseline", pass)...)
	if code != 1 || !strings.Contains(out, "REGRESSION") || !strings.Contains(out, "incomplete") {
		t.Errorf("a baseline that passed against an incomplete run: exit %d\n%s", code, out)
	}
	code, out = exec(t, append(common, "--specs", hollow, "--baseline", pass, "--tol-incomplete", "1")...)
	if code != 0 || !strings.Contains(out, "no regression") {
		t.Errorf("the tolerance lets it by: exit %d\n%s", code, out)
	}
}

func TestTheReportShowsNotApplicableBesideNotChecked(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	dir := t.TempDir()
	body := `{"id":"words","version":1,"use_case":"words","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"agent_said","value":"exactly this","profile":"scripted"}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "words.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", dir, "--profile", "live")
	if code != 0 || !strings.Contains(out, "0 criteria not checked, 1 not applicable") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
