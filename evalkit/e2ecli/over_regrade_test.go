// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const overSpec = `{"id":"echo","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
  "start":{"say":"hello","intent":"chat"},
  "branches":[{"id":"cut","when":{"after_agent_message":1},"then":{"say":"stop","intent":"cancel","over":{"after_ms":100}}}],
  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"agent_quiet_within_ms","n":500}],
  "stop_conditions":{"max_turns":3,"max_seconds":10}}`

func editJSON(t *testing.T, path string, edit func(map[string]any)) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	if raw, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return raw
}

// storeAsACall rewrites the stored evidence of the only trial as that of a voice run with the given spoken facts, with the
// digest the runner would have written. A job directory holds text runs only, so no run stores such evidence itself.
func storeAsACall(t *testing.T, dir, spoken string) {
	t.Helper()
	attempt := filepath.Join(onlyTrial(t, dir), "attempt-1")
	raw := editJSON(t, filepath.Join(attempt, "evidence.json"), func(m map[string]any) {
		in := m["input"].(map[string]any)
		in["voice"] = true
		in["facts"].(map[string]any)["facts"].(map[string]any)["spoken"] = json.RawMessage(spoken)
	})
	sum := sha256.Sum256(raw)
	editJSON(t, filepath.Join(attempt, "attempt.json"), func(m map[string]any) { m["files"].(map[string]any)["evidence.json"] = hex.EncodeToString(sum[:]) })
}

func TestRegradeAndDiffJudgeTheStoredFactsOfWhatWasSaidOverTheAgent(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	args := verifiedArgs(t, url)
	i := slices.Index(args, "--specs")
	if err := os.WriteFile(filepath.Join(args[i+1], "echo.json"), []byte(overSpec), 0o600); err != nil {
		t.Fatal(err)
	}
	graded := func(spoken string, wantCode int) (string, string) {
		dir := filepath.Join(t.TempDir(), "job")
		if code, out := execVerified(t, append(slices.Clip(args), "--job-dir", dir)...); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		storeAsACall(t, dir, spoken)
		code, out := execRegrade(t, dir)
		if code != wantCode {
			t.Errorf("%s: exit %d, want %d\n%s", spoken, code, wantCode, out)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "regrades", "1", "result.json"))
		if err != nil {
			t.Fatal(err)
		}
		return dir, string(raw)
	}
	quick, result := graded(`[{"said":"stop","heard":"stop","over":true,"quiet_after_onset_ms":300}]`, TestCodes.Pass)
	if !strings.Contains(result, `"kind": "agent_quiet_within_ms"`) || !strings.Contains(result, `"verdict": "PASS"`) {
		t.Errorf("quick:\n%s", result)
	}
	slow, result := graded(`[{"said":"stop","heard":"stop","over":true,"quiet_after_onset_ms":900}]`, TestCodes.Failed)
	if !strings.Contains(result, "900 ms") {
		t.Errorf("the stored time is not in the finding:\n%s", result)
	}
	if _, result := graded(`[{"said":"stop","heard":"stop","over":true}]`, TestCodes.Failed); !strings.Contains(result, "not measured") {
		t.Errorf("a missing time:\n%s", result)
	}
	if code, out := execDiff(t, quick, slow); code != TestCodes.Failed || !strings.Contains(out, "REGRESSION") {
		t.Errorf("diff: exit %d\n%s", code, out)
	}
	if code, out := execDiff(t, slow, slow); code != TestCodes.Pass {
		t.Errorf("diff of the same: exit %d\n%s", code, out)
	}
}
