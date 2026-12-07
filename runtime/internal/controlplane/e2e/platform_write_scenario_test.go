//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/models/modelstest"
)

// The conversation in which the assistant changes something on the platform: the person asks, the planner plans a write of the catalog
// (platform.agents.update), the engine asks for the yes and sends nothing before it, the yes runs the write through the real Control API with
// the delegation of the person, and a no changes nothing. Only the model is scripted.

var renameRequest = regexp.MustCompile(`agent (\S+) at version (\d+)`)

func platformWriteScript() modelstest.Script {
	return modelstest.Script{
		Selector: func(string) string { return `{"capabilities":["platform.agents.update"]}` },
		Interpreter: func(user string) string {
			switch {
			case strings.Contains(user, "<input>Yes, go ahead</input>"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"APPROVE"}]}`
			case strings.Contains(user, "<input>No, leave it</input>"):
				return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REJECT"}]}`
			}
			return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"rename an agent"}]}`
		},
		Planner: func(user string) string {
			m := renameRequest.FindStringSubmatch(user)
			if m == nil {
				return `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"no agent named"}`
			}
			return fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the agent"},`+
				`"steps":[{"key":"rename","capability":"platform.agents.update","input":{"agentId":%q,"name":"billing-agent","description":"billing support","expectedVersion":%s},`+
				`"provenance":{"agentId":{"source":"user","confidence":1,"quote":%q},"expectedVersion":{"source":"user","confidence":1,"quote":%q}}}]}`,
				m[1], m[2], m[1], "version "+m[2])
		},
	}
}

// startRenameStack starts the authoring stack with the script of the writes and makes the agent the person will ask to rename.
func startRenameStack(t *testing.T) (*authoringStack, string, string) {
	t.Helper()
	s := startAuthoringStack(t, func(o *authoringOptions) {
		script := platformWriteScript()
		o.script = &script
	})
	a, _, err := s.Agents.CreateAgent(s.Env.Ctx(), s.tn.Developer, agents.CreateAgent{Name: "billing-agent", Spec: agents.Spec{
		ModelVersionID: s.tn.Deps.ModelVersionID, PromptVersionID: s.tn.Deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return s, a.ID, strconv.Itoa(a.Version)
}

func (s *authoringStack) agentNamed(name string) int {
	return int(s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND name = $2`, s.tn.Account.ID, name))
}

func (s *authoringStack) agentDescribed(text string) int {
	return int(s.Env.Count(`SELECT count(*) FROM agents WHERE account_id = $1 AND description = $2`, s.tn.Account.ID, text))
}

func (s *authoringStack) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func (s *authoringStack) count(query string) int {
	var n int
	if err := s.dataAdmin.QueryRowContext(context.Background(), query).Scan(&n); err != nil {
		return -1
	}
	return n
}

func TestAWriteOfThePlatformWaitsForTheYesAndThenRunsAsThePerson(t *testing.T) {
	s, id, version := startRenameStack(t)
	c := s.connect(t, "")
	c.send(t, "Please rename agent "+id+" at version "+version+" to billing-support-2.")

	// The plan is made and the engine waits for the yes: nothing has been sent to the Control API.
	s.waitFor(t, "the question for the yes", func() bool {
		return s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	if n := s.agentNamed("billing-agent"); n != 1 || s.agentDescribed("billing support") != 0 {
		t.Fatalf("before the yes the agent was changed: billing-agent %d, described %d", n, s.agentDescribed("billing support"))
	}
	if n := s.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'platform.agents.update' AND state = 'SUCCEEDED'`); n != 0 {
		t.Fatalf("%d update operations succeeded before the yes", n)
	}

	c.send(t, "Yes, go ahead")
	c.waitSaid(t, "Done:", 60*time.Second)
	if s.agentDescribed("billing support") != 1 || s.agentNamed("billing-agent") != 1 {
		t.Fatalf("after the yes: billing-agent %d, described %d", s.agentNamed("billing-agent"), s.agentDescribed("billing support"))
	}
	if n := s.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'platform.agents.update' AND state = 'SUCCEEDED'`); n != 1 {
		t.Fatalf("update operations that succeeded = %d, want 1", n)
	}
	if n := s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`); n != 0 {
		t.Fatalf("%d approvals are still open", n)
	}
	// The Control API did it for the person, not for a service.
	if n := s.Env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND actor_user_id = $2 AND action = 'agent.update'`, s.tn.Account.ID, s.tn.Developer.UserID); n != 1 {
		t.Fatalf("agent.update audited for the person = %d, want 1", n)
	}
}

func TestANoToAWriteOfThePlatformChangesNothing(t *testing.T) {
	s, id, version := startRenameStack(t)
	c := s.connect(t, "")
	c.send(t, "Please rename agent "+id+" at version "+version+" to billing-support-2.")
	s.waitFor(t, "the question for the yes", func() bool {
		return s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})

	c.send(t, "No, leave it")
	s.waitFor(t, "the answer to be recorded", func() bool {
		return s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 0
	})
	time.Sleep(500 * time.Millisecond) // the engine has had time to do wrongly what it must not do
	if s.agentNamed("billing-agent") != 1 || s.agentDescribed("billing support") != 0 {
		t.Fatalf("a no changed the agent: billing-agent %d, described %d", s.agentNamed("billing-agent"), s.agentDescribed("billing support"))
	}
	if n := s.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'platform.agents.update' AND state IN ('SUCCEEDED', 'DISPATCHING', 'UNKNOWN')`); n != 0 {
		t.Fatalf("%d update operations went out after a no", n)
	}
}

var renameWithoutVersion = regexp.MustCompile(`agent (\S+) to`)

// The planner of the model writes only the write: no version, no read. The request does not carry a version either.
func platformDerivedScript() modelstest.Script {
	script := platformWriteScript()
	script.Planner = func(user string) string {
		m := renameWithoutVersion.FindStringSubmatch(user)
		if m == nil {
			return `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"no agent named"}`
		}
		return fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the agent"},`+
			`"steps":[{"key":"rename","capability":"platform.agents.update","input":{"agentId":%q,"name":"billing-agent","description":"billing support"},`+
			`"provenance":{"agentId":{"source":"user","confidence":1,"quote":%q}}}]}`, m[1], m[1])
	}
	return script
}

