// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/pflag"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

// matrixModel says "we are 4" and is then done, except for an aggressive persona, which is done at once, so that its runs fail. It
// records the seed of every conversation: -1 when none was asked for.
type matrixModel struct {
	mu     sync.Mutex
	opened []models.Config
	calls  []seededCall
}

type seededCall struct {
	seed           int
	system, prompt string
}

func (m *matrixModel) answer(seed int, system, prompt string) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, seededCall{seed, system, prompt})
	if strings.Contains(system, "Tone: Aggressive") || spoke(prompt) {
		return json.RawMessage(`{"action":"done","text":"","choice":"","facts_used":[]}`), nil
	}
	return json.RawMessage(userAnswer(prompt)), nil
}

// spoke says whether the user already said its step: fillers can stand anywhere in it, the number cannot change.
func spoke(prompt string) bool {
	return slices.ContainsFunc(strings.Split(prompt, "\n"), func(l string) bool { return strings.HasPrefix(l, "You: ") && strings.Contains(l, "4") })
}

func (m *matrixModel) Propose(_ context.Context, system, user string, _ json.RawMessage) (json.RawMessage, error) {
	return m.answer(-1, system, user)
}

func (m *matrixModel) Seeded(seed int) simuser.Model { return seededFake{m, seed} }

type seededFake struct {
	m    *matrixModel
	seed int
}

func (s seededFake) Propose(_ context.Context, system, user string, _ json.RawMessage) (json.RawMessage, error) {
	return s.m.answer(s.seed, system, user)
}

func (m *matrixModel) config(name string) Config {
	return Config{Name: name, Codes: TestCodes, VerifyTarget: true, openUserModel: func(_ context.Context, c models.Config) (simuser.Model, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.opened = append(m.opened, c)
		return m, nil
	}}
}

type command = func(context.Context, []string, *bytes.Buffer, *bytes.Buffer) int

func (m *matrixModel) exec(f command, args []string) (int, string) {
	var out, errb bytes.Buffer
	code := f(context.Background(), args, &out, &errb)
	return code, out.String() + errb.String()
}

// asTheCLI runs a command as runtime/app/cli does: the options are bound to a pflag set and the action gets the other arguments.
func asTheCLI(configure func(*pflag.FlagSet, Config) Action, c Config) command {
	return func(ctx context.Context, args []string, stdout, stderr *bytes.Buffer) int {
		fs := pflag.NewFlagSet(c.Name, pflag.ContinueOnError)
		fs.SetOutput(stderr)
		action := configure(fs, c)
		if err := fs.Parse(args); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return c.Codes.Usage
		}
		return action(ctx, fs.Args(), stdout, stderr)
	}
}

func (m *matrixModel) run(args ...string) (int, string) {
	return m.exec(asTheCLI(ConfigureRun, m.config("robotelos test run")), args)
}

func (m *matrixModel) resume(args ...string) (int, string) {
	return m.exec(asTheCLI(ConfigureResume, m.config("robotelos test resume")), args)
}

func (m *matrixModel) regrade(args ...string) (int, string) {
	return m.exec(func(ctx context.Context, a []string, o, e *bytes.Buffer) int {
		return Regrade(ctx, a, o, e, m.config("robotelos test regrade"))
	}, args)
}

func (m *matrixModel) diff(args ...string) (int, string) {
	return m.exec(func(ctx context.Context, a []string, o, e *bytes.Buffer) int {
		return Diff(ctx, a, o, e, m.config("robotelos test diff"))
	}, args)
}

// matrixReport reads the fields of a report that a persona matrix adds, as they are written.
type matrixReport struct {
	K     int `json:"k"`
	Specs []struct {
		ID      string          `json:"id"`
		Persona string          `json:"persona"`
		Runs    []e2e.RunResult `json:"runs"`
	} `json:"specs"`
	Rows []struct {
		Persona    string   `json:"persona"`
		Passed     int      `json:"passed"`
		Graded     int      `json:"graded"`
		Runs       int      `json:"runs"`
		Rate       float64  `json:"rate"`
		Low        float64  `json:"low"`
		High       float64  `json:"high"`
		Difference *float64 `json:"difference"`
	} `json:"persona_summary"`
	Metrics e2e.Metrics `json:"metrics"`
}

