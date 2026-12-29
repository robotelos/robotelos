// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metamodel

import (
	"fmt"
	"io/fs"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

var wikiLinkPattern = regexp.MustCompile(`^\s*\[\[([^\]#|]+)(?:[|#][^\]]*)?\]\]\s*$`)

// wikiPage is one page with its frontmatter as plain values. Dates stay the
// text that the author wrote.
type wikiPage struct {
	path   string
	fields map[string]any
	body   string
}

func (page *wikiPage) text(name string) string { return scalarText(page.fields[name]) }

func (page *wikiPage) stem() string { return strings.TrimSuffix(path.Base(page.path), ".md") }

func parsePage(filePath string, data []byte) (*wikiPage, string) {
	frontmatter, body, ok := splitPage(data)
	if !ok {
		return nil, "no frontmatter"
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte("\n"+frontmatter), &document); err != nil {
		return nil, "cannot read the frontmatter: " + strings.ReplaceAll(err.Error(), "\n", " ")
	}
	page := &wikiPage{path: filePath, fields: map[string]any{}, body: body}
	if len(document.Content) == 0 {
		return page, ""
	}
	value, err := plainValue(document.Content[0])
	if err != nil {
		return nil, err.Error()
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return nil, "frontmatter must be a mapping"
	}
	page.fields = fields
	return page, ""
}

func plainValue(node *yaml.Node) (any, error) {
	switch node.Kind {
	case yaml.MappingNode:
		values := make(map[string]any, len(node.Content)/2)
		for index := 0; index+1 < len(node.Content); index += 2 {
			value, err := plainValue(node.Content[index+1])
			if err != nil {
				return nil, err
			}
			values[node.Content[index].Value] = value
		}
		return values, nil
	case yaml.SequenceNode:
		values := make([]any, 0, len(node.Content))
		for _, item := range node.Content {
			value, err := plainValue(item)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, nil
	case yaml.ScalarNode:
		if node.Tag == "!!timestamp" {
			return node.Value, nil
		}
		var value any
		if err := node.Decode(&value); err != nil {
			return nil, fmt.Errorf("line %d: %w", node.Line, err)
		}
		return value, nil
	default:
		return nil, fmt.Errorf("line %d: YAML anchors and aliases are not supported", node.Line)
	}
}

func scalarText(value any) string {
	switch typed := value.(type) {
	case nil, map[string]any, []any:
		return ""
	case string:
		return strings.TrimSpace(typed)
	default:
		return fmt.Sprint(typed)
	}
}

// asList returns a list value, or a single value as a list of one.
func asList(value any) []any {
	switch typed := value.(type) {
	case nil:
		return nil
	case []any:
		return typed
	default:
		return []any{typed}
	}
}

func isEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

// linkStem returns the page name in a value that is one wiki link.
func linkStem(value any) string {
	text, _ := value.(string)
	if match := wikiLinkPattern.FindStringSubmatch(text); match != nil {
		return path.Base(strings.TrimSpace(match[1]))
	}
	return ""
}

// pageIndex finds a page by the name or the ID that a wiki link uses.
type pageIndex map[string]*wikiPage

func (index pageIndex) resolve(value any) *wikiPage {
	if stem := linkStem(value); stem != "" {
		return index[stem]
	}
	return nil
}

func (model *Metamodel) checkPages() error {
	pages, err := model.readPages()
	if err != nil {
		return err
	}
	index := make(pageIndex, 2*len(pages))
	for _, page := range pages {
		index[page.stem()] = page
		index[page.text("id")] = page
	}
	for _, page := range pages {
		pageType, ok := model.types[page.text("type")]
		if !ok {
			model.report(page.path, "type %q is not a page type", page.text("type"))
			continue
		}
		model.checkPageFields(page, pageType)
		model.checkTranslations(page.path, page.fields["translations"])
		if match := variablePattern.FindString(stripCode(page.body)); match != "" {
			model.report(page.path, "template variable %s left on the page", match)
		}
		switch pageType.Name {
		case "domain-term":
			model.checkDomainTerm(page)
		case "diagram":
			model.checkDiagram(page, pageType)
		case "quality-requirement":
			if isEmpty(page.fields["dimensions"]) {
				model.report(page.path, "dimensions must name one or more Q42 dimensions")
			}
		case "resource":
			model.checkResource(page)
		}
	}
	model.checkRoadmap(pages, index)
	return nil
}

func (model *Metamodel) readPages() ([]*wikiPage, error) {
	var paths []string
	for _, root := range []string{"wiki", "raw/sources"} {
		err := fs.WalkDir(model.files, root, func(filePath string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("%s: symlink entries are not allowed", filePath)
			}
			if !entry.IsDir() && path.Ext(filePath) == ".md" && !strings.EqualFold(entry.Name(), "README.md") {
				paths = append(paths, filePath)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("list the pages in %s: %w", root, err)
		}
	}
	pages := make([]*wikiPage, 0, len(paths))
	for _, filePath := range paths {
		data, err := readFile(model.files, filePath)
		if err != nil {
			return nil, err
		}
		page, problem := parsePage(filePath, data)
		if problem != "" {
			model.report(filePath, "%s", problem)
			continue
		}
		pages = append(pages, page)
	}
	return pages, nil
}

func (model *Metamodel) checkPageFields(page *wikiPage, pageType *Type) {
	if path.Dir(page.path) != pageType.Folder {
		model.report(page.path, "a %s page belongs in %s", pageType.Name, pageType.Folder)
	}
	prefixes := append([]string{pageType.Prefix}, pageType.OldPrefixes...)
	id := page.text("id")
	prefix, number, _ := strings.Cut(id, "-")
	if _, err := strconv.ParseUint(number, 10, 32); err != nil || len(number) < 3 || !slices.Contains(prefixes, prefix) || !strings.HasPrefix(page.stem()+"-", id+"-") {
		model.report(page.path, "ID and file name must use the prefix %s and a number of three or more digits", strings.Join(prefixes, " or "))
	}
	if statuses := model.lifecycles[pageType.Lifecycle]; !slices.Contains(statuses, page.text("status")) {
		model.report(page.path, "status %q is not one of %s", page.text("status"), strings.Join(statuses, ", "))
	}

	stereotype := page.text("stereotype")
	if values := model.stereotypeValues(pageType.Name); stereotype != "" && !slices.Contains(values, stereotype) {
		model.report(page.path, "unknown stereotype %s; use one of: %s", stereotype, strings.Join(values, ", "))
		return // the stereotype decides which fields are allowed
	}
	if own, ok := model.stereotypes[stereotypeKey{pageType.Name, stereotype}]; ok && len(own.Levels) > 0 && !slices.Contains(own.Levels, page.text("level")) {
		model.report(page.path, "level %q is not one of %s", page.text("level"), strings.Join(own.Levels, ", "))
	}
	declared := []string{localAuthoringField}
	for _, field := range model.Fields(pageType.Name, stereotype) {
		declared = append(declared, field.Name)
		value := page.fields[field.Name]
		if isEmpty(value) {
			if field.Required {
				model.report(page.path, "required field %s is missing or empty", field.Name)
			}
			continue
		}
		if len(field.Values) == 0 || field.Name == "stereotype" {
			continue
		}
		if _, isList := value.([]any); isList != (field.Kind == "list") {
			model.report(page.path, "%s must be %s", field.Name, map[bool]string{true: "a list", false: "one value"}[field.Kind == "list"])
			continue
		}
		for _, item := range asList(value) {
			if !slices.Contains(field.Values, scalarText(item)) {
				model.report(page.path, "%s %s is not one of %s", field.Name, scalarText(item), strings.Join(field.Values, ", "))
			}
		}
	}
	for _, key := range sortedKeys(page.fields) {
		if !slices.Contains(declared, key) {
			suffix := ""
			if stereotype != "" {
				suffix = " for stereotype " + stereotype
			} else if pageType.field("stereotype") != nil {
				suffix = " without a stereotype"
			}
			model.report(page.path, "field %s is not declared by %s%s", key, pageType.Name, suffix)
		}
	}
}

// entryMaps returns the entries of a structured list. An entry that is no
// mapping or has other keys is a finding.
func (model *Metamodel) entryMaps(page *wikiPage, field string, allowed ...string) []map[string]any {
	value := page.fields[field]
	if value == nil {
		return nil
	}
	list, ok := value.([]any)
	if !ok {
		model.report(page.path, "%s must be a list", field)
		return nil
	}
	var entries []map[string]any
	for position, item := range list {
		entry, ok := item.(map[string]any)
		for key := range entry {
			ok = ok && slices.Contains(allowed, key)
		}
		if !ok {
			model.report(page.path, "%s entry %d must be a map with only %s", field, position+1, strings.Join(allowed, ", "))
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

func (model *Metamodel) checkDomainTerm(page *wikiPage) {
	for _, attribute := range model.entryMaps(page, "attributes", "name", "type", "multiplicity", "identifier") {
		if name, ok := attribute["name"].(string); !ok || strings.TrimSpace(name) == "" {
			model.report(page.path, "each attribute needs a name")
		}
		identifier, isBool := attribute["identifier"].(bool)
		if _, exists := attribute["identifier"]; exists && !isBool {
			model.report(page.path, "identifier must be a boolean")
		}
		if identifier && page.text("stereotype") != "entity" {
			model.report(page.path, "only entities can have identifier attributes")
		}
	}
	for _, relationship := range model.entryMaps(page, "relationships", "to", "label", "kind", "multiplicity") {
		if _, exists := relationship["multiplicity"]; exists && relationship["kind"] == "generalization" {
			model.report(page.path, "generalization does not carry multiplicity")
		}
	}
}

func (model *Metamodel) checkDiagram(page *wikiPage, pageType *Type) {
	field := pageType.field("syntax")
	if field == nil {
		return
	}
	var blocks []string
	fence := ""
	for line := range strings.SplitSeq(page.body, "\n") {
		match := fencePattern.FindStringSubmatch(strings.TrimSpace(line))
		if fence == "" && match != nil {
			fence = match[1]
			if language := strings.ToLower(match[2]); slices.Contains(field.Values, language) {
				blocks = append(blocks, language)
			}
		} else if fence != "" && closesFence(match, fence) {
			fence = ""
		}
	}
	if len(blocks) != 1 {
		model.report(page.path, "needs exactly one diagram block (%s), found %d", strings.Join(field.Values, " or "), len(blocks))
	} else if syntax := page.text("syntax"); slices.Contains(field.Values, syntax) && syntax != blocks[0] {
		model.report(page.path, "the diagram block is %s, but syntax says %s", blocks[0], syntax)
	}
}

func (model *Metamodel) checkResource(page *wikiPage) {
	amount, unit := page.fields["amount"], page.fields["unit"]
	if (amount == nil) != (unit == nil) {
		model.report(page.path, "amount and unit must be recorded together")
	}
	switch number := amount.(type) {
	case nil, int, int64, uint64:
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) {
			model.report(page.path, "amount must be a finite number")
		}
	default:
		model.report(page.path, "amount must be a finite number")
	}
	if text, ok := unit.(string); unit != nil && (!ok || strings.TrimSpace(text) == "") {
		model.report(page.path, "unit must be non-empty text")
	}
	if available := page.fields["available"]; available != nil {
		period, ok := available.(map[string]any)
		for key := range period {
			ok = ok && (key == "from" || key == "until")
		}
		if !ok {
			model.report(page.path, "available must be a map with only from and until keys")
		} else {
			for _, key := range sortedKeys(period) {
				if period[key] == nil {
					continue
				}
				if _, err := time.Parse(time.DateOnly, scalarText(period[key])); err != nil {
					model.report(page.path, "available.%s must be a date in YYYY-MM-DD format", key)
				}
			}
		}
	}
	if !isEmpty(page.fields["members"]) && page.text("kind") != "team" {
		model.report(page.path, "only a team can have members")
	}
}
