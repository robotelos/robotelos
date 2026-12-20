// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"google.golang.org/protobuf/reflect/protoreflect"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/authoring"
)

// Every RPC of the agent lifecycle services is reachable from the CLI, and the CLI has one way to
// reach it: apply a resource, get a resource, decide a promotion, or (for fleets) a fleet command.
func findPlatformCommand(args []string) (platformCommand, []string, bool) {
	root := newRootCommand(noEnv, defaultDeps())
	cmd, remaining, err := root.Find(args)
	if err == nil {
		for _, spec := range platformCommands {
			if cmd.CommandPath() == "robotelos "+spec.path {
				return spec, remaining, true
			}
		}
	}
	return platformCommand{}, nil, false
}

func buildPlatformForTest(spec platformCommand, args []string) (platformInvocation, error) { //nolint:unparam // integration tests execute the invocation
	return buildPlatformForTestIn(spec, args, nil)
}

// buildPlatformForTestIn is buildPlatformForTest with standard input for `apply -f -`.
func buildPlatformForTestIn(spec platformCommand, args []string, stdin io.Reader) (platformInvocation, error) {
	root := &cobra.Command{Use: "robotelos"}
	if stdin != nil {
		root.SetIn(stdin)
	}
	cmd := commandPath(root, spec.path)
	build := spec.build(cmd)
	if err := cmd.ParseFlags(args); err != nil {
		return nil, fmt.Errorf("parse flags: %w", err)
	}
	if err := cmd.ValidateArgs(cmd.Flags().Args()); err != nil {
		return nil, fmt.Errorf("validate arguments: %w", err)
	}
	return build(cmd.Flags().Args())
}

func TestEveryRPCOfEveryServiceHasExactlyOneWayInTheCLI(t *testing.T) {
	registered := map[string]bool{}
	for _, c := range platformCommands {
		if registered[c.path] {
			t.Errorf("command %q is registered twice", c.path)
		}
		registered[c.path] = true
	}
	var rpcs []string
	for _, name := range []string{"Agents", "Deployments", "Permissions", "Audit", "FleetEvents", "AccountFleets", "AgentRollouts", "Promotions", "Fleets"} {
		desc := controlplanev1.File_robotelos_controlplane_v1_platform_proto.Services().ByName(protoreflect.Name(name))
		for i := range desc.Methods().Len() {
			rpcs = append(rpcs, name+"/"+string(desc.Methods().Get(i).Name()))
		}
	}
	// The authoring services (package authoring) are held to the same rule, and a new one is held to it by this line.
	rpcs = append(rpcs, authoring.Methods()...)
	// The Secrets service too, except the intake grant: it has no command yet, and its grant is a credential that is handed
	// to the intake, never printed (design-secrets.md, section 5).
	secrets := controlplanev1.File_robotelos_controlplane_v1_secrets_proto.Services().ByName("Secrets")
	for i := range secrets.Methods().Len() {
		if name := string(secrets.Methods().Get(i).Name()); name != "IssueSecretIntakeGrant" {
			rpcs = append(rpcs, "Secrets/"+name)
		}
	}
	if len(rpcs) < 30 {
		t.Fatalf("only %d RPCs found; the test is not looking at the services", len(rpcs))
	}
	for _, rpc := range rpcs {
		way, ok := platformCommandForMethod[rpc]
		if !ok {
			t.Errorf("RPC %s has no way in the CLI in platformCommandForMethod", rpc)
			continue
		}
		verb, kind, _ := strings.Cut(way, " ")
		switch verb {
		case "apply":
			if !contains(applyKinds(), kind) {
				t.Errorf("RPC %s maps to %q, but apply does not know the kind %q", rpc, way, kind)
			}
		case "get":
			if !contains(getKinds(), kind) {
				t.Errorf("RPC %s maps to %q, but get does not know the kind %q", rpc, way, kind)
			}
		case "delete":
			if _, ok := deleteKinds[kind]; !ok || !registered[verb] {
				t.Errorf("RPC %s maps to %q, but delete does not know the kind %q", rpc, way, kind)
			}
		case "approve", "reject", "cancel":
			if kind != "promotion" || !registered[verb] {
				t.Errorf("RPC %s maps to %q, which is not a registered decision", rpc, way)
			}
		case "advance":
			if kind != "rollout" || !registered[verb] {
				t.Errorf("RPC %s maps to %q, which is not a registered verb on a rollout", rpc, way)
			}
		case "revoke":
			if (kind != "rollout" && kind != "secret") || !registered[verb] {
				t.Errorf("RPC %s maps to %q, which is not a registered verb on a rollout or a secret", rpc, way)
			}
		default:
			if !registered[way] {
				t.Errorf("RPC %s maps to %q, which is not a registered command", rpc, way)
			}
		}
	}
	for rpc := range platformCommandForMethod {
		if !contains(rpcs, rpc) {
			t.Errorf("platformCommandForMethod names %s, which is not an RPC", rpc)
		}
	}
}

func contains(list []string, s string) bool { return slices.Contains(list, s) }

