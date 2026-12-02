// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/e2e"
	"github.com/robotelos/robotelos/runtime/internal/personas"
	"github.com/robotelos/robotelos/runtime/internal/trials"
)

// fakeAccount is the seam of the CLI: it answers as the server's ListPersonas does, with every persona whose name or description holds the
// query, case-insensitive, so that the code under test has to pick the exact name itself.
type fakeAccount struct {
	mu       sync.Mutex
	id       string
	personas []*controlplanev1.Persona
	err      error
	calls    []accountCall
}

type accountCall struct {
	account string
	names   []string
}

var storedSeq atomic.Int64

func stored(name, tone string) *controlplanev1.Persona {
	return &controlplanev1.Persona{
		Id: fmt.Sprintf("00000000-0000-4000-8000-%012d", storedSeq.Add(1)), Name: name, Description: "a stored persona",
		Scope: "team", Language: "English", Tone: tone, Version: 3,
	}
}

func (f *fakeAccount) list(_ context.Context, account string, names []string) (AccountLookup, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, accountCall{account, slices.Clone(names)})
	if f.err != nil {
		return AccountLookup{}, f.err
	}
	out := AccountLookup{AccountID: f.id, Matches: map[string][]*controlplanev1.Persona{}}
	for _, n := range names {
		for _, p := range f.personas {
			if strings.Contains(strings.ToLower(p.GetName()), strings.ToLower(n)) || strings.Contains(strings.ToLower(p.GetDescription()), strings.ToLower(n)) {
				out.Matches[n] = append(out.Matches[n], p)
			}
		}
	}
	return out, nil
}

// asAccount is the configuration of a run that may read the personas of the fake account.
func (m *matrixModel) asAccount(f *fakeAccount) Config {
	c := m.config("robotelos test run")
	c.AccountPersonas = f.list
	return c
}

func (m *matrixModel) runAccount(f *fakeAccount, args ...string) (int, string) {
	return m.exec(asTheCLI(ConfigureRun, m.asAccount(f)), args)
}

func specOf(t *testing.T, p *controlplanev1.Persona) (*controlplanev1.PersonaSpec, e2e.PersonaRef) {
	t.Helper()
	spec, err := personas.FromAccount(p)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := e2e.PersonaRefOf(spec)
	if err != nil {
		t.Fatal(err)
	}
	return spec, *ref
}

