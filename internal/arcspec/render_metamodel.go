// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	maxMetamodelFileBytes  = 512 << 10
	maxMetamodelTotalBytes = 8 << 20
	maxMetamodelFiles      = 256
)

type metamodelField struct {
	Name     string `yaml:"name"`
	Kind     string `yaml:"kind"`
	Doc      string `yaml:"doc"`
	Optional bool   `yaml:"optional"`
}

type metamodelRead struct {
	Type   string   `yaml:"type"`
	Fields []string `yaml:"fields"`
}

type metamodelSection struct {
	ID          string   `yaml:"id"`
	Title       string   `yaml:"title"`
	Types       []string `yaml:"types"`
	Projections []string `yaml:"projections"`
}

type metamodelDocument struct {
	Type            string              `yaml:"type"`
	Construct       string              `yaml:"construct"`
	Name            string              `yaml:"name"`
	Title           string              `yaml:"title"`
	Label           string              `yaml:"label"`
	Field           string              `yaml:"field"`
	Prefix          string              `yaml:"prefix"`
	Folder          string              `yaml:"folder"`
	Lifecycle       string              `yaml:"lifecycle"`
	Aliases         []string            `yaml:"aliases"`
	Extends         string              `yaml:"extends"`
	Fields          []metamodelField    `yaml:"fields"`
	Direction       string              `yaml:"direction"`
	Semantics       string              `yaml:"semantics"`
	Inverse         string              `yaml:"inverse"`
	Edges           []relationRule      `yaml:"edges"`
	Reads           []metamodelRead     `yaml:"reads"`
	Output          string              `yaml:"output"`
	Anchor          string              `yaml:"anchor"`
	Check           string              `yaml:"check"`
	Sections        []metamodelSection  `yaml:"sections"`
	Version         string              `yaml:"version"`
	Constructs      []string            `yaml:"constructs"`
	UniversalFields []metamodelField    `yaml:"universal-fields"`
	Lifecycles      map[string][]string `yaml:"lifecycles"`
	AppliesTo       yaml.Node           `yaml:"applies-to"`
}

type metamodelConstruct struct {
	Name      string
	AnchorID  string
	Title     string
	Prefix    string
	Folder    string
	Lifecycle string
	Extends   string
	Fields    []metamodelField
	Direction string
	Semantics string
	Inverse   string
	Edges     []relationRule
	Reads     []metamodelRead
	Output    string
	Anchor    string
	Check     string
	Sections  []metamodelSection
	AppliesTo []string
	Doc       string
	Optional  bool
}

type metamodelReference struct {
	Version         string
	Types           []metamodelConstruct
	Relations       []metamodelConstruct
	Projections     []metamodelConstruct
	Stereotypes     []metamodelConstruct
	Rules           []metamodelConstruct
	Frameworks      []metamodelConstruct
	Anchors         []metamodelConstruct
	Constructs      []string
	UniversalFields []metamodelField
	Lifecycles      map[string][]string
}

