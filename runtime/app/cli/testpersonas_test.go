// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/trials"
)

// fakePersonas serves ListPersonas in pages of two, matching a part of the name as the server does.
type fakePersonas struct {
	controlplanev1.UnimplementedPersonasServer
	mu       sync.Mutex
	personas []*controlplanev1.Persona
	queries  []string
	accounts []string
	failWith error
}

func (f *fakePersonas) ListPersonas(_ context.Context, r *controlplanev1.ListPersonasRequest) (*controlplanev1.ListPersonasResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, r.GetQuery())
	f.accounts = append(f.accounts, r.GetAccountId())
	if f.failWith != nil {
		return nil, f.failWith
	}
	var match []*controlplanev1.Persona
	for _, p := range f.personas {
		if strings.Contains(strings.ToLower(p.GetName()), strings.ToLower(r.GetQuery())) {
			match = append(match, p)
		}
	}
	start := 0
	if r.GetPageToken() != "" {
		_, _ = fmt.Sscanf(r.GetPageToken(), "t%d", &start)
	}
	end, next := min(start+2, len(match)), ""
	if end < len(match) {
		next = fmt.Sprintf("t%d", end)
	}
	return &controlplanev1.ListPersonasResponse{Personas: match[start:end], NextPageToken: next}, nil
}

func accountPersona(name, tone string) *controlplanev1.Persona {
	return &controlplanev1.Persona{Id: "id-" + name, Name: name, Scope: "team", Language: "English", Tone: tone, Version: 2}
}

// testRunAccount runs robotelos test run against a target with the persona list given, as the logged-in user of e.
func testRunAccount(t *testing.T, e *cliEnv, extra ...string) (int, string) {
	t.Helper()
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	dir := t.TempDir()
	writeSpec(t, dir, "a.json", specJSON("a", passCrit, ""))
	args := append([]string{"test", "run", dir, "--url", startTarget(t), "--transport", "ws", "--agent", "mock", "--quiet", "150ms"}, extra...)
	_, stderr, err := e.run(args...)
	var out strings.Builder
	return exitStatus(err, &out), stderr + out.String()
}

func TestAccountPersonasAreReadPageByPageAndPickedByExactName(t *testing.T) {
	e := newCLIEnv(t)
	e.personas.personas = []*controlplanev1.Persona{
		accountPersona("hesitant a", "Polite"), accountPersona("hesitant b", "Polite"), accountPersona("hesitant c", "Polite"),
		accountPersona("hesitant", "Aggressive"), accountPersona("eager", "Direct"),
	}
	job := filepath.Join(t.TempDir(), "job")
	code, out := testRunAccount(t, e, "--persona", "account:hesitant,account:eager,as-written", "--job-dir", job)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := strings.Join(e.personas.queries, ","); got != "hesitant,hesitant,eager" {
		t.Errorf("queries %s: the pages of a name are read to the end", got)
	}
	if len(e.api.lastCalls()) == 0 || e.api.lastCalls()[0] != "GetCurrentUser" || e.personas.accounts[0] != "account-1" {
		t.Errorf("the active account is used: %v %v", e.api.lastCalls(), e.personas.accounts)
	}
	raw, err := trials.ReadJob(job)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw.Matrix) != 3 || raw.Matrix[0].Name != "hesitant" || raw.Matrix[0].PersonaID != "id-hesitant" || raw.Matrix[0].AccountID != "account-1" || raw.Matrix[0].Version != 2 || raw.Matrix[1].Name != "eager" {
		t.Fatalf("%+v", raw.Matrix)
	}
	body, _ := os.ReadFile(filepath.Join(job, "job.json"))
	if strings.Contains(string(body), testToken) || strings.Contains(out, testToken) {
		t.Error("the login's token is in the job or the output")
	}
}

func TestTheAccountFlagSkipsTheActiveAccountAndResumeTakesNone(t *testing.T) {
	e := newCLIEnv(t)
	e.personas.personas = []*controlplanev1.Persona{accountPersona("hesitant", "Polite")}
	job := filepath.Join(t.TempDir(), "job")
	if code, out := testRunAccount(t, e, "--persona", "account:hesitant", "--account", "acct-7", "--job-dir", job); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if e.personas.accounts[0] != "acct-7" {
		t.Errorf("%v", e.personas.accounts)
	}
	for _, c := range e.api.lastCalls() {
		if c == "GetCurrentUser" {
			t.Errorf("--account given: the active account is not asked for")
		}
	}
	_, _, err := e.run("test", "resume", job, "--account", "acct-7")
	if err == nil || exitStatus(err, &strings.Builder{}) != 2 {
		t.Errorf("--account on resume: %v", err)
	}
}

func TestAccountPersonaLookupFailuresMapToExitCodes(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"no right":    {status.Error(codes.PermissionDenied, "missing personas.read"), 2},
		"no account":  {status.Error(codes.NotFound, "no such account"), 2},
		"unavailable": {status.Error(codes.Unavailable, "down"), 4},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			e.personas.failWith = c.err
			job := filepath.Join(t.TempDir(), "job")
			code, out := testRunAccount(t, e, "--persona", "account:x", "--job-dir", job)
			if code != c.want || strings.Contains(out, testToken) {
				t.Fatalf("exit %d, want %d:\n%s", code, c.want, out)
			}
			if _, err := os.Stat(job); err == nil {
				t.Error("a job was written")
			}
		})
	}
}
