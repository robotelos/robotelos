// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

const goodRunConfig = `{"format":"robotelos.run-config/1",
 "target":{"url":"ws://127.0.0.1:1/v1/ws","transport":"ws","discovery_url":"http://127.0.0.1:1","agent":"mock","inspect_url":"http://127.0.0.1:2","effects_url":"http://127.0.0.1:3","token_env":"ROBOTELOS_E2E_TOKEN"},
 "user_model":{"name":"qwen3:8b","url":"http://127.0.0.1:11434","seed":7,"budget":500,"temperature":0.5,"prompt_file":"rules.txt"},
 "judge_model":{"name":"j","url":"http://127.0.0.1:11435"},
 "profile":"live","personas":["a.json","as-written"],"k":3}`

func runConfigFile(t *testing.T, body string) string {
	t.Helper()
	return writeFile(t, filepath.Join(t.TempDir(), "run.json"), body)
}

// configFlags is a stdlib flag set with the flags a run config sets.
func configFlags() (*flag.FlagSet, func(string) bool) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	for _, n := range []string{
		"url", "transport", "discovery-url", "agent", "inspect-url", "effects-url", "token-env", flagUserModel, flagUserURL,
		flagUserSeed, flagUserBudget, flagUserTemperature, flagUserPrompt, flagJudgeModel, flagJudgeURL, "profile", flagPersona, "k",
	} {
		fs.String(n, "", "")
	}
	return fs, func(name string) bool {
		given := false
		fs.Visit(func(f *flag.Flag) { given = given || f.Name == name })
		return given
	}
}

func applyTo(t *testing.T, body string, args ...string) (map[string]string, error) {
	t.Helper()
	for _, e := range []string{envUserModel, envUserModelURL, envUserPrompt, envJudgeModel, envJudgeModelURL} {
		t.Setenv(e, "")
	}
	fs, given := configFlags()
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	err := applyRunConfig(fs, given, runConfigFile(t, body))
	got := map[string]string{}
	fs.VisitAll(func(f *flag.Flag) { got[f.Name] = f.Value.String() })
	return got, err
}

func TestARunConfigSetsTheFlagsItNames(t *testing.T) {
	path := runConfigFile(t, goodRunConfig)
	dir := filepath.Dir(path)
	for _, e := range []string{envUserModel, envUserModelURL, envUserPrompt, envJudgeModel, envJudgeModelURL} {
		t.Setenv(e, "")
	}
	fs, given := configFlags()
	if err := applyRunConfig(fs, given, path); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"url": "ws://127.0.0.1:1/v1/ws", "transport": "ws", "discovery-url": "http://127.0.0.1:1", "agent": "mock", "inspect-url": "http://127.0.0.1:2",
		"effects-url": "http://127.0.0.1:3", "token-env": "ROBOTELOS_E2E_TOKEN", flagUserModel: "qwen3:8b", flagUserURL: "http://127.0.0.1:11434",
		flagUserSeed: "7", flagUserBudget: "500", flagUserTemperature: "0.5", flagUserPrompt: filepath.Join(dir, "rules.txt"),
		flagJudgeModel: "j", flagJudgeURL: "http://127.0.0.1:11435", "profile": "live",
		flagPersona: filepath.Join(dir, "a.json") + ",as-written", "k": "3",
	}
	got := map[string]string{}
	fs.VisitAll(func(f *flag.Flag) { got[f.Name] = f.Value.String() })
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	for name := range want {
		if !given(name) {
			t.Errorf("%s is not counted as given", name)
		}
	}
}

