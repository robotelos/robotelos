// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stateSpecDir(t *testing.T, value string) string {
	t.Helper()
	dir := t.TempDir()
	body := `{"id":"state","version":1,"use_case":"state","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"state_equals","key":"goals","value":"` + value + `"}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func inspectServer(t *testing.T) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"conversation":"c","counts":{"goals":1}}`))
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

// With --inspect-url the state of the system is judged: a goal that is there passes, one that is
// not fails the check. Without it the criterion is reported as not checked and the run is INCOMPLETE.
func TestTheInspectionOfTheTargetMakesStateCriteriaJudgeable(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms"}

	code, out := exec(t, append(common, "--specs", stateSpecDir(t, "1"), "--inspect-url", inspectServer(t))...)
	if code != 0 || !strings.Contains(out, "0 criteria not checked") {
		t.Errorf("a state that is as the spec says passes: exit %d\n%s", code, out)
	}
	code, out = exec(t, append(common, "--specs", stateSpecDir(t, "2"), "--inspect-url", inspectServer(t))...)
	if code != 1 || !strings.Contains(out, "state_equals") {
		t.Errorf("a state that differs fails the check and names the criterion: exit %d\n%s", code, out)
	}
	code, out = exec(t, append(common, "--specs", stateSpecDir(t, "2"))...)
	if code != 1 || !strings.Contains(out, "1 criteria not checked") || !strings.Contains(out, "INCOMPLETE") {
		t.Errorf("without the inspection a required state criterion is not checked and the run is INCOMPLETE (slice S1a; it used to exit 0): exit %d\n%s", code, out)
	}
	if code, out := exec(t, append(common, "--specs", stateSpecDir(t, "1"), "--inspect-url", "ftp://x")...); code != 2 || !strings.Contains(out, "--inspect-url") {
		t.Errorf("a bad address is a usage mistake: exit %d\n%s", code, out)
	}
}
