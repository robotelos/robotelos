// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// RelationState records whether a relation was omitted, explicitly null, empty,
// populated, or contains targets that cannot yet be resolved.
type RelationState string

const (
	RelationAbsent     RelationState = "absent"
	RelationNull       RelationState = "null"
	RelationEmpty      RelationState = "empty"
	RelationLinked     RelationState = "linked"
	RelationUnresolved RelationState = "unresolved"
)

// Entity is the architecture data needed by the first deterministic Go projections.
// Parent and goal order is preserved from the source frontmatter.
type Entity struct {
	ID              string
	Type            string
	Title           string
	Status          string
	Stereotype      string
	Level           string
	Delivery        string
	DeliveryChecked string
	Path            string
	Body            string
	Parents         []string
	Goals           []string
	Sources         []string
	Links           []WikiLink
	ParentState     RelationState
	GoalState       RelationState
	SourcesState    RelationState
}

// Backlink records an inbound body or typed relationship edge.
type Backlink struct {
	FromID string
	Kind   string
	Line   int
}

// Model is the canonical in-memory index for imported architecture pages.
type Model struct {
	Entities   map[string]*Entity
	Backlinks  map[string][]Backlink
	aliases    map[string]string
	aliasPaths map[string]string
}

var relationWikiLinkPattern = regexp.MustCompile(`^\s*\[\[([^\]]+)\]\]\s*$`)

// LoadModel reads goal and functional-requirement metadata from the source tree.
// It indexes IDs and filenames before resolving links, so input traversal order
// cannot change graph results.
func LoadModel(root string) (*Model, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve architecture root: %w", err)
	}
	if err := requireRealDirectory(absoluteRoot); err != nil {
		return nil, fmt.Errorf("architecture root: %w", err)
	}
	if err := requireRealDirectory(filepath.Join(absoluteRoot, "wiki")); err != nil {
		return nil, fmt.Errorf("architecture wiki root: %w", err)
	}
	root = absoluteRoot
	model := &Model{Entities: make(map[string]*Entity), Backlinks: make(map[string][]Backlink), aliases: make(map[string]string), aliasPaths: make(map[string]string)}
	for _, folder := range []string{"wiki/goals", "wiki/functional-requirements"} {
		base := filepath.Join(absoluteRoot, filepath.FromSlash(folder))
		if err := requireRealDirectory(base); err != nil {
			return nil, fmt.Errorf("architecture folder %s: %w", base, err)
		}
		err = filepath.WalkDir(base, func(filePath string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s: symlink entries are not allowed in the architecture source tree", filePath)
			}
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".md") || strings.EqualFold(entry.Name(), "README.md") {
				return nil
			}
			data, err := os.ReadFile(filePath)
			if err != nil {
				return fmt.Errorf("read %s: %w", filePath, err)
			}
			relative, err := filepath.Rel(root, filePath)
			if err != nil {
				return fmt.Errorf("relative path %s: %w", filePath, err)
			}
			entity, _, _, err := parseModelPage(filepath.ToSlash(relative), data)
			if err != nil {
				return err
			}
			if _, exists := model.Entities[entity.ID]; exists {
				return fmt.Errorf("%s: duplicate id %s", entity.Path, entity.ID)
			}
			model.Entities[entity.ID] = entity
			for _, alias := range []string{entity.ID, filepath.Base(strings.TrimSuffix(entity.Path, filepath.Ext(entity.Path))), strings.TrimSuffix(entity.Path, filepath.Ext(entity.Path))} {
				if err := model.addAlias(alias, entity.ID, entity.Path); err != nil {
					return err
				}
			}
			if folder == "wiki/goals" && entity.Type != "goal" {
				return fmt.Errorf("%s: type %q in goals directory must be goal", entity.Path, entity.Type)
			}
			if folder == "wiki/functional-requirements" && entity.Type != "functional-requirement" {
				return fmt.Errorf("%s: type %q in functional-requirements directory must be functional-requirement", entity.Path, entity.Type)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	// Re-read relation values after all aliases have been indexed. This supports
	// forward references and makes aliases independent of filesystem order.
	ids := make([]string, 0, len(model.Entities))
	for id := range model.Entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		entity := model.Entities[id]
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(entity.Path)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", entity.Path, err)
		}
		_, node, body, err := parseModelPage(entity.Path, data)
		if err != nil {
			return nil, err
		}
		entity.GoalState, entity.Goals, err = relation(node, "goal", model.aliases)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entity.Path, err)
		}
		entity.ParentState, entity.Parents, err = relation(node, "parent", model.aliases)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entity.Path, err)
		}
		entity.SourcesState, entity.Sources, err = relation(node, "sources", model.aliases)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entity.Path, err)
		}
		entity.Body = string(body)
		entity.Links = ParseWikiLinks(body)
		for _, targetID := range entity.Goals {
			model.addBacklink(targetID, Backlink{FromID: entity.ID, Kind: "goal"})
		}
		for _, targetID := range entity.Parents {
			model.addBacklink(targetID, Backlink{FromID: entity.ID, Kind: "parent"})
		}
		for _, link := range entity.Links {
			if targetID, ok := model.aliases[link.Target]; ok {
				model.addBacklink(targetID, Backlink{FromID: entity.ID, Kind: "body", Line: link.Line})
			}
		}
	}
	for targetID := range model.Backlinks {
		backlinks := model.Backlinks[targetID]
		sort.SliceStable(backlinks, func(i, j int) bool {
			if backlinks[i].FromID != backlinks[j].FromID {
				return backlinks[i].FromID < backlinks[j].FromID
			}
			if backlinks[i].Kind != backlinks[j].Kind {
				return backlinks[i].Kind < backlinks[j].Kind
			}
			return backlinks[i].Line < backlinks[j].Line
		})
		model.Backlinks[targetID] = backlinks
	}
	return model, nil
}