// halfFinish removes every second trial of a job, as an interruption would, and its report.
func halfFinish(t *testing.T, dir string) {
	t.Helper()
	for i, p := range planOf(t, dir) {
		if i%2 == 1 {
			if err := os.RemoveAll(filepath.Join(dir, "trials", p.ID)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Remove(filepath.Join(dir, "result.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAMixedListOfAccountPersonasFilesAndAsWrittenRunsAndIsRecorded(t *testing.T) {
	s := newMatrix(t)
	m := &matrixModel{}
	f := &fakeAccount{id: "acct-1", personas: []*controlplanev1.Persona{stored("hesitant", "Polite"), stored("grumpy", "Aggressive"), stored("grumpy caller", "Polite")}}
	dir := filepath.Join(t.TempDir(), "job")
	list := "account:hesitant,account:grumpy," + s.polite + ",as-written"
	code, out := m.runAccount(f, s.args(t, list, "--job-dir", dir, "--user-seed", "7", "--account", "acct-1")...)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (the aggressive persona fails):\n%s", code, out)
	}
	if len(f.calls) != 1 || f.calls[0].account != "acct-1" || !slices.Equal(f.calls[0].names, []string{"hesitant", "grumpy"}) {
		t.Fatalf("the account is asked once for all names: %+v", f.calls)
	}

	r := reportOf(t, filepath.Join(dir, "result.json"))
	var rows []string
	for _, row := range r.Rows {
		rows = append(rows, row.Persona)
	}
	if !slices.Equal(rows, []string{"hesitant", "grumpy", "Polite one", "as-written"}) {
		t.Fatalf("%v", rows)
	}
	if r.Rows[0].Passed != r.Rows[0].Graded || r.Rows[1].Passed == r.Rows[1].Graded {
		t.Errorf("hesitant passes and grumpy does not: %+v", r.Rows)
	}

	hesitantSpec, hesitantRef := specOf(t, f.personas[0])
	job := jobOf(t, dir)
	if len(job.Matrix) != 4 || len(job.Personas) != 0 {
		t.Fatalf("%+v", job.Matrix)
	}
	got := job.Matrix[0]
	if got.Name != "hesitant" || got.Source != trials.SourceAccount || got.Path != "" || got.AccountID != "acct-1" || got.PersonaID != f.personas[0].Id || got.Version != 3 {
		t.Fatalf("%+v", got)
	}
	back, err := personas.FromSnapshot(got.Snapshot)
	if err != nil || back.GetTone() != hesitantSpec.GetTone() || back.GetName() != "hesitant" || back.GetScope() != "" {
		t.Fatalf("snapshot %s: %v", got.Snapshot, err)
	}
	for _, spec := range []string{"echo", "played"} {
		if rec := got.Specs[spec]; rec.Digest != hesitantRef.Digest || rec.Name != "hesitant" {
			t.Errorf("%s: %+v, want digest %s", spec, rec, hesitantRef.Digest)
		}
	}
	if p := r.Specs[4].Runs[0].Persona; p == nil || *p != hesitantRef {
		t.Errorf("the run records %+v, want %+v", p, hesitantRef)
	}
	if job.Matrix[2].Source != trials.SourceFile || job.Matrix[2].Path != s.polite || len(job.Matrix[2].Snapshot) != 0 {
		t.Errorf("a file: %+v", job.Matrix[2])
	}
	if job.Matrix[3].Name != e2e.AsWritten || job.Matrix[3].Source != "" || job.Matrix[3].Path != "" {
		t.Errorf("as-written: %+v", job.Matrix[3])
	}
	if !strings.Contains(out, "account:hesitant") || !strings.Contains(out, "acct-1") || !strings.Contains(out, "version 3") {
		t.Errorf("the output says which stored persona was played:\n%s", out)
	}
	// The credential of the login never reaches the job.
	raw, _ := os.ReadFile(filepath.Join(dir, "job.json"))
	if strings.Contains(string(raw), "secret-token") {
		t.Errorf("job.json holds a token")
	}
	played := 0
	for _, c := range m.calls {
		if strings.Contains(c.system, "Tone: Aggressive") {
			played++
		}
	}
	if played == 0 {
		t.Errorf("the model user was not given the stored persona: %v", m.calls)
	}
}

func TestAResumePlaysTheSnapshotAndNeverAsksTheAccount(t *testing.T) {
	s := newMatrix(t)
	m := &matrixModel{}
	f := &fakeAccount{id: "acct-1", personas: []*controlplanev1.Persona{stored("grumpy", "Aggressive"), stored("hesitant", "Polite")}}
	dir := filepath.Join(t.TempDir(), "job")
	list := "account:grumpy,account:hesitant"
	if code, out := m.runAccount(f, s.args(t, list, "--job-dir", dir, "--user-seed", "7", "--k", "2")...); code != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	before := reportOf(t, filepath.Join(dir, "result.json"))
	halfFinish(t, dir)

	// The stored persona changes meanwhile, and the account is not reachable: the resume has no seam.
	f.personas[0].Tone, f.personas[0].Version = "Polite", 4
	f.err = errors.New("the account must not be asked")
	m2 := &matrixModel{}
	if code, out := m2.resume(dir); code != 1 {
		t.Fatalf("resume: exit %d:\n%s", code, out)
	}
	after := reportOf(t, filepath.Join(dir, "result.json"))
	if after.Rows[0].Passed != before.Rows[0].Passed || after.Metrics.Runs != before.Metrics.Runs || after.Metrics.Failed != before.Metrics.Failed {
		t.Errorf("the resumed job plays the persona as it was: %+v against %+v", after.Metrics, before.Metrics)
	}
	if len(f.calls) != 1 {
		t.Errorf("the account was asked %d times", len(f.calls))
	}
	if !slices.ContainsFunc(m2.calls, func(c seededCall) bool { return strings.Contains(c.system, "Tone: Aggressive") }) {
		t.Errorf("the snapshot's tone was not played after the resume: %v", m2.calls)
	}

	// The same list may be given again, another may not.
	if code, out := m2.resume(dir, "--persona", list); code != 1 {
		t.Errorf("the job's own list: exit %d:\n%s", code, out)
	}
	for _, other := range []string{"account:grumpy", "account:hesitant,account:grumpy", "account:grumpy," + s.polite, "account:grumpy,account:other"} {
		if code, out := m2.resume(dir, "--persona", other); code != 2 || !strings.Contains(out, "persona") {
			t.Errorf("%s: exit %d:\n%s", other, code, out)
		}
	}
	// --account is not a flag of resume.
	if code, out := m2.resume(dir, "--account", "acct-1"); code != 2 || !strings.Contains(out, "account") {
		t.Errorf("--account on resume: exit %d:\n%s", code, out)
	}
	var o, e bytes.Buffer
	if code := Resume(context.Background(), []string{dir, "--account", "acct-1"}, &o, &e, m2.config("robotelos test resume")); code != 2 {
		t.Errorf("--account on Resume: exit %d: %s%s", code, o.String(), e.String())
	}
}

func TestAResumeRefusesASnapshotThatDoesNotMatchItsDigest(t *testing.T) {
	s := newMatrix(t)
	m := &matrixModel{}
	f := &fakeAccount{id: "acct-1", personas: []*controlplanev1.Persona{stored("grumpy", "Aggressive")}}
	dir := filepath.Join(t.TempDir(), "job")
	if code, out := m.runAccount(f, s.args(t, "account:grumpy,as-written", "--job-dir", dir, "--user-seed", "7")...); code != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	halfFinish(t, dir)
	raw, err := os.ReadFile(filepath.Join(dir, "job.json"))
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), `"tone": "Aggressive"`, `"tone": "Polite"`, 1)
	if edited == string(raw) {
		t.Fatalf("the snapshot is not in job.json: %s", raw)
	}
	writeFile(t, filepath.Join(dir, "job.json"), edited)
	if code, out := m.resume(dir); code != 2 || !strings.Contains(out, "snapshot") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestASinglePersonaFromTheAccountReplacesThePersonaOfEverySpec(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	specs := mixedSpecs(t)
	m := &matrixModel{}
	f := &fakeAccount{id: "acct-1", personas: []*controlplanev1.Persona{stored("grumpy", "Aggressive")}}
	dir := filepath.Join(t.TempDir(), "job")
	args := userArgs(t, url, specs, modelFlags("--job-dir", dir, "--user-seed", "7", "--persona", "account:grumpy")...)
	code, out := m.runAccount(f, args...)
	if code != 1 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if len(f.calls) != 1 || f.calls[0].account != "" || !slices.Equal(f.calls[0].names, []string{"grumpy"}) {
		t.Errorf("without --account the active account is asked for: %+v", f.calls)
	}
	_, ref := specOf(t, f.personas[0])
	job := jobOf(t, dir)
	for _, id := range []string{"echo", "played"} {
		p := job.Personas[id]
		if p.Name != "grumpy" || p.Source != trials.SourceAccount || p.AccountID != "acct-1" || p.Version != 3 || p.Digest != ref.Digest || p.Path != "" || len(p.Snapshot) == 0 {
			t.Errorf("%s: %+v", id, p)
		}
	}
	if !slices.ContainsFunc(m.calls, func(c seededCall) bool { return strings.Contains(c.system, "Tone: Aggressive") }) {
		t.Errorf("%v", m.calls)
	}

	halfFinish(t, dir)
	f.personas[0].Tone = "Polite"
	m2 := &matrixModel{}
	if code, out := m2.resume(dir, "--persona", "account:grumpy"); code != 1 {
		t.Fatalf("resume: exit %d:\n%s", code, out)
	}
	if code, out := m2.resume(dir, "--persona", "account:other"); code != 2 || !strings.Contains(out, "persona") {
		t.Errorf("another persona: exit %d:\n%s", code, out)
	}
	file := writeFile(t, filepath.Join(t.TempDir(), "g.json"), `{"name":"grumpy","tone":"Aggressive"}`)
	if code, out := m2.resume(dir, "--persona", file); code != 2 {
		t.Errorf("a file for an account persona: exit %d:\n%s", code, out)
	}
}

// stripKey removes every text member of that name from decoded JSON, as a job written before the member existed lacks it.
func stripKey(v any, key string) {
	switch x := v.(type) {
	case map[string]any:
		if _, isText := x[key].(string); isText {
			delete(x, key)
		}
		for _, e := range x {
			stripKey(e, key)
		}
	case []any:
		for _, e := range x {
			stripKey(e, key)
		}
	}
}

func TestAJobWrittenBeforeAccountPersonasStillResumes(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	s := newMatrix(t)
	for name, list := range map[string]string{"matrix": s.list, "single": s.polite} {
		t.Run(name, func(t *testing.T) {
			m := &matrixModel{}
			dir := filepath.Join(t.TempDir(), "job")
			args := userArgs(t, url, s.specs, modelFlags("--job-dir", dir, "--user-seed", "7", "--persona", list)...)
			if code, out := m.run(args...); code != 1 && code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "job.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"source": "file"`) && !strings.Contains(string(raw), `"source":"file"`) {
				t.Fatalf("a new job names the source of a file persona: %s", raw)
			}
			var doc any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			stripKey(doc, "source")
			old, _ := json.MarshalIndent(doc, "", "  ")
			writeFile(t, filepath.Join(dir, "job.json"), string(old))
			halfFinish(t, dir)
			job := jobOf(t, dir)
			if name == "matrix" && (job.Matrix[0].Name != e2e.AsWritten || job.Matrix[0].Source != "" || job.Matrix[1].Source != "" || job.Matrix[1].Path != s.polite) {
				t.Fatalf("%+v", job.Matrix)
			}
			if code, out := m.resume(dir); code != 1 && code != 0 {
				t.Fatalf("resume: exit %d:\n%s", code, out)
			}
			if code, out := m.resume(dir, "--persona", list); code != 1 && code != 0 {
				t.Fatalf("resume with the list: exit %d:\n%s", code, out)
			}
			if _, err := os.Stat(filepath.Join(dir, "result.json")); err != nil {
				t.Errorf("the resumed job has no report: %v", err)
			}
		})
	}
}

func TestTheLookupRefusesBeforeAnythingIsWrittenOrTheTargetIsContacted(t *testing.T) {
	deadTarget := "ws://127.0.0.1:1/v1/ws" // contacting it would fail with another message and exit code
	file := writeFile(t, filepath.Join(t.TempDir(), "hesitant.json"), `{"name":"hesitant"}`)
	two := []*controlplanev1.Persona{stored("hesitant", "Polite"), stored("hesitant", "Direct")}
	two[1].Scope, two[1].OwnerUserId = "personal", "u-1"
	two[1].Id = "00000000-0000-4000-8000-0000000000aa"
	invalid := stored("odd", "Rude")
	for name, c := range map[string]struct {
		personas []*controlplanev1.Persona
		err      error
		nilSeam  bool
		persona  string
		more     []string
		code     int
		want     string
	}{
		"not found":          {persona: "account:hesitant", code: 2, want: `no persona named "hesitant"`},
		"substring only":     {personas: []*controlplanev1.Persona{stored("very hesitant", "Polite"), stored("hesitant caller", "Polite")}, persona: "account:hesitant", code: 2, want: `no persona named "hesitant"`},
		"other case":         {personas: []*controlplanev1.Persona{stored("Hesitant", "Polite")}, persona: "account:hesitant", code: 2, want: `no persona named "hesitant"`},
		"ambiguous":          {personas: two, persona: "account:hesitant", code: 2, want: "ambiguous"},
		"in a list":          {persona: "as-written,account:hesitant", code: 2, want: `no persona named "hesitant"`},
		"usage error":        {err: fmt.Errorf("%w: PermissionDenied: no", ErrAccountUsage), persona: "account:hesitant", code: 2, want: "PermissionDenied"},
		"other error":        {err: errors.New("the server is down"), persona: "account:hesitant", code: 4, want: "the server is down"},
		"no seam":            {nilSeam: true, persona: "account:hesitant", code: 2, want: "login"},
		"reserved name":      {persona: "account:as-written", code: 2, want: "reserved"},
		"no name":            {persona: "account:", code: 2, want: "name"},
		"empty entry":        {persona: "account:hesitant,", code: 2, want: "empty"},
		"invalid stored":     {personas: []*controlplanev1.Persona{invalid}, persona: "account:odd", code: 2, want: "invalid"},
		"same name as file":  {personas: []*controlplanev1.Persona{stored("hesitant", "Polite")}, persona: "account:hesitant," + file, code: 2, want: `two personas named "hesitant"`},
		"account without it": {persona: file, more: []string{"--account", "acct-1"}, code: 2, want: "--account"},
		"with a sweep":       {persona: "account:hesitant", more: []string{"--sweep"}, code: 2, want: "--sweep"},
	} {
		t.Run(name, func(t *testing.T) {
			m := &matrixModel{}
			f := &fakeAccount{id: "acct-1", personas: c.personas, err: c.err}
			cfg := m.asAccount(f)
			if c.nilSeam {
				cfg.AccountPersonas = nil
			}
			dir := filepath.Join(t.TempDir(), "job")
			args := userArgs(t, deadTarget, mixedSpecs(t), modelFlags(append([]string{"--job-dir", dir, "--persona", c.persona}, c.more...)...)...)
			code, out := m.exec(asTheCLI(ConfigureRun, cfg), args)
			if code != c.code || !strings.Contains(out, c.want) {
				t.Fatalf("exit %d, want %d with %q:\n%s", code, c.code, c.want, out)
			}
			if _, err := os.Stat(dir); err == nil {
				t.Errorf("a job directory was written")
			}
			if strings.Contains(out, "secret-token") {
				t.Errorf("the token is printed:\n%s", out)
			}
		})
	}
}

func TestAnAccountPersonaIsOfTestRunOnly(t *testing.T) {
	url, _ := startStating(t, "local", "sandbox")
	// robotelos-e2e (no verified target) takes no --persona at all, so no account persona either.
	m := &matrixModel{}
	cfg := Config{Name: "robotelos-e2e", Codes: LegacyCodes}
	if code, out := m.exec(asTheCLI(ConfigureRun, cfg), userArgs(t, url, mixedSpecs(t), "--persona", "account:x")); code == 0 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if code, out := m.exec(asTheCLI(ConfigureRun, cfg), userArgs(t, url, mixedSpecs(t), "--account", "a")); code == 0 || !strings.Contains(out, "robotelos test run") {
		t.Errorf("--account: exit %d:\n%s", code, out)
	}
	// regrade and diff take neither flag.
	for _, name := range []string{"--persona", "--account"} {
		if code, _ := m.regrade(t.TempDir(), name, "x"); code != 2 {
			t.Errorf("regrade %s: exit %d", name, code)
		}
	}
}

func TestThePersonaListSplitsAccountEntriesWithoutLookingAtTheFileSystem(t *testing.T) {
	for value, want := range map[string]struct {
		entries []string
		list    bool
	}{
		"account:a":               {[]string{"account:a"}, false},
		"account:a,account:b":     {[]string{"account:a", "account:b"}, true},
		"account:a,as-written":    {[]string{"account:a", "as-written"}, true},
		"as-written,account:a b":  {[]string{"as-written", "account:a b"}, true},
		"account:with space":      {[]string{"account:with space"}, false},
		"account:a,./some/file.j": {[]string{"account:a", "./some/file.j"}, true},
	} {
		entries, list := personaList(value)
		if !slices.Equal(entries, want.entries) || list != want.list {
			t.Errorf("%q: %v %v", value, entries, list)
		}
	}
}

func TestTheKeyOfARecordIsStableAcrossOldAndNewJobs(t *testing.T) {
	for name, c := range map[string]struct {
		record trials.MatrixPersona
		want   string
	}{
		"as-written":      {trials.MatrixPersona{Name: "as-written"}, ""},
		"old file":        {trials.MatrixPersona{Name: "P", Path: "/x/p.json"}, "/x/p.json"},
		"new file":        {trials.MatrixPersona{Name: "P", Path: "/x/p.json", Source: trials.SourceFile}, "/x/p.json"},
		"account":         {trials.MatrixPersona{Name: "hesitant", Source: trials.SourceAccount, AccountID: "a"}, "account:hesitant"},
		"account renamed": {trials.MatrixPersona{Name: "hesitant", Path: "/ignored", Source: trials.SourceAccount}, "account:hesitant"},
	} {
		if got := matrixKey(c.record); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if got := personaKey(trials.Persona{Name: "g", Source: trials.SourceAccount}); got != "account:g" {
		t.Errorf("%q", got)
	}
	if got := personaKey(trials.Persona{Name: "g", Path: "/a/g.json"}); got != "/a/g.json" {
		t.Errorf("%q", got)
	}
	if got := personaKey(trials.Persona{}); got != "" {
		t.Errorf("%q", got)
	}
}
