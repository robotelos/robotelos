// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/oauth2"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/cliauth"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2ecli"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// fakePersonas serves ListPersonas in pages of two, matching a part of the name as the server does.
type fakePersonas struct {
	controlplanev1.UnimplementedPersonasServer
	mu       sync.Mutex
	personas []*controlplanev1.Persona
	queries  []string
	accounts []string
	failWith error
	// hook, when set, answers every RPC (personaapply_test.go).
	hook controlplanev1.PersonasServer
}

func (f *fakePersonas) GetPersona(ctx context.Context, r *controlplanev1.GetPersonaRequest) (*controlplanev1.Persona, error) {
	if f.hook == nil {
		return f.UnimplementedPersonasServer.GetPersona(ctx, r)
	}
	return f.hook.GetPersona(ctx, r)
}

func (f *fakePersonas) CreatePersona(ctx context.Context, r *controlplanev1.CreatePersonaRequest) (*controlplanev1.Persona, error) {
	if f.hook == nil {
		return f.UnimplementedPersonasServer.CreatePersona(ctx, r)
	}
	return f.hook.CreatePersona(ctx, r)
}

func (f *fakePersonas) UpdatePersona(ctx context.Context, r *controlplanev1.UpdatePersonaRequest) (*controlplanev1.Persona, error) {
	if f.hook == nil {
		return f.UnimplementedPersonasServer.UpdatePersona(ctx, r)
	}
	return f.hook.UpdatePersona(ctx, r)
}

func (f *fakePersonas) DuplicatePersona(ctx context.Context, r *controlplanev1.DuplicatePersonaRequest) (*controlplanev1.Persona, error) {
	if f.hook == nil {
		return f.UnimplementedPersonasServer.DuplicatePersona(ctx, r)
	}
	return f.hook.DuplicatePersona(ctx, r)
}

func (f *fakePersonas) DeletePersona(ctx context.Context, r *controlplanev1.DeletePersonaRequest) (*emptypb.Empty, error) {
	if f.hook == nil {
		return f.UnimplementedPersonasServer.DeletePersona(ctx, r)
	}
	return f.hook.DeletePersona(ctx, r)
}