// Commands that only edit or read desired state are gone: apply and get replace them (ADR 0018).
func TestTheCommandsThatAResourceReplacesAreGone(t *testing.T) {
	for _, line := range []string{
		"deploy support 1 --env dev", "promote support 1 --from dev --to prod", "deployment status support", "deployment history support",
		"deployment rollback support", "deployment revoke support", "eval record support 1", "env list", "env enable stg",
		"agent create support", "agent apply -f a.yaml", "agent get support", "agent list", "agent draft show support",
		"agent version create support", "agent version list support", "agent release show support 1",
		"promotion show p1", "promotion list support", "promotion approve p1", "promotion reject p1", "promotion cancel p1",
	} {
		if command, _, ok := findPlatformCommand(strings.Fields(line)); ok {
			t.Errorf("%q still matches the command %q", line, command.path)
		}
	}
}

// One name per thing: the singular names and the release view were extra ways to read what get
// version, get environments and get revisions already show.
func TestGetKnowsEachKindByOneName(t *testing.T) {
	for _, kind := range []string{"version", "environment", "revision"} {
		command, rest, _ := findPlatformCommand([]string{"get", kind, "x"})
		if _, err := buildPlatformForTest(command, rest); err == nil || !strings.Contains(err.Error(), "unknown kind") {
			t.Errorf("get %s: err = %v, want an unknown kind", kind, err)
		}
	}
	// A kind is also its own plural when it lists: prompt and prompts, model and models, skill and skills, mcp-server and mcp-servers.
	want := []string{"agent", "agents", "audit", "billing", "draft", "environments", "fleet-events", "fleets", "invoices", "mcp-server", "mcp-servers", "model", "models", "persona", "personas", "promotion", "promotions", "prompt", "prompts", "release", "releases", "revisions", "rollout", "rollouts", "secret", "skill", "skills", "usage"}
	if got := getKinds(); !slices.Equal(got, want) {
		t.Errorf("get knows %v, want %v", got, want)
	}
}

func TestFindPlatformCommandPrefersTheLongestPath(t *testing.T) {
	for args, want := range map[string]string{
		"apply -f x.yaml":           "apply",
		"get rollout support/dev":   "get",
		"approve promotion p1":      "approve",
		"reject promotion p1":       "reject",
		"cancel promotion p1":       "cancel",
		"pool put f1 shared":        "pool put",
		"fleet rotate-credential f": "fleet rotate-credential",
		"can-i promotions.review":   "can-i",
	} {
		got, _, ok := findPlatformCommand(strings.Fields(args))
		if !ok || got.path != want {
			t.Errorf("%q matched %q (found=%v), want %q", args, got.path, ok, want)
		}
	}
	if _, _, ok := findPlatformCommand([]string{"fleet"}); ok {
		t.Error("a bare group name must not match a command")
	}
}

