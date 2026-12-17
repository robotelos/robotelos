//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/testfixtures"
	"github.com/robotelos/robotelos/runtime/internal/cliauth"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// asUserCLI runs the real robotelos command line against the real server as a user, with the login a token of the environment gives.
func (h *cliHarness) asUserCLI(user string) func(args ...string) (int, string) {
	config := filepath.Join(h.t.TempDir(), "config")
	file, _ := cliconfig.Load(config)
	if err := file.SetContext("local", cliconfig.Cluster{API: h.addr}, cliconfig.User{TokenEnv: "ROBOTELOS_TEST_TOKEN"}, ""); err != nil {
		h.t.Fatal(err)
	}
	if err := file.UseContext("local"); err != nil {
		h.t.Fatal(err)
	}
	if err := cliconfig.Save(config, file); err != nil {
		h.t.Fatal(err)
	}
	values := map[string]string{"ROBOTELOS_CONFIG": config, "ROBOTELOS_TEST_TOKEN": "user:" + user}
	return func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		err := runWith(context.Background(), args, &out, &errOut, func(k string) string { return values[k] }, deps{store: cliauth.NewMemoryStore()})
		return exitStatus(err, &errOut), out.String() + errOut.String()
	}
}

func (h *cliHarness) personasOf(user string) controlplanev1.PersonasClient {
	conn, err := grpc.NewClient(h.addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithPerRPCCredentials(bearerCreds{user}))
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = conn.Close() })
	return controlplanev1.NewPersonasClient(conn)
}

