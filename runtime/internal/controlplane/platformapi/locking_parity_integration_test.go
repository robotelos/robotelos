//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/channels"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/mcpservers"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/prompts"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/skills"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/testfixtures"
)

// One lock for every resource that is changed in place: models, prompts, skills, MCP servers and the environments
// answer the same way to the same version, through the REST gateway (and so through the protovalidate interceptor
// and the service behind it). A change names the version it was built on (expected_version, from 1 on) or sets force.
//
//	missing, no force            400   (the API requires one or the other)
//	0, -1, and 0 with force      400   (0 is no version)
//	a stale version              409   (ABORTED, ErrorInfo VERSION_CONFLICT)
//	the current version          200
//	a stale version with force   200
//	force alone                  200
//
// A new operation that takes expected_version joins the operations below; TestEveryRequestWithAnExpectedVersion...
// (constraints_test.go) fails when a request message with that field is not covered by a rule of this shape.

type lockOp struct {
	name string
	// call performs the operation on a resource that is at version `current`, naming version v (nil: none) and force.
	call func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any)
	// create makes the resource the operation changes and returns its id and its current version.
	create func(t *testing.T, a *api) (id string, current int)
	// read gets the resource: the status of the answer (not 200 once it is gone) and the version it is at.
	read func(t *testing.T, a *api, id string) (status int, version int)
}

var lockNames atomic.Int64

func uniqueName(prefix string) string { return fmt.Sprintf("%s-%d", prefix, lockNames.Add(1)) }

// withQuery appends expectedVersion and force as query parameters, where the resource takes them there.
func withQuery(path string, v *int, force bool) string {
	var parts []string
	if v != nil {
		parts = append(parts, fmt.Sprintf("expectedVersion=%d", *v))
	}
	if force {
		parts = append(parts, "force=true")
	}
	if len(parts) == 0 {
		return path
	}
	return path + "?" + strings.Join(parts, "&")
}

// withBody adds expectedVersion and force to a JSON body, where the resource takes them there.
func withBody(body map[string]any, v *int, force bool) map[string]any {
	if v != nil {
		body["expectedVersion"] = *v
	}
	if force {
		body["force"] = true
	}
	return body
}

