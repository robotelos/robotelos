//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// personaRow reads the stored persona of the name as its owner sees it.
func (h *cliHarness) personaRow(user, acct, name string) *controlplanev1.Persona {
	h.t.Helper()
	list, err := h.personasOf(user).ListPersonas(h.s.Env.Ctx(), &controlplanev1.ListPersonasRequest{AccountId: acct, Query: name})
	if err != nil {
		h.t.Fatal(err)
	}
	for _, p := range list.GetPersonas() {
		if p.GetName() == name {
			return p
		}
	}
	return nil
}

// personaAudit counts the audit records of a persona, whoever may read them.
func (h *cliHarness) personaAudit(id string) int {
	h.t.Helper()
	var n int
	if err := h.s.Env.Admin.QueryRow(h.s.Env.Ctx(), `SELECT count(*) FROM audit_events WHERE resource_type='persona' AND resource_id=$1`, id).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func personaFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "persona.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// #676 acceptances 1, 2 and 8 against PostgreSQL: the example file creates the persona with every field and prints its
// id and version 1; applying it again keeps version 1 and writes no audit record; the file of get applies unchanged;
// one changed field is version 2.
func TestAPersonaFileAppliesOnceAndThenChangesNothing(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	file := personaFile(t, examplePersonaFile)
	out, err := h.run(dev, "apply -f "+file+" --account "+acct)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	p := h.personaRow(dev, acct, "hesitant-caller")
	if p == nil || out != "persona/hesitant-caller created version 1 (id "+p.GetId()+")\n" {
		t.Fatalf("apply printed %q, stored %v", out, p)
	}
	if p.GetScope() != "team" || p.GetTone() != "Polite" || p.GetKnowledgeLevel() != "Beginner" || p.GetEmotionalState() != "Confused" || p.GetLanguage() != "English" ||
		strings.Join(p.GetTraits(), ",") != "hesitant,apologetic" || strings.Join(p.GetBehaviorModifiers(), ",") != "repeats the question" || p.GetSpokenLanguage() != "en" ||
		strings.Join(p.GetSpeech().GetFillers(), "|") != "um,|uh,|you know," || strings.Join(p.GetSpeech().GetSelfCorrections(), "|") != "no, sorry,|I mean," ||
		p.GetSpeech().GetPauseMs() != 250 || p.GetSpeech().GetRate() != 0.5 || p.GetDescription() != "Unsure of the words, starts again and corrects herself." {
		t.Errorf("stored %v", p)
	}
	audits := h.personaAudit(p.GetId())

	out, err = h.run(dev, "apply -f "+file+" --account "+acct)
	if err != nil || out != "persona/hesitant-caller unchanged version 1 (id "+p.GetId()+")\n" {
		t.Fatalf("second apply = %q, %v", out, err)
	}
	if n := h.personaAudit(p.GetId()); n != audits {
		t.Errorf("the unchanged apply wrote %d audit records", n-audits)
	}

	got, err := h.run(dev, "get persona hesitant-caller -o yaml --account "+acct)
	if err != nil {
		t.Fatalf("get -o yaml: %v", err)
	}
	if strings.Contains(got, p.GetId()) {
		t.Errorf("the file carries the id:\n%s", got)
	}
	out, err = h.run(dev, "apply -f "+personaFile(t, got)+" --account "+acct)
	if err != nil || !strings.Contains(out, "unchanged version 1") || h.personaAudit(p.GetId()) != audits {
		t.Fatalf("apply of the file of get = %q, %v", out, err)
	}

	out, err = h.run(dev, "apply -f "+personaFile(t, strings.Replace(examplePersonaFile, "tone: Polite", "tone: Direct", 1))+" --account "+acct)
	if err != nil || out != "persona/hesitant-caller changed: was version 1, now version 2 (id "+p.GetId()+")\n" {
		t.Fatalf("changed apply = %q, %v", out, err)
	}
	if h.personaAudit(p.GetId()) != audits+1 {
		t.Errorf("the changed apply wrote %d audit records, want 1", h.personaAudit(p.GetId())-audits)
	}
}

// #676 acceptance 3 against PostgreSQL: a file with another scope is refused, naming the stored scope, and the row
// keeps its version and fields.
func TestAPersonaFileWithAnotherScopeIsRefused(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	if out, err := h.run(dev, "apply -f "+personaFile(t, examplePersonaFile)+" --account "+acct); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	before := h.personaRow(dev, acct, "hesitant-caller")
	moved := strings.NewReplacer("scope: team", "scope: personal", "tone: Polite", "tone: Direct").Replace(examplePersonaFile)
	out, err := h.run(dev, "apply -f "+personaFile(t, moved)+" --account "+acct)
	if err == nil || !strings.Contains(err.Error(), `persona "hesitant-caller" is team, the file says personal`) {
		t.Fatalf("apply with another scope = %q, %v", out, err)
	}
	after := h.personaRow(dev, acct, "hesitant-caller")
	if after.GetVersion() != 1 || after.GetScope() != "team" || after.GetTone() != "Polite" || !after.GetUpdatedAt().AsTime().Equal(before.GetUpdatedAt().AsTime()) {
		t.Errorf("after the refusal %v", after)
	}
}

// #676 acceptance 6 against PostgreSQL: delete persona NAME deletes only that persona and names its id.
func TestDeletePersonaByNameAgainstTheDatabase(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	for _, name := range []string{"caller", "caller-two"} {
		if out, err := h.run(dev, "apply -f "+personaFile(t, strings.Replace(examplePersonaFile, "hesitant-caller", name, 1))+" --account "+acct); err != nil {
			t.Fatalf("apply %s: %v\n%s", name, err, out)
		}
	}
	id := h.personaRow(dev, acct, "caller").GetId()
	out, err := h.run(dev, "delete persona caller --yes --account "+acct)
	if err != nil || out != "persona/caller deleted (id "+id+")\n" {
		t.Fatalf("delete = %q, %v", out, err)
	}
	if h.personaRow(dev, acct, "caller") != nil || h.personaRow(dev, acct, "caller-two") == nil {
		t.Error("delete removed the wrong persona")
	}
}

// #676 acceptance 7 through the CLI: the remove of the delete kind sends the version it read, so a stale read (2 while
// the persona is at 3) is refused by the server and the row remains.
func TestDeletePersonaOnAStaleReadIsRefused(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	for _, tone := range []string{"Polite", "Direct", "Professional"} {
		if out, err := h.run(dev, "apply -f "+personaFile(t, strings.Replace(examplePersonaFile, "tone: Polite", "tone: "+tone, 1))+" --account "+acct); err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
	}
	p := h.personaRow(dev, acct, "hesitant-caller")
	if p.GetVersion() != 3 {
		t.Fatalf("persona at version %d, want 3", p.GetVersion())
	}
	conn, err := grpc.NewClient(h.addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithPerRPCCredentials(bearerCreds{dev}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	r := &deleteRequest{kind: personaDelete, name: "hesitant-caller"}
	err = r.remove(&pendingDelete{acct: acct, id: p.GetId(), version: 2})(h.s.Env.Ctx(), platformClients{Personas: controlplanev1.NewPersonasClient(conn)}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "read version 2, stored version 3") || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Fatalf("stale delete = %v", err)
	}
	if h.personaRow(dev, acct, "hesitant-caller") == nil {
		t.Fatal("the persona was deleted")
	}
}

// A persona name is unique in its account, team and personal alike (#675): a file whose name another member holds as a
// personal persona, which the caller cannot see, is created and refused with the service's conflict text.
func TestApplyShowsTheNameConflictOfAHiddenPersona(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev, maint := tn.Account.ID, tn.Developer.UserID, tn.Maintainer.UserID
	private := strings.Replace(examplePersonaFile, "scope: team", "scope: personal", 1)
	if out, err := h.run(maint, "apply -f "+personaFile(t, private)+" --account "+acct); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	out, err := h.run(dev, "apply -f "+personaFile(t, examplePersonaFile)+" --account "+acct)
	if err == nil || !strings.Contains(err.Error()+out, "a persona with that name or identity already exists") {
		t.Fatalf("a taken name = %v\n%s; want the conflict text", err, out)
	}
	if h.personaRow(dev, acct, "hesitant-caller") != nil {
		t.Error("a second persona was created")
	}
}
