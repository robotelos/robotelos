// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/api/scopes"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The read operations of the hosted MCP inventory that have a Control API method become capabilities of the planner. Each one is built from the
// method it calls, so that its input and its outputs cannot drift from the API.
func TestEveryReadOperationBecomesACapabilityThePlannerCanUse(t *testing.T) {
	defs, err := Defs()
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != len(operations) || len(defs) < 20 {
		t.Fatalf("%d capabilities for %d operations", len(defs), len(operations))
	}
	if _, err := taskplanner.NewRegistry(defs...); err != nil {
		t.Fatalf("the planner refuses the catalog: %v", err)
	}
	seen := map[string]bool{}
	for i, d := range defs {
		if seen[d.ID] || !strings.HasPrefix(d.ID, "platform.") {
			t.Errorf("%s: id is duplicated or outside platform.*", d.ID)
		}
		seen[d.ID] = true
		if !operations[i].Write && (d.Kind != taskplanner.KindQuery || !d.RetrySafe || d.AsksFirst(true)) {
			t.Errorf("%s: a read is a QUERY that may be repeated and needs no approval: %+v", d.ID, d)
		}
		props, _ := d.InputSchema["properties"].(map[string]any)
		if _, has := props["accountId"]; has {
			t.Errorf("%s: the account is not the model to choose", d.ID)
		}
		required, _ := d.InputSchema["required"].([]any)
		for _, r := range required {
			if _, has := props[r.(string)]; !has {
				t.Errorf("%s: required field %v is not an input", d.ID, r)
			}
		}
		if len(d.Outputs) == 0 || d.Outcome == nil || !slices.Contains(d.Outputs, d.Outcome.Field) {
			t.Errorf("%s: the outcome must be one of the outputs: %+v", d.ID, d)
		}
		if strings.TrimSpace(d.Description) == "" {
			t.Errorf("%s: the model needs a description", d.ID)
		}
	}
}

// What the engine may sign for a read is exactly what the operation needs: the scope exists, may be delegated, and opens the method.
func TestEveryOperationNamesADelegableScopeThatOpensItsMethod(t *testing.T) {
	for _, op := range operations {
		if !scopes.Known(op.Scope) || !scopes.Delegable(op.Scope) {
			t.Errorf("%s: scope %q is unknown or not delegable", op.ID, op.Scope)
			continue
		}
		if !scopes.Opens([]string{op.Scope}, op.method()) {
			t.Errorf("%s: scope %q does not open %s", op.ID, op.Scope, op.method())
		}
	}
}

// Nothing secret leaves with a read: the outputs are listed, never the whole response.
func TestNoOutputOfAReadIsASecret(t *testing.T) {
	secret := []string{"authConfig", "secretRef", "secret", "credential", "token"}
	for _, op := range operations {
		for _, out := range op.Outputs {
			for _, s := range secret {
				if strings.EqualFold(out, s) {
					t.Errorf("%s exposes %s", op.ID, out)
				}
			}
		}
	}
}

// A write changes something that was there before. It waits for the yes of the person, it is never repeated blindly (the Control API has no
// command id for it: a repeat after an unknown outcome could do it twice), it is fenced by the version the person saw, and it never offers
// the way around the fence (force). Its scope opens that operation and its inverse, nothing else.
func TestEveryWriteWaitsForTheYesIsFencedAndHasANarrowScope(t *testing.T) {
	defs, err := Defs()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]taskplanner.CapabilityDef{}
	for _, d := range defs {
		byID[d.ID] = d
	}
	writes := 0
	for _, op := range operations {
		if !op.Write {
			continue
		}
		writes++
		d := byID[op.ID]
		if d.Kind != taskplanner.KindAction || d.Approval != taskplanner.AskAlways || d.RetrySafe {
			t.Errorf("%s: a write is an ACTION that needs the yes and is not blindly repeated: %+v", op.ID, d)
		}
		props, _ := d.InputSchema["properties"].(map[string]any)
		for _, never := range []string{"force", "preview", "accountId"} {
			if _, has := props[never]; has {
				t.Errorf("%s offers %s to the model", op.ID, never)
			}
		}
		if op.Fence != "" {
			required, _ := d.InputSchema["required"].([]any)
			if !slices.Contains(required, any(op.Fence)) {
				t.Errorf("%s: the version the person saw (%s) must be required: %v", op.ID, op.Fence, required)
			}
		}
		if n := len(scopes.Methods(op.Scope)); n > 2 {
			t.Errorf("%s: scope %q opens %d methods; a write scope opens the operation and its inverse", op.ID, op.Scope, n)
		}
		for _, banned := range []string{"Delete", "Deploy", "Rollback", "Revoke", "Credential", "CallMcpTool", "Promotion"} {
			if strings.Contains(op.Method, banned) {
				t.Errorf("%s calls %s, which is not for the engine", op.ID, op.Method)
			}
		}
	}
	if writes < 6 {
		t.Errorf("%d writes in the catalog, want at least 6", writes)
	}
}

// The fence of every write is the version of a read of the same thing: the model plans the write, and the planner derives the read and the
// binding from the typed contracts, for each of the writes that has a fence.
func TestEveryFencedWriteGetsTheReadOfTheSameThingAndABinding(t *testing.T) {
	defs, err := Defs()
	if err != nil {
		t.Fatal(err)
	}
	cat, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ idField, fence, readCapability, output string }{
		"platform.agents.update":         {"agentId", "expectedVersion", "platform.agents.get", "version"},
		"platform.agents.publish":        {"agentId", "expectedRevision", "platform.agents.draft.get", "revision"},
		"platform.models.archive":        {"modelId", "expectedVersion", "platform.models.get", "version"},
		"platform.models.unarchive":      {"modelId", "expectedVersion", "platform.models.get", "version"},
		"platform.mcp_servers.archive":   {"serverId", "expectedVersion", "platform.mcp_servers.get", "version"},
		"platform.mcp_servers.unarchive": {"serverId", "expectedVersion", "platform.mcp_servers.get", "version"},
	}
	for _, op := range operations {
		if op.Fence == "" {
			continue
		}
		c, ok := cases[op.ID]
		if !ok {
			t.Errorf("%s has a fence and no expectation here", op.ID)
			continue
		}
		raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Change it"},"steps":[{"key":"change","capability":"` + op.ID +
			`","input":{"` + c.idField + `":"id-1"}}]}`
		a, err := taskplanner.DecodeAnswer([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		got, err := taskplanner.ExpandAnswer(*a.Plan, cat)
		if err != nil {
			t.Errorf("%s: %v", op.ID, err)
			continue
		}
		if len(got.Steps) != 2 || got.Steps[0].Capability != c.readCapability {
			t.Errorf("%s: the read before it is %+v, want %s", op.ID, got.Steps, c.readCapability)
			continue
		}
		if b := got.Steps[1].Bindings[c.fence]; b.Step != got.Steps[0].Key || b.Output != c.output {
			t.Errorf("%s: binding of %s = %+v, want %s.%s", op.ID, c.fence, b, got.Steps[0].Key, c.output)
		}
	}
}
