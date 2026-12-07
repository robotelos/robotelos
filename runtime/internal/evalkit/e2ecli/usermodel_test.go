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

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
	"github.com/robotelos/robotelos/runtime/internal/models/modelstest"
)

const userAddress = "http://127.0.0.1:11999"

// fakeUserModel says "we are 4" once in each conversation and is then done.
type fakeUserModel struct {
	mu      sync.Mutex
	opened  []models.Config
	systems []string
}

func userAnswer(prompt string) string {
	if strings.Contains(prompt, "You: we are 4") {
		return `{"action":"done","text":"","choice":"","facts_used":[]}`
	}
	return `{"action":"say","text":"we are 4","choice":"","facts_used":["party"]}`
}

func (f *fakeUserModel) Propose(_ context.Context, system, user string, _ json.RawMessage) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.systems = append(f.systems, system)
	return json.RawMessage(userAnswer(user)), nil
}

func (f *fakeUserModel) open(_ context.Context, c models.Config) (simuser.Model, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, c)
	return f, nil
}

func (f *fakeUserModel) config(name string) Config {
	return Config{Name: name, Codes: TestCodes, VerifyTarget: true, openUserModel: f.open}
}

func (f *fakeUserModel) run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb, f.config("robotelos test run"))
	return code, out.String() + errb.String()
}

func (f *fakeUserModel) resume(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Resume(context.Background(), args, &out, &errb, f.config("robotelos test resume"))
	return code, out.String() + errb.String()
}

// mixedSpecs is a scripted spec and one that a model user plays.
func mixedSpecs(t *testing.T) string {
	t.Helper()
	dir := specDir(t, "zzz")
	body := `{"id":"played","version":1,"use_case":"c","goal":"g","persona":{"name":"P","tone":"Direct","traits":["hurried"]},
	  "start":{"say":"hello","intent":"chat"},
	  "user":{"mode":"model","goal":"Book a table.","facts":[{"id":"party","about":"how many","value":"4"}]},
	  "success_criteria":[{"kind":"agent_said","value":"You said: we are 4"}],"stop_conditions":{"max_turns":4,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "played.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func userArgs(t *testing.T, url, specs string, more ...string) []string {
	t.Helper()
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	t.Setenv(envUserModel, "")
	t.Setenv(envUserModelURL, "")
	return append([]string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specs, "--inspect-url", idleInspection(t)}, more...)
}

// idleInspection is the target's inspection with nothing at work, which a spec that a model plays needs.
func idleInspection(t *testing.T) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"conversation":"c","counts":{"runs_working":0}}`))
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func modelFlags(more ...string) []string {
	return append([]string{"--user-model", "qwen3:8b", "--user-model-url", userAddress}, more...)
}

