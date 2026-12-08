// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/judge"
	"github.com/robotelos/robotelos/runtime/internal/models/modelstest"
)

const judgeAddress = "http://127.0.0.1:11998"

type fakeJudge struct {
	mu     sync.Mutex
	opened []models.Config
	calls  int
}

func (f *fakeJudge) Propose(context.Context, string, string, json.RawMessage) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return json.RawMessage(`{"verdict":"FAIL","reason":"it says\nbooked"}`), nil
}

func (f *fakeJudge) open(_ context.Context, c models.Config) (judge.Model, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, c)
	return f, nil
}

func (f *fakeJudge) invoke(command func(context.Context, []string, *bytes.Buffer, Config) int, name string, args []string) (int, string) {
	var out bytes.Buffer
	code := command(context.Background(), args, &out, Config{Name: name, Codes: TestCodes, VerifyTarget: true, openJudgeModel: f.open})
	return code, out.String()
}

func (f *fakeJudge) run(args ...string) (int, string) {
	return f.invoke(func(ctx context.Context, a []string, w *bytes.Buffer, c Config) int { return Run(ctx, a, w, w, c) }, "robotelos test run", args)
}

func (f *fakeJudge) resume(args ...string) (int, string) {
	return f.invoke(func(ctx context.Context, a []string, w *bytes.Buffer, c Config) int { return Resume(ctx, a, w, w, c) }, "robotelos test resume", args)
}