func reportOf(t *testing.T, path string) matrixReport {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r matrixReport
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

type planRow struct {
	ID         string `json:"id"`
	Cell       string `json:"cell"`
	SpecID     string `json:"spec_id"`
	SpecDigest string `json:"spec_digest"`
	Repeat     int    `json:"repeat"`
	Persona    string `json:"persona"`
}

func planOf(t *testing.T, dir string) []planRow {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Trials []planRow `json:"trials"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p.Trials
}

// matrixSetup is a target, the two specs of mixedSpecs and two persona files: Polite passes, Rude (aggressive) fails the played spec.
type matrixSetup struct {
	url, specs, polite, rude, list string
}

func newMatrix(t *testing.T) matrixSetup {
	t.Helper()
	url, _ := startStating(t, "local", "sandbox")
	dir := t.TempDir()
	s := matrixSetup{
		url: url, specs: mixedSpecs(t),
		polite: writeFile(t, filepath.Join(dir, "polite.json"), `{"name":"Polite one","tone":"Polite"}`),
		rude:   writeFile(t, filepath.Join(dir, "rude.json"), `{"name":"Rude","tone":"Aggressive"}`),
	}
	s.list = "as-written," + s.polite + "," + s.rude
	return s
}

func (s matrixSetup) args(t *testing.T, list string, more ...string) []string {
	t.Helper()
	return userArgs(t, s.url, s.specs, modelFlags(append([]string{"--persona", list}, more...)...)...)
}

// start runs a matrix job into a new directory and wants the exit code.
func (s matrixSetup) start(t *testing.T, m *matrixModel, want int, list string, more ...string) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "job")
	code, out := m.run(s.args(t, list, append([]string{"--job-dir", dir, "--user-seed", "7"}, more...)...)...)
	if code != want {
		t.Fatalf("exit %d, want %d:\n%s", code, want, out)
	}
	return dir, out
}

func TestAPersonaMatrixRunsEverySpecKTimesForEveryPersona(t *testing.T) {
	s := newMatrix(t)
	m := &matrixModel{}
	// The failing persona's runs count as runs do: the exit code is that of a failure.
	dir, out := s.start(t, m, 1, s.list, "--k", "2")

	plan := planOf(t, dir)
	ids, cells := map[string]bool{}, map[string]bool{}
	for _, p := range plan {
		ids[p.ID], cells[p.Cell] = true, true
	}
	if len(plan) != 12 || len(ids) != 12 || len(cells) != 6 {
		t.Fatalf("%d trials, %d ids, %d cells: %+v", len(plan), len(ids), len(cells), plan)
	}

	r := reportOf(t, filepath.Join(dir, "result.json"))
	var got []string
	for _, sp := range r.Specs {
		got = append(got, fmt.Sprintf("%s/%s/%d", sp.ID, sp.Persona, len(sp.Runs)))
	}
	want := []string{"echo/as-written/2", "echo/Polite one/2", "echo/Rude/2", "played/as-written/2", "played/Polite one/2", "played/Rude/2"}
	if !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	if r.K != 2 || r.Metrics.Runs != 12 || r.Metrics.Specs != 6 || r.Metrics.PassK != 5 || r.Metrics.Failed != 2 {
		t.Errorf("k %d, %+v", r.K, r.Metrics)
	}
	// as-written has no persona file here; the others record theirs.
	if p := r.Specs[3].Runs[0].Persona; p != nil {
		t.Errorf("as-written recorded %+v", p)
	}
	if p := r.Specs[5].Runs[0].Persona; p == nil || *p != refOf(t, s.rude) {
		t.Errorf("rude recorded %+v", p)
	}

	if len(r.Rows) != 3 {
		t.Fatalf("%+v", r.Rows)
	}
	for i, w := range []struct {
		name   string
		passed int
		diff   float64
	}{{"as-written", 4, 0}, {"Polite one", 4, 0}, {"Rude", 2, -0.5}} {
		row := r.Rows[i]
		low, high := evals.Wilson(w.passed, 4)
		if row.Persona != w.name || row.Passed != w.passed || row.Graded != 4 || row.Runs != 4 || row.Rate != float64(w.passed)/4 || row.Low != low || row.High != high {
			t.Errorf("row %d: %+v", i, row)
		}
		switch {
		case i == 0 && row.Difference != nil:
			t.Errorf("as-written has a difference from itself: %v", *row.Difference)
		case i > 0 && (row.Difference == nil || math.Abs(*row.Difference-w.diff) > 1e-9):
			t.Errorf("row %d: difference %v", i, row.Difference)
		}
	}
	for _, line := range []string{"persona as-written", "persona Polite one", "persona Rude", "2 of 4 graded runs passed", "-50.0 points", "played [Rude]"} {
		if !strings.Contains(out, line) {
			t.Errorf("the summary lacks %q:\n%s", line, out)
		}
	}

	job := jobOf(t, dir)
	if len(job.Personas) != 0 {
		t.Errorf("a matrix job records its personas in persona_matrix only: %+v", job.Personas)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "job.json"))
	if !strings.Contains(string(raw), `"persona_matrix"`) {
		t.Errorf("%s", raw)
	}
}

func TestAsWrittenKeepsThePersonaRefOfASpec(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	specs := refSpecs(t, "personas/own.json")
	rude := writeFile(t, filepath.Join(t.TempDir(), "rude.json"), `{"name":"Rude","tone":"Aggressive"}`)
	m := &matrixModel{}
	dir := filepath.Join(t.TempDir(), "job")
	if code, out := m.run(userArgs(t, url, specs, modelFlags("--job-dir", dir, "--persona", "as-written,"+rude)...)...); code != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	r := reportOf(t, filepath.Join(dir, "result.json"))
	own := refOf(t, filepath.Join(specs, "personas", "own.json"))
	if p := r.Specs[0].Runs[0].Persona; p == nil || *p != own || r.Specs[0].Persona != "as-written" {
		t.Errorf("%+v %+v", r.Specs[0], p)
	}
	if !strings.Contains(m.calls[0].system, "Tone: Polite") {
		t.Errorf("%s", m.calls[0].system)
	}
	// The persona_ref file of as-written is held to its digest too.
	writeFile(t, filepath.Join(specs, "personas", "own.json"), `{"name":"Own","tone":"Direct"}`)
	if code, out := m.resume(dir); code != 2 || !strings.Contains(out, "persona") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestAHalfFinishedMatrixIsResumedAndRegraded(t *testing.T) {
	s := newMatrix(t)
	m := &matrixModel{}
	dir, _ := s.start(t, m, 1, s.list, "--k", "2")
	before := reportOf(t, filepath.Join(dir, "result.json"))
	var removed int
	for i, p := range planOf(t, dir) {
		if i%2 == 1 {
			if err := os.RemoveAll(filepath.Join(dir, "trials", p.ID)); err != nil {
				t.Fatal(err)
			}
			removed++
		}
	}
	if err := os.Remove(filepath.Join(dir, "result.json")); err != nil {
		t.Fatal(err)
	}
	if code, out := m.resume(dir, "--persona", s.list); code != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	after := reportOf(t, filepath.Join(dir, "result.json"))
	if removed != 6 || fmt.Sprintf("%+v", after.Rows[2].Passed) != fmt.Sprintf("%+v", before.Rows[2].Passed) || after.Metrics.Runs != 12 || after.Metrics.Passed != before.Metrics.Passed {
		t.Errorf("removed %d, %+v against %+v", removed, after.Metrics, before.Metrics)
	}
	// Without the flag the job's own personas are read.
	if code, out := m.resume(dir); code != 1 {
		t.Errorf("exit %d:\n%s", code, out)
	}

	code, out := m.regrade(dir)
	if code != 1 || !strings.Contains(out, "persona Rude") {
		t.Fatalf("regrade: exit %d:\n%s", code, out)
	}
	got := reportOf(t, filepath.Join(dir, "regrades", "1", "result.json"))
	if len(got.Rows) != 3 || got.Rows[2].Passed != 2 || len(got.Specs) != 6 || got.Specs[5].Persona != "Rude" || len(got.Specs[5].Runs) != 2 {
		t.Errorf("%+v", got)
	}

	other := writeFile(t, filepath.Join(t.TempDir(), "other.json"), `{"name":"Other"}`)
	for name, list := range map[string]string{
		"another file": "as-written," + s.polite + "," + other,
		"fewer":        "as-written," + s.polite,
		"other order":  s.polite + ",as-written," + s.rude,
		"one file":     s.polite,
	} {
		if code, out := m.resume(dir, "--persona", list); code != 2 || !strings.Contains(out, "persona") {
			t.Errorf("%s: exit %d:\n%s", name, code, out)
		}
	}
	store := t.TempDir()
	base := filepath.Join(dir, "result.json")
	for name, extra := range map[string][]string{
		"baseline": {"--baseline", base}, "latest": {"--baseline-latest"}, "store": {"--store", store}, "suite": {"--suite", "s"},
		"store and suite": {"--store", store, "--suite", "s", "--baseline-latest"},
	} {
		if code, out := m.resume(append([]string{dir}, extra...)...); code != 2 || !strings.Contains(out, "persona matrix") {
			t.Errorf("resume %s: exit %d:\n%s", name, code, out)
		}
	}
	writeFile(t, s.rude, `{"name":"Rude","tone":"Direct"}`)
	if code, out := m.resume(dir); code != 2 || !strings.Contains(out, "persona") {
		t.Errorf("a changed persona: exit %d:\n%s", code, out)
	}
}

func TestDiffMatchesMatrixJobsBySpecAndPersona(t *testing.T) {
	s := newMatrix(t)
	m := &matrixModel{}
	base, _ := s.start(t, m, 1, s.list)
	reordered, _ := s.start(t, m, 1, s.rude+","+s.polite+",as-written")
	if code, out := m.diff(base, reordered); code != 0 || !strings.Contains(out, "no regression") {
		t.Errorf("the same personas in another order: exit %d:\n%s", code, out)
	}
	fewer, _ := s.start(t, m, 0, "as-written,"+s.polite)
	if code, out := m.diff(base, fewer); code != 2 || !strings.Contains(out, "personas") {
		t.Errorf("other personas: exit %d:\n%s", code, out)
	}
	plain := filepath.Join(t.TempDir(), "plain")
	if code, out := m.run(userArgs(t, s.url, s.specs, modelFlags("--job-dir", plain, "--user-seed", "7")...)...); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for name, dirs := range map[string][2]string{"matrix base": {base, plain}, "matrix compared": {plain, base}} {
		if code, out := m.diff(dirs[0], dirs[1]); code != 2 || !strings.Contains(out, "persona matrix") {
			t.Errorf("%s: exit %d:\n%s", name, code, out)
		}
	}
	writeFile(t, s.rude, `{"name":"Rude","tone":"Direct"}`)
	changed, _ := s.start(t, m, 0, s.list)
	if code, out := m.diff(base, changed); code != 2 || !strings.Contains(out, "persona Rude of spec echo differs") {
		t.Errorf("another digest: exit %d:\n%s", code, out)
	}
	// A cell that got worse is named by spec and persona.
	writeFile(t, s.polite, `{"name":"Polite one","tone":"Polite"}`)
	worse, _ := s.start(t, m, 0, s.list)
	plan := planOf(t, worse)
	for _, p := range plan {
		if p.SpecID == "played" && p.Persona == "Rude" {
			setVerdict(t, filepath.Join(worse, "result.json"), "played", "Rude", evals.VerdictFail)
		}
	}
	if code, out := m.diff(changed, worse); code != 1 || !strings.Contains(out, "spec played (persona Rude)") {
		t.Errorf("a worse cell: exit %d:\n%s", code, out)
	}
}

// setVerdict changes the verdict of the runs of one cell of a report.
func setVerdict(t *testing.T, path, spec, persona string, v evals.Verdict) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r map[string]any
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	for _, s := range r["specs"].([]any) {
		sp := s.(map[string]any)
		if sp["id"] == spec && sp["persona"] == persona {
			for _, run := range sp["runs"].([]any) {
				run.(map[string]any)["verdict"] = string(v)
			}
		}
	}
	if raw, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAPersonaMatrixThatCannotBeRunIsRefusedBeforeTheTargetIsContacted(t *testing.T) {
	const nowhere = "ws://127.0.0.1:1/v1/ws"
	dir := t.TempDir()
	good := writeFile(t, filepath.Join(dir, "good.json"), `{"name":"Good"}`)
	same := writeFile(t, filepath.Join(dir, "same.json"), `{"name":"Good","tone":"Polite"}`)
	reserved := writeFile(t, filepath.Join(dir, "reserved.json"), `{"name":"as-written"}`)
	bad := writeFile(t, filepath.Join(dir, "bad.json"), `{"nom":"x"}`)
	job := filepath.Join(t.TempDir(), "job")
	with := func(list string, more ...string) []string {
		return verifiedArgs(t, nowhere, append([]string{"--persona", list, "--job-dir", job}, more...)...)
	}
	list := "as-written," + good
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no job dir":      {verifiedArgs(t, nowhere, "--persona", list), "needs --job-dir"},
		"missing file":    {with("as-written," + good + ".none"), "open persona"},
		"bad file":        {with(good + "," + bad), "PersonaSpec"},
		"empty entry":     {with(good + ","), "empty"},
		"duplicate name":  {with(good + "," + same), `two personas named "Good"`},
		"as-written file": {with(good + "," + reserved), "reserved"},
		"as-written two":  {with("as-written,as-written"), `two personas named "as-written"`},
		"missing ref":     {userArgs(t, nowhere, refSpecs(t, "personas/none.json"), modelFlags("--persona", list, "--job-dir", job)...), "open persona"},
		"baseline":        {with(list, "--baseline", good), "persona matrix"},
		"baseline latest": {with(list, "--baseline-latest"), "persona matrix"},
		"store":           {with(list, "--store", dir), "persona matrix"},
		"suite":           {with(list, "--suite", "s"), "persona matrix"},
		"sweep":           {verifiedArgs(t, nowhere, "--persona", list, "--sweep"), "does not go with --sweep"},
		"voice":           {with(list, "--channel", "voice", "--caller-url", "http://127.0.0.1:1"), "text channel only"},
	} {
		t.Setenv("ROBOTELOS_E2E_CALLER_TOKEN", "c")
		code, out := execVerified(t, tc.args...)
		if code != 2 || !strings.Contains(out, tc.want) {
			t.Errorf("%s: exit %d, want %q:\n%s", name, code, tc.want, out)
		}
	}
	if code, out := exec(t, verifiedArgs(t, nowhere, "--persona", list)...); code != 2 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("robotelos-e2e: exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(job); !os.IsNotExist(err) {
		t.Errorf("a refused run left a job: %v", err)
	}
}

func TestAJobWithOnePersonaOrNoneIsWrittenAsBefore(t *testing.T) {
	s := newMatrix(t)
	// as-written alone is no persona, and a path that has a comma is still one file.
	comma := writeFile(t, filepath.Join(t.TempDir(), "a,b.json"), `{"name":"Comma","tone":"Polite"}`)
	for name, flags := range map[string][]string{"none": nil, "one": {"--persona", s.polite}, "as-written": {"--persona", "as-written"}, "comma": {"--persona", comma}} {
		m := &matrixModel{}
		dir := filepath.Join(t.TempDir(), "job")
		code, out := m.run(userArgs(t, s.url, s.specs, modelFlags(append([]string{"--job-dir", dir}, flags...)...)...)...)
		if code != 0 || strings.Contains(out, "graded runs passed") {
			t.Fatalf("%s: exit %d:\n%s", name, code, out)
		}
		job := jobOf(t, dir)
		for i, p := range planOf(t, dir) {
			sum := sha256.Sum256([]byte(job.Specs[i].Digest + "\x00" + job.Profile + "\x00text"))
			if p.Cell != hex.EncodeToString(sum[:])[:12] || p.ID != p.Cell+"-r1" {
				t.Errorf("%s: the cell of %s is not as before: %+v", name, p.SpecID, p)
			}
		}
		for _, f := range []string{"job.json", "plan.json", "result.json"} {
			raw, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				t.Fatal(err)
			}
			for _, added := range []string{"persona_matrix", "persona_summary", `"persona": "`} {
				if strings.Contains(string(raw), added) {
					t.Errorf("%s: %s holds %s:\n%s", name, f, added, raw)
				}
			}
		}
		if (name == "none" || name == "as-written") != (len(job.Personas) == 0) {
			t.Errorf("%s: %+v", name, job.Personas)
		}
		if job.Temperature == nil || *job.Temperature != 0 {
			t.Errorf("%s: temperature %v", name, job.Temperature)
		}
		for _, c := range m.calls {
			if c.seed != -1 {
				t.Errorf("%s: a seed was sent at temperature 0: %d", name, c.seed)
			}
		}
		if code, out := m.resume(dir); code != 0 {
			t.Errorf("%s: resume: exit %d:\n%s", name, code, out)
		}
		if code, out := m.resume(dir, "--persona", s.list); code != 2 || !strings.Contains(out, "persona") {
			t.Errorf("%s: a list on resume: exit %d:\n%s", name, code, out)
		}
	}
}

