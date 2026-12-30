//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
)

// describedSkill creates a team skill with a description (nil writes NULL) and one version whose stored metadata is the
// given JSON. Nothing in the API writes skill_versions.metadata, so the fixture writes it directly.
func (f fixture) describedSkill(name string, description any, metadata string) string {
	id, version := uuid.NewString(), uuid.NewString()
	f.env.Exec(`INSERT INTO skills (id, account_id, name, description) VALUES ($1, $2, $3, $4)`, id, f.acct.ID, name, description)
	f.env.Exec(`INSERT INTO skill_versions (id, skill_id, account_id, version, content, metadata) VALUES ($1, $2, $3, 1, 'Do it.', $4::jsonb)`,
		version, id, f.acct.ID, metadata)
	return version
}

func TestCompileCarriesTheNameAndDescriptionOfASkillInItsMetadata(t *testing.T) {
	f := newFixture(t)
	cases := map[string]struct {
		name        string
		description any // nil is NULL
		stored      string
		want        map[string]any
	}{
		"name and description": {
			name: "triage", description: "Sorts tickets.", stored: `{}`,
			want: map[string]any{"name": "triage", "description": "Sorts tickets."},
		},
		"no description leaves the key out": {
			name: "undescribed", description: nil, stored: `{}`,
			want: map[string]any{"name": "undescribed"},
		},
		"an empty description leaves the key out": {
			name: "empty", description: "", stored: `{}`,
			want: map[string]any{"name": "empty"},
		},
		"the skill's own name and description replace the tenant's keys, other keys stay": {
			name: "overwritten", description: "Real.", stored: `{"name":"tenant-name","description":"tenant text","tier":"gold"}`,
			want: map[string]any{"name": "overwritten", "description": "Real.", "tier": "gold"},
		},
		"a tenant's description does not stand in for a skill without one": {
			name: "reserved", description: nil, stored: `{"description":"tenant text"}`,
			want: map[string]any{"name": "reserved"},
		},
		"stored metadata that is JSON null": {
			name: "from-null", description: "From null.", stored: `null`,
			want: map[string]any{"name": "from-null", "description": "From null."},
		},
	}
	versions := map[string]string{} // case -> skill version id
	spec := f.spec()
	for label, c := range cases {
		versions[label] = f.describedSkill(c.name, c.description, c.stored)
		spec.SkillVersionIDs = append(spec.SkillVersionIDs, versions[label])
	}
	agent, draft, err := f.svc.CreateAgent(f.env.Ctx(), f.actor, agents.CreateAgent{Name: "skilled", Spec: spec})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	v, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision)
	if err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	rel, err := f.svc.GetRelease(f.env.Ctx(), f.actor, agent.ID, v.Number)
	if err != nil {
		t.Fatalf("GetRelease: %v", err)
	}
	var artifact struct {
		Skills []struct {
			VersionID string         `json:"versionId"`
			Metadata  map[string]any `json:"metadata"`
		} `json:"skills"`
	}
	if err := json.Unmarshal([]byte(rel.Artifact), &artifact); err != nil {
		t.Fatalf("decode the artifact: %v", err)
	}
	got := map[string]map[string]any{}
	for _, s := range artifact.Skills {
		got[s.VersionID] = s.Metadata
	}
	for label, c := range cases {
		if m := got[versions[label]]; !reflect.DeepEqual(m, c.want) {
			t.Errorf("%s: metadata = %v, want %v", label, m, c.want)
		}
	}
}
