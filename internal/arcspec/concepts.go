// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"
)

const maxDefinitionLength = 240

var definitionPattern = regexp.MustCompile(`(?s)\*\*(?:Definition|Purpose|Snapshot|Identity)\.\*\*\s*(.*?)(?:\n\n|$)`)

// Concept is one concept that several page types describe, such as a domain
// term and the building block that implements it. These pages stay separate and
// link each other.
type Concept struct {
	Title string        `json:"title"`
	Pages []ConceptPage `json:"pages"`
}

// ConceptPage is one view of a concept. MissingLinks names the other pages of
// the concept that it does not link. The definition lets a reader compare what
// the pages say about the concept.
type ConceptPage struct {
	ID           string   `json:"id"`
	Path         string   `json:"path"`
	Definition   string   `json:"definition,omitempty"`
	MissingLinks []string `json:"missingLinks,omitempty"`
}

// Concepts finds the wiki pages of different types that share a title, or whose
// alias is the title of another page. The result is sorted by title.
func (model *Model) Concepts() []Concept {
	byTitle := make(map[string][]*Entity)
	for _, entity := range model.Entities {
		if strings.HasPrefix(entity.Path, "wiki/") {
			key := conceptKey(entity.Title)
			byTitle[key] = append(byTitle[key], entity)
		}
	}
	concepts := make(map[string]Concept)
	for _, titled := range byTitle {
		pages := slices.Clone(titled)
		for _, entity := range titled {
			for _, alias := range entity.Aliases {
				pages = append(pages, byTitle[conceptKey(alias)]...)
			}
		}
		slices.SortFunc(pages, func(left, right *Entity) int { return strings.Compare(left.ID, right.ID) })
		pages = slices.Compact(pages)
		ids := make([]string, len(pages))
		severalTypes := false
		for index, entity := range pages {
			ids[index] = entity.ID
			severalTypes = severalTypes || path.Dir(entity.Path) != path.Dir(pages[0].Path)
		}
		if !severalTypes {
			continue
		}
		concept := Concept{Title: pages[0].Title}
		for _, entity := range pages {
			linked := model.linkedIDs(entity)
			linked[entity.ID] = true
			page := ConceptPage{ID: entity.ID, Path: entity.Path, Definition: definitionOf(entity.Body)}
			for _, id := range ids {
				if !linked[id] {
					page.MissingLinks = append(page.MissingLinks, id)
				}
			}
			concept.Pages = append(concept.Pages, page)
		}
		// Titles that name each other as aliases give the same pages twice.
		concepts[strings.Join(ids, " ")] = concept
	}
	result := make([]Concept, 0, len(concepts))
	for _, concept := range concepts {
		result = append(result, concept)
	}
	slices.SortFunc(result, func(left, right Concept) int {
		return cmp.Or(strings.Compare(conceptKey(left.Title), conceptKey(right.Title)), strings.Compare(left.Pages[0].ID, right.Pages[0].ID), cmp.Compare(len(left.Pages), len(right.Pages)))
	})
	return result
}

// linkedIDs returns every page that the entity links in a field or in its body.
func (model *Model) linkedIDs(entity *Entity) map[string]bool {
	linked := make(map[string]bool)
	for _, ids := range [][]string{entity.Goals, entity.Parents, entity.Sources} {
		for _, id := range ids {
			linked[id] = true
		}
	}
	for _, edge := range entity.TypedEdges {
		linked[edge.TargetID] = true
	}
	for _, link := range entity.Links {
		if id, ok := model.aliases[link.Target]; ok {
			linked[id] = true
		}
	}
	return linked
}

func conceptKey(title string) string { return strings.ToLower(strings.TrimSpace(title)) }

func definitionOf(body string) string {
	match := definitionPattern.FindStringSubmatch(body)
	if match == nil {
		return ""
	}
	text := []rune(strings.Join(strings.Fields(match[1]), " "))
	if len(text) > maxDefinitionLength {
		return string(text[:maxDefinitionLength]) + "…"
	}
	return string(text)
}
