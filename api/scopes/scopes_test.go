// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scopes_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/api/scopes"
)

// The Control API's own description of itself: every method of every service it serves.
func allMethods() map[string]bool {
	out := map[string]bool{}
	for _, d := range []grpc.ServiceDesc{
		controlplanev1.Accounts_ServiceDesc, controlplanev1.AccountFleets_ServiceDesc, controlplanev1.Agents_ServiceDesc,
		controlplanev1.AgentRollouts_ServiceDesc, controlplanev1.Audit_ServiceDesc, controlplanev1.Deployments_ServiceDesc,
		controlplanev1.FleetEvents_ServiceDesc, controlplanev1.Fleets_ServiceDesc, controlplanev1.McpServers_ServiceDesc,
		controlplanev1.Models_ServiceDesc, controlplanev1.Permissions_ServiceDesc, controlplanev1.Promotions_ServiceDesc,
		controlplanev1.Prompts_ServiceDesc, controlplanev1.Secrets_ServiceDesc, controlplanev1.Skills_ServiceDesc,
	} {
		for _, m := range d.Methods {
			out["/"+d.ServiceName+"/"+m.MethodName] = true
		}
	}
	return out
}

func TestEveryRegisteredMethodExistsAndEveryScopeIsWellFormed(t *testing.T) {
	exists := allMethods()
	name := regexp.MustCompile(`^[a-z]+(:[a-z]+)+$`)
	for _, s := range scopes.All() {
		if !name.MatchString(s.Name) {
			t.Errorf("scope %q is not of the form resource:action", s.Name)
		}
		if len(s.Methods) == 0 {
			t.Errorf("scope %s opens nothing", s.Name)
		}
		for _, m := range s.Methods {
			if !exists[m] {
				t.Errorf("scope %s names %s, which is not a method of any Control API service", s.Name, m)
			}
		}
	}
}

// What is never available to a token whose membership is a claim, whatever it asks: the credentials of other systems, the
// execution of a tool, deployment and its undoing, promotion and rollout, fleets, the account's own people, and secret versions
// (their revocation and intake grants: the MCP tools get_secret and revoke_secret go with the caller's identity token). Those stay
// with the identity provider's token and the database lookup, where a human is asked.
func TestWhatIsDangerousIsNeverInAScope(t *testing.T) {
	forbidden := []string{
		"Credential", "CallMcpTool", "/DeployAgentRelease", "/RollbackDeployment", "/RevokeAgentRollout", "Promotion", "Rollout", "Fleet", "RuntimePool",
		"RecordEvaluation", "SetEnvironmentEnabled", "SetPromotionPolicy", "/robotelos.controlplane.v1.Accounts/", "Secret",
	}
	for _, s := range scopes.All() {
		for _, m := range s.Methods {
			for _, bad := range forbidden {
				if strings.Contains(m, bad) {
					t.Errorf("scope %s opens %s, which must stay out of every scope (%s)", s.Name, m, bad)
				}
			}
		}
	}
}

func TestNothingIsOpenUnlessAScopeNamesIt(t *testing.T) {
	opened := map[string]bool{}
	for _, s := range scopes.All() {
		for _, m := range s.Methods {
			opened[m] = true
		}
	}
	for m := range allMethods() {
		if scopes.Opens(scopes.Names(), m) != opened[m] {
			t.Errorf("%s: Opens over every scope = %v, but the registry says %v", m, scopes.Opens(scopes.Names(), m), opened[m])
		}
	}
	if scopes.Opens(nil, "/robotelos.controlplane.v1.Agents/GetAgent") || scopes.Opens([]string{"nope:read"}, "/robotelos.controlplane.v1.Agents/GetAgent") {
		t.Error("no scopes, or an unregistered scope, opened a method")
	}
	if scopes.Opens([]string{"agents:read"}, "/robotelos.controlplane.v1.Agents/DeleteAgent") {
		t.Error("a read scope opened DeleteAgent")
	}
}

// Delegation, the engine acting for a person, is the narrowest use of the registry: the two scopes the authoring capability needs and the
// read scopes of the platform capabilities (runtime/dataplane/capabilities/platform), and exactly the methods they name. Nothing that writes,
// deletes, deploys or moves credentials, except creating an agent draft.
func TestOnlyTheAuthoringScopesAndTheReadScopesCanBeDelegated(t *testing.T) {
	var delegable []string
	for _, s := range scopes.All() {
		if s.Delegable {
			delegable = append(delegable, s.Name)
		}
	}
	slices.Sort(delegable)
	if !slices.Equal(delegable, []string{"agents:create", "agents:draft:read", "agents:metadata:write", "agents:publish", "agents:read", "deployments:read", "mcpservers:archive", "mcpservers:read", "models:archive", "models:read", "prompts:read", "skills:read"}) {
		t.Fatalf("delegable scopes = %v, want the authoring scopes and the read scopes of the platform capabilities", delegable)
	}
	if !scopes.Delegable("agents:create") || scopes.Delegable("agents:delete") || scopes.Delegable("models:write") || scopes.Delegable("mcpservers:delete") || scopes.Delegable("nope") {
		t.Fatal("Delegable disagrees with the registry")
	}
	if got := scopes.Methods("agents:draft:read"); !slices.Equal(got, []string{"/robotelos.controlplane.v1.Agents/GetAgentDraft"}) {
		t.Fatalf("agents:draft:read opens %v, want GetAgentDraft only", got)
	}
}

func TestAMethodIsAskedForTheNarrowestScopeThatOpensIt(t *testing.T) {
	for method, want := range map[string]string{
		"/robotelos.controlplane.v1.Agents/GetAgentDraft": "agents:draft:read",
		"/robotelos.controlplane.v1.Agents/GetAgent":      "agents:read",
		"/robotelos.controlplane.v1.Agents/CreateAgent":   "agents:create",
		"/robotelos.controlplane.v1.Models/ListModels":    "models:read",
	} {
		if got, ok := scopes.ForMethod(method); !ok || got != want {
			t.Errorf("ForMethod(%s) = %q, %v; want %q", method, got, ok, want)
		}
	}
	for _, closed := range []string{"/robotelos.controlplane.v1.Accounts/IssueApiToken", "/robotelos.controlplane.v1.Deployments/DeployAgentRelease", "/nope/Nope"} {
		if got, ok := scopes.ForMethod(closed); ok {
			t.Errorf("ForMethod(%s) = %q: a method no scope names must have none", closed, got)
		}
	}
}

func TestTheRegistryCannotBeChangedFromOutside(t *testing.T) {
	all := scopes.All()
	all[0].Methods[0] = "/tampered/Method"
	all[0].Delegable = !all[0].Delegable
	again := scopes.All()
	if again[0].Methods[0] == "/tampered/Method" {
		t.Fatal("a caller changed the registry through the returned value")
	}
	if m := scopes.Methods(again[0].Name); len(m) > 0 {
		m[0] = "/tampered/Method"
		if scopes.Methods(again[0].Name)[0] == "/tampered/Method" {
			t.Fatal("Methods returns the registry's own slice")
		}
	}
}
