// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLintLoadsPersonasAndSkipsTheirFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "personas"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeSpec(t, dir, "personas/rich.json", `{"name":"Rich","tone":"Direct","traits":["x"],"tts_voice":"v"}`)
	writeSpec(t, dir, "personas/talk.json", `{"name":"Talk","speech":{"fillers":["um"]}}`)
	writeSpec(t, dir, "a.json", specJSON("a", passCrit, `"persona_ref":"personas/talk.json",`))
	writeSpec(t, dir, "b.json", specJSON("b", passCrit, ""))
	clean, out := testRun(t, "test", "lint", dir)
	if !strings.Contains(out, "2 specs") || strings.Contains(out, "cannot be decoded") || strings.Contains(out, "note:") || strings.Contains(out, "persona_ref") {
		t.Fatalf("exit %d:\n%s", clean, out)
	}

	writeSpec(t, dir, "b.json", specJSON("b", passCrit, `"persona_ref":"personas/rich.json",`))
	code, out := testRun(t, "test", "lint", dir)
	if code != clean || !strings.Contains(out, "b.json: b: note: ") || !strings.Contains(out, "(tone, traits)") {
		t.Errorf("a note is not an issue: exit %d:\n%s", code, out)
	}
	writeSpec(t, dir, "b.json", specJSON("b", passCrit, `"persona_ref":"personas/rich.json","user":{"mode":"model","goal":"g"},`))
	if _, out = testRun(t, "test", "lint", dir); strings.Contains(out, "note:") {
		t.Errorf("a model plays it: %s", out)
	}
	for _, ref := range []string{"personas/none.json", "../x.json"} {
		writeSpec(t, dir, "b.json", specJSON("b", passCrit, `"persona_ref":"`+ref+`",`))
		if code, out = testRun(t, "test", "lint", dir); code != 1 || !strings.Contains(out, "b.json: b: all: persona_ref: ") {
			t.Errorf("%s: exit %d:\n%s", ref, code, out)
		}
	}
}
