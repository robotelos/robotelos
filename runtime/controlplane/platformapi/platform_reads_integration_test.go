//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/agentauthoring"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/platform"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/domain/delegation"
)

func readCall(account, user, capability, input string) engine.Call {
	return engine.Call{RunID: "run-r", AccountID: account, OpKey: "r1", Capability: capability, Input: json.RawMessage(input), IdempotencyKey: "run-r/c/h/r1", Principal: "par_" + user}
}

// The reads of the platform, over a real connection, with the delegation the engine signs for the person of the run and only the one scope
// of the operation: the person sees what the person may see, and nothing else, whatever account the model names.
func TestThePlatformReadsRunThroughTheRealControlAPIForThePersonOfTheRun(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, _ := delegation.NewVerifier(pub)
	a := newAPIWith(t, verifier)
	reads, closeReads, err := platform.Connect(a.addr, priv)
	if err != nil {
		t.Fatal(err)
	}
	defer closeReads()

	// An agent exists, made the way the assistant makes it.
	author, closeAuthor, err := agentauthoring.Connect(a.addr, priv)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAuthor()
	create := callFor(a.tn.Account.ID, "reads-1", a.spec(), "readable-agent")
	create.Principal = "par_" + a.tn.Developer.UserID
	if out, err := author.InvokeOutcome(context.Background(), create); err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("the agent was not made: %+v, %v", out, err)
	}

	got, err := reads.Invoke(context.Background(), readCall(a.tn.Account.ID, a.tn.Developer.UserID, "platform.agents.list", `{"pageSize":50}`))
	if err != nil {
		t.Fatalf("platform.agents.list: %v", err)
	}
	if !strings.Contains(string(got), "readable-agent") {
		t.Errorf("the agent is not in the list: %s", got)
	}

	models, err := reads.Invoke(context.Background(), readCall(a.tn.Account.ID, a.tn.Developer.UserID, "platform.models.list", `{}`))
	if err != nil {
		t.Fatalf("platform.models.list: %v", err)
	}
	var list struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(models, &list); err != nil || len(list.Models) == 0 {
		t.Fatalf("the models of the workspace: %s (%v)", models, err)
	}
	for _, m := range list.Models {
		for _, secret := range []string{"authConfig", "secretRef", "credential"} {
			if _, has := m[secret]; has {
				t.Errorf("a model leaves with %s: %v", secret, m)
			}
		}
	}

	// The model names another account in the input: it is ignored, the account is the run's. And a run for an account of another workspace is
	// refused by the Control API, not answered.
	other := newAPIWith(t, verifier)
	if _, err := reads.Invoke(context.Background(), readCall(other.tn.Account.ID, a.tn.Developer.UserID, "platform.agents.list", `{"accountId":"`+a.tn.Account.ID+`"}`)); err == nil || !errors.Is(err, engine.ErrRefused) {
		t.Errorf("a person of one workspace read another workspace: %v", err)
	}
}

// The writes of the platform, over a real connection with the delegation of the person: the version the person saw is the fence, a stale
// version changes nothing even when the model writes force, and archiving a model can be undone.
func TestThePlatformWritesAreFencedByTheVersionThePersonSaw(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, _ := delegation.NewVerifier(pub)
	a := newAPIWith(t, verifier)
	p, closeP, err := platform.Connect(a.addr, priv)
	if err != nil {
		t.Fatal(err)
	}
	defer closeP()
	author, closeAuthor, err := agentauthoring.Connect(a.addr, priv)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAuthor()
	create := callFor(a.tn.Account.ID, "writes-1", a.spec(), "fenced-agent")
	create.Principal = "par_" + a.tn.Developer.UserID
	if out, err := author.InvokeOutcome(context.Background(), create); err != nil || out.Status != engine.OutcomeApplied {
		t.Fatalf("the agent was not made: %+v, %v", out, err)
	}
	run := func(capability, input string) (json.RawMessage, error) {
		return p.Invoke(context.Background(), readCall(a.tn.Account.ID, a.tn.Developer.UserID, capability, input))
	}
	list, err := run("platform.agents.list", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var agents struct {
		Agents []struct {
			ID, Name string
		} `json:"agents"`
	}
	if err := json.Unmarshal(list, &agents); err != nil {
		t.Fatal(err)
	}
	var agentID string
	for _, ag := range agents.Agents {
		if ag.Name == "fenced-agent" {
			agentID = ag.ID
		}
	}
	if agentID == "" {
		t.Fatalf("the agent is not in the list: %s", list)
	}
	got, err := run("platform.agents.get", `{"agentId":"`+agentID+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	var seen struct{ Version float64 }
	_ = json.Unmarshal(got, &seen)

	// A stale version changes nothing, and force does not get round it.
	stale := int(seen.Version) + 5
	if _, err := run("platform.agents.update", `{"agentId":"`+agentID+`","name":"fenced-agent","description":"changed","expectedVersion":`+itoa(stale)+`,"force":true}`); err == nil || !errors.Is(err, engine.ErrRefused) {
		t.Fatalf("a stale version was accepted: %v", err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'fenced-agent'`, a.tn.Account.ID); n != 1 {
		t.Fatalf("the agent was changed by a stale version (%d named fenced-agent)", n)
	}
	// The version the person saw changes it.
	if _, err := run("platform.agents.update", `{"agentId":"`+agentID+`","name":"fenced-agent","description":"changed","expectedVersion":`+itoa(int(seen.Version))+`}`); err != nil {
		t.Fatalf("the update with the current version: %v", err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = 'fenced-agent' AND description = 'changed'`, a.tn.Account.ID); n != 1 {
		t.Fatalf("agents named fenced-agent with the new description = %d, want 1", n)
	}

	// Archiving a model and bringing it back.
	models, err := run("platform.models.list", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var ml struct {
		Models []struct {
			ID      string
			Version float64
		} `json:"models"`
	}
	if err := json.Unmarshal(models, &ml); err != nil || len(ml.Models) == 0 {
		t.Fatalf("models: %s (%v)", models, err)
	}
	m := ml.Models[0]
	input := func(version int) string { return `{"modelId":"` + m.ID + `","expectedVersion":` + itoa(version) + `}` }
	// The delegation gives no right the person does not have: a developer may not manage models, whatever the engine signs.
	if _, err := run("platform.models.archive", input(int(m.Version))); err == nil || !errors.Is(err, engine.ErrRefused) {
		t.Fatalf("a developer archived a model: %v", err)
	}
	// The owner may, and may undo it.
	asOwner := func(capability, in string) (json.RawMessage, error) {
		return p.Invoke(context.Background(), readCall(a.tn.Account.ID, a.tn.Owner.UserID, capability, in))
	}
	archived, err := asOwner("platform.models.archive", input(int(m.Version)))
	if err != nil || !strings.Contains(string(archived), `"isActive":false`) {
		t.Fatalf("archive: %s, %v", archived, err)
	}
	var after struct{ Version float64 }
	_ = json.Unmarshal(archived, &after)
	if _, err := asOwner("platform.models.unarchive", input(int(m.Version)+5)); err == nil || !errors.Is(err, engine.ErrRefused) {
		t.Fatalf("unarchive with a stale version was accepted: %v", err)
	}
	back, err := asOwner("platform.models.unarchive", input(int(after.Version)))
	if err != nil || !strings.Contains(string(back), `"isActive":true`) {
		t.Fatalf("unarchive: %s, %v", back, err)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
