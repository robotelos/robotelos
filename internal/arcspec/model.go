// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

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

// ScalarFieldState preserves the difference between an omitted scalar field
// and a field explicitly set to YAML null.
type ScalarFieldState string

const (
	ScalarFieldAbsent ScalarFieldState = ""
	ScalarFieldNull   ScalarFieldState = "null"
	ScalarFieldValue  ScalarFieldState = "value"
)

// Entity is the architecture data needed by the first deterministic Go projections.
// Parent and goal order is preserved from the source frontmatter.
type Entity struct {
	ID                      string
	Type                    string
	Title                   string
	Aliases                 []string
	Status                  string
	LocalAuthoring          bool
	Stereotype              string
	Level                   string
	PlanningPriority        string
	PlanningLane            string
	PlanningOrder           int
	Delivery                string
	DeliveryChecked         string
	DeliveryState           ScalarFieldState
	DeliveryCheckedState    ScalarFieldState
	DeliveryTag             string
	DeliveryRawValue        string
	DeliveryCheckedTag      string
	DeliveryCheckedRawValue string
	Quality                 *QualityRequirementFields
	Terminology             *DomainTermFields
	Stakeholder             *StakeholderFields
	ExternalInterface       *ExternalInterfaceFields
	Roadmap                 *RoadmapFields
	RuntimeSteps            []RuntimeStep
	Deployment              *DeploymentFields
	legacyPublicRoute       string
	publicRouteReviewed     bool
	Category                string
	DesignState             string
	Created                 string
	Updated                 string
	Decided                 string
	Kind                    string
	Severity                string
	CodeLocation            string
	AppliesToWholeSystem    bool
	Path                    string
	Body                    string
	Parents                 []string
	Goals                   []string
	Sources                 []string
	TypedEdges              []TypedEdge
	Links                   []WikiLink
	ParentState             RelationState
	GoalState               RelationState
	SourcesState            RelationState
}

// QualityRequirementFields records classification metadata independently of
// delivery and acceptance evidence.
type QualityRequirementFields struct {
	Dimensions []string `yaml:"dimensions"`
	Priority   string   `yaml:"priority"`
	Testable   *bool    `yaml:"testable"`
}

type DomainTermFields struct {
	Aliases        []string `yaml:"aliases"`
	BoundedContext string   `yaml:"bounded-context"`
	Agreed         *bool    `yaml:"agreed"`
}

// RuntimeStep preserves a directed, ordered interaction from a runtime scenario.
type RuntimeStep struct {
	From    string `yaml:"from"`
	To      string `yaml:"to"`
	Message string `yaml:"message"`
	Note    string `yaml:"note"`
}

type DeploymentFields struct {
	Technology  string                 `yaml:"technology"`
	Connections []DeploymentConnection `yaml:"connects"`
}

type DeploymentConnection struct {
	To       string `yaml:"to"`
	Protocol string `yaml:"protocol"`
	Note     string `yaml:"note"`
}

// Backlink records an inbound body or typed relationship edge.
type Backlink struct {
	FromID string
	Kind   string
	Line   int
}

// TypedEdge is a resolved wiki link held in a field declared by the Systems42
// relation metamodel.
type TypedEdge struct {
	Relation string
	TargetID string
	Kind     string
}

type relationDefinition struct {
	Name      string         `yaml:"name"`
	Field     string         `yaml:"field"`
	Direction string         `yaml:"direction"`
	Semantics string         `yaml:"semantics"`
	Inverse   string         `yaml:"inverse"`
	Edges     []relationRule `yaml:"edges"`
}

type relationRule struct {
	From        string `yaml:"from"`
	To          string `yaml:"to"`
	Cardinality string `yaml:"cardinality"`
}

// Model is the canonical in-memory index for imported architecture pages.
type Model struct {
	// WithoutSpecification is set for a repository that has no specification.
	WithoutSpecification bool

	Entities            map[string]*Entity
	Backlinks           map[string][]Backlink
	aliases             map[string]string
	aliasPaths          map[string]string
	relations           map[string]relationDefinition
	adrReferences       map[string]adrReference
	requirementLevels   map[string][]string
	implementableLevels map[string][]string
	deliveryStates      map[string][]string
	deliveryValues      []string
	legacyPublicRoutes  map[string]bool
	legacyGoalFragments map[string]bool
	sourceSnapshots     map[string][]byte
	root                string
}

// RequirementSnapshot returns a copy of the exact source bytes parsed during
// model loading. It lets callers validate and inspect one immutable snapshot
// instead of reopening the path after whole-model validation.
func (model *Model) RequirementSnapshot(id string) ([]byte, bool) {
	if model == nil {
		return nil, false
	}
	snapshot, ok := model.sourceSnapshots[id]
	if !ok {
		return nil, false
	}
	return bytes.Clone(snapshot), true
}

var relationWikiLinkPattern = regexp.MustCompile(`^\s*\[\[([^\]]+)\]\]\s*$`)

// LoadModelIfPresent loads the specification below root. A repository that has
// none gets an empty model, which relaxes what only pages can satisfy. A
// specification that is there but broken stays an error.
func LoadModelIfPresent(root string) (*Model, error) {
	for _, part := range []string{"wiki", "_system"} {
		// A folder with only a project's own templates is not a specification.
		if _, err := os.Lstat(filepath.Join(root, part)); !errors.Is(err, fs.ErrNotExist) {
			return LoadModel(root)
		}
	}
	if err := refuseSubdirectory(root); err != nil {
		return nil, err
	}
	return &Model{WithoutSpecification: true}, nil
}