// renderMetamodelReference projects a small, read-only view from explicitly
// allowlisted metamodel metadata. It never copies source prose, templates,
// scripts, raw documents or derived-from paths into the public site.
func renderMetamodelReference(root string, validatedRelations map[string]relationDefinition) ([]byte, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("architecture root is required for metamodel publication")
	}
	reference, err := loadMetamodelReference(root, validatedRelations)
	if err != nil {
		return nil, err
	}
	var body strings.Builder
	fmt.Fprintf(&body, "# Systems42 metamodel %s {#metamodel-title}\n\n", safeMetamodelText(reference.Version))
	fmt.Fprintf(&body, "This read-only reference summarizes the pinned Systems42 metamodel, version **%s**. It contains %d content types, %d relations, %d projections, %d stereotypes, %d rules and %d frameworks. The construct inventory preserves all %d construct anchors, including %d standards anchors.\n\n",
		safeMetamodelText(reference.Version), len(reference.Types), len(reference.Relations), len(reference.Projections), len(reference.Stereotypes), len(reference.Rules), len(reference.Frameworks), metamodelAnchorCount(reference), len(reference.Anchors))
	body.WriteString("**Attribution and license:** Systems42 contributors, including req42 and arc42 authors. Adapted for Robotelos. This derived summary is shared under the [Creative Commons Attribution-ShareAlike 4.0 International License](https://creativecommons.org/licenses/by-sa/4.0/) (CC BY-SA 4.0).\n\n")
	body.WriteString("The page publishes selected, typed metadata from the versioned metamodel and standards anchors. It does not publish raw source records, internal derivation paths, templates or scripts. The former interactive dashboard is not fully migrated: its graph controls and `mm-*` container fragments are omitted; the tables below provide an accessible textual reference. Declared method rules are shown as declarations and do not imply that every rule is enforced by the Go linter.\n\n")
	fmt.Fprintf(&body, "## Version %s {#version}\n\nThe imported metamodel declares version **%s**.\n\n", safeMetamodelText(reference.Version), safeMetamodelText(reference.Version))
	body.WriteString("## Language of the metamodel {#language}\n\n")
	fmt.Fprintf(&body, "The metamodel defines %d constructs: %s.\n\n", len(reference.Constructs), safeMetamodelText(strings.Join(reference.Constructs, ", ")))
	body.WriteString("Universal fields apply across content types unless a type opts out.\n\n| Field | Kind | Optional | Documentation |\n| --- | --- | --- | --- |\n")
	for _, field := range reference.UniversalFields {
		fmt.Fprintf(&body, "| %s | %s | %t | %s |\n", safeMetamodelCell(field.Name), safeMetamodelCell(field.Kind), field.Optional, safeMetamodelCell(field.Doc))
	}
	body.WriteByte('\n')
	body.WriteString("Lifecycle states:\n\n")
	lifecycleNames := make([]string, 0, len(reference.Lifecycles))
	for name := range reference.Lifecycles {
		lifecycleNames = append(lifecycleNames, name)
	}
	sort.Strings(lifecycleNames)
	for _, name := range lifecycleNames {
		fmt.Fprintf(&body, "- **%s:** %s\n", safeMetamodelText(name), safeMetamodelText(strings.Join(reference.Lifecycles[name], ", ")))
	}
	body.WriteByte('\n')

	body.WriteString("## Content types {#types}\n\n")
	for _, item := range reference.Types {
		fmt.Fprintf(&body, "### %s {#%s}\n\n", safeMetamodelText(item.Title), safeMetamodelText(item.AnchorID))
		fmt.Fprintf(&body, "ID prefix: `%s`. Folder: `%s`. Lifecycle: `%s`.\n\n", safeMetamodelText(item.Prefix), safeMetamodelText(item.Folder), safeMetamodelText(item.Lifecycle))
		if len(item.Fields) != 0 {
			body.WriteString("| Field | Kind |\n| --- | --- |\n")
			for _, field := range item.Fields {
				fmt.Fprintf(&body, "| %s | %s |\n", safeMetamodelCell(field.Name), safeMetamodelCell(field.Kind))
			}
			body.WriteByte('\n')
		}
	}

	body.WriteString("## Relations {#relations}\n\nEach row preserves the declared edge direction and cardinality from the relation definitions used by the Go validator.\n\n")
	for _, item := range reference.Relations {
		fmt.Fprintf(&body, "### %s {#%s}\n\nField: `%s`; direction: %s; semantics: %s; inverse: %s.\n\n", safeMetamodelText(item.Name), safeMetamodelText(item.AnchorID), safeMetamodelText(item.Title), safeMetamodelText(item.Direction), safeMetamodelText(item.Semantics), safeMetamodelText(item.Inverse))
		body.WriteString("| From | To | Cardinality |\n| --- | --- | --- |\n")
		for _, edge := range item.Edges {
			fmt.Fprintf(&body, "| %s | %s | %s |\n", safeMetamodelCell(edge.From), safeMetamodelCell(edge.To), safeMetamodelCell(edge.Cardinality))
		}
		body.WriteByte('\n')
	}

	body.WriteString("## Projections {#projections}\n\n")
	for _, item := range reference.Projections {
		fmt.Fprintf(&body, "### %s {#%s}\n\nOutput: `%s`. Anchor: `%s`.\n\n", safeMetamodelText(item.Name), safeMetamodelText(item.AnchorID), safeMetamodelText(item.Output), safeMetamodelText(item.Anchor))
		if len(item.Reads) != 0 {
			body.WriteString("| Reads type | Declared fields |\n| --- | --- |\n")
			for _, read := range item.Reads {
				fmt.Fprintf(&body, "| %s | %s |\n", safeMetamodelCell(read.Type), safeMetamodelCell(strings.Join(read.Fields, ", ")))
			}
			body.WriteByte('\n')
		}
	}

	body.WriteString("## Stereotypes {#stereotypes}\n\n")
	for _, item := range reference.Stereotypes {
		fmt.Fprintf(&body, "### %s {#%s}\n\nExtends: `%s`.\n\n", safeMetamodelText(item.Title), safeMetamodelText(item.AnchorID), safeMetamodelText(item.Extends))
	}
	body.WriteString("\n## Declared rules {#rules}\n\n")
	for _, item := range reference.Rules {
		fmt.Fprintf(&body, "### %s {#%s}\n\nApplies to: %s.\n\n%s\n\n", safeMetamodelText(item.Name), safeMetamodelText(item.AnchorID), safeMetamodelText(strings.Join(item.AppliesTo, ", ")), safeMetamodelText(item.Check))
	}

	body.WriteString("## Frameworks {#frameworks}\n\n")
	for _, item := range reference.Frameworks {
		fmt.Fprintf(&body, "### %s {#%s}\n\n| Section | Title | Types | Projections |\n| --- | --- | --- | --- |\n", safeMetamodelText(item.Name), safeMetamodelText(item.AnchorID))
		for _, section := range item.Sections {
			fmt.Fprintf(&body, "| %s | %s | %s | %s |\n", safeMetamodelCell(section.ID), safeMetamodelCell(section.Title), safeMetamodelCell(strings.Join(section.Types, ", ")), safeMetamodelCell(strings.Join(section.Projections, ", ")))
		}
		body.WriteByte('\n')
	}

	body.WriteString("## Standards anchors {#anchors}\n\n")
	for _, item := range reference.Anchors {
		fmt.Fprintf(&body, "### %s {#%s}\n\nApplies to: %s.\n\n", safeMetamodelText(item.Title), safeMetamodelText(item.AnchorID), safeMetamodelText(strings.Join(item.AppliesTo, ", ")))
	}
	body.WriteString("\n## Relationship graph {#graph}\n\nThe relation tables above are the keyboard-accessible textual alternative to the former interactive graph.\n")
	return frontmatter(map[string]any{"title": "Systems42 Metamodel", "url": "/metamodel/"}, body.String()), nil
}

