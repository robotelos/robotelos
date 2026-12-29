// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/internal/clikit"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// execEnv runs the command with env as its whole environment and returns the exit status and
// both streams apart.
func execEnv(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = clikit.Run(context.Background(), newCommand(envOf(env)), args, &out, &errb)
	return code, out.String(), errb.String()
}

func dataset(t *testing.T, name string) string {
	t.Helper()
	return repo.Path(t, "evalkit", "testdata", name)
}

// Every target keeps its flags and their defaults; the four that call a model often also take
// the pace flags.
func TestEveryTargetHasItsFlagsWithTheirDefaults(t *testing.T) {
	common := map[string]string{"url": "", "model": "", "set": "", "k": "1", "out": ""}
	pace := map[string]string{"pause": "0s", "retry-wait": "0s"}
	graded := map[string]string{"baseline": "", "tol-unusable": "0", "tol-failed": "0"}
	want := map[string]map[string]string{
		"interpreter": {
			"data": "evalkit/testdata/interpreter.json", "attempts": "1", "prompt-file": "", "baseline": "",
			"tol-exact": "0", "tol-false-work": "0", "tol-missed-work": "0", "tol-unusable": "0",
		},
		"narrator": {"data": "evalkit/testdata/narrator.json"},
		"planner":  {"data": "evalkit/testdata/planner.json", "report": ""},
		"chooser":  {"data": "evalkit/testdata/chooser.json"},
		"rhythm":   {"data": "evalkit/testdata/rhythm.json"},
		"selector": {
			"data": "evalkit/testdata/selector.json", "catalog": "evalkit/testdata/selector-catalog.json",
			"sizes": "[0,100,200]", "approaches": "[index,contracts]", "baseline": "", "tol-incomplete": "0",
		},
		"refer":    {"data": "evalkit/testdata/refer.json", "terms": "off", "baseline": ""},
		"terms":    {"data": "evalkit/testdata/terms.json", "terms": "evalkit/testdata/terms", "variants": "[names,all,excerpt,related]"},
		"glossary": {"data": "evalkit/testdata/glossary.json", "glossaries": "evalkit/testdata/glossaries", "arms": "[none,text,block,block-german]", "judge-model": ""},
		"telling":  {"data": "evalkit/testdata/telling.json", "known": "evalkit/testdata/narrator-proactive.json", "arms": "[today,own,roles]"},
	}
	merge := func(dst map[string]string, srcs ...map[string]string) {
		for _, s := range srcs {
			maps.Copy(dst, s)
		}
	}
	merge(want["interpreter"], common, pace)
	merge(want["narrator"], common, pace, graded)
	merge(want["planner"], common, pace, graded)
	merge(want["chooser"], common)
	merge(want["rhythm"], common)
	merge(want["selector"], common, pace)
	merge(want["refer"], common)
	merge(want["terms"], common)
	merge(want["glossary"], common)
	merge(want["telling"], common, pace)

	root := newCommand(envOf(nil))
	for target, flags := range want {
		cmd, _, err := root.Find([]string{target})
		if err != nil || cmd.Name() != target {
			t.Fatalf("no target %s: %v", target, err)
		}
		n := 0
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			n++
			def, ok := flags[f.Name]
			if !ok {
				t.Errorf("%s: unexpected flag --%s", target, f.Name)
			} else if f.DefValue != def {
				t.Errorf("%s: --%s defaults to %q, want %q", target, f.Name, f.DefValue, def)
			}
			if f.Shorthand != "" {
				t.Errorf("%s: --%s has a one-letter form -%s", target, f.Name, f.Shorthand)
			}
		})
		if n != len(flags) {
			t.Errorf("%s has %d flags, want %d", target, n, len(flags))
		}
	}
}

func TestHelpIsPrintedToStandardOutputAndExitsZero(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"interpreter", "-h"}, {"narrator", "--help"}, {"planner", "-h"}, {"chooser", "--help"}} {
		code, stdout, stderr := execEnv(t, nil, args...)
		if code != 0 || stderr != "" || !strings.Contains(stdout, "Usage:") {
			t.Errorf("%v: exit %d, stderr %q, stdout:\n%s", args, code, stderr, stdout)
		}
		if len(args) == 2 && (!strings.Contains(stdout, "--url") || !strings.Contains(stdout, "--model")) {
			t.Errorf("%v: the help of a target lists its flags:\n%s", args, stdout)
		}
	}
	if _, stdout, _ := execEnv(t, nil, "--help"); !strings.Contains(stdout, "Exit codes: 0 no regression, 1 regression against the baseline, 2 wrong usage or an error.") {
		t.Errorf("the help names the exit codes:\n%s", stdout)
	}
}