// The request names no version. The planner derives the read of the agent from the typed contracts, the engine reads, asks for the yes and
// writes with the version that the read recorded, through the real Control API as the person.
func TestAWriteOfThePlatformNeedsNoVersionInTheRequestBecauseThePlannerDerivesTheRead(t *testing.T) {
	s := startAuthoringStack(t, func(o *authoringOptions) {
		script := platformDerivedScript()
		o.script = &script
	})
	a, _, err := s.Agents.CreateAgent(s.Env.Ctx(), s.tn.Developer, agents.CreateAgent{Name: "billing-agent", Spec: agents.Spec{
		ModelVersionID: s.tn.Deps.ModelVersionID, PromptVersionID: s.tn.Deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := s.connect(t, "")
	c.send(t, "Please rename agent "+a.ID+" to billing-support-2.")

	s.waitFor(t, "the question for the yes", func() bool {
		return s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	// The read happened, by itself, before the question; the write has not.
	if n := s.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'platform.agents.get' AND state = 'SUCCEEDED'`); n != 1 {
		t.Fatalf("reads that succeeded before the yes = %d, want 1 (derived by the planner)", n)
	}
	if s.agentNamed("billing-agent") != 1 || s.agentDescribed("billing support") != 0 {
		t.Fatalf("before the yes the agent was changed")
	}

	c.send(t, "Yes, go ahead")
	c.waitSaid(t, "Done:", 60*time.Second)
	if s.agentDescribed("billing support") != 1 || s.agentNamed("billing-agent") != 1 {
		t.Fatalf("after the yes: billing-agent %d, described %d", s.agentNamed("billing-agent"), s.agentDescribed("billing support"))
	}
	// The write was sent with a version, and the plan holds the reference and not the number.
	sent := s.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = 'platform.agents.update' AND state = 'SUCCEEDED'`)
	if !strings.Contains(sent, `"expectedVersion"`) {
		t.Errorf("the write went out without the version: %s", sent)
	}
	plan := s.str(`SELECT plan::text FROM robotelos_engine_runs WHERE plan IS NOT NULL LIMIT 1`)
	if !strings.Contains(plan, `"bindings"`) || !strings.Contains(plan, `rename_get`) {
		t.Errorf("the plan must hold the read and the binding:\n%s", plan)
	}
}

func (s *authoringStack) str(query string) string {
	var v string
	if err := s.dataAdmin.QueryRowContext(context.Background(), query).Scan(&v); err != nil {
		return err.Error()
	}
	return v
}