func (f *fakePersonas) ListPersonas(ctx context.Context, r *controlplanev1.ListPersonasRequest) (*controlplanev1.ListPersonasResponse, error) {
	if f.hook != nil {
		return f.hook.ListPersonas(ctx, r)
	}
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

func TestNoActiveAccountAndNoAccountFlagIsAUsageErrorThatNamesTheFix(t *testing.T) {
	e := newCLIEnv(t)
	e.api.noActive = true
	job := filepath.Join(t.TempDir(), "job")
	code, out := testRunAccount(t, e, "--persona", "account:x", "--job-dir", job)
	if code != 2 || !strings.Contains(out, "robotelos account use") || !strings.Contains(out, "--account") {
		t.Fatalf("exit %d, want 2 naming the fix:\n%s", code, out)
	}
	if _, err := os.Stat(job); err == nil {
		t.Error("a job was written")
	}
	// With --account the active account is not needed.
	e.personas.personas = []*controlplanev1.Persona{accountPersona("x", "Polite")}
	if code, out := testRunAccount(t, e, "--persona", "account:x", "--account", "acct-7", "--job-dir", job); code != 0 {
		t.Fatalf("--account: exit %d:\n%s", code, out)
	}
}

func TestNoActiveAccountIsASentinelAndOtherCommandsKeepTheirMessage(t *testing.T) {
	e := newCLIEnv(t)
	e.api.noActive = true
	_, _, err := e.run("get", "agents")
	if err == nil || !strings.Contains(err.Error(), "no account selected") || errors.Is(err, e2ecli.ErrAccountUsage) {
		t.Errorf("%v", err)
	}
	if !errors.Is(errNoActiveAccount, errNoActiveAccount) || errNoActiveAccount.Error() != "no account selected: pass --account or run `robotelos account use <account-id>`" {
		t.Errorf("%v", errNoActiveAccount)
	}
}

// timeoutError is a net.Error that says it timed out.
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestSessionOpenFailuresAreUsageExceptNetworkAndDeadlineErrors(t *testing.T) {
	unknownAuthority := x509.UnknownAuthorityError{}
	for name, c := range map[string]struct {
		err   error
		usage bool
	}{
		"not logged in":      {cliauth.ErrNotLoggedIn, true},
		"session expired":    {cliauth.ErrSessionExpired, true},
		"no context":         {cliconfig.ErrNoContext, true},
		"keychain":           {errors.New("keyring: secret service unavailable"), true},
		"unknown authority":  {&url.Error{Op: "Get", URL: "https://idp/.well-known", Err: unknownAuthority}, true},
		"bad certificate":    {&url.Error{Op: "Get", URL: "https://idp/", Err: x509.CertificateInvalidError{Reason: x509.Expired}}, true},
		"host name":          {&url.Error{Op: "Get", URL: "https://idp/", Err: x509.HostnameError{Host: "idp"}}, true},
		"tls verification":   {&url.Error{Op: "Get", URL: "https://idp/", Err: &tls.CertificateVerificationError{Err: unknownAuthority}}, true},
		"unsupported scheme": {&url.Error{Op: "Get", URL: "ftp://idp/", Err: errors.New("unsupported protocol scheme \"ftp\"")}, true},
		"dns":                {&url.Error{Op: "Get", URL: "https://idp/", Err: &net.DNSError{Err: "no such host", Name: "idp"}}, false},
		"timeout":            {&url.Error{Op: "Get", URL: "https://idp/", Err: timeoutError{}}, false},
		"connection refused": {&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, false},
		"deadline":           {fmt.Errorf("discover: %w", context.DeadlineExceeded), false},
		"cancelled":          {fmt.Errorf("discover: %w", context.Canceled), false},
	} {
		t.Run(name, func(t *testing.T) {
			got := sessionFailure(fmt.Errorf("context %q: %w", "prod", c.err))
			if errors.Is(got, e2ecli.ErrAccountUsage) != c.usage || !errors.Is(got, c.err) {
				t.Errorf("usage %v, want %v: %v", errors.Is(got, e2ecli.ErrAccountUsage), c.usage, got)
			}
		})
	}
}

// loginRun runs test run with the account persona and the login context "prod", whose token source answers with err.
func loginRun(t *testing.T, ctx context.Context, err error, cancel context.CancelFunc) (int, string) {
	t.Helper()
	l := newLoginEnv(t)
	l.deps.tokenSource = func(context.Context, cliauth.Config, cliauth.Store, string) (oauth2.TokenSource, error) {
		if cancel != nil {
			cancel()
		}
		return nil, err
	}
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	dir := t.TempDir()
	writeSpec(t, dir, "a.json", specJSON("a", passCrit, ""))
	job := filepath.Join(t.TempDir(), "job")
	args := []string{"--context", "prod", "test", "run", dir, "--url", startTarget(t), "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--persona", "account:x", "--job-dir", job}
	var out, errOut bytes.Buffer
	runErr := runWith(ctx, args, &out, &errOut, l.getenv, l.deps)
	var msg strings.Builder
	code := exitStatus(runErr, &msg)
	if _, statErr := os.Stat(job); statErr == nil {
		t.Error("a job was written")
	}
	return code, errOut.String() + out.String() + msg.String()
}

func TestSessionOpenFailuresMapToExitCodesThroughTheCommand(t *testing.T) {
	if code, out := loginRun(t, context.Background(), cliauth.ErrNotLoggedIn, nil); code != 2 || !strings.Contains(out, "robotelos login") {
		t.Errorf("not logged in: exit %d:\n%s", code, out)
	}
	if code, out := loginRun(t, context.Background(), &url.Error{Op: "Get", URL: "https://idp/", Err: x509.UnknownAuthorityError{}}, nil); code != 2 {
		t.Errorf("unknown authority: exit %d:\n%s", code, out)
	}
	if code, out := loginRun(t, context.Background(), &url.Error{Op: "Get", URL: "https://idp/", Err: timeoutError{}}, nil); code != 4 {
		t.Errorf("timeout: exit %d:\n%s", code, out)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if code, out := loginRun(t, ctx, fmt.Errorf("discover: %w", context.Canceled), cancel); code != 5 {
		t.Errorf("cancelled: exit %d:\n%s", code, out)
	}
}