func TestTestRunReadsPersonasOfTheAccount(t *testing.T) {
	h := newCLIHarness(t)
	ctx := h.s.Env.Ctx()
	a, b := h.s.NewTenant(), h.s.NewTenant()
	dev, maint := a.Developer, a.Maintainer
	create := func(actor core.Actor, spec testfixtures.PersonaSpec) testfixtures.Persona {
		t.Helper()
		p, err := h.s.TestFixtures.CreatePersona(ctx, actor, spec)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	hesitant := create(dev, testfixtures.PersonaSpec{Name: "hesitant", Tone: "Polite", Speech: testfixtures.PersonaSpeech{Style: "hesitant", Fillers: []string{"um"}}})
	create(dev, testfixtures.PersonaSpec{Name: "hesitant caller", Tone: "Polite"})
	eager := create(dev, testfixtures.PersonaSpec{Name: "eager", Tone: "Direct"})
	create(maint, testfixtures.PersonaSpec{Name: "secret-one", Tone: "Direct", Scope: "personal"})
	create(b.Developer, testfixtures.PersonaSpec{Name: "other-tenant", Tone: "Direct"})
	create(b.Developer, testfixtures.PersonaSpec{Name: "eager", Tone: "Aggressive"})
	h.active.byUser[dev.UserID] = a.Account.ID
	h.active.byUser[maint.UserID] = a.Account.ID
	h.active.byUser[b.Developer.UserID] = b.Account.ID

	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	target := startTarget(t)
	specs := t.TempDir()
	writeSpec(t, specs, "a.json", specJSON("a", passCrit, ""))
	runAs := func(cli func(...string) (int, string), persona string, more ...string) (int, string, string) {
		job := filepath.Join(t.TempDir(), "job")
		args := append([]string{"test", "run", specs, "--url", target, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--persona", persona, "--job-dir", job}, more...)
		code, out := cli(args...)
		return code, out, job
	}
	cli := h.asUserCLI(dev.UserID)
	run := func(persona string, more ...string) (int, string, string) { return runAs(cli, persona, more...) }

	t.Run("an exact name is found, also in a mixed list, with the active account", func(t *testing.T) {
		code, out, job := run("account:hesitant,account:eager,as-written")
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		j, err := trials.ReadJob(job)
		if err != nil || len(j.Matrix) != 3 {
			t.Fatalf("%v %+v", err, j.Matrix)
		}
		m := j.Matrix[0]
		if m.Name != "hesitant" || m.Source != trials.SourceAccount || m.AccountID != a.Account.ID || m.PersonaID != hesitant.ID || m.Version != hesitant.Version {
			t.Errorf("%+v", m)
		}
		if j.Matrix[1].PersonaID != eager.ID || j.Matrix[2].Name != e2e.AsWritten {
			t.Errorf("%+v", j.Matrix)
		}
		// The digest is that of the converted spec, read back through the API.
		got, err := h.personasOf(dev.UserID).GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: a.Account.ID, PersonaId: hesitant.ID})
		if err != nil {
			t.Fatal(err)
		}
		spec, err := personas.FromAccount(got)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := e2e.PersonaRefOf(spec)
		if err != nil || m.Specs["a"].Digest != ref.Digest {
			t.Errorf("digest %s, want %s (%v)", m.Specs["a"].Digest, ref.Digest, err)
		}
	})

	t.Run("a single persona", func(t *testing.T) {
		code, out, job := run("account:eager", "--account", a.Account.ID)
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		j, _ := trials.ReadJob(job)
		if p := j.Personas["a"]; p.Name != "eager" || p.Source != trials.SourceAccount || p.AccountID != a.Account.ID || len(p.Snapshot) == 0 {
			t.Errorf("%+v", p)
		}
	})

	t.Run("only an exact name matches, and only what the caller may see", func(t *testing.T) {
		for _, c := range []struct{ persona, account, want string }{
			{"account:hesitan", "", "no persona named"},
			{"account:caller", "", "no persona named"},
			{"account:secret-one", "", "no persona named"},   // another user's personal persona
			{"account:other-tenant", "", "no persona named"}, // the other tenant's persona
			{"account:absent", "", `no persona named "absent"`},
			{"account:other-tenant", b.Account.ID, "PermissionDenied"}, // an account the caller is not in
		} {
			var more []string
			if c.account != "" {
				more = []string{"--account", c.account}
			}
			code, out, job := run(c.persona, more...)
			if code != 2 || !strings.Contains(out, c.want) {
				t.Errorf("%s (%s): exit %d:\n%s", c.persona, c.account, code, out)
			}
			if _, err := os.Stat(job); err == nil {
				t.Errorf("%s: a job was written", c.persona)
			}
		}
		// The other tenant sees its own "eager", not ours.
		code, out, job := runAs(h.asUserCLI(b.Developer.UserID), "account:eager")
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		j, _ := trials.ReadJob(job)
		if j.Personas["a"].AccountID != b.Account.ID || !strings.Contains(string(j.Personas["a"].Snapshot), "Aggressive") {
			t.Errorf("%+v", j.Personas["a"])
		}
	})

	// A persona name is unique in the account, team and personal alike (#675): a personal persona cannot take the name
	// of a team persona, so account:NAME means the one persona for every member.
	t.Run("a personal persona cannot take a team name, so a name means one persona", func(t *testing.T) {
		if _, err := h.s.TestFixtures.CreatePersona(ctx, dev, testfixtures.PersonaSpec{Name: "hesitant", Tone: "Direct", Scope: "personal"}); !errors.Is(err, core.ErrConflict) {
			t.Fatalf("personal persona named like a team one = %v, want conflict", err)
		}
		for _, who := range []string{dev.UserID, maint.UserID} {
			code, out, job := runAs(h.asUserCLI(who), "account:hesitant")
			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			if j, _ := trials.ReadJob(job); j.Personas["a"].Name != "hesitant" || strings.Contains(string(j.Personas["a"].Snapshot), "Direct") {
				t.Errorf("%s: %+v", who, j.Personas["a"])
			}
		}
	})

	t.Run("a resume plays the snapshot, with no login and after the persona changed", func(t *testing.T) {
		code, out, job := run("account:eager,as-written")
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		before, _ := trials.ReadJob(job)
		if _, err := h.s.TestFixtures.UpdatePersona(ctx, dev, eager.ID, testfixtures.PersonaSpec{Name: "eager", Tone: "Aggressive"}); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(job, "result.json"))
		var o, e bytes.Buffer
		// No config and no token of a login: the resume needs neither.
		err := runWith(context.Background(), []string{"test", "resume", job}, &o, &e, func(k string) string {
			if k == "ROBOTELOS_E2E_TOKEN" {
				return "secret-token"
			}
			return ""
		}, deps{store: cliauth.NewMemoryStore()})
		if code := exitStatus(err, &e); code != 0 {
			t.Fatalf("resume: exit %d:\n%s%s", code, o.String(), e.String())
		}
		after, _ := trials.ReadJob(job)
		if before.Matrix[0].Specs["a"].Digest != after.Matrix[0].Specs["a"].Digest || strings.Contains(string(after.Matrix[0].Snapshot), "Aggressive") {
			t.Errorf("the job changed with the account persona: %+v", after.Matrix[0])
		}
		if code, out := cli("test", "resume", job, "--account", a.Account.ID); code != 2 {
			t.Errorf("--account on resume: exit %d:\n%s", code, out)
		}
	})

	t.Run("a job of an older format still resumes", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "p.json")
		if err := os.WriteFile(file, []byte(`{"name":"filed","tone":"Polite"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, job := run(file + ",as-written")
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, out)
		}
		raw, _ := os.ReadFile(filepath.Join(job, "job.json"))
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		for _, m := range doc["persona_matrix"].([]any) {
			entry := m.(map[string]any)
			delete(entry, "source")
			if specs, ok := entry["specs"].(map[string]any); ok {
				for _, s := range specs {
					delete(s.(map[string]any), "source")
				}
			}
		}
		old, _ := json.Marshal(doc)
		if err := os.WriteFile(filepath.Join(job, "job.json"), old, 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(job, "result.json"))
		if code, out := cli("test", "resume", job); code != 0 {
			t.Errorf("exit %d:\n%s", code, out)
		}
	})
}