// A usage mistake exits 2, says what is wrong after the name of the command and points to the
// help of the command it reached.
func TestUsageMistakesNameTheProblemAndPointToTheHelp(t *testing.T) {
	for name, tc := range map[string]struct {
		args       []string
		msg, usage string
	}{
		"no target":              {nil, "robotelos-eval: name a target: " + usageLine, "robotelos-eval"},
		"unknown target":         {[]string{"judge"}, `robotelos-eval: unknown command "judge" for "robotelos-eval"`, "robotelos-eval"},
		"single-dash long flag":  {[]string{"interpreter", "-url", "http://x"}, "robotelos-eval: unknown shorthand flag: 'u' in -url", "robotelos-eval interpreter"},
		"unknown flag":           {[]string{"chooser", "--tol-failed", "1"}, "robotelos-eval: unknown flag: --tol-failed", "robotelos-eval chooser"},
		"bad flag value":         {[]string{"planner", "--k", "many"}, `robotelos-eval: invalid argument "many" for "--k"`, "robotelos-eval planner"},
		"positional argument":    {[]string{"narrator", "--url", "http://x", "--model", "m", "extra"}, `robotelos-eval: unexpected argument "extra"`, "robotelos-eval narrator"},
		"positional on the root": {[]string{"interpreter", "chooser"}, `robotelos-eval: unexpected argument "chooser"`, "robotelos-eval interpreter"},
	} {
		code, stdout, stderr := execEnv(t, nil, tc.args...)
		hint := "Run '" + tc.usage + " --help' for usage.\n"
		if code != clikit.ExitUsage || stdout != "" || !strings.HasPrefix(stderr, tc.msg) || !strings.HasSuffix(stderr, "\n"+hint) {
			t.Errorf("%s: exit %d, want 2 with %q and %q; stdout %q, stderr:\n%s", name, code, tc.msg, hint, stdout, stderr)
		}
	}
}

// An error of a run exits 2 like a usage mistake, not 1, which is reserved for a regression;
// clikit prints the same hint after it.
func TestAnErrorOfARunExitsTwoWithItsMessageAndTheHint(t *testing.T) {
	code, _, stderr := execEnv(t, nil, "interpreter", "--url", "http://x", "--model", "m", "--data", "nope.json")
	if code != 2 || !strings.HasPrefix(stderr, "robotelos-eval: read the dataset: ") ||
		!strings.HasSuffix(stderr, "\nRun 'robotelos-eval interpreter --help' for usage.\n") {
		t.Errorf("exit %d, stderr:\n%s", code, stderr)
	}
	code, _, stderr = execEnv(t, nil, "chooser", "--url", "http://x")
	if code != 2 || !strings.HasPrefix(stderr, "robotelos-eval: --model is required") {
		t.Errorf("exit %d, stderr:\n%s", code, stderr)
	}
}

// A regression exits 1 and prints nothing on standard error: the regressions are on standard output.
func TestARegressionExitsOneAndPrintsNoErrorOrHint(t *testing.T) {
	var ans atomic.Value
	ans.Store(chat)
	url := server(t, &ans)
	base := filepath.Join(t.TempDir(), "base.json")
	common := []string{"interpreter", "--url", url, "--model", "fake", "--data", dataset(t, "interpreter.json"), "--set", "dev"}
	if code, _, stderr := execEnv(t, nil, append(common, "--out", base)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	ans.Store(work)
	code, stdout, stderr := execEnv(t, nil, append(common, "--baseline", base)...)
	if code != clikit.ExitFailure || stderr != "" || !strings.Contains(stdout, "REGRESSION: ") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr, stdout)
	}
}