func (model *Model) addBacklink(targetID string, backlink Backlink) {
	model.Backlinks[targetID] = append(model.Backlinks[targetID], backlink)
}

func requireRealDirectory(directory string) error {
	info, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("stat %s: %w", directory, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a real directory (symlink paths are not allowed)", directory)
	}
	return nil
}

func (model *Model) addAlias(alias, id, entityPath string) error {
	if existing, ok := model.aliases[alias]; ok && existing != id {
		return fmt.Errorf("ambiguous link alias %q in %s and %s", alias, model.aliasPaths[alias], entityPath)
	}
	model.aliases[alias] = id
	model.aliasPaths[alias] = entityPath
	return nil
}

// Validate checks typed relationship targets and rejects cycles in parent edges.
func (model *Model) Validate() error {
	ids := make([]string, 0, len(model.Entities))
	for id := range model.Entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		entity := model.Entities[id]
		if entity.GoalState != RelationAbsent && entity.Type != "functional-requirement" {
			return fmt.Errorf("%s: goal relation is only allowed on functional-requirement pages", entity.Path)
		}
		if entity.GoalState == RelationUnresolved && len(entity.Goals) == 0 {
			return fmt.Errorf("%s: goal relation is not a list of resolvable wiki links", entity.Path)
		}
		if entity.ParentState == RelationUnresolved && len(entity.Parents) == 0 {
			return fmt.Errorf("%s: parent relation is not a list of resolvable wiki links", entity.Path)
		}
		if entity.Type == "goal" && len(entity.Parents) > 1 {
			return fmt.Errorf("%s: goal parent relation allows at most one target", entity.Path)
		}
		for _, targetID := range entity.Goals {
			target, ok := model.Entities[targetID]
			if !ok {
				return fmt.Errorf("%s: unresolved goal target %s", entity.Path, targetID)
			}
			if target.Type != "goal" {
				return fmt.Errorf("%s: goal target %s has type %q, want goal", entity.Path, targetID, target.Type)
			}
		}
		for _, targetID := range entity.Parents {
			target, ok := model.Entities[targetID]
			if !ok {
				return fmt.Errorf("%s: unresolved parent target %s", entity.Path, targetID)
			}
			if target.Type != entity.Type {
				return fmt.Errorf("%s: parent target %s has type %q, want %q", entity.Path, targetID, target.Type, entity.Type)
			}
		}
	}
	state := make(map[string]uint8, len(model.Entities))
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("parent cycle includes %s", id)
		case 2:
			return nil
		}
		state[id] = 1
		for _, parent := range model.Entities[id].Parents {
			if err := visit(parent); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func parseModelPage(name string, data []byte) (*Entity, *yaml.Node, []byte, error) {
	frontmatter, body, ok := splitFrontmatter(data)
	if !ok {
		return nil, nil, nil, fmt.Errorf("%s: missing YAML frontmatter", name)
	}
	var document yaml.Node
	if err := yaml.Unmarshal(frontmatter, &document); err != nil {
		return nil, nil, nil, fmt.Errorf("%s: malformed frontmatter: %w", name, err)
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, nil, nil, fmt.Errorf("%s: frontmatter must be a mapping", name)
	}
	fields := document.Content[0]
	if err := rejectDuplicateYAMLKeys(fields); err != nil {
		return nil, nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	value := func(key string) (*yaml.Node, bool) {
		for i := 0; i+1 < len(fields.Content); i += 2 {
			if fields.Content[i].Value == key {
				return fields.Content[i+1], true
			}
		}
		return nil, false
	}
	text := func(key string) string {
		node, _ := value(key)
		if node == nil || node.Kind != yaml.ScalarNode || node.Tag == "!!null" {
			return ""
		}
		return strings.TrimSpace(node.Value)
	}
	entity := &Entity{
		ID: text("id"), Type: text("type"), Title: text("title"), Status: text("status"),
		Stereotype: text("stereotype"), Level: text("level"), Delivery: text("delivery"),
		DeliveryChecked: text("delivery-checked"), Path: name,
	}
	if entity.ID == "" {
		return nil, nil, nil, fmt.Errorf("%s: missing id", name)
	}
	if entity.Type == "" {
		return nil, nil, nil, fmt.Errorf("%s: missing type", name)
	}
	return entity, &document, body, nil
}

func rejectDuplicateYAMLKeys(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		seen := make(map[string]struct{}, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode {
				return fmt.Errorf("frontmatter mapping keys must be scalars")
			}
			if _, exists := seen[key.Value]; exists {
				return fmt.Errorf("duplicate frontmatter key %q", key.Value)
			}
			seen[key.Value] = struct{}{}
			if err := rejectDuplicateYAMLKeys(node.Content[i+1]); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range node.Content {
		if err := rejectDuplicateYAMLKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func splitFrontmatter(data []byte) ([]byte, []byte, bool) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "---\r\n") {
		return nil, nil, false
	}
	start := strings.IndexByte(text, '\n') + 1
	for _, delimiter := range []string{"\n---\n", "\n---\r\n", "\r\n---\r\n"} {
		if end := strings.Index(text[start:], delimiter); end >= 0 {
			absolute := start + end
			return []byte(text[start:absolute]), []byte(text[absolute+len(delimiter):]), true
		}
	}
	return nil, nil, false
}

func relation(document *yaml.Node, key string, aliases map[string]string) (RelationState, []string, error) {
	if len(document.Content) != 1 {
		return RelationAbsent, nil, nil
	}
	fields := document.Content[0]
	var node *yaml.Node
	for i := 0; i+1 < len(fields.Content); i += 2 {
		if fields.Content[i].Value == key {
			node = fields.Content[i+1]
			break
		}
	}
	if node == nil {
		return RelationAbsent, nil, nil
	}
	if node.Tag == "!!null" {
		return RelationNull, nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return RelationUnresolved, nil, fmt.Errorf("%s relation must be a sequence or null", key)
	}
	if len(node.Content) == 0 {
		return RelationEmpty, []string{}, nil
	}
	resolved := make([]string, 0, len(node.Content))
	unresolved := false
	for _, item := range node.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return RelationUnresolved, nil, fmt.Errorf("%s relation item must be a wiki link string", key)
		}
		match := relationWikiLinkPattern.FindStringSubmatch(item.Value)
		if len(match) != 2 {
			return RelationUnresolved, nil, fmt.Errorf("%s relation item must be a wiki link", key)
		}
		target := strings.TrimSpace(strings.SplitN(match[1], "|", 2)[0])
		target = strings.SplitN(target, "#", 2)[0]
		if target == "" {
			return RelationUnresolved, nil, fmt.Errorf("%s relation item has an empty target", key)
		}
		if id, ok := aliases[target]; ok {
			resolved = append(resolved, id)
		} else {
			resolved = append(resolved, target)
			unresolved = true
		}
	}
	if unresolved {
		return RelationUnresolved, resolved, nil
	}
	return RelationLinked, resolved, nil
}