func lockOps() []lockOp {
	var ops []lockOp
	acct := func(a *api) string { return "/api/v1/accounts/" + a.tn.Account.ID }
	owner := func(a *api) string { return a.tn.Owner.UserID }
	// versionAt reads the resource at path + id + suffix.
	versionAt := func(path, suffix string) func(*testing.T, *api, string) (int, int) {
		return func(t *testing.T, a *api, id string) (int, int) {
			t.Helper()
			status, out := a.rest(t, "GET", acct(a)+path+id+suffix, owner(a), nil)
			version, _ := out["version"].(float64)
			return status, int(version)
		}
	}

	// archived wraps a create function: the resource is archived (with force) and its version is read again, for
	// the operations that start from an archived resource.
	archived := func(create func(*testing.T, *api) (string, int), path, action string) func(*testing.T, *api) (string, int) {
		return func(t *testing.T, a *api) (string, int) {
			t.Helper()
			id, _ := create(t, a)
			if status, out := a.rest(t, "POST", acct(a)+path+id+action+"?force=true", owner(a), map[string]any{}); status != http.StatusOK {
				t.Fatalf("archive %s = %d %v", id, status, out)
			}
			status, out := a.rest(t, "GET", acct(a)+path+id, owner(a), nil)
			if status != http.StatusOK {
				t.Fatalf("get %s = %d %v", id, status, out)
			}
			return id, int(out["version"].(float64))
		}
	}
	createModel := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/models", owner(a), map[string]any{"spec": map[string]any{
			"name": uniqueName("gpt"), "provider": "openai", "providerModelId": "gpt-4.1", "authStrategy": "api_key", "capabilities": []string{"vision"},
		}})
		if status != http.StatusOK {
			t.Fatalf("create model = %d %v", status, out)
		}
		return out["id"].(string), 1
	}
	modelSpec := func() map[string]any {
		return map[string]any{"name": uniqueName("gpt"), "provider": "openai", "providerModelId": "gpt-4.1", "authStrategy": "api_key", "capabilities": []string{"vision"}}
	}
	ops = append(ops,
		lockOp{name: "model update", create: createModel, read: versionAt("/models/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/models/"+id, owner(a), withBody(map[string]any{"spec": modelSpec()}, v, force))
		}},
		lockOp{name: "model archive", create: createModel, read: versionAt("/models/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "POST", withQuery(acct(a)+"/models/"+id+":archive", v, force), owner(a), map[string]any{})
		}},
		lockOp{name: "model unarchive", create: archived(createModel, "/models/", ":archive"), read: versionAt("/models/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "POST", withQuery(acct(a)+"/models/"+id+":unarchive", v, force), owner(a), map[string]any{})
		}},
		lockOp{name: "model delete", create: createModel, read: versionAt("/models/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/models/"+id, v, force), owner(a), nil)
		}},
	)

	createPrompt := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/prompts", owner(a), map[string]any{"spec": map[string]any{"name": uniqueName("greeter"), "promptType": "chat", "content": "Hello"}})
		if status != http.StatusOK {
			t.Fatalf("create prompt = %d %v", status, out)
		}
		return out["prompt"].(map[string]any)["id"].(string), 1
	}
	ops = append(ops,
		lockOp{name: "prompt update", create: createPrompt, read: versionAt("/prompts/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/prompts/"+id, owner(a),
				withBody(map[string]any{"spec": map[string]any{"name": uniqueName("greeter"), "promptType": "chat", "content": "Hello again"}}, v, force))
		}},
		lockOp{name: "prompt delete", create: createPrompt, read: versionAt("/prompts/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/prompts/"+id, v, force), owner(a), nil)
		}},
	)

	createSkill := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/skills", owner(a), map[string]any{"spec": map[string]any{"name": uniqueName("refunds"), "instructions": "Explain refunds", "modality": "text", "channels": []string{"web"}}})
		if status != http.StatusOK {
			t.Fatalf("create skill = %d %v", status, out)
		}
		return out["id"].(string), 1
	}
	ops = append(ops,
		lockOp{name: "skill update", create: createSkill, read: versionAt("/skills/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/skills/"+id, owner(a),
				withBody(map[string]any{"spec": map[string]any{"name": uniqueName("refunds"), "instructions": "Explain refunds again", "modality": "text", "channels": []string{"web"}}}, v, force))
		}},
		lockOp{name: "skill delete", create: createSkill, read: versionAt("/skills/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/skills/"+id, v, force), owner(a), nil)
		}},
	)

	createServer := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/mcp-servers", owner(a), map[string]any{
			"spec": map[string]any{"name": uniqueName("mock"), "transport": "streamable_http"}, "initialBinding": map[string]any{"environment": "dev", "url": a.s.McpMock.URL + "/mcp"},
		})
		if status != http.StatusOK {
			t.Fatalf("create MCP server = %d %v", status, out)
		}
		return out["id"].(string), 1
	}
	ops = append(ops,
		lockOp{name: "MCP server update", create: createServer, read: versionAt("/mcp-servers/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/mcp-servers/"+id, owner(a),
				withBody(map[string]any{"spec": map[string]any{"name": uniqueName("mock"), "transport": "streamable_http"}}, v, force))
		}},
		lockOp{name: "MCP server archive", create: createServer, read: versionAt("/mcp-servers/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "POST", withQuery(acct(a)+"/mcp-servers/"+id+":archive", v, force), owner(a), map[string]any{})
		}},
		lockOp{name: "MCP server unarchive", create: archived(createServer, "/mcp-servers/", ":archive"), read: versionAt("/mcp-servers/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "POST", withQuery(acct(a)+"/mcp-servers/"+id+":unarchive", v, force), owner(a), map[string]any{})
		}},
		lockOp{name: "MCP server delete", create: createServer, read: versionAt("/mcp-servers/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/mcp-servers/"+id, v, force), owner(a), nil)
		}},
		lockOp{name: "MCP binding update", create: createServer, read: versionAt("/mcp-servers/", "/bindings/dev"), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/mcp-servers/"+id+"/bindings/dev", owner(a), withBody(map[string]any{"url": a.s.McpMock.URL + "/sse"}, v, force))
		}},
		lockOp{name: "MCP binding delete", create: createServer, read: versionAt("/mcp-servers/", "/bindings/dev"), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/mcp-servers/"+id+"/bindings/dev", v, force), owner(a), nil)
		}},
	)

	// The environments are rows of the account, not resources made by the test: the id is the environment's name and
	// the current version is read before each call. A policy change that changes nothing keeps the version.
	currentEnv := func(t *testing.T, a *api, name string) int {
		t.Helper()
		status, out := a.rest(t, "GET", acct(a)+"/environments", owner(a), nil)
		if status != http.StatusOK {
			t.Fatalf("list environments = %d %v", status, out)
		}
		for _, e := range out["environments"].([]any) {
			env := e.(map[string]any)
			if env["name"] == name || env["environment"] == name {
				return int(env["version"].(float64))
			}
		}
		t.Fatalf("environment %s is not in %v", name, out)
		return 0
	}
	createEnv := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		return "stg", currentEnv(t, a, "stg")
	}
	readEnv := func(t *testing.T, a *api, name string) (int, int) {
		t.Helper()
		return http.StatusOK, currentEnv(t, a, name)
	}
	policy := func(approvals int) map[string]any {
		return map[string]any{"requireApproval": true, "approverRoles": []string{"owner"}, "minApprovals": approvals, "progressDeadlineSeconds": 60}
	}
	var flip atomic.Int64
	ops = append(ops,
		lockOp{name: "environment promotion policy", create: createEnv, read: readEnv, call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/environments/"+id+"/promotion-policy", owner(a), withBody(map[string]any{"policy": policy(1 + int(flip.Add(1)%4))}, v, force))
		}},
		lockOp{name: "environment enabled", create: createEnv, read: readEnv, call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PATCH", acct(a)+"/environments/"+id, owner(a), withBody(map[string]any{"enabled": flip.Add(1)%2 == 0}, v, force))
		}},
	)

	createAgent := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/agents", owner(a), map[string]any{
			"name": uniqueName("agent"), "spec": map[string]any{"modelVersionId": a.tn.Deps.ModelVersionID},
		})
		if status != http.StatusOK {
			t.Fatalf("create agent = %d %v", status, out)
		}
		return out["agent"].(map[string]any)["id"].(string), 1
	}
	ops = append(ops,
		lockOp{name: "agent update", create: createAgent, read: versionAt("/agents/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/agents/"+id, owner(a), withBody(map[string]any{"name": platformtest.Value[string](a.s.Env, `SELECT name FROM agents WHERE id = $1`, id), "description": uniqueName("described")}, v, force))
		}},
		lockOp{name: "agent delete", create: createAgent, read: versionAt("/agents/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/agents/"+id, v, force), owner(a), nil)
		}},
	)

	createPersona := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/personas", owner(a), map[string]any{"spec": map[string]any{
			"name": uniqueName("caller"), "tone": "Professional", "knowledgeLevel": "Intermediate", "emotionalState": "Neutral",
		}})
		if status != http.StatusOK {
			t.Fatalf("create persona = %d %v", status, out)
		}
		return out["id"].(string), 1
	}
	createMockUser := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/mock-users", owner(a), map[string]any{"spec": map[string]any{
			"name": uniqueName("mock"), "userId": uniqueName("identity"), "actorKind": "customer",
		}})
		if status != http.StatusOK {
			t.Fatalf("create mock user = %d %v", status, out)
		}
		return out["id"].(string), 1
	}
	createChannel := func(t *testing.T, a *api) (string, int) {
		t.Helper()
		status, out := a.rest(t, "POST", acct(a)+"/channels", owner(a), map[string]any{"spec": map[string]any{
			"channelKey": strings.ReplaceAll(strings.ToLower(uniqueName("ch")), "-", "_"), "displayName": uniqueName("channel"), "sortOrder": 50, "enabled": true,
		}})
		if status != http.StatusOK {
			t.Fatalf("create channel = %d %v", status, out)
		}
		return out["id"].(string), 1
	}
	ops = append(ops,
		lockOp{name: "persona update", create: createPersona, read: versionAt("/personas/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/personas/"+id, owner(a), withBody(map[string]any{"spec": map[string]any{"name": uniqueName("caller"), "tone": "Direct", "knowledgeLevel": "Expert", "emotionalState": "Neutral"}}, v, force))
		}},
		lockOp{name: "persona delete", create: createPersona, read: versionAt("/personas/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/personas/"+id, v, force), owner(a), nil)
		}},
		lockOp{name: "mock user update", create: createMockUser, read: versionAt("/mock-users/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/mock-users/"+id, owner(a), withBody(map[string]any{"spec": map[string]any{"name": uniqueName("mock"), "userId": uniqueName("identity"), "actorKind": "customer"}}, v, force))
		}},
		lockOp{name: "mock user delete", create: createMockUser, read: versionAt("/mock-users/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/mock-users/"+id, v, force), owner(a), nil)
		}},
		lockOp{name: "channel update", create: createChannel, read: versionAt("/channels/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "PUT", acct(a)+"/channels/"+id, owner(a), withBody(map[string]any{"spec": map[string]any{"displayName": uniqueName("channel"), "sortOrder": 60, "enabled": false}}, v, force))
		}},
		lockOp{name: "channel delete", create: createChannel, read: versionAt("/channels/", ""), call: func(t *testing.T, a *api, id string, v *int, force bool) (int, map[string]any) {
			return a.rest(t, "DELETE", withQuery(acct(a)+"/channels/"+id, v, force), owner(a), nil)
		}},
	)

	return ops
}

