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

const noiseSpec = `{"id":"echo","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
  "start":{"say":"hello","intent":"chat"},
  "branches":[{"id":"noise","when":{"after_agent_message":1},"then":{"noise_ms":500,"over":{"after_ms":100}}}],
  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"agent_paused_and_resumed","n":700},{"kind":"agent_spoke_at_least_ms","n":5000}],
  "stop_conditions":{"max_turns":3,"max_seconds":10}}`

func TestRegradeJudgesTheStoredTimelineOfACall(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	args := verifiedArgs(t, url)
	i := slices.Index(args, "--specs")
	if err := os.WriteFile(filepath.Join(args[i+1], "echo.json"), []byte(noiseSpec), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		timeline string
		code     int
		want     string
	}{
		"good":  {`{"settled":true,"agent":[{"start_ms":0,"end_ms":3400},{"start_ms":4000,"end_ms":7000}],"sounds":[{"start_ms":3000,"end_ms":3500,"over":true}]}`, TestCodes.Pass, `"verdict": "PASS"`},
		"short": {`{"settled":true,"agent":[{"start_ms":0,"end_ms":3400}],"sounds":[{"start_ms":3000,"end_ms":3500,"over":true}]}`, TestCodes.Failed, "3400 ms"},
		"none":  {`null`, TestCodes.Failed, "no timeline"},
	} {
		dir := filepath.Join(t.TempDir(), "job")
		if code, out := execVerified(t, append(slices.Clip(args), "--job-dir", dir)...); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		attempt := filepath.Join(onlyTrial(t, dir), "attempt-1")
		raw := editJSON(t, filepath.Join(attempt, "evidence.json"), func(m map[string]any) {
			in := m["input"].(map[string]any)
			in["voice"] = true
			in["facts"].(map[string]any)["facts"].(map[string]any)["timeline"] = json.RawMessage(tc.timeline)
		})
		sum := sha256.Sum256(raw)
		editJSON(t, filepath.Join(attempt, "attempt.json"), func(m map[string]any) { m["files"].(map[string]any)["evidence.json"] = hex.EncodeToString(sum[:]) })
		code, out := execRegrade(t, dir)
		if code != tc.code {
			t.Errorf("%s: exit %d, want %d\n%s", name, code, tc.code, out)
		}
		result, err := os.ReadFile(filepath.Join(dir, "regrades", "1", "result.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(result), `"kind": "agent_paused_and_resumed"`) || !strings.Contains(string(result), tc.want) {
			t.Errorf("%s: want %q in\n%s", name, tc.want, result)
		}
	}
}
