// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
)

func writeFile(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// refSpecs is a directory with a model-played spec whose persona_ref is ref, and personas/own.json.
func refSpecs(t *testing.T, ref string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "played.json"), `{"id":"played","version":1,"use_case":"c","goal":"g","persona":{"name":"P","tone":"Direct"},"persona_ref":"`+ref+`",
	  "start":{"say":"hello","intent":"chat"},
	  "user":{"mode":"model","goal":"Book a table.","facts":[{"id":"party","about":"how many","value":"4"}]},
	  "success_criteria":[{"kind":"agent_said","value":"You said: we are 4"}],"stop_conditions":{"max_turns":4,"max_seconds":10}}`)
	writeFile(t, filepath.Join(dir, "personas", "own.json"), `{"name":"Own","tone":"Polite"}`)
	return dir
}

func refOf(t *testing.T, path string) e2e.PersonaRef {
	t.Helper()
	p, err := personas.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := e2e.PersonaRefOf(p)
	if err != nil {
		t.Fatal(err)
	}
	return *ref
}

func TestAJobRecordsThePersonaOfItsSpecAndResumeReadsItAgain(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	specs := refSpecs(t, "personas/own.json")
	dir := filepath.Join(t.TempDir(), "job")
	args := userArgs(t, url, ".", modelFlags("--job-dir", dir)...)
	f := &fakeUserModel{}
	t.Run("started from the folder of the specs", func(t *testing.T) {
		t.Chdir(specs)
		if code, out := f.run(t, args...); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
	})
	if len(f.systems) == 0 || !strings.Contains(f.systems[0], "Tone: Polite") || strings.Contains(f.systems[0], "Tone: Direct") {
		t.Fatalf("%q", f.systems)
	}
	got := jobOf(t, dir).Personas["played"]
	want := refOf(t, filepath.Join(specs, "personas", "own.json"))
	if got.Name != "Own" || got.Digest != want.Digest || !filepath.IsAbs(got.Path) || filepath.Base(got.Path) != "own.json" {
		t.Fatalf("%+v", got)
	}
	t.Chdir(t.TempDir())
	if code, out := f.resume(t, dir); code != 0 {
		t.Fatalf("resume elsewhere: exit %d:\n%s", code, out)
	}
	writeFile(t, got.Path, `{"name":"Own","tone":"Aggressive"}`)
	if code, out := f.resume(t, dir); code != 2 || !strings.Contains(out, "persona of spec played") {
		t.Errorf("a changed persona: exit %d:\n%s", code, out)
	}
}

func TestThePersonaFlagReplacesThePersonaOfEverySpec(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	specs := refSpecs(t, "personas/none.json") // the flag wins: the ref is not read
	given := writeFile(t, filepath.Join(t.TempDir(), "given.json"), `{"name":"Given","tone":"Aggressive"}`)
	other := writeFile(t, filepath.Join(t.TempDir(), "other.json"), `{"name":"Other"}`)
	run := func(file string) string {
		dir := filepath.Join(t.TempDir(), "job")
		f := &fakeUserModel{}
		if code, out := f.run(t, userArgs(t, url, specs, modelFlags("--job-dir", dir, "--user-seed", "1", "--persona", file)...)...); code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		if file == given && !strings.Contains(f.systems[0], "Tone: Aggressive") {
			t.Errorf("%q", f.systems[0])
		}
		return dir
	}
	dir := run(given)
	if p := jobOf(t, dir).Personas["played"]; p.Name != "Given" || p.Path != given {
		t.Fatalf("%+v", p)
	}
	f := &fakeUserModel{}
	for _, extra := range [][]string{nil, {"--persona", given}} {
		if code, out := f.resume(t, append([]string{dir}, extra...)...); code != 0 {
			t.Errorf("resume %v: exit %d:\n%s", extra, code, out)
		}
	}
	if code, out := f.resume(t, dir, "--persona", other); code != 2 || !strings.Contains(out, "persona") {
		t.Errorf("another file on resume: exit %d:\n%s", code, out)
	}
	var out strings.Builder
	if code := Diff(context.Background(), []string{dir, run(other)}, &out, &out, f.config("robotelos test diff")); code != 2 || !strings.Contains(out.String(), "persona of spec played differs") {
		t.Errorf("diff: exit %d:\n%s", code, out.String())
	}
}

func TestAPersonaIsRecordedWithoutAJobDirectory(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	given := writeFile(t, filepath.Join(t.TempDir(), "given.json"), `{"name":"Given"}`)
	report := filepath.Join(t.TempDir(), "r.json")
	if code, out := execVerified(t, verifiedArgs(t, url, "--persona", given, "--out", report)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	raw, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e2e.DecodeReport(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Specs[0].Runs[0].Persona; got == nil || *got != refOf(t, given) {
		t.Errorf("%+v", got)
	}
}

func TestAPersonaThatCannotBeUsedIsRefusedBeforeTheTargetIsContacted(t *testing.T) {
	const nowhere = "ws://127.0.0.1:1/v1/ws"
	good := writeFile(t, filepath.Join(t.TempDir(), "good.json"), `{"name":"Good"}`)
	bad := writeFile(t, filepath.Join(t.TempDir(), "bad.json"), `{"nom":"x"}`)
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"missing file":       {verifiedArgs(t, nowhere, "--persona", good+".none"), "open persona"},
		"bad file":           {verifiedArgs(t, nowhere, "--persona", bad), "PersonaSpec"},
		"empty flag":         {verifiedArgs(t, nowhere, "--persona="), "--persona needs"},
		"with a sweep":       {verifiedArgs(t, nowhere, "--persona", good, "--sweep"), "does not go with --sweep"},
		"missing ref":        {userArgs(t, nowhere, refSpecs(t, "personas/none.json")), "open persona"},
		"ref outside folder": {userArgs(t, nowhere, refSpecs(t, "own.json")), "personas/"},
		"ref with dots":      {userArgs(t, nowhere, refSpecs(t, "personas/../personas/own.json")), "personas/"},
	} {
		code, out := execVerified(t, tc.args...)
		if code != 2 || !strings.Contains(out, tc.want) {
			t.Errorf("%s: exit %d:\n%s", name, code, out)
		}
	}
	if code, out := exec(t, verifiedArgs(t, nowhere, "--persona", good)...); code != 2 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("robotelos-e2e: exit %d:\n%s", code, out)
	}
}

func TestASweepLeavesASpecWithAPersonaRefUnrunnable(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := specDir(t, "zzz")
	writeFile(t, filepath.Join(dir, "ref.json"), `{"id":"ref","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},"persona_ref":"personas/none.json",
	  "start":{"say":"hello","intent":"chat"},"success_criteria":[{"kind":"agent_messages_at_least","n":1}],"stop_conditions":{"max_turns":1,"max_seconds":10}}`)
	_, out := execVerified(t, append(verifiedArgs(t, url, "--sweep"), "--specs", dir)...)
	if !strings.Contains(out, "ref: UNRUNNABLE") || !strings.Contains(out, "persona_ref") {
		t.Errorf("%s", out)
	}
}
