// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"strings"
	"testing"
)

func publicTestEntity(id, entityType string) *Entity {
	return &Entity{ID: id, Type: entityType, Title: "Title of " + id, legacyPublicRoute: "/page/" + id + "/", publicRouteReviewed: true}
}

func TestOpenIssuesCountOnceAndLeaveOutClosedAndUnpublishedOnes(t *testing.T) {
	first, second := publicTestEntity("GOAL-1", "goal"), publicTestEntity("GOAL-2", "goal")
	open, closed, hidden := publicTestEntity("ISS-1", "issue"), publicTestEntity("ISS-2", "issue"), &Entity{ID: "ISS-3", Type: "issue", Title: "Secret", Status: "open"}
	open.Status, open.Severity, closed.Status = "open", "major", "resolved"
	model := &Model{
		Entities:           map[string]*Entity{first.ID: first, second.ID: second, open.ID: open, closed.ID: closed, hidden.ID: hidden},
		legacyPublicRoutes: map[string]bool{"/issues/": true},
		Backlinks: map[string][]Backlink{
			"GOAL-1": {{FromID: "ISS-1"}, {FromID: "ISS-1"}, {FromID: "ISS-2"}, {FromID: "ISS-3"}, {FromID: "GOAL-2"}},
			"GOAL-2": {{FromID: "ISS-1"}},
		},
	}
	if got := issueFlag([]*Entity{first, second}, model); got != "[1 open issue](/issues/)" {
		t.Errorf("flag = %q", got)
	}
	var page strings.Builder
	writePageIssues(&page, first, model)
	if text := page.String(); !strings.Contains(text, "ISS-1") || strings.Contains(text, "ISS-2") || strings.Contains(text, "ISS-3") || strings.Contains(text, "Secret") {
		t.Errorf("issues of the page: %s", text)
	}
}

func TestRuntimeChecksNameOnlyStepsWithoutADeclaredUse(t *testing.T) {
	parent, inside, target, other := publicTestEntity("BB-1", "building-block"), publicTestEntity("BB-2", "building-block"), publicTestEntity("BB-3", "building-block"), publicTestEntity("BB-4", "building-block")
	inside.Parents = []string{"BB-1"}
	parent.TypedEdges = []TypedEdge{{Relation: "uses", TargetID: "BB-3"}}
	model := &Model{Entities: map[string]*Entity{}, aliases: map[string]string{}}
	for _, entity := range []*Entity{parent, inside, target, other} {
		model.Entities[entity.ID], model.aliases[entity.ID] = entity, entity.ID
	}
	scenario := &Entity{ID: "RS-1", RuntimeSteps: []RuntimeStep{
		{From: "[[BB-2]]", To: "[[BB-3]]", Message: "allowed through the parent"},
		{From: "[[BB-3]]", To: "[[BB-4]]", Message: "not declared"},
		{From: "[[BB-3]]", To: "[[BB-4]]", Message: "again"},
		{From: "a person", To: "[[BB-4]]", Message: "plain text"},
	}}
	var page strings.Builder
	writeRuntimeChecks(&page, scenario, model)
	if text := page.String(); strings.Count(text, "declare no such use") != 1 || !strings.Contains(text, "[BB-3](/page/BB-3/) → [BB-4](/page/BB-4/)") {
		t.Errorf("runtime checks: %s", text)
	}
}

func TestEpicCardsCountAllRequirementsBelowAnEpic(t *testing.T) {
	model := &Model{Entities: map[string]*Entity{}}
	add := func(id, level, parent string) {
		entity := &Entity{ID: id, Type: "functional-requirement", Title: id, Level: level, Path: "wiki/functional-requirements/" + id + ".md"}
		if parent != "" {
			entity.Parents = []string{parent}
		}
		model.Entities[id] = entity
	}
	add("FR-1", "epic", "")
	add("FR-2", "feature", "FR-1")
	add("FR-3", "story", "FR-2")
	add("FR-4", "story", "FR-1")
	add("FR-5", "epic", "")
	var page strings.Builder
	writeEpicCards(&page, publicEntitiesOfType(model, "functional-requirement"), model)
	text := page.String()
	if !strings.Contains(text, "1 feature · 2 stories") || strings.Count(text, "Not broken down yet") != 1 || strings.Count(text, "\n- ") != 2 {
		t.Errorf("epic cards: %s", text)
	}
}