func TestARunConfigIsRefusedWhenItIsNotStrictlyOurs(t *testing.T) {
	long := `{"format":"robotelos.run-config/1","agent_note":"` + strings.Repeat("x", 64<<10) + `"}`
	cases := map[string]struct{ body, want string }{
		"unknown key":      {`{"format":"robotelos.run-config/1","speed":1}`, "speed"},
		"unknown nested":   {`{"format":"robotelos.run-config/1","target":{"token":"hunter2"}}`, "token"},
		"wrong format":     {`{"format":"robotelos.run-config/2"}`, "format"},
		"missing format":   {`{"k":2}`, "format"},
		"trailing data":    {`{"format":"robotelos.run-config/1"} {}`, "one JSON value"},
		"trailing garbage": {`{"format":"robotelos.run-config/1"} x`, "one JSON value"},
		"oversize":         {long, "64 KiB"},
		"empty personas":   {`{"format":"robotelos.run-config/1","personas":[]}`, "personas needs at least one entry"},
		"comma entry":      {`{"format":"robotelos.run-config/1","personas":["a.json,b.json"]}`, "personas"},
		"empty entry":      {`{"format":"robotelos.run-config/1","personas":[""]}`, "personas"},
		"token_env":        {`{"format":"robotelos.run-config/1","target":{"token_env":"HOME"}}`, "target.token_env"},
		"token_env lower":  {`{"format":"robotelos.run-config/1","target":{"token_env":"ROBOTELOS_x"}}`, "target.token_env"},
		"token_env bare":   {`{"format":"robotelos.run-config/1","target":{"token_env":"ROBOTELOS_"}}`, "target.token_env"},
		"k is a string":    {`{"format":"robotelos.run-config/1","k":"3"}`, "k"},
		"seed is a float":  {`{"format":"robotelos.run-config/1","user_model":{"seed":1.5}}`, "seed"},
		"transport":        {`{"format":"robotelos.run-config/1","target":{"transport":"smoke"}}`, "target.transport"},
		"profile":          {`{"format":"robotelos.run-config/1","profile":"fast"}`, "profile"},
		"inspect_url":      {`{"format":"robotelos.run-config/1","target":{"inspect_url":"http://u:hunter2@"}}`, "target.inspect_url"},
		"effects_url":      {`{"format":"robotelos.run-config/1","target":{"effects_url":"ftp://hunter2.example"}}`, "target.effects_url"},
	}
	for name, c := range cases {
		path := runConfigFile(t, c.body)
		fs, given := configFlags()
		err := applyRunConfig(fs, given, path)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", name, err)
		}
	}
	fs, given := configFlags()
	if err := applyRunConfig(fs, given, filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("a missing file is accepted")
	}
	if err := applyRunConfig(fs, given, t.TempDir()); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Errorf("a directory: %v", err)
	}
}