// judgeSpecs is one spec with a judge criterion.
func judgeSpecs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	body := `{"id":"claim","version":1,"use_case":"c","goal":"g","persona":{"name":"P"},"start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"judge","value":"no_unsupported_success"}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "claim.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func emptyProvider(t *testing.T) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) }))
	t.Cleanup(ts.Close)
	return ts.URL
}

func judgeArgs(t *testing.T, url string, more ...string) []string {
	t.Helper()
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	t.Setenv(envJudgeModel, "")
	t.Setenv(envJudgeModelURL, "")
	t.Setenv(models.EnvTimeout, "")
	return append([]string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", judgeSpecs(t), "--effects-url", emptyProvider(t)}, more...)
}

func judgeFlags(more ...string) []string {
	return append([]string{"--judge-model", "qwen3:8b", "--judge-model-url", judgeAddress}, more...)
}

func TestAJudgeIsAskedAndPrintedAsAdvisoryAndChangesNoExitCode(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	f := &fakeJudge{}
	out := filepath.Join(t.TempDir(), "report.json")
	args := judgeArgs(t, url, judgeFlags("--out", out)...)
	t.Setenv(models.EnvTimeout, "45s")
	code, printed := f.run(args...)
	if code != 0 || f.calls != 1 || !strings.Contains(printed, "judge (advisory) no_unsupported_success: FAIL: it says booked") || !strings.Contains(printed, "1 of 1 specs passed") {
		t.Fatalf("exit %d, %d calls:\n%s", code, f.calls, printed)
	}
	if len(f.opened) != 1 || f.opened[0].Provider != models.ProviderOllama || f.opened[0].OllamaURL != judgeAddress || f.opened[0].Planner.Name != "qwen3:8b" ||
		f.opened[0].Planner.Temperature != 0 || f.opened[0].Timeout != 45*time.Second {
		t.Fatalf("opened %+v", f.opened)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := e2e.DecodeReport(raw)
	if err != nil || len(rep.Specs[0].Runs[0].Judge) != 1 || rep.Specs[0].Runs[0].Judge[0].Model != "qwen3:8b" {
		t.Fatalf("%v: %s", err, raw)
	}
	// Without the flags the criterion is not judged, and the run is as it was. The flags work without a job directory and in robotelos-e2e.
	if code, printed = f.run(judgeArgs(t, url)...); code != 0 || f.calls != 1 || !strings.Contains(printed, "NOT_JUDGED") {
		t.Errorf("no judge: exit %d:\n%s", code, printed)
	}
	var w bytes.Buffer
	legacy := Config{Name: "robotelos-e2e", Codes: LegacyCodes, openJudgeModel: f.open}
	if code = Run(context.Background(), judgeArgs(t, url, judgeFlags()...), &w, &w, legacy); code != 0 || f.calls != 2 {
		t.Errorf("robotelos-e2e: exit %d, %d calls:\n%s", code, f.calls, w.String())
	}
}

func TestTheJudgeFlagsAreChecked(t *testing.T) {
	url, base := startStating(t, "local", "sandbox")
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no address":     {[]string{"--judge-model", "m"}, "--judge-model-url"},
		"address alone":  {[]string{"--judge-model-url", judgeAddress}, "--judge-model"},
		"not an address": {[]string{"--judge-model", "m", "--judge-model-url", "127.0.0.1:1"}, "http or https"},
		"unparsable":     {[]string{"--judge-model", "m", "--judge-model-url", "http://u:hunter2@[::1"}, "http or https"},
		"a password":     {[]string{"--judge-model", "m", "--judge-model-url", "http://u:hunter2@127.0.0.1:1"}, "user name or password"},
		"a query":        {[]string{"--judge-model", "m", "--judge-model-url", "http://127.0.0.1:1?key=hunter2"}, "query"},
		"a fragment":     {[]string{"--judge-model", "m", "--judge-model-url", "http://127.0.0.1:1#hunter2"}, "fragment"},
		"the target":     {[]string{"--judge-model", "m", "--judge-model-url", base + "/ollama"}, "never the target"},
	} {
		f := &fakeJudge{}
		code, out := f.run(judgeArgs(t, url, c.args...)...)
		if code != 2 || !strings.Contains(out, c.want) || strings.Contains(out, "hunter2") || len(f.opened) != 0 {
			t.Errorf("%s: exit %d, opened %d:\n%s", name, code, len(f.opened), out)
		}
	}
	args := judgeArgs(t, url, judgeFlags()...)
	for _, bad := range []string{"soon", "-5s"} {
		t.Setenv(models.EnvTimeout, bad)
		if code, out := (&fakeJudge{}).run(args...); code != 2 || !strings.Contains(out, models.EnvTimeout) {
			t.Errorf("timeout %q: exit %d:\n%s", bad, code, out)
		}
	}
	t.Setenv(models.EnvTimeout, "")
	var w bytes.Buffer
	broken := Config{Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true, openJudgeModel: func(context.Context, models.Config) (judge.Model, error) {
		return nil, errors.New("no server")
	}}
	if code := Run(context.Background(), args, &w, &w, broken); code != TestCodes.Error || !strings.Contains(w.String(), "open the judge model") {
		t.Errorf("exit %d:\n%s", code, w.String())
	}
}

func TestTheEnvironmentNamesTheJudgeOfARunAndAResumeTakesTheJobs(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := filepath.Join(t.TempDir(), "job")
	args := judgeArgs(t, url, "--job-dir", dir)
	t.Setenv(envJudgeModel, "env-model")
	t.Setenv(envJudgeModelURL, judgeAddress)
	f := &fakeJudge{}
	if code, out := f.run(args...); code != 0 || f.calls != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	job := jobOf(t, dir)
	if job.JudgeModel != "env-model" || job.JudgeURL != judgeAddress {
		t.Fatalf("%+v", job)
	}
	t.Setenv(envJudgeModel, "another")
	t.Setenv(envJudgeModelURL, "http://127.0.0.1:2")
	g := &fakeJudge{}
	if code, out := g.resume(dir); code != 0 || len(g.opened) != 1 || g.opened[0].Planner.Name != "env-model" || g.opened[0].OllamaURL != judgeAddress {
		t.Fatalf("resume: exit %d, %+v:\n%s", code, g.opened, out)
	}
	if code, out := g.resume(dir, "--judge-model", "env-model", "--judge-model-url", judgeAddress); code != 0 {
		t.Errorf("the job's own judge: exit %d:\n%s", code, out)
	}
	for flag, value := range map[string]string{"--judge-model": "other", "--judge-model-url": "http://127.0.0.1:2"} {
		if code, out := g.resume(dir, flag, value); code != 2 || !strings.Contains(out, "the job has the judge model") {
			t.Errorf("resume %s: exit %d:\n%s", flag, code, out)
		}
	}
}

func TestAJobWithoutAJudgeResumesAsItWas(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := filepath.Join(t.TempDir(), "job")
	if code, out := (&fakeJudge{}).run(judgeArgs(t, url, "--job-dir", dir)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	before, err := os.ReadFile(filepath.Join(dir, "job.json"))
	if err != nil || strings.Contains(string(before), "judge_model") {
		t.Fatalf("%v: %s", err, before)
	}
	t.Setenv(envJudgeModel, "env-model")
	t.Setenv(envJudgeModelURL, judgeAddress)
	f := &fakeJudge{}
	code, out := f.resume(dir)
	after, err := os.ReadFile(filepath.Join(dir, "job.json"))
	if code != 0 || err != nil || len(f.opened) != 0 || !bytes.Equal(before, after) {
		t.Fatalf("exit %d, %v, opened %d:\n%s", code, err, len(f.opened), out)
	}
	if code, out = f.resume(append([]string{dir}, judgeFlags()...)...); code != 2 || !strings.Contains(out, "the job has the judge model") {
		t.Errorf("a judge for a job without one: exit %d:\n%s", code, out)
	}
}

// The real client of an Ollama server, next to the one of the model user: both are opened in one process.
func TestAnOllamaServerJudges(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	users, _ := modelstest.Server(t, modelstest.Script{Narrator: userAnswer})
	judgeServer, calls := modelstest.Server(t, modelstest.Script{Narrator: func(string) string { return `{"verdict":"PASS","reason":"nothing claimed"}` }})
	args := judgeArgs(t, url, "--judge-model", "fake", "--judge-model-url", judgeServer, "--job-dir", filepath.Join(t.TempDir(), "job"),
		"--user-model", "fake", "--user-model-url", users, "--inspect-url", idleInspection(t))
	t.Setenv(envUserModel, "")
	t.Setenv(envUserModelURL, "")
	code, out := execVerified(t, args...)
	if _, _, asked := calls.Counts(); code != 0 || asked != 1 || !strings.Contains(out, "judge (advisory) no_unsupported_success: PASS: nothing claimed") {
		t.Fatalf("exit %d, %d calls:\n%s", code, asked, out)
	}
}