// seedOf is the documented derivation for the job seed 7 of these tests: the first eight bytes of
// sha256("robotelos-user-seed/1\n<job seed>\n<repeat>"), modulo 2^31-1.
func seedOf(repeat int) int {
	sum := sha256.Sum256(fmt.Appendf(nil, "robotelos-user-seed/1\n7\n%d", repeat))
	return int(binary.BigEndian.Uint64(sum[:8]) % math.MaxInt32)
}

func TestATemperatureGivesEveryRepeatItsOwnSeed(t *testing.T) {
	s := newMatrix(t)
	speaking := writeFile(t, filepath.Join(t.TempDir(), "um.json"), `{"name":"Um","tone":"Polite","speech":{"fillers":["um","uh","er","ah","oh","hm"]}}`)
	m := &matrixModel{}
	// The fillers change what the agent echoes, so that persona fails the criterion about it: exit 1.
	dir, out := s.start(t, m, 1, "as-written,"+s.polite+","+speaking, "--k", "3", "--user-temperature", "0.7")
	if job := jobOf(t, dir); job.Temperature == nil || *job.Temperature != 0.7 {
		t.Fatalf("%+v\n%s", job.Temperature, out)
	}
	if len(m.opened) != 1 || m.opened[0].Planner.Temperature != 0.7 {
		t.Fatalf("%+v", m.opened)
	}
	// The seeds in the order of the conversations: repeat 1 to 3, the same for every persona.
	conversations := func(calls []seededCall) []int {
		var out []int
		for _, c := range calls {
			if !spoke(c.prompt) {
				out = append(out, c.seed)
			}
		}
		return out
	}
	one, two, three := seedOf(1), seedOf(2), seedOf(3)
	if one == two || two == three || one == three {
		t.Fatalf("%d %d %d", one, two, three)
	}
	if got, want := conversations(m.calls), []int{one, two, three, one, two, three, one, two, three}; !slices.Equal(got, want) {
		t.Fatalf("seeds %v, want %v", got, want)
	}

	// The speech effects use the same seed.
	p, err := personas.Load(speaking)
	if err != nil {
		t.Fatal(err)
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte("we are 4"))
	r := reportOf(t, filepath.Join(dir, "result.json"))
	cell := r.Specs[5]
	if cell.ID != "played" || cell.Persona != "Um" {
		t.Fatalf("%+v", cell)
	}
	for i, run := range cell.Runs {
		want := personas.Apply("we are 4", []string{"4"}, p.GetSpeech(), int64(seedOf(i+1))^int64(h.Sum64()))
		var said []string
		for _, e := range run.Transcript {
			said = append(said, e.Text)
		}
		if !slices.Contains(said, want) {
			t.Errorf("repeat %d: %q not in %q", i+1, want, said)
		}
	}

	// A resumed trial gets the seed its repeat had.
	for _, p := range planOf(t, dir) {
		if p.SpecID == "played" && p.Persona == "Polite one" && p.Repeat == 2 {
			if err := os.RemoveAll(filepath.Join(dir, "trials", p.ID)); err != nil {
				t.Fatal(err)
			}
		}
	}
	again := &matrixModel{}
	if code, out := again.resume(dir); code != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := conversations(again.calls); !slices.Equal(got, []int{two}) || again.opened[0].Planner.Temperature != 0.7 {
		t.Errorf("resumed with %v, temperature %v", got, again.opened[0].Planner.Temperature)
	}
	if code, out := again.resume(dir, "--user-temperature", "0.7"); code != 1 {
		t.Errorf("the same temperature again: exit %d:\n%s", code, out)
	}
	if code, out := again.resume(dir, "--user-temperature", "0.2"); code != 2 || !strings.Contains(out, "user temperature") {
		t.Errorf("another temperature: exit %d:\n%s", code, out)
	}
}

