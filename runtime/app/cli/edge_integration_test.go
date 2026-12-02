//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
)

// Edge cases of the command line itself, written to find bugs.

func writeRaw(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAFileWithSeveralResourcesAppliesInOrderAndStopsAtTheFirstFailureSayingWhatWasDone(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	agent := "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\nspec:\n  model: " + tn.Deps.ModelVersionID + "\n  prompt: " + tn.Deps.PromptVersionID + "\n"
	version := "apiVersion: robotelos.io/v1\nkind: AgentRelease\nmetadata:\n  agent: support\n"
	dev1 := "apiVersion: robotelos.io/v1\nkind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 1\n"
	missing := "apiVersion: robotelos.io/v1\nkind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 7\n"

	// An agent, its first version and its dev rollout in one file: dependencies are applied in file order.
	all := writeRaw(t, "all.yaml", agent+"---\n"+version+"---\n"+dev1)
	out, err := h.run(dev, "apply -f "+all+" --account "+acct)
	if err != nil || !strings.Contains(out, "agent/support created") || !strings.Contains(out, "version 1 created") || !strings.Contains(out, "generation 1 changed") {
		t.Fatalf("apply of three resources = %q, %v", out, err)
	}
	// Applying the same file again changes nothing, resource by resource.
	out, err = h.run(dev, "apply -f "+all+" --account "+acct)
	if err != nil || strings.Count(out, "unchanged") != 3 {
		t.Fatalf("a second apply = %q, %v; want three unchanged", out, err)
	}

	// The second resource fails on the server: the first was applied and the user must be told.
	partial := writeRaw(t, "partial.yaml", strings.Replace(agent, "name: support", "name: billing", 1)+"---\n"+missing)
	out, err = h.run(dev, "apply -f "+partial+" --account "+acct)
	if err == nil {
		t.Fatalf("a file with a rollout of a version that does not exist was applied: %q", out)
	}
	if !strings.Contains(out, "agent/billing created") {
		t.Fatalf("the user is not told that the first resource was applied before the failure:\noutput: %q\nerror: %v", out, err)
	}
	if !strings.Contains(err.Error(), "document 2") && !strings.Contains(err.Error(), "agentrollout") {
		t.Fatalf("the error does not say which resource failed: %v", err)
	}

	// A file that is wrong anywhere is refused before anything is applied.
	bad := writeRaw(t, "bad.yaml", strings.Replace(agent, "name: support", "name: never", 1)+"---\napiVersion: robotelos.io/v1\nkind: Widget\n")
	if _, err := h.run(dev, "apply -f "+bad+" --account "+acct); err == nil {
		t.Fatal("a file with an unknown kind was applied")
	}
	if out, _ := h.run(dev, "get agents --account "+acct); strings.Contains(out, "never") {
		t.Fatal("a file that failed validation still created its first resource")
	}
}

func TestFilesFromOtherEditorsAreRead(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	body := "apiVersion: robotelos.io/v1\r\nkind: Agent\r\nmetadata:\r\n  name: support\r\nspec:\r\n  model: " + tn.Deps.ModelVersionID + "\r\n"
	for name, content := range map[string]string{
		"windows line endings":           body,
		"a byte order mark":              "\xef\xbb\xbf" + strings.ReplaceAll(body, "\r\n", "\n"),
		"comments and a document marker": "# my agent\n---\n" + strings.ReplaceAll(body, "\r\n", "\n") + "...\n",
	} {
		file := writeRaw(t, "agent.yaml", content)
		agentName := "support"
		_ = agentName
		if out, err := h.run(dev, "apply -f "+file+" --account "+acct); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

func TestAnAgentIsFoundByNameAmongMoreThanOnePageOfAgents(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	const total = 230 // the CLI reads agents 200 at a time
	for i := range total {
		if _, _, err := h.s.Agents.CreateAgent(h.s.Env.Ctx(), tn.Developer, agents.CreateAgent{
			Name: fmt.Sprintf("agent-%03d", i), Spec: agents.Spec{ModelVersionID: tn.Deps.ModelVersionID, PromptVersionID: tn.Deps.PromptVersionID},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"agent-000", "agent-199", "agent-200", "agent-229"} {
		out, err := h.run(dev, "get agent "+name+" --account "+acct)
		if err != nil || !strings.Contains(out, name) {
			t.Errorf("get agent %s = %q, %v", name, out, err)
		}
	}
	if _, err := h.run(dev, "get agent agent-230 --account "+acct); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Errorf("an agent that does not exist = %v", err)
	}
	out, err := h.run(dev, "get agents --account "+acct)
	if err != nil || strings.Count(out, "agent-") < 200 {
		t.Errorf("get agents lists %d agents, want the first page of at least 200: %v", strings.Count(out, "agent-"), err)
	}
}

func TestHostileTextInResourceFilesIsReportedNotCrashed(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	head := "apiVersion: robotelos.io/v1\n"
	for name, doc := range map[string]string{
		"an agent name with SQL":           head + "kind: Agent\nmetadata:\n  name: \"x'; DROP TABLE agents; --\"\nspec:\n  model: " + tn.Deps.ModelVersionID + "\n",
		"an agent name with a NUL":         head + "kind: Agent\nmetadata:\n  name: \"a\\0b\"\nspec:\n  model: " + tn.Deps.ModelVersionID + "\n",
		"an enormous name":                 head + "kind: Agent\nmetadata:\n  name: " + strings.Repeat("a", 100000) + "\nspec:\n  model: " + tn.Deps.ModelVersionID + "\n",
		"a rollout of an unknown agent":    head + "kind: AgentRollout\nmetadata:\n  agent: nobody\n  environment: dev\nspec:\n  version: 1\n",
		"a rollout by a uuid that is none": head + "kind: AgentRollout\nmetadata:\n  agent: 00000000-0000-0000-0000-000000000000\n  environment: dev\nspec:\n  version: 1\n",
		"an environment with a NUL":        head + "kind: Environment\nmetadata:\n  name: \"st\\0g\"\nspec:\n  enabled: true\n",
		"an evaluation name with a NUL":    head + "kind: Evaluation\nspec:\n  agent: nobody\n  version: 1\n  environment: dev\n  name: \"a\\0b\"\n  passed: true\n",
		"a huge version number":            head + "kind: AgentRollout\nmetadata:\n  agent: nobody\n  environment: dev\nspec:\n  version: 99999999999999999999\n",
	} {
		out, err := h.run(dev, "apply -f "+writeRaw(t, "x.yaml", doc)+" --account "+acct)
		if err == nil {
			t.Errorf("%s was applied: %q", name, out)
			continue
		}
		if strings.Contains(err.Error(), "Internal") || strings.Contains(err.Error(), "SQLSTATE") || strings.Contains(err.Error(), "panic") {
			t.Errorf("%s reached the user as an internal error: %v", name, err)
		}
	}
	if out, _ := h.run(dev, "get agents --account "+acct); strings.Contains(out, "DROP") {
		t.Error("hostile text was stored as an agent")
	}
}

func TestADraftIsTestedAsAPreviewOnDevFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev, maint := tn.Account.ID, tn.Developer.UserID, tn.Maintainer.UserID
	head := "apiVersion: robotelos.io/v1\n"
	agent := writeRaw(t, "agent.yaml", head+"kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n")
	preview := writeRaw(t, "preview.yaml", head+"kind: AgentRelease\nmetadata:\n  agent: support\nspec:\n  preview: true\n")
	publish := writeRaw(t, "publish.yaml", head+"kind: AgentRelease\nmetadata:\n  agent: support\n")
	rollout := func(env string, version int) string {
		return writeRaw(t, env+".yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: "+env+"\nspec:\n  version: "+fmt.Sprint(version)+"\n")
	}
	must := func(user, line string) string {
		t.Helper()
		out, err := h.run(user, line+" --account "+acct)
		if err != nil {
			t.Fatalf("robotelos %s: %v\n%s", line, err, out)
		}
		return out
	}
	must(dev, "apply -f "+agent)
	if out := must(dev, "apply -f "+preview); !strings.Contains(out, "version 1 (preview) created") {
		t.Fatalf("preview: %q", out)
	}
	if out := must(dev, "get agent support"); !strings.Contains(out, "current release: -") {
		t.Fatalf("a preview became the current release: %q", out)
	}
	if out := must(dev, "get releases support"); !strings.Contains(out, "preview") {
		t.Fatalf("get releases: %q", out)
	}
	if out := must(dev, "apply -f "+rollout("dev", 1)); !strings.Contains(out, "generation 1 changed") {
		t.Fatalf("a preview in dev: %q", out)
	}
	must(maint, "apply -f "+writeRaw(t, "stg.yaml", head+"kind: Environment\nmetadata:\n  name: stg\nspec:\n  enabled: true\n"))
	for _, env := range []string{"stg", "prod"} {
		if _, err := h.run(dev, "apply -f "+rollout(env, 1)+" --account "+acct); err == nil || !strings.Contains(err.Error(), "preview") {
			t.Errorf("a preview in %s = %v, want a refusal that says it is a preview", env, err)
		}
	}
	// Publishing after the preview is a new, published version.
	if out := must(dev, "apply -f "+publish); !strings.Contains(out, "version 2 created") || strings.Contains(out, "preview") {
		t.Fatalf("publish: %q", out)
	}
	if out := must(dev, "get agent support"); strings.Contains(out, "current release: -") {
		t.Fatalf("publishing did not set the current release: %q", out)
	}
}

func TestTheApproversOfAnEnvironmentAreSetAndSeveralApprovalsAreNeeded(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev, maint, owner := tn.Account.ID, tn.Developer.UserID, tn.Maintainer.UserID, tn.Owner.UserID
	head := "apiVersion: robotelos.io/v1\n"
	must := func(user, line string) string {
		t.Helper()
		out, err := h.run(user, line+" --account "+acct)
		if err != nil {
			t.Fatalf("robotelos %s: %v\n%s", line, err, out)
		}
		return out
	}
	policy := writeRaw(t, "policy.yaml", head+"kind: Environment\nmetadata:\n  name: prod\nspec:\n  promotion:\n    requireEvaluation: true\n    requireApproval: true\n    approvers: [owner, maintainer]\n    minApprovals: 2\n")
	if _, err := h.run(dev, "apply -f "+policy+" --account "+acct); err == nil || !strings.Contains(err.Error(), "environments.manage") {
		t.Fatalf("a developer changing the policy = %v, want a refusal naming environments.manage", err)
	}
	if out := must(maint, "apply -f "+policy); !strings.Contains(out, "environment/prod") || !strings.Contains(out, "2 approvals") {
		t.Fatalf("apply policy: %q", out)
	}
	if out := must(dev, "get environments"); !strings.Contains(out, "owner,maintainer") || !strings.Contains(out, "2") {
		t.Fatalf("get environments: %q", out)
	}

	must(dev, "apply -f "+writeRaw(t, "a.yaml", head+"kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n"))
	must(dev, "apply -f "+writeRaw(t, "v.yaml", head+"kind: AgentRelease\nmetadata:\n  agent: support\n"))
	must(dev, "apply -f "+writeRaw(t, "d.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 1\n"))
	must(dev, "apply -f "+writeRaw(t, "e.yaml", head+"kind: Evaluation\nspec:\n  agent: support\n  version: 1\n  environment: dev\n  name: r\n  passed: true\n"))
	out := must(dev, "apply -f "+writeRaw(t, "p.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: prod\nspec:\n  version: 1\n"))
	id := strings.Fields(strings.SplitN(out, "promotion/", 2)[1])[0]

	if out := must(maint, "approve promotion "+id); !strings.Contains(out, "awaiting_approval") || !strings.Contains(out, "1 of 2") {
		t.Fatalf("first approval: %q", out)
	}
	if out := must(dev, "get rollouts support"); strings.Contains(out, "prod") && strings.Contains(out, "ACTIVE") && strings.Contains(out, "prod         1") {
		t.Fatalf("production changed after one of two approvals: %q", out)
	}
	if out := must(owner, "approve promotion "+id); !strings.Contains(out, "applying") {
		t.Fatalf("second approval: %q", out)
	}
}

func TestTheAuditTrailIsReadFromTheCommandLineByWhoMay(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev, maint := tn.Account.ID, tn.Developer.UserID, tn.Maintainer.UserID
	head := "apiVersion: robotelos.io/v1\n"
	must := func(user, line string) string {
		t.Helper()
		out, err := h.run(user, line+" --account "+acct)
		if err != nil {
			t.Fatalf("robotelos %s: %v\n%s", line, err, out)
		}
		return out
	}
	must(dev, "apply -f "+writeRaw(t, "a.yaml", head+"kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n"))
	must(dev, "apply -f "+writeRaw(t, "v.yaml", head+"kind: AgentRelease\nmetadata:\n  agent: support\n"))
	must(dev, "apply -f "+writeRaw(t, "d.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 1\n"))
	must(dev, "apply -f "+writeRaw(t, "e.yaml", head+"kind: Evaluation\nspec:\n  agent: support\n  version: 1\n  environment: dev\n  name: r\n  passed: true\n"))
	out := must(dev, "apply -f "+writeRaw(t, "p.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: prod\nspec:\n  version: 1\n"))
	must(maint, "approve promotion "+strings.Fields(strings.SplitN(out, "promotion/", 2)[1])[0])

	if _, err := h.run(dev, "get audit --account "+acct); err == nil || !strings.Contains(err.Error(), "audit.read") {
		t.Fatalf("a developer reading the trail = %v, want a refusal naming audit.read", err)
	}
	trail := must(maint, "get audit support")
	for _, want := range []string{"agent.create", "agent.version.create", "deployment.deploy", "evaluation.record", "promotion.request", "promotion.approve", maint[:8], dev[:8]} {
		if !strings.Contains(trail, want) {
			t.Errorf("the trail lacks %q:\n%s", want, trail)
		}
	}
	if lines := strings.Split(strings.TrimSpace(trail), "\n"); !strings.Contains(lines[1], "deployment.promotion") && !strings.Contains(lines[1], "promotion.approve") {
		t.Errorf("the newest entry should be the approval's:\n%s", trail)
	}
	if out := must(maint, "get audit support -o json"); !strings.Contains(out, `"events"`) || !strings.Contains(out, `"promotion.approve"`) {
		t.Fatalf("json: %q", out)
	}
	if _, err := h.run(maint, "get audit nobody --account "+acct); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("the trail of an agent that does not exist = %v", err)
	}
}