func loadMetamodelReference(root string, validatedRelations map[string]relationDefinition) (metamodelReference, error) {
	var result metamodelReference
	rooted, err := openArchitectureRoot(root)
	if err != nil {
		return result, fmt.Errorf("open metamodel root: %w", err)
	}
	defer func() { _ = rooted.Close() }()
	constructDirs := []struct {
		folder    string
		construct string
	}{
		{folder: "types", construct: "type"},
		{folder: "relations", construct: "relation"},
		{folder: "projections", construct: "projection"},
		{folder: "stereotypes", construct: "stereotype"},
		{folder: "rules", construct: "rule"},
		{folder: "frameworks", construct: "framework"},
	}
	for _, directory := range []string{"_system", "_system/metamodel", "_system/anchors"} {
		present, err := rootedDirectory(rooted, directory)
		if err != nil || !present {
			if err == nil {
				err = fmt.Errorf("required directory %s is missing", directory)
			}
			return result, fmt.Errorf("metamodel publication input: %w", err)
		}
	}
	totalBytes := int64(0)
	loaded := make(map[string][]metamodelDocument, len(constructDirs))
	for _, directory := range constructDirs {
		relative := filepath.ToSlash(filepath.Join("_system", "metamodel", directory.folder))
		present, err := rootedDirectory(rooted, filepath.FromSlash(relative))
		if err != nil || !present {
			if err == nil {
				err = fmt.Errorf("required directory %s is missing", relative)
			}
			return result, fmt.Errorf("metamodel %s directory: %w", directory.construct, err)
		}
		documents, err := readMetamodelDirectory(rooted, relative, directory.construct, &totalBytes)
		if err != nil {
			return result, err
		}
		loaded[directory.construct] = documents
	}
	versionData, err := readRootedRegularFile(rooted, filepath.ToSlash(filepath.Join("_system", "metamodel", "metamodel-version.md")), &totalBytes)
	if err != nil {
		return result, err
	}
	versionDoc, err := parseMetamodelDocument("metamodel-version.md", versionData)
	if err != nil || strings.TrimSpace(versionDoc.Version) == "" {
		return result, errors.New("metamodel version file has no version")
	}
	result.Version = strings.TrimSpace(versionDoc.Version)
	metaData, err := readRootedRegularFile(rooted, filepath.ToSlash(filepath.Join("_system", "metamodel", "meta-metamodel.md")), &totalBytes)
	if err != nil {
		return result, fmt.Errorf("read meta-metamodel language: %w", err)
	}
	language, err := parseMetamodelDocument("meta-metamodel.md", metaData)
	if err != nil {
		return result, err
	}
	result.Constructs, result.UniversalFields, result.Lifecycles = language.Constructs, language.UniversalFields, language.Lifecycles
	for _, document := range loaded["type"] {
		if document.Label == "" || document.Prefix == "" || document.Folder == "" {
			return result, fmt.Errorf("metamodel type %s is missing label, prefix, or folder", document.Name)
		}
		result.Types = append(result.Types, constructFromDocument(document, "type-"+document.Name))
	}
	if len(loaded["relation"]) != len(validatedRelations) {
		return result, fmt.Errorf("metamodel has %d relations but validated Go model has %d", len(loaded["relation"]), len(validatedRelations))
	}
	for _, document := range loaded["relation"] {
		definition, exists := validatedRelations[document.Field]
		if !exists || definition.Name != document.Name || definition.Direction != document.Direction || definition.Semantics != document.Semantics || definition.Inverse != document.Inverse || !reflect.DeepEqual(definition.Edges, document.Edges) {
			return result, fmt.Errorf("relation %s does not match the validated Go relation definition", document.Name)
		}
		item := constructFromDocument(document, "rel-"+document.Name)
		item.Title = document.Field
		item.Edges = definition.Edges
		item.Direction, item.Semantics, item.Inverse = definition.Direction, definition.Semantics, definition.Inverse
		result.Relations = append(result.Relations, item)
	}
	for _, document := range loaded["projection"] {
		result.Projections = append(result.Projections, constructFromDocument(document, "proj-"+document.Name))
	}
	for _, document := range loaded["stereotype"] {
		anchorName := document.Name
		if document.Extends != "" {
			anchorName = document.Extends + "-" + document.Name
		}
		result.Stereotypes = append(result.Stereotypes, constructFromDocument(document, "stereotype-"+anchorName))
	}
	for _, document := range loaded["rule"] {
		result.Rules = append(result.Rules, constructFromDocument(document, "rule-"+document.Name))
	}
	for _, document := range loaded["framework"] {
		result.Frameworks = append(result.Frameworks, constructFromDocument(document, "fw-"+document.Name))
	}
	anchorDocs, err := readMetamodelDirectory(rooted, filepath.ToSlash(filepath.Join("_system", "anchors")), "anchor", &totalBytes)
	if err != nil {
		return result, err
	}
	for _, document := range anchorDocs {
		if document.Title == "" {
			return result, errors.New("metamodel standard anchor has no title")
		}
		name := document.Title
		if len(document.Aliases) > 0 {
			name = document.Aliases[0]
		}
		result.Anchors = append(result.Anchors, constructFromDocument(document, "anchor-"+metamodelSlug(name)))
	}
	for _, items := range [][]metamodelConstruct{result.Types, result.Relations, result.Projections, result.Stereotypes, result.Rules, result.Frameworks, result.Anchors} {
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	}
	seenAnchors := make(map[string]string, metamodelAnchorCount(result))
	for _, group := range []struct {
		construct string
		items     []metamodelConstruct
	}{
		{construct: "type", items: result.Types},
		{construct: "relation", items: result.Relations},
		{construct: "projection", items: result.Projections},
		{construct: "stereotype", items: result.Stereotypes},
		{construct: "rule", items: result.Rules},
		{construct: "framework", items: result.Frameworks},
		{construct: "anchor", items: result.Anchors},
	} {
		for _, item := range group.items {
			if previous, exists := seenAnchors[item.AnchorID]; exists {
				return result, fmt.Errorf("duplicate public metamodel anchor %q for %s and %s", item.AnchorID, previous, group.construct)
			}
			seenAnchors[item.AnchorID] = group.construct
		}
	}
	return result, nil
}

