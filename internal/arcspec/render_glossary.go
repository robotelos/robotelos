// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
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
	for _, term := range terms {
		fmt.Fprintf(output, "### [%s — %s](%s)\n\n", term.ID, backlogText(term.Title), term.legacyPublicRoute)
		if term.Terminology != nil {
			writeDomainTermFields(output, term.Terminology)
		}
		fmt.Fprintf(output, "**Specification status:** %s\n\n", specificationStatus(term))
		definition := labeledParagraph(rewriteWikiLinks(term, model), "Definition")
		if definition != "" {
			fmt.Fprint(output, string(escapeMarkdownPlaceholders([]byte(definition))), "\n\n")
		}
	}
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
	for _, term := range terms {
		fmt.Fprintf(&output, "- [%s](%s) — %s", term.ID, term.legacyPublicRoute, backlogText(term.Title))
		seen := make(map[TypedEdge]bool)
		for _, edge := range term.TypedEdges {
			target := model.Entities[edge.TargetID]
			if target == nil || target.LocalAuthoring || entityURL(target) == "" || seen[edge] {
				continue
			}
			seen[edge] = true
			label := edge.Relation
			if edge.Kind != "" {
				label = edge.Kind
			}
			fmt.Fprintf(&output, ". %s: %s", backlogText(label), renderTargets([]string{target.ID}, model))
		}
		for _, parentID := range term.Parents {
			parent := model.Entities[parentID]
			if parent != nil && !parent.LocalAuthoring && entityURL(parent) != "" {
				fmt.Fprintf(&output, ". Parent: %s", renderTargets([]string{parentID}, model))
			}
		}
		output.WriteByte('\n')
	}
	return frontmatter(map[string]any{"title": "Domain term relationships"}, output.String())
}