func TestAUserTemperatureThatCannotBeUsedIsRefused(t *testing.T) {
	const nowhere = "ws://127.0.0.1:1/v1/ws"
	job := filepath.Join(t.TempDir(), "job")
	m := &matrixModel{}
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"without a model": {verifiedArgs(t, nowhere, "--user-temperature", "0.5", "--job-dir", job), "need --user-model"},
		"zero without":    {verifiedArgs(t, nowhere, "--user-temperature", "0", "--job-dir", job), "need --user-model"},
		"below":           {userArgs(t, nowhere, mixedSpecs(t), modelFlags("--job-dir", job, "--user-temperature", "-0.1")...), "0 to 2"},
		"above":           {userArgs(t, nowhere, mixedSpecs(t), modelFlags("--job-dir", job, "--user-temperature", "2.1")...), "0 to 2"},
		"not a number":    {userArgs(t, nowhere, mixedSpecs(t), modelFlags("--job-dir", job, "--user-temperature", "NaN")...), "0 to 2"},
	} {
		if code, out := m.run(tc.args...); code != 2 || !strings.Contains(out, tc.want) {
			t.Errorf("%s: exit %d:\n%s", name, code, out)
		}
	}
	if code, out := exec(t, verifiedArgs(t, nowhere, "--user-temperature", "0.5")...); code != 2 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("robotelos-e2e: exit %d:\n%s", code, out)
	}
}