// refuseSubdirectory fails when a folder above the repository root has a
// specification or an issue catalog: the command then runs in a subfolder, and
// the standard templates would silently replace the repository's own.
func refuseSubdirectory(specification string) error {
	absolute, err := filepath.Abs(specification)
	if err != nil {
		return fmt.Errorf("resolve architecture root: %w", err)
	}
	// specification is <repository>/architecture/arc.
	current := filepath.Dir(filepath.Dir(absolute))
	for parent := filepath.Dir(current); parent != current; current, parent = parent, filepath.Dir(parent) {
		// Another repository's templates do not apply to a nested repository.
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
			return nil
		}
		for _, name := range []string{"architecture/arc/_system", catalogPath} {
			if _, err := os.Stat(filepath.Join(parent, filepath.FromSlash(name))); err == nil {
				return fmt.Errorf("%s has %s; run from there or pass --root %s", parent, name, parent)
			}
		}
	}
	return nil
}

// LoadModel reads every wiki entity and raw source metadata from the source tree.
// Raw source bodies remain outside the projection model. It indexes IDs and
// filenames before resolving links, so traversal order cannot change results.
func LoadModel(root string) (*Model, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve architecture root: %w", err)
	}
	if err := rejectSymlinkAncestors(absoluteRoot); err != nil {
		return nil, fmt.Errorf("architecture root: %w", err)
	}
	if err := requireRealDirectory(absoluteRoot); err != nil {
		return nil, fmt.Errorf("architecture root: %w", err)
	}
	if err := requireRealDirectory(filepath.Join(absoluteRoot, "wiki")); err != nil {
		return nil, fmt.Errorf("architecture wiki root: %w", err)
	}
	if err := requireRealDirectory(filepath.Join(absoluteRoot, "raw")); err != nil {
		return nil, fmt.Errorf("architecture raw root: %w", err)
	}
	if err := requireRealDirectory(filepath.Join(absoluteRoot, "raw", "sources")); err != nil {
		return nil, fmt.Errorf("architecture source root: %w", err)
	}
	relations, err := loadRelationDefinitions(absoluteRoot)
	if err != nil {
		return nil, err
	}
	requirementLevels, levels, deliveryStates, deliveryValues, err := loadRequirementDeliveryRules(absoluteRoot)
	if err != nil {
		return nil, err
	}
	root = absoluteRoot
	model := &Model{Entities: make(map[string]*Entity), Backlinks: make(map[string][]Backlink), aliases: make(map[string]string), aliasPaths: make(map[string]string), relations: relations, requirementLevels: requirementLevels, implementableLevels: levels, deliveryStates: deliveryStates, deliveryValues: deliveryValues, sourceSnapshots: make(map[string][]byte), root: root}
	sourceBytes := make(map[string][]byte)
	rooted, err := openArchitectureRoot(absoluteRoot)
	if err != nil {
		return nil, fmt.Errorf("open architecture source root: %w", err)
	}
	defer func() { _ = rooted.Close() }()
	var sourceTotalBytes int64
	for _, folder := range []string{"wiki", "raw/sources"} {
		base := filepath.Join(absoluteRoot, filepath.FromSlash(folder))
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
			relative, err := filepath.Rel(root, filePath)
			if err != nil {
				return fmt.Errorf("relative path %s: %w", filePath, err)
			}
			relativeSlash := filepath.ToSlash(relative)
			data, err := readRootedRegularFile(rooted, relativeSlash, &sourceTotalBytes)
			if err != nil {
				return fmt.Errorf("read %s: %w", filePath, err)
			}
			entity, _, _, err := parseModelPage(relativeSlash, data)
			if err != nil {
				return err
			}
			if _, exists := model.Entities[entity.ID]; exists {
				return fmt.Errorf("%s: duplicate id %s", entity.Path, entity.ID)
			}
			model.Entities[entity.ID] = entity
			sourceBytes[entity.ID] = data
			if entity.Type == "functional-requirement" {
				model.sourceSnapshots[entity.ID] = data
			}
			for _, alias := range []string{entity.ID, filepath.Base(strings.TrimSuffix(entity.Path, filepath.Ext(entity.Path))), strings.TrimSuffix(entity.Path, filepath.Ext(entity.Path))} {
				if err := model.addAlias(alias, entity.ID, entity.Path); err != nil {
					return err
				}
			}
			if strings.HasPrefix(folder, "raw/") && entity.Type != "source" {
				return fmt.Errorf("%s: type %q in raw/sources must be source", entity.Path, entity.Type)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("scan architecture source: %w", err)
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
		data := sourceBytes[id]
		_, node, body, err := parseModelPage(entity.Path, data)
		if err != nil {
			return nil, err
		}
		entity.GoalState, entity.Goals, err = relation(node, "goal", model.aliases)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entity.Path, err)
		}
		entity.ParentState, entity.Parents, err = relationAllowScalar(node, "parent", model.aliases)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entity.Path, err)
		}
		entity.SourcesState, entity.Sources, err = relation(node, "sources", model.aliases)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entity.Path, err)
		}
		entity.TypedEdges, err = relationEdges(node, model.relations, model.aliases)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entity.Path, err)
		}
		if !strings.HasPrefix(entity.Path, "raw/sources/") {
			entity.Body = string(body)
			entity.Links = ParseWikiLinks(body)
		}
		for _, targetID := range entity.Goals {
			model.addBacklink(targetID, Backlink{FromID: entity.ID, Kind: "goal"})
		}
		for _, targetID := range entity.Parents {
			model.addBacklink(targetID, Backlink{FromID: entity.ID, Kind: "parent"})
		}
		for _, targetID := range entity.Sources {
			model.addBacklink(targetID, Backlink{FromID: entity.ID, Kind: "sources"})
		}
		for _, edge := range entity.TypedEdges {
			model.addBacklink(edge.TargetID, Backlink{FromID: entity.ID, Kind: edge.Relation})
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

func (model *Model) relationsByName(name string) (relationDefinition, bool) {
	for _, definition := range model.relations {
		if definition.Name == name {
			return definition, true
		}
	}
	return relationDefinition{}, false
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
		if entity.Type != "functional-requirement" && (entity.DeliveryState != ScalarFieldAbsent || entity.DeliveryCheckedState != ScalarFieldAbsent) {
			return fmt.Errorf("%s: delivery fields are only allowed on functional-requirement pages", entity.Path)
		}
		if entity.Type == "functional-requirement" {
			if len(model.requirementLevels) > 0 {
				label := entityLocation(entity)
				if entity.Stereotype == "" {
					return fmt.Errorf("%s: functional requirement needs a stereotype", label)
				}
				levels, exists := model.requirementLevels[entity.Stereotype]
				if !exists {
					return fmt.Errorf("%s: unknown functional-requirement stereotype %s", label, entity.Stereotype)
				}
				if entity.Level == "" {
					return fmt.Errorf("%s: functional requirement requires a level for stereotype %s", label, entity.Stereotype)
				}
				if !slices.Contains(levels, entity.Level) {
					return fmt.Errorf("%s: level %s is not in stereotype %s", label, entity.Level, entity.Stereotype)
				}
			}
			if entity.DeliveryState == ScalarFieldValue {
				if len(model.deliveryValues) == 0 || len(model.deliveryStates) == 0 {
					return fmt.Errorf("%s: delivery metamodel is unavailable for populated delivery records", entity.Path)
				}
				if !slices.Contains(model.deliveryValues, entity.DeliveryRawValue) {
					return fmt.Errorf("%s: invalid delivery state %s", entity.Path, entity.DeliveryRawValue)
				}
				if entity.Stereotype == "" {
					return fmt.Errorf("%s: delivery record requires a functional-requirement stereotype", entity.Path)
				}
				allowedStates, exists := model.deliveryStates[entity.Stereotype]
				if !exists {
					return fmt.Errorf("%s: delivery record uses unknown functional-requirement stereotype %s", entity.Path, entity.Stereotype)
				}
				if len(allowedStates) == 0 {
					allowedStates = model.deliveryValues
				}
				if !slices.Contains(allowedStates, entity.DeliveryRawValue) {
					return fmt.Errorf("%s: delivery %s is not allowed in stereotype %s", entity.Path, entity.DeliveryRawValue, entity.Stereotype)
				}
				if entity.Level == "" {
					return fmt.Errorf("%s: delivery record requires a level for stereotype %s", entity.Path, entity.Stereotype)
				}
				if !slices.Contains(model.requirementLevels[entity.Stereotype], entity.Level) {
					return fmt.Errorf("%s: level %s is not in stereotype %s", entity.Path, entity.Level, entity.Stereotype)
				}
				if !slices.Contains(model.implementableLevels[entity.Stereotype], entity.Level) {
					return fmt.Errorf("%s: delivery is not allowed at %s level %s", entity.Path, entity.Stereotype, entity.Level)
				}
				if entity.DeliveryCheckedState != ScalarFieldValue {
					return fmt.Errorf("%s: delivery requires delivery-checked", entity.Path)
				}
			} else if entity.DeliveryCheckedState == ScalarFieldValue {
				return fmt.Errorf("%s: delivery-checked without delivery", entity.Path)
			}
		}
		if entity.GoalState != RelationAbsent && entity.Type != "functional-requirement" {
			return fmt.Errorf("%s: goal relation is only allowed on functional-requirement pages", entity.Path)
		}
		if entity.GoalState == RelationUnresolved && len(entity.Goals) == 0 {
			return fmt.Errorf("%s: goal relation is not a list of resolvable wiki links", entity.Path)
		}
		if entity.ParentState == RelationUnresolved && len(entity.Parents) == 0 {
			return fmt.Errorf("%s: parent relation is not a list of resolvable wiki links", entity.Path)
		}
		if entity.SourcesState == RelationUnresolved && len(entity.Sources) == 0 {
			return fmt.Errorf("%s: sources relation is not a list of resolvable wiki links", entity.Path)
		}
		parentLimit, parentTypes := parentRelationTargets(entity.Type)
		if len(entity.Parents) > parentLimit {
			if parentLimit == 1 {
				return fmt.Errorf("%s: %s parent relation allows at most one target", entity.Path, entity.Type)
			}
			return fmt.Errorf("%s: %s parent relation does not allow targets", entity.Path, entity.Type)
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
			if _, ok := parentTypes[target.Type]; !ok {
				return fmt.Errorf("%s: parent target %s has type %q, invalid for %q", entity.Path, targetID, target.Type, entity.Type)
			}
			if entity.Type == "domain-term" && target.Stereotype != "sum-type" {
				return fmt.Errorf("%s: parent must resolve to another domain term with stereotype sum-type", entity.Path)
			}
		}
		for _, targetID := range entity.Sources {
			target, ok := model.Entities[targetID]
			if !ok {
				return fmt.Errorf("%s: unresolved source target %s", entity.Path, targetID)
			}
			if target.Type != "source" {
				return fmt.Errorf("%s: source target %s has type %q, want source", entity.Path, targetID, target.Type)
			}
		}
		checkedRelations := make(map[string]bool)
		for _, edge := range entity.TypedEdges {
			target, ok := model.Entities[edge.TargetID]
			if !ok {
				return fmt.Errorf("%s: unresolved %s target %s", entity.Path, edge.Relation, edge.TargetID)
			}
			definition, ok := model.relationsByName(edge.Relation)
			if !ok {
				return fmt.Errorf("%s: relation %s has no metamodel definition", entity.Path, edge.Relation)
			}
			allowed := false
			for _, rule := range definition.Edges {
				if (rule.From == "any" || rule.From == entity.Type) && (rule.To == "any" || rule.To == target.Type) {
					allowed = true
					break
				}
			}
			if !allowed {
				return fmt.Errorf("%s: %s target %s has type %q, disallowed by relation metamodel", entity.Path, edge.Relation, edge.TargetID, target.Type)
			}
			if edge.Relation == "relationships" && target.Stereotype == "" {
				return fmt.Errorf("%s: relationship target must resolve to a structured domain term", entity.Path)
			}
			if edge.Relation == "relationships" && entity.ID == target.ID && edge.Kind == "generalization" {
				return fmt.Errorf("%s: a term cannot generalize itself", entity.Path)
			}
			if checkedRelations[edge.Relation] {
				continue
			}
			checkedRelations[edge.Relation] = true
			maximum := -1
			for _, rule := range definition.Edges {
				if rule.From == "any" || rule.From == entity.Type {
					if limit, ok := relationMaximum(rule.Cardinality); ok && (maximum < 0 || limit < maximum) {
						maximum = limit
					}
				}
			}
			count := 0
			for _, candidate := range entity.TypedEdges {
				if candidate.Relation == edge.Relation {
					count++
				}
			}
			if maximum >= 0 && count > maximum {
				return fmt.Errorf("%s: relation %s allows at most %d targets", entity.Path, edge.Relation, maximum)
			}
		}
		if entity.Type == "functional-requirement" && entity.Stereotype == "use-case" {
			for _, required := range []struct{ relation, field string }{
				{relation: "primary-actor", field: "primary-actor"},
				{relation: "scope-building-block", field: "scope-building-block"},
			} {
				found := false
				for _, edge := range entity.TypedEdges {
					if edge.Relation == required.relation {
						found = true
						break
					}
				}
				if !found {
					return fmt.Errorf("%s: required field %s is missing or empty", entity.Path, required.field)
				}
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
	return model.validateImplementedUseCaseDelivery(ids)
}

// validateImplementedUseCaseDelivery mirrors the source metamodel linter's
// refinement rule: every active refining story must be implemented before a
// use case can be marked implemented. It reads all parent edges directly so
// multi-parent requirements do not depend on a display projection.
func (model *Model) validateImplementedUseCaseDelivery(ids []string) error {
	implementedUseCases := make(map[string]struct{})
	for _, id := range ids {
		entity := model.Entities[id]
		if entity.Type == "functional-requirement" && entity.Stereotype == "use-case" && entity.DeliveryRawValue == "implemented" {
			implementedUseCases[id] = struct{}{}
		}
	}
	if len(implementedUseCases) == 0 {
		return nil
	}
	refinementIndex := model.buildUseCaseRefinementIndex(ids)
	featureSummary := make(map[string]featureDeliverySummary, len(refinementIndex.featureStories))
	for featureID, storyIDs := range refinementIndex.featureStories {
		summary := featureDeliverySummary{hasStories: len(storyIDs) > 0}
		for _, storyID := range storyIDs {
			if model.Entities[storyID].DeliveryRawValue != "implemented" {
				summary.firstOpenStoryID = storyID
				break
			}
		}
		featureSummary[featureID] = summary
	}

	for _, id := range ids {
		useCase := model.Entities[id]
		if _, ok := implementedUseCases[id]; !ok {
			continue
		}
		refinements := refinementIndex.byUseCase[id]
		for _, childID := range refinements.directChildren {
			child := model.Entities[childID]
			if child.Level == "story" {
				if child.DeliveryRawValue != "implemented" {
					return fmt.Errorf("%s: delivery implemented, but refining story %s is %s", useCase.ID, child.ID, deliveryStateLabel(child))
				}
				continue
			}
			summary := featureSummary[childID]
			if !summary.hasStories {
				return fmt.Errorf("%s: delivery implemented, but refining %s has no stories", useCase.ID, child.ID)
			}
			if summary.firstOpenStoryID != "" {
				story := model.Entities[summary.firstOpenStoryID]
				return fmt.Errorf("%s: delivery implemented, but refining story %s is %s", useCase.ID, story.ID, deliveryStateLabel(story))
			}
		}
	}
	return nil
}

type useCaseRefinements struct {
	directChildren []string
	directStories  []string
	features       []string
}

type useCaseRefinementIndex struct {
	byUseCase           map[string]useCaseRefinements
	featureStories      map[string][]string
	directStoryUseCases map[string][]string
	useCasesByFeature   map[string][]string
	featuresByStoryID   map[string][]string
}

type featureDeliverySummary struct {
	hasStories       bool
	firstOpenStoryID string
}

func (index useCaseRefinementIndex) storyIDs(useCaseID string) []string {
	refinement := index.byUseCase[useCaseID]
	storySet := make(map[string]struct{}, len(refinement.directStories))
	for _, storyID := range refinement.directStories {
		storySet[storyID] = struct{}{}
	}
	for _, featureID := range refinement.features {
		for _, storyID := range index.featureStories[featureID] {
			storySet[storyID] = struct{}{}
		}
	}
	result := make([]string, 0, len(storySet))
	for storyID := range storySet {
		result = append(result, storyID)
	}
	sort.Strings(result)
	return result
}

func (index useCaseRefinementIndex) useCaseIDsForStory(storyID string) []string {
	useCases := make(map[string]struct{}, len(index.directStoryUseCases[storyID]))
	for _, useCaseID := range index.directStoryUseCases[storyID] {
		useCases[useCaseID] = struct{}{}
	}
	for _, featureID := range index.featuresByStoryID[storyID] {
		for _, useCaseID := range index.useCasesByFeature[featureID] {
			useCases[useCaseID] = struct{}{}
		}
	}
	result := make([]string, 0, len(useCases))
	for useCaseID := range useCases {
		result = append(result, useCaseID)
	}
	slices.Sort(result)
	return result
}

// RefiningStoryIDs returns active Agile stories linked directly to a use case
// or through one active feature. IDs are deduplicated and sorted.
func (model *Model) RefiningStoryIDs(useCaseID string) ([]string, error) {
	if model == nil {
		return nil, errors.New("architecture model is nil")
	}
	useCase := model.Entities[useCaseID]
	if useCase == nil || useCase.Type != "functional-requirement" || useCase.Stereotype != "use-case" {
		return nil, fmt.Errorf("%s is not a functional requirement use case", useCaseID)
	}
	ids := make([]string, 0, len(model.Entities))
	for id := range model.Entities {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return model.buildUseCaseRefinementIndex(ids).storyIDs(useCaseID), nil
}

// RefiningUseCaseIDs returns active use cases refined by one active Agile story
// directly or through an active feature. IDs are deduplicated and sorted.
func (model *Model) RefiningUseCaseIDs(storyID string) ([]string, error) {
	if model == nil {
		return nil, errors.New("architecture model is nil")
	}
	story := model.Entities[storyID]
	if story == nil || story.Type != "functional-requirement" || story.Stereotype != "agile" || story.Level != "story" || story.Status == "deprecated" {
		return nil, fmt.Errorf("%s is not an active Agile story", storyID)
	}
	ids := make([]string, 0, len(model.Entities))
	for id := range model.Entities {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return model.buildUseCaseRefinementIndex(ids).useCaseIDsForStory(storyID), nil
}

func (model *Model) buildUseCaseRefinementIndex(ids []string) useCaseRefinementIndex {
	index := useCaseRefinementIndex{
		byUseCase:           make(map[string]useCaseRefinements),
		featureStories:      make(map[string][]string),
		directStoryUseCases: make(map[string][]string),
		useCasesByFeature:   make(map[string][]string),
		featuresByStoryID:   make(map[string][]string),
	}
	featureSet := make(map[string]struct{})
	for id, entity := range model.Entities {
		if entity.Type == "functional-requirement" && entity.Stereotype == "use-case" {
			index.byUseCase[id] = useCaseRefinements{}
		}
	}
	for _, id := range ids {
		child := model.Entities[id]
		if child.Type != "functional-requirement" || child.Stereotype != "agile" || child.Status == "deprecated" {
			continue
		}
		for _, parentID := range child.Parents {
			result, isUseCase := index.byUseCase[parentID]
			if !isUseCase {
				continue
			}
			result.directChildren = append(result.directChildren, id)
			if child.Level == "story" {
				result.directStories = append(result.directStories, id)
			} else {
				result.features = append(result.features, id)
				featureSet[id] = struct{}{}
			}
			index.byUseCase[parentID] = result
		}
	}
	for _, id := range ids {
		story := model.Entities[id]
		if story.Type != "functional-requirement" || story.Stereotype != "agile" || story.Status == "deprecated" || story.Level != "story" {
			continue
		}
		for _, parentID := range story.Parents {
			if _, ok := featureSet[parentID]; !ok {
				continue
			}
			index.featureStories[parentID] = append(index.featureStories[parentID], id)
			index.featuresByStoryID[id] = append(index.featuresByStoryID[id], parentID)
		}
	}
	for useCaseID, result := range index.byUseCase {
		slices.Sort(result.directChildren)
		result.directChildren = slices.Compact(result.directChildren)
		slices.Sort(result.directStories)
		result.directStories = slices.Compact(result.directStories)
		slices.Sort(result.features)
		result.features = slices.Compact(result.features)
		index.byUseCase[useCaseID] = result
	}
	for featureID := range index.featureStories {
		slices.Sort(index.featureStories[featureID])
		index.featureStories[featureID] = slices.Compact(index.featureStories[featureID])
	}
	for useCaseID, entity := range model.Entities {
		if entity.Type != "functional-requirement" || entity.Stereotype != "use-case" || entity.Status == "deprecated" {
			continue
		}
		refinements := index.byUseCase[useCaseID]
		for _, storyID := range refinements.directStories {
			index.directStoryUseCases[storyID] = append(index.directStoryUseCases[storyID], useCaseID)
		}
		for _, featureID := range refinements.features {
			index.useCasesByFeature[featureID] = append(index.useCasesByFeature[featureID], useCaseID)
		}
	}
	for storyID := range index.directStoryUseCases {
		slices.Sort(index.directStoryUseCases[storyID])
		index.directStoryUseCases[storyID] = slices.Compact(index.directStoryUseCases[storyID])
	}
	for featureID := range index.useCasesByFeature {
		slices.Sort(index.useCasesByFeature[featureID])
		index.useCasesByFeature[featureID] = slices.Compact(index.useCasesByFeature[featureID])
	}
	for storyID := range index.featuresByStoryID {
		slices.Sort(index.featuresByStoryID[storyID])
		index.featuresByStoryID[storyID] = slices.Compact(index.featuresByStoryID[storyID])
	}
	return index
}

func entityLocation(entity *Entity) string {
	if entity.Path != "" {
		return entity.Path
	}
	return entity.ID
}

func deliveryStateLabel(entity *Entity) string {
	if entity.DeliveryState != ScalarFieldValue || entity.DeliveryRawValue == "" {
		return "without delivery"
	}
	return entity.DeliveryRawValue
}

func parentRelationTargets(entityType string) (int, map[string]struct{}) {
	var limit int
	types := []string{}
	switch entityType {
	case "functional-requirement":
		limit, types = int(^uint(0)>>1), []string{"functional-requirement"}
	case "goal", "domain-term", "deployment-node":
		limit, types = 1, []string{entityType}
	case "building-block":
		limit, types = 1, []string{"building-block", "context"}
	default:
		limit = 0
	}
	targets := make(map[string]struct{}, len(types))
	for _, targetType := range types {
		targets[targetType] = struct{}{}
	}
	return limit, targets
}

func loadRelationDefinitions(root string) (map[string]relationDefinition, error) {
	rooted, err := openArchitectureRoot(root)
	if err != nil {
		return nil, fmt.Errorf("relation metamodel: %w", err)
	}
	defer func() { _ = rooted.Close() }()
	for _, directory := range []string{"_system", "_system/metamodel", "_system/metamodel/relations"} {
		present, err := rootedDirectory(rooted, directory)
		if err != nil {
			return nil, fmt.Errorf("relation metamodel: %w", err)
		}
		if !present {
			return map[string]relationDefinition{}, nil
		}
	}
	definitions := make(map[string]relationDefinition)
	names := make(map[string]string)
	base := "_system/metamodel/relations"
	totalBytes := int64(0)
	entries, err := rootedDirectoryEntries(rooted, base, maxMetamodelFiles)
	if err != nil {
		return nil, fmt.Errorf("enumerate relation metamodel: %w", err)
	}
	for _, entry := range entries {
		relative := filepath.ToSlash(filepath.Join(base, entry.Name()))
		info, err := rooted.Lstat(relative)
		if err != nil {
			return nil, fmt.Errorf("stat relation definition %s: %w", relative, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s: symlink entries are not allowed in the relation metamodel", relative)
		}
		if entry.IsDir() {
			return nil, fmt.Errorf("%s: nested relation metamodel directories are not allowed", relative)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: relation metamodel input must be a regular file", relative)
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
			continue
		}
		data, err := readRootedRegularFile(rooted, relative, &totalBytes)
		if err != nil {
			return nil, fmt.Errorf("read relation definition %s: %w", relative, err)
		}
		frontmatter, _, ok := splitFrontmatter(data)
		if !ok {
			return nil, fmt.Errorf("%s: relation definition is missing YAML frontmatter", relative)
		}
		var definition relationDefinition
		if err := yaml.Unmarshal(frontmatter, &definition); err != nil {
			return nil, fmt.Errorf("%s: decode relation definition: %w", relative, err)
		}
		if definition.Name == "" || definition.Field == "" || len(definition.Edges) == 0 {
			return nil, fmt.Errorf("%s: relation definition needs name, field, and edges", relative)
		}
		if existing, exists := names[definition.Name]; exists {
			return nil, fmt.Errorf("%s: duplicate relation name %q also defined in %s", relative, definition.Name, existing)
		}
		if _, exists := definitions[definition.Field]; exists {
			return nil, fmt.Errorf("%s: duplicate relation field %q", relative, definition.Field)
		}
		for _, rule := range definition.Edges {
			if rule.From == "" || rule.To == "" {
				return nil, fmt.Errorf("%s: relation edge needs from and to types", relative)
			}
			if _, ok := relationMaximum(rule.Cardinality); !ok && rule.Cardinality != "0..*" {
				return nil, fmt.Errorf("%s: invalid relation cardinality %q", relative, rule.Cardinality)
			}
		}
		names[definition.Name] = relative
		definitions[definition.Field] = definition
	}
	return definitions, nil
}

func relationEdges(document *yaml.Node, definitions map[string]relationDefinition, aliases map[string]string) ([]TypedEdge, error) {
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, nil
	}
	fields := document.Content[0]
	edges := make([]TypedEdge, 0)
	fieldNames := make([]string, 0, len(definitions))
	for field := range definitions {
		fieldNames = append(fieldNames, field)
	}
	sort.Strings(fieldNames)
	for _, fieldName := range fieldNames {
		definition := definitions[fieldName]
		if definition.Field == "goal" || definition.Field == "parent" || definition.Field == "sources" {
			continue
		}
		var value *yaml.Node
		for i := 0; i+1 < len(fields.Content); i += 2 {
			if fields.Content[i].Value == definition.Field {
				value = fields.Content[i+1]
				break
			}
		}
		if value == nil || value.Tag == "!!null" {
			continue
		}
		if err := validateStructuredRelation(definition.Name, value); err != nil {
			return nil, fmt.Errorf("%s: %w", definition.Field, err)
		}
		var collect func(*yaml.Node, string) error
		collect = func(node *yaml.Node, edgeKind string) error {
			switch node.Kind {
			case yaml.ScalarNode:
				if node.Tag == "!!null" {
					return nil
				}
				if node.Tag != "!!str" {
					return fmt.Errorf("%s relation value must be a wiki link string", definition.Field)
				}
				match := relationWikiLinkPattern.FindStringSubmatch(node.Value)
				if len(match) != 2 {
					if definition.Field == "raised-by" && strings.TrimSpace(node.Value) == "agent" {
						return nil
					}
					return fmt.Errorf("%s relation value must be a wiki link", definition.Field)
				}
				target := strings.TrimSpace(strings.SplitN(match[1], "|", 2)[0])
				target = strings.SplitN(target, "#", 2)[0]
				if target == "" {
					return fmt.Errorf("%s relation has an empty target", definition.Field)
				}
				if id, ok := aliases[target]; ok {
					target = id
				}
				edges = append(edges, TypedEdge{Relation: definition.Name, TargetID: target, Kind: edgeKind})
				return nil
			case yaml.SequenceNode:
				for _, child := range node.Content {
					if err := collect(child, edgeKind); err != nil {
						return err
					}
				}
				return nil
			case yaml.MappingNode:
				kind := edgeKind
				for i := 0; i+1 < len(node.Content); i += 2 {
					if node.Content[i].Value == "kind" && node.Content[i+1].Kind == yaml.ScalarNode {
						kind = node.Content[i+1].Value
					}
				}
				for i := 0; i+1 < len(node.Content); i += 2 {
					key := node.Content[i].Value
					if key != "from" && key != "to" {
						continue
					}
					if err := collect(node.Content[i+1], kind); err != nil {
						return err
					}
				}
				return nil
			default:
				return fmt.Errorf("%s relation has an invalid YAML shape", definition.Field)
			}
		}
		if err := collect(value, ""); err != nil {
			return nil, err
		}
	}
	return edges, nil
}

func validateStructuredRelation(name string, node *yaml.Node) error {
	if name != "steps" && name != "connects" && name != "relationships" {
		return nil
	}
	if node.Kind != yaml.SequenceNode {
		return fmt.Errorf("%s relation must be a sequence of structured entries", name)
	}
	for index, entry := range node.Content {
		if entry.Kind != yaml.MappingNode {
			return fmt.Errorf("%s entry %d must be a mapping", name, index+1)
		}
		values := make(map[string]*yaml.Node)
		for i := 0; i+1 < len(entry.Content); i += 2 {
			values[entry.Content[i].Value] = entry.Content[i+1]
		}
		required := []string{"to"}
		switch name {
		case "steps":
			required = []string{"from", "to", "message"}
		case "relationships":
			required = []string{"to", "kind"}
		}
		for _, key := range required {
			if values[key] == nil || values[key].Tag == "!!null" || values[key].Value == "" {
				return fmt.Errorf("%s entry %d requires non-empty %s", name, index+1, key)
			}
		}
		for _, key := range []string{"from", "to"} {
			if value := values[key]; value != nil {
				if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || len(relationWikiLinkPattern.FindStringSubmatch(value.Value)) != 2 {
					return fmt.Errorf("%s entry %d %s must be a wiki link", name, index+1, key)
				}
			}
		}
		if name == "steps" && values["message"].Tag != "!!str" {
			return fmt.Errorf("steps entry %d message must be a string", index+1)
		}
		if name == "relationships" {
			if values["kind"].Kind != yaml.ScalarNode || values["kind"].Tag != "!!str" {
				return fmt.Errorf("relationships entry %d kind must be a string", index+1)
			}
			switch values["kind"].Value {
			case "association", "aggregation", "composition", "generalization":
			default:
				return fmt.Errorf("relationships entry %d kind %q is invalid", index+1, values["kind"].Value)
			}
		}
	}
	return nil
}

func relationMaximum(cardinality string) (int, bool) {
	if cardinality == "1" {
		return 1, true
	}
	if after, ok := strings.CutPrefix(cardinality, "0.."); ok {
		maximum := after
		if maximum == "*" {
			return 0, false
		}
		value, err := strconv.Atoi(maximum)
		return value, err == nil
	}
	return 0, false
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
	scalarField := func(key string) (ScalarFieldState, string, string, error) {
		node, exists := value(key)
		if !exists {
			return ScalarFieldAbsent, "", "", nil
		}
		if node.Tag == "!!null" {
			return ScalarFieldNull, node.Tag, node.Value, nil
		}
		if node.Kind != yaml.ScalarNode {
			return ScalarFieldAbsent, "", "", fmt.Errorf("%s must be a scalar or null", key)
		}
		if key == "delivery" && node.Tag != "!!str" {
			return ScalarFieldAbsent, "", "", errors.New("delivery must be a string or null")
		}
		if key == "delivery-checked" {
			if node.Tag != "!!str" && node.Tag != "!!timestamp" {
				return ScalarFieldAbsent, "", "", errors.New("delivery-checked must be an ISO 8601 timestamp or null")
			}
			if _, err := time.Parse(time.RFC3339Nano, node.Value); err != nil {
				return ScalarFieldAbsent, "", "", errors.New("delivery-checked must be an ISO 8601 timestamp with time and timezone")
			}
		}
		return ScalarFieldValue, node.Tag, node.Value, nil
	}
	deliveryState, deliveryTag, deliveryRawValue, err := scalarField("delivery")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	deliveryCheckedState, deliveryCheckedTag, deliveryCheckedRawValue, err := scalarField("delivery-checked")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	entity := &Entity{
		ID: text("id"), Type: text("type"), Title: text("title"), Status: text("status"),
		Stereotype: text("stereotype"), Level: text("level"), Delivery: text("delivery"),
		DeliveryChecked: text("delivery-checked"), DeliveryState: deliveryState,
		DeliveryCheckedState: deliveryCheckedState, DeliveryTag: deliveryTag,
		DeliveryRawValue: deliveryRawValue, DeliveryCheckedTag: deliveryCheckedTag,
		DeliveryCheckedRawValue: deliveryCheckedRawValue, Path: name,
	}
	if aliases, exists := value("aliases"); exists {
		entity.Aliases = scalarTexts(aliases)
	}
	if entity.Type == "functional-requirement" {
		entity.PlanningPriority = text("priority")
		entity.PlanningLane = text("lane")
		entity.PlanningOrder = 9999
		if order, err := strconv.Atoi(text("order")); err == nil {
			entity.PlanningOrder = order
		}
	}
	entity.Created, entity.Updated = text("created"), text("updated")
	switch entity.Type {
	case "decision-record":
		entity.Decided = text("decided")
	case "issue":
		entity.Kind, entity.Severity = text("kind"), text("severity")
	}
	switch entity.Type {
	case "constraint", "crosscutting-concept", "issue":
		entity.Category = text("category")
	}
	switch entity.Type {
	case "solution-strategy", "building-block", "crosscutting-concept", "deployment-node", "runtime-scenario":
		entity.DesignState = text("state")
	}
	if entity.Type == "crosscutting-concept" {
		if appliesTo, exists := value("applies-to"); exists && appliesTo.Kind == yaml.SequenceNode {
			entity.AppliesToWholeSystem = len(appliesTo.Content) == 0
		}
	}
	if entity.Type == "building-block" {
		entity.CodeLocation = text("location")
	}
	switch entity.Type {
	case "roadmap-entry":
		var entry RoadmapFields
		if err := fields.Decode(&entry); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: decode roadmap entry: %w", name, err)
		}
		entity.Roadmap = &entry
	case "stakeholder":
		var stakeholder StakeholderFields
		if err := fields.Decode(&stakeholder); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: decode stakeholder: %w", name, err)
		}
		entity.Stakeholder = &stakeholder
	case "external-interface":
		var external ExternalInterfaceFields
		if err := fields.Decode(&external); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: decode external interface: %w", name, err)
		}
		entity.ExternalInterface = &external
	case "domain-term":
		var term DomainTermFields
		if err := fields.Decode(&term); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: decode domain term: %w", name, err)
		}
		entity.Terminology = &term
	case "runtime-scenario":
		var scenario struct {
			Steps []RuntimeStep `yaml:"steps"`
		}
		if err := fields.Decode(&scenario); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: decode runtime scenario: %w", name, err)
		}
		entity.RuntimeSteps = scenario.Steps
	case "deployment-node":
		var deployment DeploymentFields
		if err := fields.Decode(&deployment); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: decode deployment node: %w", name, err)
		}
		entity.Deployment = &deployment
	}
	if entity.Type == "quality-requirement" {
		var quality QualityRequirementFields
		if err := fields.Decode(&quality); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: decode quality requirement metadata: %w", name, err)
		}
		entity.Quality = &quality
	}
	if node, exists := value("local-authoring"); exists {
		if node.Kind != yaml.ScalarNode || node.Tag != "!!bool" {
			return nil, nil, nil, fmt.Errorf("%s: local-authoring must be a boolean", name)
		}
		entity.LocalAuthoring = node.Value == "true"
	}
	if entity.ID == "" {
		return nil, nil, nil, fmt.Errorf("%s: missing id", name)
	}
	if entity.Type == "" {
		return nil, nil, nil, fmt.Errorf("%s: missing type", name)
	}
	return entity, &document, body, nil
}

// scalarTexts returns the texts of a scalar or of the scalars in a sequence.
func scalarTexts(node *yaml.Node) []string {
	items := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		items = node.Content
	}
	var texts []string
	for _, item := range items {
		if item.Kind == yaml.ScalarNode && item.Tag != "!!null" && item.Value != "" {
			texts = append(texts, item.Value)
		}
	}
	return texts
}

func rejectDuplicateYAMLKeys(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		seen := make(map[string]struct{}, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode {
				return errors.New("frontmatter mapping keys must be scalars")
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
	return relationValues(document, key, aliases, false)
}

func relationAllowScalar(document *yaml.Node, key string, aliases map[string]string) (RelationState, []string, error) {
	return relationValues(document, key, aliases, true)
}

func relationValues(document *yaml.Node, key string, aliases map[string]string, allowScalar bool) (RelationState, []string, error) {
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
	if allowScalar && node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		node = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{node}}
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
