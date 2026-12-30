// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"strings"
	"testing"
)

// diagramModel returns a model of the pages. An ID in hidden has no public route.
func diagramModel(hidden string, entities ...*Entity) *Model {
	model := &Model{Entities: map[string]*Entity{}, aliases: map[string]string{}}
	for _, entity := range entities {
		if entity.ID != hidden {
			entity.legacyPublicRoute = "/page/" + entity.ID + "/"
		}
		model.Entities[entity.ID] = entity
		model.aliases[entity.ID] = entity.ID
	}
	return model
}

func requireDiagram(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("diagram differs\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestDiagramLabelCannotLeaveItsQuotesOrFence(t *testing.T) {
	got := diagramLabel("a \"b\"\n```\n{{< x >}} 100%; #1 \\n")
	if strings.ContainsAny(got, "\"`{}<>%\\\n") {
		t.Errorf("label keeps a control character: %q", got)
	}
	if want := "a #quot;b#quot; #96;#96;#96; #123;#123;#lt; x #gt;#125;#125; 100#37;#59; #35;1 #92;n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWhiteBoxDiagramShowsPublishedSiblingsInterfacesAndStates(t *testing.T) {
	model := diagramModel(
		"BB-009",
		&Entity{ID: "BB-001", Type: "building-block", Title: "Parent"},
		&Entity{ID: "BB-002", Type: "building-block", Title: "Old", Parents: []string{"BB-001"}, DesignState: "outdated", TypedEdges: []TypedEdge{
			{Relation: "superseded-by", TargetID: "BB-003"},
		}},
		&Entity{ID: "BB-003", Type: "building-block", Title: "New", Parents: []string{"BB-001"}, DesignState: "planned", TypedEdges: []TypedEdge{
			{Relation: "uses", TargetID: "EIF-001"},
			{Relation: "uses", TargetID: "BB-009"},
			{Relation: "uses", TargetID: "BB-001"},
		}},
		&Entity{ID: "BB-009", Type: "building-block", Title: "Secret", Parents: []string{"BB-001"}},
		&Entity{ID: "EIF-001", Type: "external-interface", Title: "Model"},
	)
	var output strings.Builder
	writeWhiteBoxDiagram(&output, "White box", "BB-001", model)
	requireDiagram(t, output.String(), "## White box\n\n```mermaid\nflowchart LR\n"+
		"  BB_002[\"Old<br/>BB-002\"]\n  BB_003[\"New<br/>BB-003\"]\n  EIF_001([\"Model<br/>EIF-001\"])\n"+
		"  BB_003 --> EIF_001\n"+diagramStates+
		"  class BB_002 outdated\n  BB_002 -.->|\"replaced by\"| BB_003\n  class BB_003 planned\n```\n\n")

	output.Reset()
	writeWhiteBoxDiagram(&output, "White box", "BB-003", model)
	requireDiagram(t, output.String(), "")
}

func TestSequenceDiagramKeepsStepOrderAndHidesUnpublishedTitles(t *testing.T) {
	model := diagramModel(
		"BB-009",
		&Entity{ID: "STK-001", Type: "stakeholder", Title: "Customer"},
		&Entity{ID: "BB-001", Type: "building-block", Title: "Gateway"},
		&Entity{ID: "BB-009", Type: "building-block", Title: "Secret", LocalAuthoring: true},
	)
	var output strings.Builder
	writeSequenceDiagram(&output, []RuntimeStep{
		{From: "[[STK-001]]", To: "[[BB-001]]", Message: "ask; wait"},
		{From: "[[BB-001|the gateway]]", To: "[[BB-009]]", Message: "forward"},
		{From: "[[BB-001]]", To: "Mail server", Message: "send"},
	}, model)
	requireDiagram(t, output.String(), "## Sequence diagram\n\n```mermaid\nsequenceDiagram\n  autonumber\n"+
		"  actor P1 as Customer\n  participant P2 as Gateway\n  participant P3 as unpublished target\n  participant P4 as Mail server\n"+
		"  P1->>P2: ask#59; wait\n  P2->>P3: forward\n  P2->>P4: send\n```\n\n")
}

func TestDeploymentDiagramNestsNodesAndHostedBlocks(t *testing.T) {
	model := diagramModel(
		"DN-009",
		&Entity{ID: "DN-001", Type: "deployment-node", Title: "Cluster"},
		&Entity{
			ID: "DN-002", Type: "deployment-node", Title: "Pod", Parents: []string{"DN-001"},
			TypedEdges: []TypedEdge{{Relation: "hosts", TargetID: "BB-001"}},
			Deployment: &DeploymentFields{Connections: []DeploymentConnection{
				{To: "[[DN-003]]", Protocol: "gRPC"}, {To: "[[EIF-001]]"}, {To: "[[DN-009]]", Protocol: "secret"},
			}},
		},
		&Entity{ID: "DN-003", Type: "deployment-node", Title: "Database"},
		&Entity{ID: "DN-009", Type: "deployment-node", Title: "Secret"},
		&Entity{ID: "BB-001", Type: "building-block", Title: "Engine"},
		&Entity{ID: "EIF-001", Type: "external-interface", Title: "Model"},
	)
	var output strings.Builder
	writeDeploymentDiagram(&output, model)
	requireDiagram(t, output.String(), "## Deployment diagram\n\n```mermaid\nflowchart LR\n"+
		"  subgraph DN_001[\"Cluster<br/>DN-001\"]\n    subgraph DN_002[\"Pod<br/>DN-002\"]\n"+
		"      DN_002_BB_001([\"Engine<br/>BB-001\"])\n    end\n  end\n  DN_003[\"Database<br/>DN-003\"]\n"+
		"  EIF_001([\"Model<br/>EIF-001\"])\n  DN_002 -->|\"gRPC\"| DN_003\n  DN_002 --> EIF_001\n"+diagramStates+"```\n\n")
}

func TestContextDiagramDrawsOneLineForEachNeighbour(t *testing.T) {
	context := &Entity{ID: "CTX-001", Type: "context", Title: "System"}
	flows := func(tier string, flows ...InterfaceFlow) *ExternalInterfaceFields {
		return &ExternalInterfaceFields{Tier: tier, Flows: flows}
	}
	model := diagramModel(
		"EIF-009",
		context,
		&Entity{ID: "STK-001", Type: "stakeholder", Title: "Customer", Stakeholder: &StakeholderFields{Provides: []string{"request"}}},
		&Entity{ID: "STK-002", Type: "stakeholder", Title: "Bystander", Stakeholder: &StakeholderFields{}},
		&Entity{ID: "EIF-001", Type: "external-interface", Title: "Both", ExternalInterface: flows(
			"demand",
			InterfaceFlow{Label: "call", Direction: "inbound"}, InterfaceFlow{Label: "answer", Direction: "outbound"},
		)},
		&Entity{ID: "EIF-002", Type: "external-interface", Title: "Both right", ExternalInterface: flows(
			"", InterfaceFlow{Label: "prompt", Direction: "bidirectional"},
		)},
		&Entity{ID: "EIF-003", Type: "external-interface", Title: "Out", ExternalInterface: flows(
			"", InterfaceFlow{Data: strings.Repeat("ä", 41), Direction: "outbound"},
		)},
		&Entity{ID: "EIF-004", Type: "external-interface", Title: "Gone", Status: "deprecated", ExternalInterface: flows("")},
		&Entity{ID: "EIF-009", Type: "external-interface", Title: "Secret", ExternalInterface: flows("")},
	)
	var output strings.Builder
	writeContextDiagram(&output, context, model)
	requireDiagram(t, output.String(), "## Context diagram\n\n```mermaid\nflowchart LR\n  CTX_001[[\"System<br/>CTX-001\"]]\n"+
		"  STK_001([\"Customer<br/>STK-001\"])\n  STK_001 -->|\"request\"| CTX_001\n"+
		"  EIF_001[\"Both<br/>EIF-001\"]\n  EIF_001 <-->|\"call, answer\"| CTX_001\n"+
		"  EIF_002[\"Both right<br/>EIF-002\"]\n  CTX_001 <-->|\"prompt\"| EIF_002\n"+
		"  EIF_003[\"Out<br/>EIF-003\"]\n  CTX_001 -->|\""+strings.Repeat("ä", 40)+"…\"| EIF_003\n```\n\n")
}

func TestTermDiagramDrawsRelatedOnceAndLeavesOutUnlinkedTerms(t *testing.T) {
	terms := []*Entity{
		{ID: "DT-001", Title: "Run", TypedEdges: []TypedEdge{
			{Relation: "related", TargetID: "DT-002"},
			{Relation: "relationships", TargetID: "DT-002", Kind: "composition"},
			{Relation: "related", TargetID: "DT-009"},
		}},
		{ID: "DT-002", Title: "Task", TypedEdges: []TypedEdge{{Relation: "related", TargetID: "DT-001"}}},
		{ID: "DT-003", Title: "Alone"},
	}
	model := diagramModel("DT-009", append(terms, &Entity{ID: "DT-009", Title: "Secret"})...)
	var output strings.Builder
	writeTermDiagram(&output, terms, model)
	requireDiagram(t, output.String(), "## Terminology graph\n\n```mermaid\nflowchart LR\n"+
		"  DT_001[\"Run<br/>DT-001\"]\n  DT_002[\"Task<br/>DT-002\"]\n"+
		"  DT_001 --- DT_002\n  DT_001 -->|\"composition\"| DT_002\n```\n\n")

	output.Reset()
	writeTermDiagram(&output, terms[2:], model)
	requireDiagram(t, output.String(), "")
}
