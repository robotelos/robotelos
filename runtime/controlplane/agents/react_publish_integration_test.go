//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// reactAgent creates a react agent on the model version and returns it with its draft.
func (f fixture) reactAgent(t *testing.T, name, modelVersionID string) (agents.Agent, agents.Draft) {
	t.Helper()
	spec := f.spec()
	spec.Strategy = "react"
	spec.ModelVersionID = modelVersionID
	a, d, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: name, Spec: spec})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	return a, d
}

func (f fixture) releaseCount(agentID string) int64 {
	return f.env.Count(`SELECT count(*) FROM agent_releases WHERE agent_id = $1`, agentID)
}

// A react agent on a provider the data plane cannot serve it on is not released, with a message that says why, and
// nothing is written. A goal_task agent on the same model is released as before.
func TestAReactReleaseOnAProviderOtherThanOllamaIsRefused(t *testing.T) {
	f := newFixture(t)
	for _, preview := range []bool{false, true} {
		a, d := f.reactAgent(t, fmt.Sprintf("react-openai-%v", preview), f.deps.ModelVersionID)
		create := f.svc.CreateRelease
		if preview {
			create = f.svc.CreatePreview
		}
		_, err := create(f.env.Ctx(), f.actor, a.ID, d.Revision)
		if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), `model provider "openai" is not yet supported for the react strategy`) {
			t.Fatalf("preview %v: err = %v, want ErrInvalid naming the provider", preview, err)
		}
		if n := f.releaseCount(a.ID); n != 0 {
			t.Fatalf("preview %v: %d releases written", preview, n)
		}
	}
	goal, d := f.create(t, "goal-openai")
	if _, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, goal.ID, d.Revision); err != nil {
		t.Fatalf("goal_task: %v", err)
	}
}

// A react agent on Ollama is released, and releasing the unchanged draft again returns the same release: the stored
// release passes the same check.
func TestAReactReleaseOnOllamaIsReleasedAndAnUnchangedDraftReturnsIt(t *testing.T) {
	f := newFixture(t)
	a, d := f.reactAgent(t, "react-ollama", f.acct.NewOllamaModelVersion("ollama-model", "llama3"))
	first, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, a.ID, d.Revision)
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	again, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, a.ID, d.Revision)
	if err != nil || again.ID != first.ID || again.Number != first.Number {
		t.Fatalf("again = %+v, %v; want release %d", again, err, first.Number)
	}
	if n := f.releaseCount(a.ID); n != 1 {
		t.Fatalf("%d releases, want 1", n)
	}
}

// rewriteStoredArtifact makes the latest stored release of the agent one the react admission refuses, as a release
// compiled before task 26 (a skill without a name) is. A release holds still, so the guard is lifted for the rewrite.
func (f fixture) rewriteStoredArtifact(t *testing.T, agentID, from, to string) {
	t.Helper()
	if n := f.env.Count(`SELECT count(*) FROM agent_releases WHERE agent_id = $1 AND strpos(artifact, $2) > 0`, agentID, from); n != 1 {
		t.Fatalf("%d stored releases hold %s", n, from)
	}
	f.env.Exec(`ALTER TABLE agent_releases DISABLE TRIGGER agent_releases_guard`)
	defer f.env.Exec(`ALTER TABLE agent_releases ENABLE TRIGGER agent_releases_guard`)
	f.env.Exec(`UPDATE agent_releases SET artifact = replace(artifact, $2, $3) WHERE agent_id = $1`, agentID, from, to)
}

// The latest release of an unchanged draft is returned only when it passes the react check. A stored release the check
// refuses is compiled again: the draft now gives a release that passes, under a new number.
func TestAStoredReactReleaseThatIsRefusedIsCompiledAgain(t *testing.T) {
	f := newFixture(t)
	a, d := f.reactAgent(t, "react-old", f.acct.NewOllamaModelVersion("ollama-model", "llama3"))
	first, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, a.ID, d.Revision)
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	stored, err := f.svc.GetRelease(f.env.Ctx(), f.actor, a.ID, first.Number)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stored.Artifact, `"metadata":{"name":"skill-`) {
		t.Fatalf("the stored skill has no name: %s", stored.Artifact)
	}
	f.rewriteStoredArtifact(t, a.ID, `"metadata":{"name":"skill-`, `"metadata":{"old":"skill-`)
	next, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, a.ID, d.Revision)
	if err != nil {
		t.Fatalf("CreateRelease after the old release: %v", err)
	}
	if next.Number != first.Number+1 || next.ID == first.ID {
		t.Fatalf("next = %+v, want release %d", next, first.Number+1)
	}
}

// A stored react release the check refuses, of a draft that still compiles to a refused one, is refused and nothing is
// written. (The model version cannot change under a draft; the stored release stands in for one released before this
// check, on a provider the control plane no longer publishes a react release on.)
func TestAStoredReactReleaseThatIsStillRefusedWritesNothing(t *testing.T) {
	f := newFixture(t)
	a, d := f.reactAgent(t, "react-stale", f.acct.NewOllamaModelVersion("ollama-model", "llama3"))
	first, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, a.ID, d.Revision)
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	f.rewriteStoredArtifact(t, a.ID, `"provider":"ollama"`, `"provider":"openai"`)
	// The draft now compiles to a refused release too: its model version is rewritten to openai.
	f.env.Exec(`ALTER TABLE ai_model_versions DISABLE TRIGGER USER`)
	defer f.env.Exec(`ALTER TABLE ai_model_versions ENABLE TRIGGER USER`)
	f.env.Exec(`UPDATE ai_model_versions SET provider = 'openai', auth_strategy = 'api_key' WHERE provider = 'ollama' AND account_id = $1`, f.acct.ID)
	_, err = f.svc.CreateRelease(f.env.Ctx(), f.actor, a.ID, d.Revision)
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), `model provider "openai" is not yet supported`) {
		t.Fatalf("err = %v, want ErrInvalid from the react check", err)
	}
	if n := f.releaseCount(a.ID); n != 1 {
		t.Fatalf("%d releases, want only release %d", n, first.Number)
	}
}
