// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

func promptFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheJobRecordsTheBuiltInPrompt(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := filepath.Join(t.TempDir(), "job")
	f := &fakeUserModel{}
	if code, out := f.run(t, userArgs(t, url, mixedSpecs(t), modelFlags("--job-dir", dir)...)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	u := jobOf(t, dir).UserModel
	if u.PromptSource != "builtin" || u.PromptDigest != simuser.RulesDigest(simuser.BuiltinRules) || u.PromptFile != "" || u.PromptVersion != simuser.PromptVersion {
		t.Fatalf("%+v", u)
	}
	// A job with the built-in prompt takes no file on resume.
	for _, path := range []string{promptFile(t, "Mumble."), ""} {
		if code, out := f.resume(t, dir, "--user-prompt-file", path); code != 2 || (!strings.Contains(out, "prompt-file") && !strings.Contains(out, "prompt file")) {
			t.Errorf("resume with %q: exit %d:\n%s", path, code, out)
		}
	}
}

func TestAPromptFileGivesTheRulesOfAJob(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := filepath.Join(t.TempDir(), "job")
	path := promptFile(t, "\ufeffMumble a lot.\r\nNever hurry.\r\n")
	args := userArgs(t, url, mixedSpecs(t), modelFlags("--job-dir", dir, "--user-prompt-file", "rules.txt")...)
	t.Chdir(filepath.Dir(path))
	f := &fakeUserModel{}
	if code, out := f.run(t, args...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if !strings.HasPrefix(f.systems[0], "Mumble a lot.\nNever hurry.\n\nAnswer with the step only") {
		t.Errorf("%q", f.systems[0])
	}
	u := jobOf(t, dir).UserModel
	if u.PromptSource != "file" || u.PromptDigest != simuser.RulesDigest("Mumble a lot.\nNever hurry.\n") || !filepath.IsAbs(u.PromptFile) || filepath.Base(u.PromptFile) != "rules.txt" {
		t.Fatalf("%+v", u)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "job.json")); err != nil || strings.Contains(string(raw), "Mumble") {
		t.Errorf("the text is stored: %v\n%s", err, raw)
	}

	// Resume reads the recorded path, not the environment; the same path may be named.
	t.Chdir(t.TempDir())
	t.Setenv(envUserPrompt, promptFile(t, "Another."))
	for _, extra := range [][]string{nil, {"--user-prompt-file", u.PromptFile}, {"--user-prompt-file=" + u.PromptFile}} {
		g := &fakeUserModel{}
		if code, out := g.resume(t, append([]string{dir}, extra...)...); code != 0 || len(g.opened) != 1 {
			t.Errorf("resume %v: exit %d:\n%s", extra, code, out)
		}
	}
	// Another path is refused, even with the same text.
	if code, out := f.resume(t, dir, "--user-prompt-file", promptFile(t, "Mumble a lot.\nNever hurry.\n")); code != 2 || !strings.Contains(out, "the job has the user prompt file") {
		t.Errorf("another path: exit %d:\n%s", code, out)
	}
	if err := os.WriteFile(path, []byte("Shout."), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := f.resume(t, dir); code != 2 || !strings.Contains(out, "user prompt digest") {
		t.Errorf("changed text: exit %d:\n%s", code, out)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if code, out := f.resume(t, dir); code != 2 || !strings.Contains(out, "read the user prompt file") {
		t.Errorf("missing file: exit %d:\n%s", code, out)
	}
}

func TestTheEnvironmentNamesThePromptFileOfANewRun(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := filepath.Join(t.TempDir(), "job")
	args := userArgs(t, url, mixedSpecs(t), modelFlags("--job-dir", dir)...)
	t.Setenv(envUserPrompt, promptFile(t, "Mumble."))
	f := &fakeUserModel{}
	if code, out := f.run(t, args...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if u := jobOf(t, dir).UserModel; u.PromptSource != "file" || u.PromptDigest != simuser.RulesDigest("Mumble.") {
		t.Fatalf("%+v", u)
	}
	// Without a model user the variable says nothing.
	if code, out := f.run(t, userArgs(t, url, specDir(t, "zzz"), "--job-dir", filepath.Join(t.TempDir(), "plain"))...); code != 0 {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestThePromptFileIsChecked(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	specs := mixedSpecs(t)
	job := func() string { return filepath.Join(t.TempDir(), "job") }
	with := func(path string) []string { return modelFlags("--job-dir", job(), "--user-prompt-file", path) }
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"alone":     {[]string{"--job-dir", job(), "--user-prompt-file", promptFile(t, "x")}, "--user-model"},
		"no path":   {with(""), "needs a path"},
		"missing":   {with(filepath.Join(t.TempDir(), "none")), "read the user prompt file"},
		"directory": {with(t.TempDir()), "read the user prompt file"},
		"empty":     {with(promptFile(t, "")), "is empty"},
		"blank":     {with(promptFile(t, "\ufeff \r\n\t\n")), "is empty"},
		"not UTF-8": {with(promptFile(t, "\xff\xfea\x00")), "UTF-8"},
		"too large": {with(promptFile(t, strings.Repeat("a", maxPromptFile+1))), "larger than"},
	} {
		f := &fakeUserModel{}
		code, out := f.run(t, userArgs(t, url, specs, c.args...)...)
		if code != 2 || !strings.Contains(out, c.want) || len(f.opened) != 0 {
			t.Errorf("%s: exit %d, want 2 with %q:\n%s", name, code, c.want, out)
		}
	}
	f := &fakeUserModel{}
	if code, out := f.run(t, userArgs(t, url, specs, with(promptFile(t, strings.Repeat("a", maxPromptFile)))...)...); code != 0 {
		t.Errorf("at the limit: exit %d:\n%s", code, out)
	}
	if code, out := exec(t, userArgs(t, url, specs, "--user-prompt-file", "x")...); code != 2 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("robotelos-e2e: exit %d:\n%s", code, out)
	}
}