func TestUsageErrorsAreReportedBeforeAnyConnection(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	head := "apiVersion: robotelos.io/v1\n"
	good := write("agent.yaml", head+"kind: Agent\nmetadata:\n  name: support\nspec:\n  model: 11111111-1111-1111-1111-111111111111\n")
	files := map[string]string{
		"unknown kind":        write("k.yaml", head+"kind: Widget\nmetadata:\n  name: x\n"),
		"rollout no agent":    write("r1.yaml", head+"kind: AgentRollout\nmetadata:\n  environment: dev\nspec:\n  version: 1\n"),
		"rollout no env":      write("r2.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\nspec:\n  version: 1\n"),
		"rollout bad version": write("r3.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 0\n"),
		"rollout no version":  write("r5.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  paused: true\n"),
		"rollout empty spec":  write("r6.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\n"),
		"rollout bad binding": write("r7.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 1\n  connections:\n  - server: docs\n    bindingVersion: 0\n    scope: default\n"),
		"rollout unknown key": write("r4.yaml", head+"kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  vrsion: 1\n"),
		"a promotion":         write("p1.yaml", head+"kind: Promotion\nspec:\n  agent: support\n  version: 1\n  from: dev\n  to: prod\n"),
		"evaluation no name":  write("e1.yaml", head+"kind: Evaluation\nspec:\n  agent: support\n  version: 1\n  environment: dev\n  passed: true\n"),
		"environment no spec": write("n1.yaml", head+"kind: Environment\nmetadata:\n  name: stg\n"),
		"version no agent":    write("v1.yaml", head+"kind: AgentRelease\nmetadata: {}\n"),
		"policy no roles":     write("pn.yaml", head+"kind: Environment\nmetadata:\n  name: prod\nspec:\n  promotion:\n    requireApproval: true\n    minApprovals: 1\n"),
		"policy typo":         write("pt.yaml", head+"kind: Environment\nmetadata:\n  name: prod\nspec:\n  promotion:\n    approvers: [owner]\n    minApprovls: 2\n"),
		"empty":               write("empty.yaml", ""),
	}
	cases := map[string]struct {
		args string
		want string
	}{
		"apply without a file":          {"apply", "usage: robotelos apply"},
		"apply with a missing file":     {"apply -f /nonexistent.yaml", "read /nonexistent.yaml"},
		"apply an unknown kind":         {"apply -f " + files["unknown kind"], `unknown kind "Widget"`},
		"apply a rollout without agent": {"apply -f " + files["rollout no agent"], "metadata.agent is required"},
		"apply a rollout without env":   {"apply -f " + files["rollout no env"], "metadata.environment is required"},
		"apply a rollout, version zero": {"apply -f " + files["rollout bad version"], "positive number"},
		"apply a rollout no version":    {"apply -f " + files["rollout no version"], "spec.version is required"},
		"apply a rollout empty spec":    {"apply -f " + files["rollout empty spec"], "spec.version is required"},
		"apply a rollout, binding zero": {"apply -f " + files["rollout bad binding"], "spec.connections[0].bindingVersion must be a positive number"},
		"revoke without a rollout":      {"revoke", "usage: robotelos revoke rollout"},
		"revoke something else":         {"revoke agent support/dev", "usage: robotelos revoke rollout"},
		"revoke without an environment": {"revoke rollout support", "agent/environment"},
		"apply a rollout with a typo":   {"apply -f " + files["rollout unknown key"], "vrsion"},
		"apply a promotion":             {"apply -f " + files["a promotion"], `unknown kind "Promotion"`},
		"apply an evaluation no name":   {"apply -f " + files["evaluation no name"], "spec.name is required"},
		"apply an environment no spec":  {"apply -f " + files["environment no spec"], "spec must set enabled, promotion, or both"},
		"apply a policy with no roles":  {"apply -f " + files["policy no roles"], "spec.promotion.approvers"},
		"apply a policy with a typo":    {"apply -f " + files["policy typo"], "minApprovls"},
		"apply a version without agent": {"apply -f " + files["version no agent"], "metadata.agent is required"},
		"apply an empty file":           {"apply -f " + files["empty"], "no resources"},
		"get without a kind":            {"get", "usage: robotelos get"},
		"get an unknown kind":           {"get widgets", `unknown kind "widgets"`},
		"get a rollout without env":     {"get rollout support", "agent/environment"},
		"get a release with bad number": {"get release support/0", "positive number"},
		"get a release without number":  {"get release support", "agent/version"},
		"get with an unknown format":    {"get agents -o xml", "unknown output format"},
		"approve something else":        {"approve rollout x", "only a promotion"},
		"approve without an id":         {"approve promotion", "usage: robotelos approve"},
		"fleet create without a class":  {"fleet create nonprod-1", "--class is required"},
		"pool put without a file":       {"pool put f1 shared", "usage: robotelos pool put"},
	}
	for name, c := range cases {
		command, rest, ok := findPlatformCommand(strings.Fields(c.args))
		if !ok {
			t.Errorf("%s: no command matched %q", name, c.args)
			continue
		}
		_, err := buildPlatformForTest(command, rest)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, c.want)
		}
	}
	// A valid file and arguments build without touching the network.
	for _, line := range []string{"apply -f " + good, "get agents", "get rollout support/dev", "get release support/2", "revoke rollout support/dev", "revoke rollout support dev --generation 3", "approve promotion p1 --comment ok"} {
		command, rest, _ := findPlatformCommand(strings.Fields(line))
		if _, err := buildPlatformForTest(command, rest); err != nil {
			t.Errorf("%q: %v", line, err)
		}
	}
}

func TestAgentFilesAreCheckedStrictly(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for name, body := range map[string]string{
		"unknown field":   "kind: Agent\nmetadata:\n  name: a\nspec:\n  surprise: x\n",
		"wrong kind":      "kind: Prompt\nmetadata:\n  name: a\n",
		"no name":         "kind: Agent\nspec:\n  model: x\n",
		"not yaml at all": "{{{",
	} {
		if _, _, err := loadAgentFile(write(name+".yaml", body)); err == nil {
			t.Errorf("%s: the file was accepted", name)
		}
	}
	f, spec, err := loadAgentFile(write("ok.yaml", "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\n  description: first line\nspec:\n  model: m\n  prompt: p\n  temperature: 0.2\n  maxSteps: 7\n  skills: [s1, s2]\n  runtimeBehavior:\n    compaction: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Metadata.Name != "support" || spec.GetModelVersionId() != "m" || spec.GetTemperature() != 0.2 || spec.GetMaxSteps() != 7 ||
		len(spec.GetSkillVersionIds()) != 2 || !spec.GetRuntimeBehavior().GetFields()["compaction"].GetBoolValue() {
		t.Fatalf("spec = %+v", spec)
	}
}

func TestShortDigestKeepsTheAlgorithmPrefix(t *testing.T) {
	if got := short("sha256:" + strings.Repeat("a", 64)); got != "sha256:aaaaaaaaaaaa" {
		t.Fatalf("short = %q", got)
	}
	if got := short("plain"); got != "plain" {
		t.Fatalf("short = %q", got)
	}
	var b bytes.Buffer
	if err := agentLine(&b, &controlplanev1.Agent{Id: "i", Name: "n"}); err != nil || !strings.Contains(b.String(), "current release: -") {
		t.Fatalf("agentLine = %q, %v", b.String(), err)
	}
}