func jobOf(t *testing.T, dir string) trials.Job {
	t.Helper()
	job, err := trials.ReadJob(dir)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func TestAModelUserPlaysTheUserSpecsOfAJob(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := filepath.Join(t.TempDir(), "job")
	f := &fakeUserModel{}
	code, out := f.run(t, userArgs(t, url, mixedSpecs(t), modelFlags("--job-dir", dir, "--k", "2", "--parallel", "2", "--user-budget", "100000")...)...)
	if code != 0 || !strings.Contains(out, "2 of 2 specs passed") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if len(f.opened) != 1 || f.opened[0].Planner.Name != "qwen3:8b" || f.opened[0].OllamaURL != userAddress || f.opened[0].Provider != models.ProviderOllama {
		t.Fatalf("opened %+v", f.opened)
	}
	// Two trials of two turns each: a new user per trial, none for the script.
	if len(f.systems) != 4 || !strings.Contains(f.systems[0], "Tone: Direct") || !strings.Contains(f.systems[0], "Traits: hurried") {
		t.Fatalf("%d calls, %q", len(f.systems), f.systems)
	}
	u := jobOf(t, dir).UserModel
	if u.Model != "qwen3:8b" || u.URL != userAddress || u.PromptVersion != simuser.PromptVersion || u.Seed == nil || u.Budget != 100000 || u.Temperature == nil || *u.Temperature != 0 {
		t.Fatalf("%+v", u)
	}

	// Resume restores the model user, takes no other, and regrade needs none.
	g := &fakeUserModel{}
	if code, out = g.resume(t, dir); code != 0 || len(g.opened) != 1 || g.opened[0].Planner.Name != "qwen3:8b" || g.opened[0].OllamaURL != userAddress {
		t.Fatalf("resume: exit %d, %+v:\n%s", code, g.opened, out)
	}
	if got := jobOf(t, dir).UserModel; *got.Seed != *u.Seed {
		t.Errorf("the seed changed")
	}
	for flag, value := range map[string]string{"--user-model": "other", "--user-model-url": "http://127.0.0.1:2", "--user-seed": "1", "--user-budget": "5"} {
		if *u.Seed == 1 && flag == "--user-seed" {
			continue
		}
		if code, out = g.resume(t, dir, flag, value); code != 2 || !strings.Contains(out, "the job has the user") {
			t.Errorf("resume %s: exit %d:\n%s", flag, code, out)
		}
	}
	var rout, rerr bytes.Buffer
	never := Config{Name: "robotelos test regrade", Codes: TestCodes, VerifyTarget: true, openUserModel: func(context.Context, models.Config) (simuser.Model, error) {
		return nil, errors.New("regrade opened a model")
	}}
	if code = Regrade(context.Background(), []string{dir}, &rout, &rerr, never); code != 0 {
		t.Errorf("regrade: exit %d:\n%s%s", code, rout.String(), rerr.String())
	}
}

func TestAModelUserNeedsASandboxTarget(t *testing.T) {
	for _, effects := range []string{"", "real"} {
		url, _ := startStating(t, "local", effects)
		f := &fakeUserModel{}
		dir := filepath.Join(t.TempDir(), "job")
		code, out := f.run(t, userArgs(t, url, mixedSpecs(t), modelFlags("--job-dir", dir)...)...)
		if code != 2 || !strings.Contains(out, "sandbox") || len(f.opened) != 0 {
			t.Errorf("effects %q: exit %d, opened %d:\n%s", effects, code, len(f.opened), out)
		}
		// Without a spec a model plays the gate does not apply, and without --user-model it is as before.
		if code, out = f.run(t, userArgs(t, url, specDir(t, "zzz"), modelFlags("--job-dir", filepath.Join(t.TempDir(), "j2"))...)...); code != 0 {
			t.Errorf("effects %q, scripted only: exit %d:\n%s", effects, code, out)
		}
		code, out = f.run(t, userArgs(t, url, mixedSpecs(t))...)
		if code != 3 || !strings.Contains(out, "--user-model") {
			t.Errorf("effects %q, no model: exit %d:\n%s", effects, code, out)
		}
	}
}

func TestTheModelUserFlagsAreChecked(t *testing.T) {
	url, base := startStating(t, "local", "sandbox")
	specs := mixedSpecs(t)
	job := func() string { return filepath.Join(t.TempDir(), "job") }
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no job directory": {modelFlags(), "--job-dir"},
		"no address":       {[]string{"--job-dir", job(), "--user-model", "m"}, "--user-model-url"},
		"not an address":   {[]string{"--job-dir", job(), "--user-model", "m", "--user-model-url", "127.0.0.1:1"}, "http or https"},
		"a password":       {[]string{"--job-dir", job(), "--user-model", "m", "--user-model-url", "http://u:hunter2@127.0.0.1:1"}, "user name or password"},
		"a query":          {[]string{"--job-dir", job(), "--user-model", "m", "--user-model-url", "http://127.0.0.1:1?key=hunter2"}, "query"},
		"unparsable":       {[]string{"--job-dir", job(), "--user-model", "m", "--user-model-url", "http://u:hunter2@[::1"}, "http or https"},
		"the target":       {[]string{"--job-dir", job(), "--user-model", "m", "--user-model-url", base + "/ollama"}, "never the target"},
		"seed alone":       {[]string{"--job-dir", job(), "--user-seed", "3"}, "--user-model"},
		"budget alone":     {[]string{"--job-dir", job(), "--user-budget", "3"}, "--user-model"},
		"address alone":    {[]string{"--job-dir", job(), "--user-model-url", userAddress}, "--user-model"},
		"negative budget":  {modelFlags("--job-dir", job(), "--user-budget", "-1"), "--user-budget"},
	} {
		f := &fakeUserModel{}
		code, out := f.run(t, userArgs(t, url, specs, c.args...)...)
		if code != 2 || !strings.Contains(out, c.want) || len(f.opened) != 0 || strings.Contains(out, "hunter2") {
			t.Errorf("%s: exit %d, want 2 with %q:\n%s", name, code, c.want, out)
		}
	}
	// A program that does not verify its target takes no model user.
	if code, out := exec(t, userArgs(t, url, specs, modelFlags()...)...); code != 2 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("robotelos-e2e: exit %d:\n%s", code, out)
	}
}

func TestTheSameHostAndPortIsToldWhateverTheSpelling(t *testing.T) {
	for _, c := range []struct {
		target, model string
		same          bool
	}{
		{"ws://Host:11434/v1/ws", "http://host:11434", true},
		{"wss://host/v1/ws", "https://host:443", true},
		{"host:50051", "http://host:50051", true},
		{"http://host", "http://host:80/x", true},
		{"ws://host:8080/v1/ws", "http://host:11434", false},
		{"ws://other:11434/v1/ws", "http://host:11434", false},
	} {
		if got := sameEndpoint(c.target, c.model); got != c.same {
			t.Errorf("%s and %s: %v", c.target, c.model, got)
		}
	}
}

func TestTheEnvironmentNamesTheModelUserOfARunAndNotOfAResume(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	dir := filepath.Join(t.TempDir(), "job")
	args := userArgs(t, url, mixedSpecs(t), "--job-dir", dir, "--user-seed", "42")
	t.Setenv(envUserModel, "from-env")
	t.Setenv(envUserModelURL, userAddress)
	f := &fakeUserModel{}
	if code, out := f.run(t, args...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if u := jobOf(t, dir).UserModel; u.Model != "from-env" || u.URL != userAddress || *u.Seed != 42 {
		t.Fatalf("%+v", u)
	}
	t.Setenv(envUserModel, "changed")
	if code, out := f.resume(t, dir); code != 0 {
		t.Errorf("resume reads the job, not the environment: exit %d:\n%s", code, out)
	}
	// A job without a model user stays one, whatever the environment says.
	plain, _, _ := startJob(t)
	if code, out := f.resume(t, plain); code != 0 {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// The one test through the real adapter: a server that answers as Ollama does.
func TestAnOllamaServerPlaysTheUser(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	ollama, calls := modelstest.Server(t, modelstest.Script{Narrator: userAnswer})
	dir := filepath.Join(t.TempDir(), "job")
	code, out := execVerified(t, userArgs(t, url, mixedSpecs(t), "--job-dir", dir, "--user-model", "fake", "--user-model-url", ollama)...)
	if _, _, asked := calls.Counts(); code != 0 || asked != 2 {
		t.Fatalf("exit %d, %d calls:\n%s", code, asked, out)
	}
}