// --url wins over the environment, and an empty --url falls back to it.
func TestTheURLFlagWinsOverTheEnvironmentAndAnEmptyOneFallsBackToIt(t *testing.T) {
	var ans atomic.Value
	ans.Store(`{"ref":"g1"}`)
	url := server(t, &ans)
	args := []string{"chooser", "--model", "fake", "--data", dataset(t, "chooser.json"), "--set", "dev"}

	// The variable names a server that does not exist; the flag must be used.
	if code, _, stderr := execEnv(t, map[string]string{models.EnvOllamaURL: "http://127.0.0.1:1"}, append(args, "--url", url)...); code != 0 {
		t.Errorf("the flag must win over %s, exit %d:\n%s", models.EnvOllamaURL, code, stderr)
	}
	code, stdout, stderr := execEnv(t, map[string]string{models.EnvOllamaURL: url}, append(args, "--url", "")...)
	if code != 0 || !strings.Contains(stdout, "unusable 0") {
		t.Errorf("an empty --url must fall back to %s, exit %d:\n%s%s", models.EnvOllamaURL, code, stdout, stderr)
	}
}

// The chooser target runs the cases, prints its numbers and writes the report.
func TestTheChooserTargetCountsItsChoicesAndWritesTheReport(t *testing.T) {
	var ans atomic.Value
	ans.Store(`{"ref":"g1"}`) // always the first piece of work: right for some cases, wrong for others
	url := server(t, &ans)
	out := filepath.Join(t.TempDir(), "chooser.json")
	code, stdout, stderr := execEnv(t, nil, "chooser", "--url", url, "--model", "fake", "--data", dataset(t, "chooser.json"), "--set", "dev", "--k", "2", "--out", out)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"chooser, model fake", `set "dev", k=2`, "wrong work", "unusable 0", "differs: want"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%s", want, stdout)
		}
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), `"fake"`) {
		t.Errorf("the report was not written: %v %s", err, b)
	}
	code, _, stderr = execEnv(t, nil, "chooser", "--url", url, "--model", "fake", "--data", dataset(t, "chooser.json"), "--set", "nope")
	if code != 2 || !strings.Contains(stderr, `the set "nope" has no cases`) {
		t.Errorf("a set without cases, exit %d:\n%s", code, stderr)
	}
}

// The rhythm target runs the cases, prints its numbers and writes the report.
func TestTheRhythmTargetCountsItsAnswersAndWritesTheReport(t *testing.T) {
	var ans atomic.Value
	ans.Store(`{"answer":{"english":"every day","rhythm":"plain"}}`) // right for the plain cases, a miss for the others
	url := server(t, &ans)
	out := filepath.Join(t.TempDir(), "rhythm.json")
	code, stdout, stderr := execEnv(t, nil, "rhythm", "--url", url, "--model", "fake", "--data", dataset(t, "rhythm.json"), "--set", "held", "--k", "2", "--out", out)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"rhythm, model fake", `set "held", k=2`, "refused 0", "unusable 0", "differs: want other"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%s", want, stdout)
		}
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), `"fake"`) {
		t.Errorf("the report was not written: %v %s", err, b)
	}
}

// The refer target says what each kind of mistake cost and whether the bar is met.
func TestTheReferTargetSaysWhetherTheBarIsMet(t *testing.T) {
	var ans atomic.Value
	ans.Store(`{"answer":{"english":"to the dinner","thing":"1"}}`) // right for some cases, wrong for the others
	url := server(t, &ans)
	out := filepath.Join(t.TempDir(), "refer.json")
	code, stdout, stderr := execEnv(t, nil, "refer", "--url", url, "--model", "fake", "--data", dataset(t, "refer.json"), "--set", "held", "--k", "3", "--out", out)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"refer, model fake", `set "held", k=3`, "missed 0, asked 0, unusable 0", "k=3): missed", "differs: want none"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%s", want, stdout)
		}
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), `"fake"`) {
		t.Errorf("the report was not written: %v %s", err, b)
	}
	if _, stdout, _ := execEnv(t, nil, "refer", "--url", url, "--model", "fake", "--data", dataset(t, "refer.json"), "--set", "dev"); !strings.Contains(stdout, "not judged") {
		t.Errorf("a run of the other set with k=1 is judged:\n%s", stdout)
	}
	_, stdout, _ = execEnv(t, nil, "refer", "--url", url, "--model", "fake", "--data", dataset(t, "ending.json"), "--set", "held", "--k", "3")
	if !strings.Contains(stdout, "prompt ending@") || !strings.Contains(stdout, "bar for offering a capability that cancels (held, k=3): missed") {
		t.Errorf("the question what to cancel is not measured against its own bar:\n%s", stdout)
	}
}