func TestEveryResourceChangedInPlaceAnswersTheSameWayToTheSameVersion(t *testing.T) {
	a := newAPI(t)
	for _, op := range lockOps() {
		t.Run(op.name, func(t *testing.T) {
			ptr := func(n int) *int { return &n }
			cases := []struct {
				name   string
				want   int
				reason string // text the error must carry
				v      func(current int) *int
				force  bool
			}{
				{name: "missing and no force", want: http.StatusBadRequest, v: func(int) *int { return nil }},
				{name: "zero", want: http.StatusBadRequest, v: func(int) *int { return ptr(0) }},
				{name: "negative", want: http.StatusBadRequest, v: func(int) *int { return ptr(-1) }},
				{name: "zero with force", want: http.StatusBadRequest, v: func(int) *int { return ptr(0) }, force: true},
				{name: "stale", want: http.StatusConflict, reason: "VERSION_CONFLICT", v: func(c int) *int { return ptr(c + 1) }},
				{name: "current", want: http.StatusOK, v: func(c int) *int { return ptr(c) }},
				{name: "stale with force", want: http.StatusOK, v: func(c int) *int { return ptr(c + 1) }, force: true},
				{name: "force alone", want: http.StatusOK, v: func(int) *int { return nil }, force: true},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					id, current := op.create(t, a)
					status, out := op.call(t, a, id, tc.v(current), tc.force)
					if status != tc.want {
						t.Fatalf("%s %s: status = %d %v, want %d", op.name, tc.name, status, out, tc.want)
					}
					if tc.reason != "" && !strings.Contains(fmt.Sprint(out), tc.reason) {
						t.Fatalf("%s %s: answer %v does not carry %s", op.name, tc.name, out, tc.reason)
					}
				})
			}
		})
	}
}