func constructFromDocument(document metamodelDocument, anchor string) metamodelConstruct {
	title := document.Title
	if title == "" {
		title = document.Label
	}
	if title == "" {
		title = document.Name
	}
	return metamodelConstruct{
		Name: document.Name, AnchorID: anchor, Title: title, Prefix: document.Prefix, Folder: document.Folder, Lifecycle: document.Lifecycle,
		Extends: document.Extends, Fields: document.Fields, Direction: document.Direction, Semantics: document.Semantics,
		Inverse: document.Inverse, Edges: document.Edges, Reads: document.Reads, Output: document.Output, Anchor: document.Anchor,
		Check: document.Check, Sections: document.Sections, AppliesTo: metamodelAppliesTo(document.AppliesTo),
	}
}

func metamodelAppliesTo(node yaml.Node) []string {
	if node.Kind == yaml.SequenceNode {
		values := make([]string, 0, len(node.Content))
		for _, item := range node.Content {
			if item.Kind == yaml.ScalarNode && strings.TrimSpace(item.Value) != "" {
				values = append(values, item.Value)
			}
		}
		return values
	}
	if node.Kind == yaml.MappingNode {
		values := make([]string, 0, len(node.Content)/2)
		for index := 0; index+1 < len(node.Content); index += 2 {
			key, value := node.Content[index].Value, node.Content[index+1]
			switch value.Kind {
			case yaml.ScalarNode:
				values = append(values, key+": "+value.Value)
			case yaml.SequenceNode:
				items := make([]string, 0, len(value.Content))
				for _, item := range value.Content {
					if item.Kind == yaml.ScalarNode {
						items = append(items, item.Value)
					}
				}
				values = append(values, key+": ["+strings.Join(items, ", ")+"]")
			}
		}
		return values
	}
	return nil
}

