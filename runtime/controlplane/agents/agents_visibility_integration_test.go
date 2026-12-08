//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents_test

import (
	"encoding/json"
	"testing"
)

func releasedAgentDoc(t *testing.T, f fixture, name, visibility string) map[string]any {
	t.Helper()
	agent, draft := f.create(t, name)
	if visibility != "" {
		f.env.Exec(`UPDATE agents SET visibility = $2, description = 'Does the thing.' WHERE id = $1`, agent.ID, visibility)
	}
	if _, err := f.svc.CreateRelease(f.env.Ctx(), f.actor, agent.ID, draft.Revision); err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	rel, err := f.svc.GetRelease(f.env.Ctx(), f.actor, agent.ID, 1)
	if err != nil {
		t.Fatalf("GetRelease: %v", err)
	}
	var doc struct {
		Agent map[string]any `json:"agent"`
	}
	if err := json.Unmarshal([]byte(rel.Artifact), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Agent
}

func TestAPublicAgentIsReleasedWithItsVisibilityAndDescription(t *testing.T) {
	f := newFixture(t)
	doc := releasedAgentDoc(t, f, "invoice-extractor", "public")
	if doc["visibility"] != "public" || doc["description"] != "Does the thing." {
		t.Errorf("agent document of a public agent: %v", doc)
	}
}

func TestAnInternalAgentIsReleasedWithoutVisibilityOrDescription(t *testing.T) {
	f := newFixture(t)
	doc := releasedAgentDoc(t, f, "internal-helper", "")
	if _, ok := doc["visibility"]; ok {
		t.Errorf("an internal agent must not write visibility: %v", doc)
	}
	if _, ok := doc["description"]; ok {
		t.Errorf("an internal agent must not write its description: %v", doc)
	}
}
