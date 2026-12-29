// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
	"slices"
	"strings"
)

// The diagrams are drawn from the typed fields of the pages. They follow the
// diagram projections of the metamodel and show only published pages. The text
// next to a diagram names the same relationships.

const diagramStates = "  classDef planned stroke-dasharray:5 5\n  classDef outdated opacity:0.5\n"

// diagramText keeps page text from ending a Mermaid label, a code fence or a
// Hugo shortcode. Mermaid reads "#35;" as the character with that number.
var diagramText = strings.NewReplacer(
	"#", "#35;", ";", "#59;", `"`, "#quot;", "`", "#96;", "<", "#lt;", ">", "#gt;",
	"{", "#123;", "}", "#125;", "%", "#37;", `\`, "#92;",
)

func diagramLabel(value string) string {
	return diagramText.Replace(strings.Join(strings.Fields(value), " "))
}

func diagramNodeID(entity *Entity) string { return strings.ReplaceAll(entity.ID, "-", "_") }

func diagramNodeLabel(entity *Entity) string {
	return `"` + diagramLabel(entity.Title) + "<br/>" + entity.ID + `"`
}

func diagramNode(entity *Entity) string {
	return diagramNodeID(entity) + "[" + diagramNodeLabel(entity) + "]"
}

func writeDiagram(output *strings.Builder, title, source string) {
	fmt.Fprintf(output, "## %s\n\n```mermaid\n%s```\n\n", title, source)
}

func published(entity *Entity) bool { return entity != nil && entity.legacyPublicRoute != "" }

// publishedTargets returns the published pages that a relation of the entity names.
func publishedTargets(entity *Entity, relation string, model *Model) []*Entity {
	var targets []*Entity
	for _, id := range legacyTargets(entity, relation) {
		if target := model.Entities[id]; published(target) && !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	}
	return targets
}

// writeDiagramStates marks nodes that are not current and points an outdated
// node at its successor.
func writeDiagramStates(source *strings.Builder, nodes []*Entity, model *Model) {
	for _, node := range nodes {
		switch node.DesignState {
		case "planned", "target":
			fmt.Fprintf(source, "  class %s planned\n", diagramNodeID(node))
		case "outdated":
			fmt.Fprintf(source, "  class %s outdated\n", diagramNodeID(node))
		}
		for _, successor := range publishedTargets(node, "superseded-by", model) {
			if slices.Contains(nodes, successor) {
				fmt.Fprintf(source, "  %s -.->|\"replaced by\"| %s\n", diagramNodeID(node), diagramNodeID(successor))
			}
		}
	}
}

// architectureChildren returns the published pages of a type directly below a
// parent. A page without a published parent of its type is on the first level.
func architectureChildren(model *Model, entityType, parent string) []*Entity {
	var children []*Entity
	for _, entity := range sortedEntities(model, entityType) {
		if published(entity) && architectureParent(entity, model) == parent {
			children = append(children, entity)
		}
	}
	return children
}

func architectureParent(entity *Entity, model *Model) string {
	for _, id := range entity.Parents {
		if parent := model.Entities[id]; published(parent) && parent.Type == entity.Type {
			return id
		}
	}
	return ""
}

// writeWhiteBoxDiagram draws the blocks inside a parent, what they use among
// each other, and the external interfaces that they use.
func writeWhiteBoxDiagram(output *strings.Builder, title, parent string, model *Model) {
	blocks := architectureChildren(model, "building-block", parent)
	if len(blocks) == 0 {
		return
	}
	var source, edges strings.Builder
	source.WriteString("flowchart LR\n")
	for _, block := range blocks {
		fmt.Fprintf(&source, "  %s\n", diagramNode(block))
	}
	var neighbours []*Entity
	for _, block := range blocks {
		for _, target := range publishedTargets(block, "uses", model) {
			if target.Type == "external-interface" {
				if !slices.Contains(neighbours, target) {
					neighbours = append(neighbours, target)
					fmt.Fprintf(&source, "  %s([%s])\n", diagramNodeID(target), diagramNodeLabel(target))
				}
			} else if !slices.Contains(blocks, target) {
				continue
			}
			fmt.Fprintf(&edges, "  %s --> %s\n", diagramNodeID(block), diagramNodeID(target))
		}
	}
	source.WriteString(edges.String() + diagramStates)
	writeDiagramStates(&source, blocks, model)
	writeDiagram(output, title, source.String())
}

// writeSequenceDiagram draws one arrow for each step of a runtime scenario.
// Participants appear in the order of their first step.
func writeSequenceDiagram(output *strings.Builder, steps []RuntimeStep, model *Model) {
	var source, arrows strings.Builder
	source.WriteString("sequenceDiagram\n  autonumber\n")
	participants := make(map[string]string)
	participant := func(value string) string {
		keyword, label := "participant", diagramLabel(value)
		key := value
		if target := architectureEndpoint(value, model); target != nil {
			key, label = target.ID, "unpublished target"
			if entityURL(target) != "" {
				label = diagramLabel(target.Title)
			}
			if target.Type == "stakeholder" {
				keyword = "actor"
			}
		}
		if id, seen := participants[key]; seen {
			return id
		}
		id := fmt.Sprintf("P%d", len(participants)+1)
		participants[key] = id
		fmt.Fprintf(&source, "  %s %s as %s\n", keyword, id, label)
		return id
	}
	for _, step := range steps {
		from := participant(step.From)
		to := participant(step.To)
		fmt.Fprintf(&arrows, "  %s->>%s: %s\n", from, to, diagramLabel(step.Message))
	}
	writeDiagram(output, "Sequence diagram", source.String()+arrows.String())
}

// architectureEndpoint returns the page that an endpoint field links, or nil
// for plain text.
func architectureEndpoint(value string, model *Model) *Entity {
	source := []byte(strings.TrimSpace(value))
	links := parseWikiLinkText(source, 0, len(source))
	if len(links) != 1 {
		return nil
	}
	return model.Entities[model.aliases[links[0].Target]]
}

// writeDeploymentDiagram draws the nodes inside each other, the blocks they
// host, and their connections with the protocol.
func writeDeploymentDiagram(output *strings.Builder, model *Model) {
	var source, edges strings.Builder
	source.WriteString("flowchart LR\n")
	var drawn []*Entity
	var writeNodes func(string, string)
	writeNodes = func(parent, indent string) {
		for _, node := range architectureChildren(model, "deployment-node", parent) {
			drawn = append(drawn, node)
			hosts := publishedTargets(node, "hosts", model)
			if len(hosts) == 0 && len(architectureChildren(model, "deployment-node", node.ID)) == 0 {
				fmt.Fprintf(&source, "%s%s\n", indent, diagramNode(node))
				continue
			}
			fmt.Fprintf(&source, "%ssubgraph %s\n", indent, diagramNode(node))
			for _, block := range hosts {
				// Several nodes can host the same block.
				fmt.Fprintf(&source, "%s  %s_%s([%s])\n", indent, diagramNodeID(node), diagramNodeID(block), diagramNodeLabel(block))
			}
			writeNodes(node.ID, indent+"  ")
			fmt.Fprintf(&source, "%send\n", indent)
		}
	}
	writeNodes("", "  ")
	if len(drawn) == 0 {
		return
	}
	var external []*Entity
	for _, node := range drawn {
		if node.Deployment == nil {
			continue
		}
		for _, connection := range node.Deployment.Connections {
			target := architectureEndpoint(connection.To, model)
			if !published(target) {
				continue
			}
			if !slices.Contains(drawn, target) && !slices.Contains(external, target) {
				external = append(external, target)
				fmt.Fprintf(&source, "  %s([%s])\n", diagramNodeID(target), diagramNodeLabel(target))
			}
			arrow := "-->"
			if connection.Protocol != "" {
				arrow += `|"` + diagramLabel(connection.Protocol) + `"|`
			}
			fmt.Fprintf(&edges, "  %s %s %s\n", diagramNodeID(node), arrow, diagramNodeID(target))
		}
	}
	source.WriteString(edges.String() + diagramStates)
	writeDiagramStates(&source, drawn, model)
	writeDiagram(output, "Deployment diagram", source.String())
}

const maxFlowLabel = 40

// writeContextDiagram draws the system between its external interfaces and the
// people who give it something or receive something from it. A neighbour has one
// line, also when data flows in both directions.
func writeContextDiagram(output *strings.Builder, context *Entity, model *Model) {
	var source strings.Builder
	system := diagramNodeID(context)
	fmt.Fprintf(&source, "flowchart LR\n  %s[[%s]]\n", system, diagramNodeLabel(context))
	neighbours := 0
	connect := func(neighbour *Entity, node string, labels []string, incoming, outgoing, left bool) {
		neighbours++
		fmt.Fprintf(&source, "  %s\n", node)
		if len(labels) == 0 {
			return
		}
		from, to, arrow := diagramNodeID(neighbour), system, "-->"
		switch {
		case incoming && outgoing:
			arrow = "<-->"
			// Mermaid puts the first node of a line on the left.
			if !left {
				from, to = to, from
			}
		case outgoing:
			from, to = to, from
		}
		fmt.Fprintf(&source, "  %s %s|\"%s\"| %s\n", from, arrow, diagramLabel(strings.Join(labels, ", ")), to)
	}
	for _, person := range sortedEntities(model, "stakeholder") {
		fields := person.Stakeholder
		if !published(person) || fields == nil || len(fields.Provides)+len(fields.Receives) == 0 {
			continue
		}
		labels := slices.Concat(fields.Provides, fields.Receives)
		connect(person, diagramNodeID(person)+"(["+diagramNodeLabel(person)+"])", labels, len(fields.Provides) > 0, len(fields.Receives) > 0, true)
	}
	for _, external := range sortedEntities(model, "external-interface") {
		if !published(external) || external.Status == "deprecated" || external.ExternalInterface == nil {
			continue
		}
		var labels []string
		incoming, outgoing := false, false
		for _, flow := range external.ExternalInterface.Flows {
			label := flow.Label
			if label == "" {
				label = flow.Data
				if text := []rune(label); len(text) > maxFlowLabel {
					label = string(text[:maxFlowLabel]) + "…"
				}
			}
			if !slices.Contains(labels, label) {
				labels = append(labels, label)
			}
			incoming = incoming || flow.Direction != "outbound"
			outgoing = outgoing || flow.Direction != "inbound"
		}
		tier := external.ExternalInterface.Tier
		connect(external, diagramNode(external), labels, incoming, outgoing, tier == "demand" || tier == "core-operations")
	}
	if neighbours > 0 {
		writeDiagram(output, "Context diagram", source.String())
	}
}

// writeTermDiagram draws every link between two domain terms. A term without
// such a link appears only in the list below the diagram.
func writeTermDiagram(output *strings.Builder, terms []*Entity, model *Model) {
	var source, edges strings.Builder
	linked := make(map[string]bool)
	drawn := make(map[[2]string]bool)
	for _, term := range terms {
		for _, edge := range term.TypedEdges {
			target := model.Entities[edge.TargetID]
			if !slices.Contains(terms, target) || target == term {
				continue
			}
			linked[term.ID], linked[target.ID] = true, true
			if edge.Relation != "related" {
				label := edge.Relation
				if edge.Kind != "" {
					label = edge.Kind
				}
				fmt.Fprintf(&edges, "  %s -->|\"%s\"| %s\n", diagramNodeID(term), diagramLabel(label), diagramNodeID(target))
				continue
			}
			// "related" is symmetric, and both pages usually name it.
			pair := [2]string{min(term.ID, target.ID), max(term.ID, target.ID)}
			if !drawn[pair] {
				drawn[pair] = true
				fmt.Fprintf(&edges, "  %s --- %s\n", diagramNodeID(term), diagramNodeID(target))
			}
		}
	}
	if len(linked) == 0 {
		return
	}
	source.WriteString("flowchart LR\n")
	for _, term := range terms {
		if linked[term.ID] {
			fmt.Fprintf(&source, "  %s\n", diagramNode(term))
		}
	}
	writeDiagram(output, "Terminology graph", source.String()+edges.String())
}

// writeBreakdownDiagram draws the published requirements below an epic, a
// feature or a use case.
func writeBreakdownDiagram(output *strings.Builder, root *Entity, model *Model) {
	children := make(map[string][]*Entity)
	for _, requirement := range publicEntitiesOfType(model, "functional-requirement") {
		for _, parent := range requirement.Parents {
			children[parent] = append(children[parent], requirement)
		}
	}
	if len(children[root.ID]) == 0 {
		return
	}
	var source, edges strings.Builder
	source.WriteString("flowchart LR\n")
	drawn := make(map[string]bool)
	var draw func(*Entity)
	draw = func(entity *Entity) {
		if drawn[entity.ID] {
			return
		}
		drawn[entity.ID] = true
		fmt.Fprintf(&source, "  %s\n", diagramNode(entity))
		for _, child := range children[entity.ID] {
			draw(child)
			fmt.Fprintf(&edges, "  %s --> %s\n", diagramNodeID(entity), diagramNodeID(child))
		}
	}
	draw(root)
	writeDiagram(output, "Breakdown", source.String()+edges.String())
}

// writeGoalDiagram draws the goals and the epics and use cases that name them.
func writeGoalDiagram(output *strings.Builder, requirements []*Entity, model *Model) {
	var source, edges strings.Builder
	source.WriteString("flowchart LR\n")
	drawn := make(map[string]bool)
	for _, requirement := range requirements {
		if !published(requirement) || requirement.Level == "story" || requirement.Level == "feature" {
			continue
		}
		for _, id := range requirement.Goals {
			goal := model.Entities[id]
			if !published(goal) {
				continue
			}
			for _, entity := range []*Entity{goal, requirement} {
				if !drawn[entity.ID] {
					drawn[entity.ID] = true
					fmt.Fprintf(&source, "  %s\n", diagramNode(entity))
				}
			}
			fmt.Fprintf(&edges, "  %s --> %s\n", diagramNodeID(goal), diagramNodeID(requirement))
		}
	}
	if edges.Len() > 0 {
		writeDiagram(output, "Goals and the epics that serve them", source.String()+edges.String())
	}
}