func canonicalMetamodelToken(value string) bool {
	return value != "" && value == strings.ToLower(value) && metamodelSlug(value) == value
}

func readMetamodelDirectory(rooted *os.Root, relativeDirectory, construct string, totalBytes *int64) ([]metamodelDocument, error) {
	var documents []metamodelDocument
	seen := make(map[string]string)
	fileCount := 0
	entries, err := rootedDirectoryEntries(rooted, relativeDirectory, maxMetamodelFiles)
	if err != nil {
		return nil, fmt.Errorf("enumerate metamodel %s directory: %w", construct, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		relative := filepath.ToSlash(filepath.Join(filepath.FromSlash(relativeDirectory), name))
		info, err := rooted.Lstat(relative)
		if err != nil {
			return nil, fmt.Errorf("stat metamodel entry %s: %w", relative, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s: symlink entries are not allowed in metamodel publication inputs", relative)
		}
		if entry.IsDir() {
			return nil, fmt.Errorf("%s: nested metamodel directories are not allowed", relative)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: metamodel entry must be a regular file", relative)
		}
		if strings.EqualFold(name, "README.md") || !strings.EqualFold(filepath.Ext(name), ".md") {
			continue
		}
		fileCount++
		if fileCount > maxMetamodelFiles {
			return nil, fmt.Errorf("metamodel %s directory exceeds %d files", construct, maxMetamodelFiles)
		}
		data, err := readRootedRegularFile(rooted, relative, totalBytes)
		if err != nil {
			return nil, err
		}
		document, err := parseMetamodelDocument(relative, data)
		if err != nil {
			return nil, err
		}
		if construct == "anchor" && document.Type != "anchor" {
			return nil, fmt.Errorf("%s: expected anchor type, got %s", relative, document.Type)
		}
		if construct != "anchor" && (document.Type != "metamodel" || document.Construct != construct) {
			return nil, fmt.Errorf("%s: expected construct %s, got %s", relative, construct, document.Construct)
		}
		stableName := document.Name
		if construct == "anchor" {
			stableName = document.Title
		}
		if strings.TrimSpace(stableName) == "" {
			return nil, fmt.Errorf("%s: metamodel entry needs a stable name", relative)
		}
		if construct != "anchor" && (!canonicalMetamodelToken(document.Name) || (construct == "stereotype" && !canonicalMetamodelToken(document.Extends))) {
			return nil, fmt.Errorf("%s: metamodel names must use canonical lowercase kebab-case tokens", relative)
		}
		if previous, exists := seen[stableName]; exists {
			return nil, fmt.Errorf("%s: duplicate metamodel name %q also defined in %s", relative, stableName, previous)
		}
		seen[stableName] = relative
		document.Name = stableName
		documents = append(documents, document)
	}
	sort.Slice(documents, func(i, j int) bool { return documents[i].Name < documents[j].Name })
	return documents, nil
}

func parseMetamodelDocument(name string, data []byte) (metamodelDocument, error) {
	var document metamodelDocument
	frontmatter, _, ok := splitFrontmatter(data)
	if !ok {
		return document, fmt.Errorf("%s: metamodel input is missing YAML frontmatter", name)
	}
	var node yaml.Node
	if err := yaml.Unmarshal(frontmatter, &node); err != nil || len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return document, fmt.Errorf("%s: metamodel frontmatter must be a YAML mapping", name)
	}
	if err := rejectDuplicateYAMLKeys(node.Content[0]); err != nil {
		return document, fmt.Errorf("%s: %w", name, err)
	}
	if err := yaml.Unmarshal(frontmatter, &document); err != nil {
		return document, fmt.Errorf("%s: decode metamodel frontmatter: %w", name, err)
	}
	return document, nil
}

func metamodelAnchorCount(reference metamodelReference) int {
	return len(reference.Types) + len(reference.Relations) + len(reference.Projections) + len(reference.Stereotypes) + len(reference.Rules) + len(reference.Frameworks) + len(reference.Anchors)
}

func metamodelSlug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var result strings.Builder
	separator := false
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if separator && result.Len() > 0 {
				result.WriteByte('-')
			}
			separator = false
			result.WriteRune(r)
		} else {
			separator = true
		}
	}
	return strings.Trim(result.String(), "-")
}

func safeMetamodelText(value string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "<", "&lt;", ">", "&gt;", "{", "", "}", "", "[", "\\[", "]", "\\]", "`", "", "://", ":&#8203;//", "@", "&#8203;@", "www.", "www&#8203;.").Replace(strings.TrimSpace(value))
}

func safeMetamodelCell(value string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "|", "\\|", "<", "&lt;", ">", "&gt;", "{", "", "}", "", "[", "\\[", "]", "\\]", "`", "", "://", ":&#8203;//", "@", "&#8203;@", "www.", "www&#8203;.").Replace(strings.TrimSpace(value))
}