// A run with terms is compared with the one of the product on the same cases.
func TestTheReferTargetComparesAVariantOfTheTermsWithTheProduct(t *testing.T) {
	answer := `{"answer":{"english":"","thing":"none"}}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": answer}, "prompt_eval_count": 1500, "eval_count": 9})
	}))
	t.Cleanup(s.Close)
	base := filepath.Join(t.TempDir(), "off.json")
	args := []string{"refer", "--url", s.URL, "--model", "fake", "--data", dataset(t, "refer.json"), "--set", "dev"}
	if code, stdout, stderr := execEnv(t, nil, append(args, "--out", base)...); code != 0 || !strings.Contains(stdout, "terms off") || !strings.Contains(stdout, "prompt refer@") {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	args = append(args, "--terms", "related", "--baseline", base)
	code, stdout, stderr := execEnv(t, nil, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("the same answers end with %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"terms related", "prompt refer-terms@", "input tokens p50 1500", "no regression against the baseline"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%s", want, stdout)
		}
	}
	answer = `{"answer":{"english":"","thing":"1"}}`
	if code, stdout, _ = execEnv(t, nil, args...); code != 1 || !strings.Contains(stdout, "REGRESSION:") || !strings.Contains(stdout, "wrong things, 0 before") {
		t.Errorf("wrong things end with %d:\n%s", code, stdout)
	}
	for name, bad := range map[string][]string{
		"no such variant":        {"--terms", "graph"},
		"no terms for an ending": {"--data", dataset(t, "ending.json")},
		"no report":              {"--baseline", dataset(t, "refer.json")},
		"no file":                {"--baseline", base + ".no"},
	} {
		if code, _, stderr := execEnv(t, nil, append(slices.Clone(args), bad...)...); code != 2 || stderr == "" {
			t.Errorf("%s ends with %d: %s", name, code, stderr)
		}
	}
}

// The selector target measures every size and way to pick, tells of the tokens the server counted, and ends with 1 when fewer runs than in
// the baseline have the complete set.
func TestTheSelectorTargetComparesTheSizesAndFindsARegression(t *testing.T) {
	answer, tokens := `{"answer":{"capabilities":["taxi.book"]}}`, 1200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": answer}, "prompt_eval_count": tokens, "eval_count": 9})
	}))
	t.Cleanup(s.Close)
	dir := t.TempDir()
	data, base, out := filepath.Join(dir, "cases.json"), filepath.Join(dir, "base.json"), filepath.Join(dir, "out.json")
	if err := os.WriteFile(data, []byte(`{"version":1,"cases":[{"id":"a","set":"dev","lang":"en","say":"A cab at ten","want":["taxi.book"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{
		"selector", "--url", s.URL, "--model", "fake", "--data", data, "--catalog", dataset(t, "selector-catalog.json"),
		"--approaches", "index", "--sizes", "0,200", "--k", "2",
	}
	code, stdout, stderr := execEnv(t, nil, append(args, "--out", base)...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"selector, model fake", "index, 200 capabilities", "right in every run: 1 of 1 cases", "input tokens p50 1200", "language en: 2 of 2"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%s", want, stdout)
		}
	}

	if code, stdout, _ = execEnv(t, nil, append(args, "--baseline", base)...); code != 0 {
		t.Errorf("the same answers end with %d:\n%s", code, stdout)
	}
	answer = `{"answer":{"capabilities":["web.search"]}}`
	code, stdout, _ = execEnv(t, nil, append(args, "--baseline", base, "--tol-incomplete", "1", "--out", out)...)
	if code != 1 || !strings.Contains(stdout, "REGRESSION: index of 200: 2 runs without the complete set") || !strings.Contains(stdout, "missing [taxi.book]") {
		t.Errorf("worse answers end with %d:\n%s", code, stdout)
	}
	tokens = 16384 // what a server counts that cut the prompt
	code, stdout, _ = execEnv(t, nil, append(args, "--baseline", base)...)
	if code != 1 || !strings.Contains(stdout, "INVALID: the prompt did not fit the window in 2 runs") || !strings.Contains(stdout, "only 0 runs could be judged") {
		t.Errorf("cut prompts end with %d:\n%s", code, stdout)
	}
	if code, _, stderr = execEnv(t, nil, append(args, "--approaches", "graph")...); code != 2 || !strings.Contains(stderr, "graph") {
		t.Errorf("an unknown approach ends with %d: %s", code, stderr)
	}
}

// The terms target measures the variants on the same questions and says of each bar whether it is met.
func TestTheTermsTargetComparesTheVariants(t *testing.T) {
	var ans atomic.Value
	ans.Store(`{"answer":{"because":"","option":"1"}}`) // the same for every variant, so nothing helps
	url := server(t, &ans)
	out := filepath.Join(t.TempDir(), "terms.json")
	args := []string{"terms", "--url", url, "--model", "fake", "--data", dataset(t, "terms.json"), "--terms", dataset(t, "terms"), "--set", "held", "--k", "3", "--out", out}
	code, stdout, stderr := execEnv(t, nil, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"terms, model fake, prompt terms-eval@1#", `set "held", k=3`, "names    exact", "excerpt  exact", "the meanings help: no (+0.0 points)", "the relations help: no (+0.0 points)", "differs: related"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%s", want, stdout)
		}
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), `"fake"`) {
		t.Errorf("the report was not written: %v %s", err, b)
	}
	if _, stdout, _ := execEnv(t, nil, append(args, "--variants", "names,all")...); strings.Count(stdout, "not judged") != 2 {
		t.Errorf("two of the variants are judged:\n%s", stdout)
	}
	for variants, want := range map[string]string{"off": `"off"`, "names,names": "there twice", "": "none of"} {
		if code, _, stderr := execEnv(t, nil, append(args, "--variants", variants)...); code != 2 || !strings.Contains(stderr, want) {
			t.Errorf("--variants %q: exit %d, %s", variants, code, stderr)
		}
	}
	if code, _, stderr := execEnv(t, nil, append(args, "--terms", t.TempDir())...); code != 2 || !strings.Contains(stderr, "read the terms") {
		t.Errorf("a directory without terms: exit %d, %s", code, stderr)
	}
}

// The glossary target lets the agent answer freely and a judge read the answer.
func TestTheGlossaryTargetComparesTheArms(t *testing.T) {
	var ans atomic.Value
	ans.Store(`{"answer":{"because":"","option":"1"}}`) // the agent says it and the judge too, in every arm
	url := server(t, &ans)
	out := filepath.Join(t.TempDir(), "glossary.json")
	args := []string{"glossary", "--url", url, "--model", "fake", "--data", dataset(t, "glossary.json"), "--glossaries", dataset(t, "glossaries"), "--judge-model", "reader", "--set", "held", "--k", "3", "--out", out}
	code, stdout, stderr := execEnv(t, nil, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	for _, want := range []string{"by reader", "glossary, model fake, prompt react@", "judge glossary-judge@2#", "none         company", "failed 0", "a glossary in a block helps: no (+0.0 points)", "plain questions stay right with the arm block: yes", "differs: block-german"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the output misses %q:\n%s", want, stdout)
		}
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), `"answer"`) {
		t.Errorf("the report holds no answers: %v %s", err, b)
	}
	for arms, want := range map[string]string{"graph": `"graph"`, "none,none": "there twice", "": "none of"} {
		if code, _, stderr := execEnv(t, nil, append(args, "--arms", arms)...); code != 2 || !strings.Contains(stderr, want) {
			t.Errorf("--arms %q: exit %d, %s", arms, code, stderr)
		}
	}
	if code, _, stderr := execEnv(t, nil, append(args, "--glossaries", t.TempDir())...); code != 2 || !strings.Contains(stderr, "the glossary") {
		t.Errorf("a directory without glossaries: exit %d, %s", code, stderr)
	}
}

// The answers come from the measured model and are read by the other one, which is asked only after all of them.
func TestTheGlossaryTargetReadsTheAnswersWithTheOtherModel(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		asked = append(asked, body.Model)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": `{"answer":{"because":"","option":"1"}}`}})
	}))
	defer s.Close()
	code, stdout, stderr := execEnv(t, nil, "glossary", "--url", s.URL, "--model", "agent", "--judge-model", "reader", "--arms", "none,text", "--set", "dev",
		"--data", dataset(t, "glossary.json"), "--glossaries", dataset(t, "glossaries"))
	if code != 0 {
		t.Fatalf("exit %d:\n%s%s", code, stdout, stderr)
	}
	want := slices.Concat(slices.Repeat([]string{"agent"}, 72), slices.Repeat([]string{"reader"}, 72))
	if !slices.Equal(asked, want) {
		t.Errorf("the models were asked in the order %v", asked)
	}
}