// The services refuse 0 and below on their own, without the interceptor in front of them (a caller inside the process
// does not pass it): defence in depth. The resource is still there afterwards.
func TestEveryServiceRefusesAVersionBelowOneOnItsOwn(t *testing.T) {
	a := newAPI(t)
	ctx := a.s.Env.Ctx()
	actor := core.Actor{UserID: a.tn.Owner.UserID, AccountID: a.tn.Account.ID}
	for _, bad := range []int32{0, -1} {
		for _, force := range []bool{false, true} {
			name := fmt.Sprintf("version %d force %v", bad, force)
			t.Run(name, func(t *testing.T) {
				mo := []models.Option{models.ExpectVersion(bad)}
				po := []prompts.Option{prompts.ExpectVersion(bad)}
				so := []skills.Option{skills.ExpectVersion(bad)}
				fo := []testfixtures.Option{testfixtures.ExpectVersion(bad)}
				co := []channels.Option{channels.ExpectVersion(bad)}
				xo := []mcpservers.Option{mcpservers.ExpectVersion(bad)}
				eo := []deploy.EnvOption{deploy.ExpectVersion(int(bad))}
				ao := []agents.Option{agents.ExpectVersion(bad)}
				if force {
					mo, po, so, xo, eo, ao, fo, co = append(mo, models.Force()), append(po, prompts.Force()), append(so, skills.Force()), append(xo, mcpservers.Force()), append(eo, deploy.ForceUpdate()), append(ao, agents.Force()), append(fo, testfixtures.Force()), append(co, channels.Force())
				}
				ids := map[string]string{}
				for _, op := range lockOps() {
					switch op.name {
					case "model delete", "prompt delete", "skill delete", "MCP server delete", "agent delete", "persona delete", "mock user delete", "channel delete":
						id, _ := op.create(t, a)
						ids[op.name] = id
					}
				}
				refused := func(what string, err error) {
					t.Helper()
					if !errors.Is(err, core.ErrInvalid) {
						t.Fatalf("%s: err = %v, want an invalid argument", what, err)
					}
				}
				refused("model delete", a.s.Models.Delete(ctx, actor, ids["model delete"], mo...))
				_, err := a.s.Models.Archive(ctx, actor, ids["model delete"], mo...)
				refused("model archive", err)
				refused("prompt delete", a.s.Prompts.Delete(ctx, actor, ids["prompt delete"], po...))
				refused("skill delete", a.s.Skills.Delete(ctx, actor, ids["skill delete"], so...))
				refused("MCP server delete", a.s.McpServers.Delete(ctx, actor, ids["MCP server delete"], xo...))
				_, err = a.s.McpServers.UpdateBinding(ctx, actor, ids["MCP server delete"], mcpservers.BindingSpec{URL: "https://x.test"}, xo...)
				refused("MCP binding update", err)
				refused("MCP binding delete", a.s.McpServers.DeleteBinding(ctx, actor, ids["MCP server delete"], "dev", xo...))
				_, err = a.s.McpServers.Archive(ctx, actor, ids["MCP server delete"], xo...)
				refused("MCP server archive", err)
				refused("agent delete", a.s.Agents.Delete(ctx, actor, ids["agent delete"], ao...))
				refused("persona delete", a.s.TestFixtures.DeletePersona(ctx, actor, ids["persona delete"], fo...))
				refused("mock user delete", a.s.TestFixtures.DeleteMockUser(ctx, actor, ids["mock user delete"], fo...))
				refused("channel delete", a.s.Channels.Delete(ctx, actor, ids["channel delete"], co...))
				_, err = a.s.Agents.UpdateAgent(ctx, actor, ids["agent delete"], agents.Metadata{Name: "renamed"}, ao...)
				refused("agent update", err)
				refused("environment enabled", a.s.Deploy.SetEnvironmentEnabled(ctx, actor, "stg", true, eo...))
				for what, status := range map[string]int{
					"model":      statusOf(t, a, "GET", "/models/"+ids["model delete"]),
					"prompt":     statusOf(t, a, "GET", "/prompts/"+ids["prompt delete"]),
					"skill":      statusOf(t, a, "GET", "/skills/"+ids["skill delete"]),
					"MCP server": statusOf(t, a, "GET", "/mcp-servers/"+ids["MCP server delete"]),
					"agent":      statusOf(t, a, "GET", "/agents/"+ids["agent delete"]),
					"persona":    statusOf(t, a, "GET", "/personas/"+ids["persona delete"]),
					"mock user":  statusOf(t, a, "GET", "/mock-users/"+ids["mock user delete"]),
					"channel":    statusOf(t, a, "GET", "/channels/"+ids["channel delete"]),
				} {
					if status != http.StatusOK {
						t.Fatalf("the %s is gone after a refused delete: GET = %d", what, status)
					}
				}
			})
		}
	}
}

func statusOf(t *testing.T, a *api, method, path string) int {
	t.Helper()
	status, _ := a.rest(t, method, "/api/v1/accounts/"+a.tn.Account.ID+path, a.tn.Owner.UserID, nil)
	return status
}

// Every operation of the table is one request message of lockedRequests, and the other way round: a new operation
// that takes expected_version joins both (the unit test of constraints_test.go fails until it is listed).
func TestTheTableOfLockedOperationsIsTheTableOfTheRequestsWithAVersion(t *testing.T) {
	inTable := map[string]bool{}
	for _, op := range lockOps() {
		inTable[op.name] = true
	}
	listed := map[string]bool{}
	for message, op := range lockedRequests {
		listed[op] = true
		if !inTable[op] {
			t.Errorf("%s names the operation %q, which the table of lockOps does not have", message, op)
		}
	}
	for op := range inTable {
		if !listed[op] {
			t.Errorf("the operation %q is in the table of lockOps but no request message of lockedRequests names it", op)
		}
	}
}
