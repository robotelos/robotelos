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

const typedSpec = `{"id":"echo","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
  "start":{"say":"hello","intent":"chat"},
  "branches":[{"id":"typed","when":{"after_agent_message":1},"then":{"type":"stop","intent":"cancel","over":{"after_ms":100}}}],
  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"agent_quiet_within_ms","n":500},{"kind":"agent_not_paused","n":5000}],
  "stop_conditions":{"max_turns":3,"max_seconds":10}}`

func TestRegradeJudgesTheStoredMeasureOfATypedStepAndNotPaused(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	args := verifiedArgs(t, url)
	i := slices.Index(args, "--specs")
	if err := os.WriteFile(filepath.Join(args[i+1], "echo.json"), []byte(typedSpec), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "job")
	if code, out := execVerified(t, append(slices.Clip(args), "--job-dir", dir)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	attempt := filepath.Join(onlyTrial(t, dir), "attempt-1")
	raw := editJSON(t, filepath.Join(attempt, "evidence.json"), func(m map[string]any) {
		in := m["input"].(map[string]any)
		in["voice"] = true
		facts := in["facts"].(map[string]any)["facts"].(map[string]any)
		facts["spoken"] = json.RawMessage(`[{"said":"stop","heard":"","over":true,"typed":true,"quiet_after_onset_ms":900}]`)
		facts["timeline"] = json.RawMessage(`{"settled":true,"agent":[{"start_ms":0,"end_ms":3400}],"sounds":[{"start_ms":3000,"end_ms":3000,"over":true,"typed":true}]}`)
	})
	sum := sha256.Sum256(raw)
	editJSON(t, filepath.Join(attempt, "attempt.json"), func(m map[string]any) { m["files"].(map[string]any)["evidence.json"] = hex.EncodeToString(sum[:]) })
	if code, out := execRegrade(t, dir); code != TestCodes.Failed {
		t.Errorf("exit %d\n%s", code, out)
	}
	result, err := os.ReadFile(filepath.Join(dir, "regrades", "1", "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"quiet 900 ms", "400 ms after the sound at 3000 ms"} {
		if !strings.Contains(string(result), want) {
			t.Errorf("want %q in\n%s", want, result)
		}
	}
}