func TestTheSeedReachesTheOllamaServerOnlyAboveTemperatureZero(t *testing.T) {
	var mu sync.Mutex
	var options []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": []string{"completion"}})
		case "/api/chat":
			var body struct {
				Options  map[string]any `json:"options"`
				Messages []struct{ Content string }
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			options = append(options, body.Options)
			mu.Unlock()
			answer := userAnswer(body.Messages[len(body.Messages)-1].Content)
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "qwen3:8b", "done": true, "done_reason": "stop", "message": map[string]string{"role": "assistant", "content": answer}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]string{{"name": "qwen3:8b", "model": "qwen3:8b"}}})
		}
	}))
	t.Cleanup(server.Close)
	url, _ := startStating(t, "local", "sandbox")
	specs := mixedSpecs(t)
	run := func(temperature string) []map[string]any {
		options = nil
		args := userArgs(t, url, specs, "--user-model", "qwen3:8b", "--user-model-url", server.URL, "--user-seed", "7",
			"--user-temperature", temperature, "--k", "2", "--job-dir", filepath.Join(t.TempDir(), "job"))
		var out, errb bytes.Buffer
		runner := asTheCLI(ConfigureRun, Config{Name: "robotelos test run", Codes: TestCodes, VerifyTarget: true})
		if code := runner(context.Background(), args, &out, &errb); code != 0 {
			t.Fatalf("exit %d:\n%s%s", code, out.String(), errb.String())
		}
		mu.Lock()
		defer mu.Unlock()
		return options
	}
	for _, o := range run("0") {
		if _, sent := o["seed"]; sent || o["temperature"] != 0.0 {
			t.Errorf("at temperature 0: %v", o)
		}
	}
	got := run("0.8")
	var seeds []float64
	for _, o := range got {
		seed, _ := o["seed"].(float64)
		if o["temperature"] != 0.8 {
			t.Errorf("%v", o)
		}
		seeds = append(seeds, seed)
	}
	one, two := float64(seedOf(1)), float64(seedOf(2))
	if want := []float64{one, one, two, two}; !slices.Equal(seeds, want) {
		t.Errorf("seeds %v, want %v", seeds, want)
	}
}
