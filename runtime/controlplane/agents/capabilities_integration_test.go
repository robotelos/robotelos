//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// calendarTool adds a server whose one tool, freebusy, states the given hint, and returns its pin and tool version id.
func (f fixture) calendarTool(readOnly bool) (agents.ServerPin, string) {
	server, version, tool, toolVersion := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	f.env.Exec(`INSERT INTO mcp_servers (id, account_id, name) VALUES ($1, $2, $3)`, server, f.acct.ID, "calendar-"+server[:8])
	f.env.Exec(`INSERT INTO mcp_server_versions (id, server_id, account_id, version) VALUES ($1, $2, $3, 1)`, version, server, f.acct.ID)
	f.env.Exec(`INSERT INTO mcp_tools (id, account_id, server_id, name) VALUES ($1, $2, $3, 'freebusy')`, tool, f.acct.ID, server)
	annotations, err := json.Marshal(map[string]any{"readOnlyHint": readOnly})
	if err != nil {
		f.env.T.Fatal(err)
	}
	f.env.Exec(`INSERT INTO mcp_tool_versions (id, mcp_tool_id, account_id, version, definition, definition_hash, input_schema, annotations)
		VALUES ($1, $2, $3, 1, '{"name":"freebusy"}', $4, '{"type":"object","required":["start","end"],"properties":{"start":{"type":"string"},"end":{"type":"string"}}}', $5)`,
		toolVersion, tool, f.acct.ID, "fixture-"+toolVersion, string(annotations))
	f.env.Exec(`INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id) VALUES ($1, $2, $3, $4)`,
		f.acct.ID, version, tool, toolVersion)
	return agents.ServerPin{ServerID: server, ServerVersionID: version, Tools: []string{"freebusy"}}, toolVersion
}

func busy(serverID string) agents.CapabilityPin {
	return agents.CapabilityPin{Capability: "calendar.busy", ServerID: serverID, Tool: "freebusy", Access: "read",
		Input:  map[string]string{"from": "start", "to": "end"},
		Output: map[string]string{"busy": "events", "busy.start": "events.begin", "busy.end": "events.until"}}
}

func TestCapabilitiesAreStoredReleasedAndCopied(t *testing.T) {
	f := newFixture(t)
	pin, toolVersion := f.calendarTool(true)
	spec := f.spec()
	spec.Servers = append(spec.Servers, pin)
	spec.Capabilities = []agents.CapabilityPin{busy(pin.ServerID)}
	agent, draft, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "calendar", Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(draft.Spec.Capabilities, spec.Capabilities) {
		t.Fatalf("draft = %+v, want %+v", draft.Spec.Capabilities, spec.Capabilities)
	}
	// A save without a change makes no new revision.
	same, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, draft.Spec)
	if err != nil || same.Revision != draft.Revision {
		t.Fatalf("an unchanged save = revision %d, %v; want %d", same.Revision, err, draft.Revision)
	}
	release, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if release.SchemaVersion != 5 {
		t.Fatalf("schema = %d, want 5", release.SchemaVersion)
	}
	stored, err := f.svc.GetRelease(f.env.Ctx(), f.actor, agent.ID, release.Number)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"toolVersionId":"` + toolVersion + `"`, `"contractVersion":"1"`, `"readOnlyHint":true`} {
		if !strings.Contains(stored.Artifact, want) {
			t.Errorf("the artifact lacks %s: %s", want, stored.Artifact)
		}
	}
	if n := f.env.Count(`SELECT count(*) FROM agent_versions WHERE agent_id = $1 AND NOT is_working_draft AND capabilities IS NOT NULL`, agent.ID); n != 1 {
		t.Fatalf("%d released versions hold the capabilities, want 1", n)
	}
	_, copied, err := f.svc.Duplicate(f.env.Ctx(), f.actor, agent.ID, false)
	if err != nil || !reflect.DeepEqual(copied.Spec.Capabilities, spec.Capabilities) {
		t.Fatalf("copy = %+v, %v", copied.Spec.Capabilities, err)
	}
	cleared := draft.Spec
	cleared.Capabilities = nil
	updated, err := f.svc.UpdateDraft(f.env.Ctx(), f.actor, agent.ID, draft.Revision, cleared)
	if err != nil || updated.Revision == draft.Revision || updated.Spec.Capabilities != nil {
		t.Fatalf("clearing = %+v, %v", updated, err)
	}
}

func TestAReadCapabilityNeedsAToolThatSaysItOnlyReads(t *testing.T) {
	f := newFixture(t)
	pin, _ := f.calendarTool(false)
	spec := f.spec()
	spec.Servers = append(spec.Servers, pin)
	spec.Capabilities = []agents.CapabilityPin{busy(pin.ServerID)}
	_, _, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "calendar", Spec: spec})
	if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), "readOnlyHint") {
		t.Fatalf("err = %v, want ErrInvalid about readOnlyHint", err)
	}
}
