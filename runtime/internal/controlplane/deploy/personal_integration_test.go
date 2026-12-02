//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// A personal agent is deployed by its owner, and the deployment records the owner's subject: only a call whose
// subject is that one may run it. Another member of the account cannot deploy it, and a team agent records no subject.
func TestAPersonalAgentIsDeployedByItsOwnerAndTheDeploymentRecordsTheSubject(t *testing.T) {
	f := newFixture(t)
	a, d, err := f.agents.CreateAgent(f.env.Ctx(), f.developer, agents.CreateAgent{Name: "mine", Scope: "personal", Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), f.developer, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}

	// Another member does not see the personal agent at all: its versions are the owner's alone.
	if _, err := f.deploy.Deploy(f.env.Ctx(), f.maintainer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another member deploys a personal agent: %v, want ErrNotFound", err)
	}

	dep, err := f.deploy.Deploy(f.env.Ctx(), f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if err != nil {
		t.Fatalf("the owner deploys its personal agent: %v", err)
	}
	subject := platformtest.Value[string](f.env, `SELECT allowed_subject FROM agent_rollouts WHERE agent_id = $1 AND generation = $2`, a.ID, dep.Generation)
	if want := "par_" + f.developer.UserID; subject != want {
		t.Fatalf("the deployment allows subject %q, want the owner's %q", subject, want)
	}

	team, td, err := f.agents.CreateAgent(f.env.Ctx(), f.developer, agents.CreateAgent{Name: "shared", Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), f.developer, team.ID, td.Revision); err != nil {
		t.Fatal(err)
	}
	tdep := f.deployTo(t, team, 1, "dev", 0)
	if got := platformtest.Value[string](f.env, `SELECT allowed_subject FROM agent_rollouts WHERE agent_id = $1 AND generation = $2`, team.ID, tdep.Generation); got != "" {
		t.Fatalf("a team agent allows subject %q, want none", got)
	}
}
