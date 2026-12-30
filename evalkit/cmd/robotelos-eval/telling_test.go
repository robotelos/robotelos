// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
)

// The telling target measures every arm and writes what each said.
func TestTheTellingTargetComparesTheArms(t *testing.T) {
	var ans atomic.Value
	ans.Store(chat)
	out := filepath.Join(t.TempDir(), "telling.json")
	args := []string{"telling", "--url", server(t, &ans), "--model", "fake", "--data", dataset(t, "telling.json"), "--known", dataset(t, "narrator-proactive.json"), "--set", "held"}
	code, stdout, stderr := execEnv(t, nil, append(slices.Clone(args), "--out", out)...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"today  unknown right", "own    unknown right", "roles  unknown right", "prompt narrator-telling@", "roles tell an unknown source better than today: " + evalkit.TermsNotJudged} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%.1500s", want, stdout)
		}
	}
	if raw, err := os.ReadFile(out); err != nil || !strings.Contains(string(raw), evalkit.TellingReportFormat) {
		t.Errorf("the report: %v", err)
	}
	for name, bad := range map[string][]string{
		"no such arm":    {"--arms", "graph"},
		"an arm twice":   {"--arms", "own,own"},
		"no arm":         {"--arms", ""},
		"no such set":    {"--set", "all"},
		"no file":        {"--data", out + ".no"},
		"another file":   {"--data", out},
		"no known cases": {"--known", out + ".no"},
		"other cases":    {"--known", out},
		"no place":       {"--out", filepath.Join(out, "x")},
	} {
		if code, _, stderr := execEnv(t, nil, append(slices.Clone(args), bad...)...); code != 2 || stderr == "" {
			t.Errorf("%s ends with %d: %s", name, code, stderr)
		}
	}
}
