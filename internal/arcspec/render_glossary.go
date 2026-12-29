// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
)

func writeDomainTermFields(output *strings.Builder, term *DomainTermFields) {
	if len(term.Aliases) != 0 {
		fmt.Fprintf(output, "**Aliases:** %s\n\n", backlogText(strings.Join(term.Aliases, ", ")))
	}
	if term.BoundedContext != "" {
		fmt.Fprintf(output, "**Bounded context:** %s\n\n", backlogText(term.BoundedContext))
	}
	if term.Agreed != nil {
		agreed := "No"
		if *term.Agreed {
			agreed = "Yes"
		}
		fmt.Fprintf(output, "**Agreed terminology:** %s\n\n", agreed)
	}
}

func writeDomainGlossary(output *strings.Builder, terms []*Entity, model *Model) {
	output.WriteString("[Browse related terms](/graph/domain-terms/).\n\n## Glossary terms {#glossary-body}\n\n")
	sort.SliceStable(terms, func(i, j int) bool {
		return strings.ToLower(terms[i].Title) < strings.ToLower(terms[j].Title)
	})
	writeEntityTable(output, terms, []tableColumn{
		{"Definition", func(term *Entity) string { return renderedParagraph(term, "Definition", model) }},
		{"Aliases", func(term *Entity) string {
			if term.Terminology == nil {
				return ""
			}
			return backlogText(strings.Join(term.Terminology.Aliases, ", "))
		}},
		{"Context", func(term *Entity) string {
			if term.Terminology == nil {
				return ""
			}
			return backlogText(term.Terminology.BoundedContext)
		}},
	})
}

func labeledParagraph(markdown, label string) string {
	marker := "**" + label + ".**"
	var words []string
	var found bool
	for line := range strings.Lines(markdown) {
		line = strings.TrimSpace(line)
		if !found {
			remainder, matches := strings.CutPrefix(line, marker)
			if !matches {
				continue
			}
			found = true
			line = remainder
		} else if line == "" || strings.HasPrefix(line, "**") || strings.HasPrefix(line, "#") {
			break
		}
		words = append(words, strings.Fields(line)...)
	}
	return strings.Join(words, " ")
}

func renderDomainTermNetwork(terms []*Entity, model *Model) []byte {
	var output strings.Builder
	output.WriteString("[Read the glossary](/domain-terms/).\n\n")
	writeTermDiagram(&output, terms, model)
	output.WriteString("## Related terms\n\n")
	writeEntityTable(&output, terms, []tableColumn{{"Relationships", func(term *Entity) string { return termRelationships(term, model) }}})
	return frontmatter(map[string]any{"title": "Term network"}, output.String())
}

func termRelationships(term *Entity, model *Model) string {
	var relationships []string
	add := func(label string, target *Entity) {
		if target == nil || target.LocalAuthoring || entityURL(target) == "" {
			return
		}
		text := fmt.Sprintf("%s: %s %s", backlogText(label), renderTargets([]string{target.ID}, model), backlogText(target.Title))
		if !slices.Contains(relationships, text) {
			relationships = append(relationships, text)
		}
	}
	for _, edge := range term.TypedEdges {
		add(cmp.Or(edge.Kind, edge.Relation), model.Entities[edge.TargetID])
	}
	for _, parent := range term.Parents {
		add("parent", model.Entities[parent])
	}
	if len(relationships) == 0 {
		return "—"
	}
	return strings.Join(relationships, "; ")
}