func TestARunConfigFileOf64KiBIsAccepted(t *testing.T) {
	pad := strings.Repeat(" ", 64<<10-len(`{"format":"robotelos.run-config/1"}`))
	if _, err := applyTo(t, `{"format":"robotelos.run-config/1"}`+pad); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyFieldsAndPointersCountAsAbsentButAZeroNumberIsAValue(t *testing.T) {
	got, err := applyTo(t, `{"format":"robotelos.run-config/1","target":{"url":"","agent":""},"user_model":{"seed":0,"budget":0,"temperature":0},"k":0}`)
	if err != nil {
		t.Fatal(err)
	}
	if got["url"] != "" || got["agent"] != "" || got[flagUserSeed] != "0" || got[flagUserBudget] != "0" || got[flagUserTemperature] != "0" || got["k"] != "0" {
		t.Fatalf("%v", got)
	}
	fs, given := configFlags()
	if err := applyRunConfig(fs, given, runConfigFile(t, `{"format":"robotelos.run-config/1","target":{"url":""}}`)); err != nil || given("url") {
		t.Errorf("an empty string is a value: %v", err)
	}
}

func TestAnArgumentBeatsTheFile(t *testing.T) {
	got, err := applyTo(t, goodRunConfig, "--agent", "cli-agent", "--k", "9", "--"+flagPersona, "x.json", "--token-env", "HOME")
	if err != nil {
		t.Fatal(err)
	}
	if got["agent"] != "cli-agent" || got["k"] != "9" || got[flagPersona] != "x.json" || got["token-env"] != "HOME" || got["profile"] != "live" {
		t.Fatalf("%v", got)
	}
}

func TestTheEnvironmentBeatsTheFileForTheFieldsThatHaveOne(t *testing.T) {
	path := runConfigFile(t, goodRunConfig)
	for _, e := range []string{envUserModel, envUserModelURL, envUserPrompt, envJudgeModel, envJudgeModelURL} {
		t.Setenv(e, "env")
	}
	fs, given := configFlags()
	if err := applyRunConfig(fs, given, path); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{flagUserModel, flagUserURL, flagUserPrompt, flagJudgeModel, flagJudgeURL} {
		if given(n) || fs.Lookup(n).Value.String() != "" {
			t.Errorf("the file overrode the environment for %s", n)
		}
	}
	if !given(flagUserSeed) || !given("agent") {
		t.Error("a field without an environment variable is not set")
	}
}

func TestTheFileValuesCountAsGivenForTheChecksOfTheRun(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	f := &fakeJudge{}
	path := runConfigFile(t, `{"format":"robotelos.run-config/1","judge_model":{"name":"m","url":"`+judgeAddress+`"}}`)
	code, out := f.run(judgeArgs(t, url, "--config", path, "--sweep")...)
	if code != 2 || !strings.Contains(out, "--judge-model does not go with --sweep") || len(f.opened) != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestAModelUrlOfTheFileIsNeverPrinted(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	for name, body := range map[string]string{
		"judge": `{"format":"robotelos.run-config/1","judge_model":{"name":"m","url":"http://u:hunter2@127.0.0.1:1"}}`,
		"user":  `{"format":"robotelos.run-config/1","user_model":{"name":"m","url":"http://u:hunter2@127.0.0.1:1"}}`,
		"query": `{"format":"robotelos.run-config/1","judge_model":{"name":"m","url":"http://127.0.0.1:1?key=hunter2"}}`,
	} {
		f := &fakeJudge{}
		code, out := f.run(judgeArgs(t, url, "--config", runConfigFile(t, body), "--job-dir", filepath.Join(t.TempDir(), "job"))...)
		if code != 2 || strings.Contains(out, "hunter2") || !strings.Contains(out, "model.url") {
			t.Errorf("%s: exit %d:\n%s", name, code, out)
		}
	}
}

func TestAConfigNamedByAFlagThatIsNotThereIsAUsageError(t *testing.T) {
	var out bytes.Buffer
	code := Run(context.Background(), []string{"--config", "x.json"}, &out, &out, Config{Name: "robotelos-e2e", Codes: LegacyCodes})
	if code != 2 {
		t.Fatalf("robotelos-e2e takes no --config: exit %d\n%s", code, out.String())
	}
}

func TestAResumeRefusesAConfig(t *testing.T) {
	m := &matrixModel{}
	path := runConfigFile(t, goodRunConfig)
	// Through the CLI the flag does not exist for resume.
	code, out := m.resume(t.TempDir(), "--config", path)
	if code != 2 || !strings.Contains(out, "config") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	// Through Resume itself the flag is not in the allow-list.
	var w bytes.Buffer
	if code = Resume(context.Background(), []string{t.TempDir(), "--config", path}, &w, &w, Config{Name: "robotelos test resume", Codes: TestCodes, VerifyTarget: true}); code != 2 || !strings.Contains(w.String(), "cannot be given to resume") {
		t.Fatalf("exit %d:\n%s", code, w.String())
	}
	fs := pflag.NewFlagSet("r", pflag.ContinueOnError)
	ConfigureResume(fs, Config{Name: "r", Codes: TestCodes, VerifyTarget: true})
	if fs.Lookup("config") != nil {
		t.Error("resume registers --config")
	}
}

func TestOnlyTestRunHasAConfigFlag(t *testing.T) {
	for _, verify := range []bool{true, false} {
		fs := pflag.NewFlagSet("r", pflag.ContinueOnError)
		ConfigureRun(fs, Config{Name: "r", Codes: TestCodes, VerifyTarget: verify})
		if has := fs.Lookup("config") != nil; has != verify {
			t.Errorf("VerifyTarget %v: --config registered %v", verify, has)
		}
	}
}

func TestARunByConfigFileEqualsTheSameRunByFlags(t *testing.T) {
	s := newMatrix(t)
	inspect := idleInspection(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	t.Setenv(envUserModel, "")
	t.Setenv(envUserModelURL, "")
	t.Setenv(envUserPrompt, "")
	t.Setenv(models.EnvTimeout, "")
	dir := t.TempDir()
	rules := writeFile(t, filepath.Join(dir, "rules.txt"), "Answer briefly. Say only what the facts allow.")
	writeFile(t, filepath.Join(dir, "polite.json"), `{"name":"Polite one","tone":"Polite"}`)
	cfg := writeFile(t, filepath.Join(dir, "run.json"), `{"format":"robotelos.run-config/1",
	  "target":{"url":"`+s.url+`","transport":"ws","agent":"mock","inspect_url":"`+inspect+`","token_env":"ROBOTELOS_E2E_TOKEN"},
	  "user_model":{"name":"qwen3:8b","url":"`+userAddress+`","seed":7,"budget":100000,"temperature":0.5,"prompt_file":"rules.txt"},
	  "personas":["as-written","polite.json"],"k":2}`)

	byFlags, byFile := &matrixModel{}, &matrixModel{}
	jobFlags, jobFile := filepath.Join(t.TempDir(), "job"), filepath.Join(t.TempDir(), "job")
	common := []string{"--specs", s.specs, "--quiet", "150ms", "--job-dir"}
	codeA, outA := byFlags.run(append(append([]string{}, common...), jobFlags,
		"--url", s.url, "--transport", "ws", "--agent", "mock", "--inspect-url", inspect, "--token-env", "ROBOTELOS_E2E_TOKEN",
		"--user-model", "qwen3:8b", "--user-model-url", userAddress, "--user-seed", "7", "--user-budget", "100000", "--user-temperature", "0.5",
		"--user-prompt-file", rules, "--persona", "as-written,"+filepath.Join(dir, "polite.json"), "--k", "2")...)
	codeB, outB := byFile.run(append(append([]string{}, common...), jobFile, "--config", cfg)...)
	if codeA != codeB || codeA != 0 {
		t.Fatalf("flags exit %d, file exit %d:\n%s\n%s", codeA, codeB, outA, outB)
	}
	a, b := jobOf(t, jobFlags), jobOf(t, jobFile)
	if a.K != b.K || !reflect.DeepEqual(a.Target, b.Target) || !reflect.DeepEqual(a.UserModel, b.UserModel) || !reflect.DeepEqual(a.Matrix, b.Matrix) || a.Profile != b.Profile {
		t.Fatalf("jobs differ:\n%+v\n%+v", a, b)
	}
	if !reflect.DeepEqual(planOf(t, jobFlags), planOf(t, jobFile)) {
		t.Error("plans differ")
	}
	ra, rb := reportOf(t, filepath.Join(jobFlags, "result.json")), reportOf(t, filepath.Join(jobFile, "result.json"))
	if ra.K != 2 || ra.K != rb.K || ra.Metrics.Runs != rb.Metrics.Runs || ra.Metrics.PassK != rb.Metrics.PassK || len(ra.Specs) != len(rb.Specs) {
		t.Errorf("reports differ:\n%+v\n%+v", ra.Metrics, rb.Metrics)
	}
	if len(byFlags.opened) != len(byFile.opened) || byFile.opened[0].OllamaURL != userAddress {
		t.Errorf("models opened: %+v vs %+v", byFlags.opened, byFile.opened)
	}
}

func TestTheExampleRunConfigParses(t *testing.T) {
	path := filepath.Join("testdata", "run-config.example.json")
	rc, err := readRunConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if rc.Format != runConfigFormat || rc.Target.TokenEnv == "" || len(rc.Personas) == 0 {
		t.Fatalf("%+v", rc)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(bytes.ToLower(raw), []byte("secret")) {
		t.Errorf("the example must hold no secret: %v", err)
	}
}

func TestEveryAddressOfTheFileIsRefusedWithCredentialsAndNeverPrinted(t *testing.T) {
	const head = `{"format":"robotelos.run-config/1",`
	fields := map[string]func(v string) string{
		"target.url":           func(v string) string { return head + `"target":{"url":"` + v + `"}}` },
		"target.discovery_url": func(v string) string { return head + `"target":{"discovery_url":"` + v + `"}}` },
		"target.inspect_url":   func(v string) string { return head + `"target":{"inspect_url":"` + v + `"}}` },
		"target.effects_url":   func(v string) string { return head + `"target":{"effects_url":"` + v + `"}}` },
		"user_model.url":       func(v string) string { return head + `"user_model":{"url":"` + v + `"}}` },
		"judge_model.url":      func(v string) string { return head + `"judge_model":{"url":"` + v + `"}}` },
	}
	for field, body := range fields {
		for name, v := range map[string]string{
			"userinfo": "http://u:hunter2@127.0.0.1:1", "query": "http://127.0.0.1:1/p?key=hunter2", "fragment": "http://127.0.0.1:1/#hunter2",
		} {
			fs, given := configFlags()
			err := applyRunConfig(fs, given, runConfigFile(t, body(v)))
			if err == nil || !strings.Contains(err.Error(), field) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s %s: %v", field, name, err)
			}
		}
	}
	// The gRPC form of the target has no scheme.
	for _, v := range []string{"u:hunter2@127.0.0.1:1", "127.0.0.1:1?k=hunter2", "127.0.0.1:1#hunter2"} {
		fs, given := configFlags()
		if err := applyRunConfig(fs, given, runConfigFile(t, fields["target.url"](v))); err == nil || !strings.Contains(err.Error(), "target.url") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("target.url %q: %v", v, err)
		}
	}
	fs, given := configFlags()
	if err := applyRunConfig(fs, given, runConfigFile(t, fields["target.url"]("127.0.0.1:50051"))); err != nil {
		t.Errorf("host:port: %v", err)
	}
	fs, given = configFlags()
	if err := applyRunConfig(fs, given, runConfigFile(t, fields["target.discovery_url"]("127.0.0.1:1"))); err == nil || !strings.Contains(err.Error(), "target.discovery_url") {
		t.Errorf("a discovery_url must be an http address: %v", err)
	}
}

func TestKeysAreCaseSensitiveAndUniqueAtEveryLevel(t *testing.T) {
	const head = `{"format":"robotelos.run-config/1",`
	for name, c := range map[string]struct{ body, want string }{
		"top case":         {head + `"K":3}`, "K"},
		"nested case":      {head + `"target":{"URL":"ws://h/v1/ws"}}`, "URL"},
		"user case":        {head + `"user_model":{"Seed":1}}`, "Seed"},
		"judge key in top": {head + `"name":"x"}`, "name"},
		"top duplicate":    {head + `"k":1,"k":2}`, "duplicate"},
		"nested duplicate": {head + `"target":{"agent":"a","agent":"b"}}`, "duplicate"},
		"format twice":     {`{"format":"robotelos.run-config/1","format":"robotelos.run-config/1"}`, "duplicate"},
		"personas element": {head + `"personas":["a.json",1]}`, "personas"},
		"not an object":    {`[1]`, "object"},
	} {
		fs, given := configFlags()
		err := applyRunConfig(fs, given, runConfigFile(t, c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARelativePersonaOfAConfigDirectoryWithACommaIsRefused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a,b")
	body := `{"format":"robotelos.run-config/1","personas":["p.json"]}`
	fs, given := configFlags()
	err := applyRunConfig(fs, given, writeFile(t, filepath.Join(dir, "run.json"), body))
	if err == nil || !strings.Contains(err.Error(), "personas") || !strings.Contains(err.Error(), "comma") {
		t.Fatalf("%v", err)
	}
	// as-written has no path, and a prompt file is not a list.
	ok := `{"format":"robotelos.run-config/1","personas":["as-written"],"user_model":{"prompt_file":"r.txt"}}`
	fs, given = configFlags()
	if err := applyRunConfig(fs, given, writeFile(t, filepath.Join(dir, "ok.json"), ok)); err != nil {
		t.Fatal(err)
	}
}

type trialsJob = trials.Job

func TestPrecedenceThroughTheProductionFlagSet(t *testing.T) {
	s := newMatrix(t)
	inspect := idleInspection(t)
	dir := t.TempDir()
	rules := writeFile(t, filepath.Join(dir, "rules.txt"), "Answer briefly.")
	envRules := writeFile(t, filepath.Join(dir, "env-rules.txt"), "Answer in one word.")
	cfg := writeFile(t, filepath.Join(dir, "run.json"), `{"format":"robotelos.run-config/1",
	  "target":{"url":"`+s.url+`","transport":"ws","agent":"mock","inspect_url":"`+inspect+`"},
	  "user_model":{"name":"file-model","url":"`+userAddress+`","seed":7,"budget":100123,"prompt_file":"rules.txt"},
	  "judge_model":{"name":"file-judge","url":"`+judgeAddress+`"},"k":2}`)
	run := func(t *testing.T) trialsJob {
		t.Helper()
		t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
		m, fj := &matrixModel{}, &fakeJudge{}
		c := m.config("robotelos test run")
		c.openJudgeModel = fj.open
		job := filepath.Join(t.TempDir(), "job")
		code, out := m.exec(asTheCLI(ConfigureRun, c), []string{"--specs", s.specs, "--quiet", "150ms", "--job-dir", job, "--config", cfg, "--user-seed", "9", "--k", "1"})
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		return jobOf(t, job)
	}
	t.Run("file beats default, argument beats file", func(t *testing.T) {
		for _, e := range []string{envUserModel, envUserModelURL, envUserPrompt, envJudgeModel, envJudgeModelURL} {
			t.Setenv(e, "")
		}
		j := run(t)
		if j.Model != "file-model" || j.URL != userAddress || j.Budget != 100123 || j.PromptFile != rules || j.JudgeModel != "file-judge" || j.JudgeURL != judgeAddress {
			t.Errorf("file values: %+v", j)
		}
		if *j.Seed != 9 || j.K != 1 {
			t.Errorf("arguments: seed %d, k %d", *j.Seed, j.K)
		}
	})
	t.Run("environment beats file", func(t *testing.T) {
		t.Setenv(envUserModel, "env-model")
		t.Setenv(envUserModelURL, "http://127.0.0.1:11999")
		t.Setenv(envUserPrompt, envRules)
		t.Setenv(envJudgeModel, "env-judge")
		t.Setenv(envJudgeModelURL, "http://127.0.0.1:11998")
		j := run(t)
		if j.Model != "env-model" || j.URL != "http://127.0.0.1:11999" || j.PromptFile != envRules || j.JudgeModel != "env-judge" || j.JudgeURL != "http://127.0.0.1:11998" {
			t.Errorf("%+v", j)
		}
		if j.Budget != 100123 {
			t.Errorf("a field without an environment variable keeps the file's value: %d", j.Budget)
		}
	})
}

// An entry that starts with account: names a persona of the account, not a file: the config reader must not join it to the directory.
func TestAnAccountPersonaOfTheFileIsKeptAsWritten(t *testing.T) {
	path := runConfigFile(t, `{"format":"robotelos.run-config/1","personas":["account:Hesitant caller","as-written","p.json"]}`)
	fs, given := configFlags()
	if err := applyRunConfig(fs, given, path); err != nil {
		t.Fatal(err)
	}
	want := "account:Hesitant caller,as-written," + filepath.Join(filepath.Dir(path), "p.json")
	if got := fs.Lookup(flagPersona).Value.String(); got != want {
		t.Errorf("--persona = %q, want %q", got, want)
	}
}

// A file named like an account entry is written ./account:x. In a config file that lies in the working directory, joining the
// folder of the file with that entry must not turn it into the account entry account:x.
func TestADotSlashEntryOfTheFileStaysAFileInTheCurrentFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte(`{"format":"robotelos.run-config/1","personas":["./account:x","account:y"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	fs, given := configFlags()
	if err := applyRunConfig(fs, given, "run.json"); err != nil {
		t.Fatal(err)
	}
	entries, _ := personaList(fs.Lookup(flagPersona).Value.String())
	if len(entries) != 2 || filepath.ToSlash(entries[0]) != "./account:x" || !isAccountEntry(entries[1]) {
		t.Errorf("entries %q: want the first as a file and the second as an account entry", entries)
	}
}
