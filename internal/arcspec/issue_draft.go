// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

const maxIssueDraftBytes = 60 * 1024

// IssueDraftInput contains noninteractive issue body content and typed trace data.
type IssueDraftInput struct {
	Kind      string
	Title     string
	Sections  map[string]string
	TraceJSON string
}

// IssueDraft is a read-only preview. Creating a GitHub issue is a separate command.
type IssueDraft struct {
	Kind  string
	Title string
	Body  string
	Trace IssueTracePayload
}

type issueTemplateCatalog struct {
	SchemaVersion int                          `yaml:"schemaVersion"`
	TraceSchema   string                       `yaml:"traceSchema"`
	IssueKinds    map[string]issueKindTemplate `yaml:"issueKinds"`
	Criteria      struct {
		Fields         []string `yaml:"fields"`
		IDPattern      string   `yaml:"idPattern"`
		RequireUnique  bool     `yaml:"requireUniqueIDs"`
		PreserveScope  bool     `yaml:"preserveIssueScope"`
		RequireCurrent bool     `yaml:"passingRequiresCurrentEvidence"`
	} `yaml:"acceptanceCriteria"`
	Rendering struct {
		TitleExplicitInput  bool     `yaml:"titleIsExplicitInput"`
		SectionsFromOrder   bool     `yaml:"bodySectionsComeFromSectionOrder"`
		TraceBlock          bool     `yaml:"tracePayloadIsManagedBlock"`
		Markers             []string `yaml:"hiddenTraceBlockMarkers"`
		EscapeTitleAndTrace bool     `yaml:"escapeUntrustedTitleAndTraceValues"`
		IncludeEmpty        bool     `yaml:"includeEmptyOptionalSections"`
	} `yaml:"rendering"`
}

type issueKindTemplate struct {
	Description   string   `yaml:"description"`
	Required      []string `yaml:"requiredSections"`
	Order         []string `yaml:"sectionOrder"`
	RequiredTrace []string `yaml:"requiredTrace"`
	AllowedTrace  []string `yaml:"allowedTrace"`
}

// IssueTracePayload is the compact typed trace metadata embedded in issue bodies.
type IssueTracePayload struct {
	SchemaVersion int              `json:"schemaVersion"`
	Kind          string           `json:"kind"`
	Trace         IssueTraceFields `json:"trace"`
}

type IssueTraceFields struct {
	Goals                  []string `json:"goals,omitempty"`
	FunctionalRequirements []string `json:"functionalRequirements,omitempty"`
	QualityRequirements    []string `json:"qualityRequirements,omitempty"`
	Constraints            []string `json:"constraints,omitempty"`
	Strategies             []string `json:"strategies,omitempty"`
	DecisionRecords        []string `json:"decisionRecords,omitempty"`
	AcceptanceScenarios    []string `json:"acceptanceScenarios,omitempty"`
	DependsOnIssues        []int    `json:"dependsOnIssues,omitempty"`
	ParentIssue            *int     `json:"parentIssue,omitempty"`
}

var acceptanceInputPattern = regexp.MustCompile(`^\s*(AC-[A-Za-z0-9][A-Za-z0-9._-]{0,61})\s*:\s*(\S.*)$`)

// RenderIssueDraft validates and renders an issue body without contacting GitHub.
func RenderIssueDraft(catalogPath string, model *Model, input IssueDraftInput) (IssueDraft, error) {
	if model == nil {
		return IssueDraft{}, errors.New("architecture model is required")
	}
	if err := model.Validate(); err != nil {
		return IssueDraft{}, fmt.Errorf("validate architecture model: %w", err)
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || strings.IndexFunc(title, unicode.IsControl) >= 0 || strings.Contains(title, "{{") || strings.Contains(title, "}}") {
		return IssueDraft{}, errors.New("title must be a non-empty single line without Hugo shortcode delimiters")
	}
	catalog, err := loadIssueTemplateCatalog(catalogPath)
	if err != nil {
		return IssueDraft{}, err
	}
	kind, exists := catalog.IssueKinds[input.Kind]
	if !exists {
		return IssueDraft{}, fmt.Errorf("unsupported issue kind %q", input.Kind)
	}
	budget := len(title) + 128
	for section := range input.Sections {
		if !containsString(kind.Order, section) || section == "traceability" {
			return IssueDraft{}, fmt.Errorf("unknown or managed section %q for %s", section, input.Kind)
		}
		if strings.Contains(input.Sections[section], "<!-- robotelos-backlog:v1:") || strings.Contains(input.Sections[section], "<!-- robotelos-arc:create:v1:") {
			return IssueDraft{}, fmt.Errorf("section %s contains a managed trace marker", section)
		}
		if strings.IndexFunc(input.Sections[section], func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) >= 0 {
			return IssueDraft{}, fmt.Errorf("section %s contains a control character", section)
		}
		if len(input.Sections[section]) > maxIssueDraftBytes {
			return IssueDraft{}, fmt.Errorf("section %s exceeds %d bytes", section, maxIssueDraftBytes)
		}
		budget += len(input.Sections[section])
		if budget > maxIssueDraftBytes {
			return IssueDraft{}, fmt.Errorf("issue content exceeds %d bytes", maxIssueDraftBytes)
		}
	}
	if err := requireIssueSections(input.Kind, kind, input.Sections); err != nil {
		return IssueDraft{}, err
	}
	trace, schemaInput, err := parseIssueTrace(input.TraceJSON, input.Kind)
	if err != nil {
		return IssueDraft{}, err
	}
	if err := validateIssueTraceSchema(filepath.Dir(catalogPath), catalog.TraceSchema, schemaInput); err != nil {
		return IssueDraft{}, err
	}
	if err := validateIssueTrace(&trace, kind, model, catalogPath); err != nil {
		return IssueDraft{}, err
	}
	if err := validateIssueCriteria(input.Sections["acceptanceCriteria"], catalog.Criteria.IDPattern, catalog.Criteria.RequireUnique); err != nil {
		return IssueDraft{}, err
	}
	traceBytes, err := json.Marshal(trace)
	if err != nil {
		return IssueDraft{}, fmt.Errorf("encode issue trace payload: %w", err)
	}
	var body strings.Builder
	fmt.Fprintf(&body, "# %s\n", markdownHeading(title))
	for _, section := range kind.Order {
		if section == "traceability" {
			body.WriteString("\n## Traceability\n\n")
			body.WriteString("<!-- robotelos-backlog:v1:begin -->\n")
			body.Write(traceBytes)
			body.WriteString("\n<!-- robotelos-backlog:v1:end -->\n")
			continue
		}
		value, present := input.Sections[section]
		if !present || strings.TrimSpace(value) == "" {
			continue
		}
		if section == "acceptanceCriteria" {
			value = renderIssueCriteria(value)
		}
		fmt.Fprintf(&body, "\n## %s\n\n%s\n", headingName(section), strings.TrimSpace(value))
	}
	if body.Len() > maxIssueDraftBytes {
		return IssueDraft{}, fmt.Errorf("rendered issue body exceeds %d bytes", maxIssueDraftBytes)
	}
	return IssueDraft{Kind: input.Kind, Title: title, Body: body.String(), Trace: trace}, nil
}

// requireIssueSections names every missing section at once, so that one retry is enough.
func requireIssueSections(name string, kind issueKindTemplate, sections map[string]string) error {
	var missing []string
	for _, section := range kind.Required {
		if strings.TrimSpace(sections[section]) == "" {
			missing = append(missing, section)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	message := fmt.Sprintf("required sections of %s are missing: %s; pass each as --section name=text", name, strings.Join(missing, ", "))
	if len(kind.RequiredTrace) > 0 {
		message += fmt.Sprintf(" (%s also needs --trace with %s)", name, strings.Join(kind.RequiredTrace, ", "))
	}
	return errors.New(message)
}

func loadIssueTemplateCatalog(catalogPath string) (issueTemplateCatalog, error) {
	file, err := openRegularFileNoSymlinks(catalogPath)
	if err != nil {
		return issueTemplateCatalog{}, fmt.Errorf("open issue template catalog: %w", err)
	}
	var catalog issueTemplateCatalog
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	decodeErr := decoder.Decode(&catalog)
	closeErr := file.Close()
	if closeErr != nil {
		return issueTemplateCatalog{}, fmt.Errorf("close issue template catalog: %w", closeErr)
	}
	if decodeErr != nil {
		return issueTemplateCatalog{}, fmt.Errorf("decode issue template catalog: %w", decodeErr)
	}
	if catalog.SchemaVersion != 1 || catalog.TraceSchema == "" || !catalog.Rendering.TraceBlock || !catalog.Rendering.TitleExplicitInput || !catalog.Rendering.SectionsFromOrder || !catalog.Rendering.EscapeTitleAndTrace || catalog.Rendering.IncludeEmpty || catalog.Criteria.IDPattern == "" || len(catalog.Criteria.Fields) != 2 || catalog.Criteria.Fields[0] != "id" || catalog.Criteria.Fields[1] != "text" || !catalog.Criteria.RequireUnique || !catalog.Criteria.PreserveScope || !catalog.Criteria.RequireCurrent || len(catalog.Rendering.Markers) != 2 || catalog.Rendering.Markers[0] != "<!-- robotelos-backlog:v1:begin -->" || catalog.Rendering.Markers[1] != "<!-- robotelos-backlog:v1:end -->" {
		return issueTemplateCatalog{}, errors.New("issue template catalog has unsupported or incomplete versioned contracts")
	}
	if err := validateIssueTemplateCatalog(catalog); err != nil {
		return issueTemplateCatalog{}, err
	}
	return catalog, nil
}

func validateIssueTemplateCatalog(catalog issueTemplateCatalog) error {
	validKinds := map[string]bool{"epic": true, "feature": true, "story": true, "task": true, "bug": true, "spike": true, "e2e-scenario": true}
	validSections := map[string]bool{
		"outcome": true, "why": true, "scope": true, "nonGoals": true, "acceptanceCriteria": true, "traceability": true, "risks": true,
		"userStory": true, "context": true, "dependencies": true, "objective": true, "work": true, "verification": true,
		"observed": true, "expected": true, "reproduction": true, "environment": true, "question": true, "timebox": true,
		"decisionOutput": true, "options": true, "scenarioId": true, "journey": true, "fixture": true, "assertions": true,
		"negativeCases": true, "evidencePolicy": true,
	}
	validTrace := map[string]bool{"goals": true, "functionalRequirements": true, "qualityRequirements": true, "constraints": true, "strategies": true, "decisionRecords": true, "acceptanceScenarios": true, "dependsOnIssues": true, "parentIssue": true}
	if len(catalog.IssueKinds) != len(validKinds) {
		return errors.New("issue template catalog must define exactly seven issue kinds")
	}
	for kindName, kind := range catalog.IssueKinds {
		if !validKinds[kindName] || strings.TrimSpace(kind.Description) == "" {
			return fmt.Errorf("issue template catalog has an unknown or undescribed kind %q", kindName)
		}
		if len(kind.Order) == 0 {
			return fmt.Errorf("issue kind %s has no section order", kindName)
		}
		if len(kind.Required) == 0 {
			return fmt.Errorf("issue kind %s has no required sections", kindName)
		}
		order := make(map[string]bool, len(kind.Order))
		traceabilityCount := 0
		for _, section := range kind.Order {
			if !validSections[section] {
				return fmt.Errorf("issue kind %s has unknown section %q", kindName, section)
			}
			if order[section] {
				return fmt.Errorf("issue kind %s repeats section %s", kindName, section)
			}
			order[section] = true
			if section == "traceability" {
				traceabilityCount++
			}
		}
		if traceabilityCount != 1 {
			return fmt.Errorf("issue kind %s must have exactly one traceability section", kindName)
		}
		required := make(map[string]bool, len(kind.Required))
		for _, section := range kind.Required {
			if section == "traceability" || !order[section] || required[section] {
				return fmt.Errorf("issue kind %s has a missing, managed, or duplicate required section %q", kindName, section)
			}
			required[section] = true
		}
		allowedTrace := make(map[string]bool, len(kind.AllowedTrace))
		for _, field := range kind.AllowedTrace {
			if !validTrace[field] || allowedTrace[field] {
				return fmt.Errorf("issue kind %s has an unknown or duplicate trace field %q", kindName, field)
			}
			allowedTrace[field] = true
		}
		requiredTrace := make(map[string]bool, len(kind.RequiredTrace))
		for _, field := range kind.RequiredTrace {
			if !validTrace[field] || !allowedTrace[field] || requiredTrace[field] {
				return fmt.Errorf("issue kind %s has an invalid or duplicate required trace field %q", kindName, field)
			}
			requiredTrace[field] = true
		}
	}
	return nil
}

func validateIssueTraceSchema(catalogDirectory, schemaName string, payload []byte) error {
	schema, err := loadIssueTraceSchema(catalogDirectory, schemaName)
	if err != nil {
		return err
	}
	return validateIssueTraceAgainstSchema(schema, payload)
}

func loadIssueTraceSchema(catalogDirectory, schemaName string) (*jsonschema.Schema, error) {
	if !filepath.IsLocal(schemaName) || filepath.Base(schemaName) != schemaName {
		return nil, errors.New("trace schema path must be a local file name")
	}
	schemaPath := filepath.Join(catalogDirectory, schemaName)
	file, err := openRegularFileNoSymlinks(schemaPath)
	if err != nil {
		return nil, fmt.Errorf("open trace payload schema: %w", err)
	}
	const maxSchemaBytes = 1 << 20
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("stat trace payload schema: %w", err)
	}
	if info.Size() > maxSchemaBytes {
		_ = file.Close()
		return nil, fmt.Errorf("trace payload schema exceeds %d bytes", maxSchemaBytes)
	}
	schemaBytes, err := io.ReadAll(io.LimitReader(file, maxSchemaBytes+1))
	closeErr := file.Close()
	if err != nil {
		return nil, fmt.Errorf("read trace payload schema: %w", err)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close trace payload schema: %w", closeErr)
	}
	if len(schemaBytes) > maxSchemaBytes {
		return nil, fmt.Errorf("trace payload schema exceeds %d bytes", maxSchemaBytes)
	}
	var document map[string]any
	if err := json.Unmarshal(schemaBytes, &document); err != nil {
		return nil, fmt.Errorf("decode trace payload schema: %w", err)
	}
	if err := requireLocalSchemaReferences(document); err != nil {
		return nil, err
	}
	schemaID, ok := document["$id"].(string)
	if !ok || schemaID == "" {
		return nil, errors.New("trace payload schema has no $id")
	}
	compiler := newLocalSchemaCompiler()
	if err := compiler.AddResource(schemaID, document); err != nil {
		return nil, fmt.Errorf("register trace payload schema: %w", err)
	}
	schema, err := compiler.Compile(schemaID)
	if err != nil {
		return nil, fmt.Errorf("compile trace payload schema: %w", err)
	}
	return schema, nil
}

type denyExternalSchemaLoader struct{}

func (denyExternalSchemaLoader) Load(reference string) (any, error) {
	return nil, fmt.Errorf("external schema resource %q is not registered", reference)
}

func newLocalSchemaCompiler() *jsonschema.Compiler {
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(denyExternalSchemaLoader{})
	return compiler
}

func validateIssueTraceAgainstSchema(schema *jsonschema.Schema, payload []byte) error {
	var value any
	if err := json.Unmarshal(payload, &value); err != nil {
		return fmt.Errorf("decode normalized trace payload: %w", err)
	}
	if err := schema.Validate(value); err != nil {
		return fmt.Errorf("trace payload does not match schema: %w", err)
	}
	return nil
}

func parseIssueTrace(raw, kind string) (IssueTracePayload, []byte, error) {
	if strings.TrimSpace(raw) == "" {
		payload := IssueTracePayload{SchemaVersion: 1, Kind: kind, Trace: IssueTraceFields{}}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return IssueTracePayload{}, nil, fmt.Errorf("encode issue trace payload: %w", err)
		}
		return payload, encoded, nil
	}
	if len(raw) > maxIssueDraftBytes {
		return IssueTracePayload{}, nil, fmt.Errorf("trace JSON exceeds %d bytes", maxIssueDraftBytes)
	}
	if err := rejectDuplicateJSONKeys([]byte(raw)); err != nil {
		return IssueTracePayload{}, nil, err
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var payload IssueTracePayload
	if err := decoder.Decode(&payload); err != nil {
		return IssueTracePayload{}, nil, fmt.Errorf("decode issue trace JSON: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return IssueTracePayload{}, nil, errors.New("trace JSON must contain exactly one value")
	}
	if payload.SchemaVersion != 1 || payload.Kind != kind {
		return IssueTracePayload{}, nil, fmt.Errorf("trace schema version and kind must match issue kind %s", kind)
	}
	return payload, []byte(raw), nil
}

func rejectDuplicateJSONKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var parseValue func() error
	parseValue = func() error {
		token, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("read JSON token: %w", err)
		}
		delimiter, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delimiter {
		case '{':
			seen := make(map[string]bool)
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return fmt.Errorf("read JSON object key: %w", err)
				}
				key, ok := keyToken.(string)
				if !ok {
					return errors.New("trace JSON object has a non-string key")
				}
				if seen[key] {
					return fmt.Errorf("trace JSON contains duplicate object key %q", key)
				}
				seen[key] = true
				if err := parseValue(); err != nil {
					return err
				}
			}
			if _, err := decoder.Token(); err != nil {
				return fmt.Errorf("read JSON object end: %w", err)
			}
			return nil
		case '[':
			for decoder.More() {
				if err := parseValue(); err != nil {
					return err
				}
			}
			if _, err := decoder.Token(); err != nil {
				return fmt.Errorf("read JSON array end: %w", err)
			}
			return nil
		default:
			return errors.New("trace JSON has an unexpected closing delimiter")
		}
	}
	if err := parseValue(); err != nil {
		return fmt.Errorf("validate trace JSON keys: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("trace JSON must contain exactly one value")
	}
	return nil
}

func requireLocalSchemaReferences(value any) error {
	switch current := value.(type) {
	case map[string]any:
		for key, child := range current {
			if key == "$ref" {
				reference, ok := child.(string)
				if !ok || !strings.HasPrefix(reference, "#") {
					return errors.New("trace schema may only use local references")
				}
			}
			if err := requireLocalSchemaReferences(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range current {
			if err := requireLocalSchemaReferences(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateIssueTrace(payload *IssueTracePayload, kind issueKindTemplate, model *Model, catalogPath string) error {
	allowed := make(map[string]bool, len(kind.AllowedTrace))
	for _, field := range kind.AllowedTrace {
		allowed[field] = true
	}
	values := map[string][]string{
		"goals": payload.Trace.Goals, "functionalRequirements": payload.Trace.FunctionalRequirements,
		"qualityRequirements": payload.Trace.QualityRequirements, "constraints": payload.Trace.Constraints,
		"strategies": payload.Trace.Strategies, "decisionRecords": payload.Trace.DecisionRecords,
		"acceptanceScenarios": payload.Trace.AcceptanceScenarios,
	}
	for field, ids := range values {
		if len(ids) == 0 {
			continue
		}
		if !allowed[field] {
			return fmt.Errorf("trace field %s is not allowed for %s", field, payload.Kind)
		}
		prefix, entityType, pattern := issueTraceIDContract(field)
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if !pattern.MatchString(id) {
				return fmt.Errorf("trace ID %q has the wrong type for %s", id, field)
			}
			if seen[id] {
				return fmt.Errorf("duplicate trace ID %s", id)
			}
			seen[id] = true
			if field == "acceptanceScenarios" {
				if !modelHasAcceptanceScenario(model, id) {
					return fmt.Errorf("unresolved acceptance scenario %s", id)
				}
				continue
			}
			if field == "decisionRecords" {
				if strings.HasPrefix(id, "ADR-MA-00") {
					continue // permanent aliases are accepted without renumbering.
				}
				if strings.HasPrefix(id, "ADR-") {
					if err := resolveNumberedADR(catalogPath, id); err != nil {
						return err
					}
					continue
				}
			}
			entity, exists := model.Entities[id]
			if !exists {
				return fmt.Errorf("unresolved %s trace ID %s", field, id)
			}
			if entity.Type != entityType || prefix != "" && !strings.HasPrefix(id, prefix+"-") {
				return fmt.Errorf("trace ID %s resolves to type %s, want %s", id, entity.Type, entityType)
			}
		}
		sort.Strings(ids)
	}
	issueNumbers := map[string][]int{"dependsOnIssues": payload.Trace.DependsOnIssues}
	for field, numbers := range issueNumbers {
		if len(numbers) > 0 && !allowed[field] {
			return fmt.Errorf("trace field %s is not allowed for %s", field, payload.Kind)
		}
		seen := make(map[int]bool, len(numbers))
		for _, number := range numbers {
			if number < 1 || seen[number] {
				return fmt.Errorf("%s must contain unique positive issue numbers", field)
			}
			seen[number] = true
		}
		sort.Ints(numbers)
	}
	if payload.Trace.ParentIssue != nil {
		if !allowed["parentIssue"] {
			return fmt.Errorf("trace field parentIssue is not allowed for %s", payload.Kind)
		}
		if *payload.Trace.ParentIssue < 1 {
			return errors.New("parentIssue must be positive")
		}
	}
	for _, field := range kind.RequiredTrace {
		if !traceFieldPresent(payload.Trace, field) {
			return fmt.Errorf("issue kind %s requires trace field %s", payload.Kind, field)
		}
	}
	return nil
}

func modelHasAcceptanceScenario(model *Model, id string) bool {
	registry, exists := model.Entities["FR-136"]
	if !exists || registry.Type != "functional-requirement" {
		return false
	}
	rowPattern := regexp.MustCompile(`^\s*\|\s*\[(` + regexp.QuoteMeta(id) + `):[^\]]+\]\(https://github\.com/robotelos/robotelos/issues/[1-9][0-9]*\)\s*\|`)
	for line := range strings.SplitSeq(registry.Body, "\n") {
		if rowPattern.MatchString(line) {
			return true
		}
	}
	return false
}

func resolveNumberedADR(catalogPath, id string) error {
	number, err := strconv.Atoi(strings.TrimPrefix(id, "ADR-"))
	if err != nil || number < 1 || number > 9999 {
		return fmt.Errorf("invalid numbered ADR ID %s", id)
	}
	repositoryRoot := filepath.Clean(filepath.Join(filepath.Dir(catalogPath), "..", "..", ".."))
	adrDirectory := filepath.Join(repositoryRoot, "docs", "adr")
	if err := rejectSymlinkAncestors(adrDirectory); err != nil {
		return fmt.Errorf("ADR registry path: %w", err)
	}
	if err := requireRealDirectory(adrDirectory); err != nil {
		return fmt.Errorf("ADR registry: %w", err)
	}
	pattern := filepath.Join(adrDirectory, fmt.Sprintf("%04d-*.md", number))
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return fmt.Errorf("search ADR registry: %w", err)
	}
	if legacyDRs, ambiguous := ambiguousADRDecisionAliases[id]; ambiguous {
		return fmt.Errorf("%s is ambiguous in docs/adr; use its stable decision record ID(s): %s", id, strings.Join(legacyDRs, ", "))
	}
	if len(matches) != 1 {
		return fmt.Errorf("unresolved or ambiguous decision record %s in docs/adr", id)
	}
	file, err := openRegularFileNoSymlinks(matches[0])
	if err != nil {
		return fmt.Errorf("open decision record %s: %w", id, err)
	}
	return file.Close()
}

// ambiguousADRDecisionAliases records the four legacy ADR numbers that were
// assigned to two decisions. New references must use the stable ARC decision
// record IDs listed here, which identify each choice without guessing by slug.
var ambiguousADRDecisionAliases = map[string][]string{
	"ADR-0019": {"DR-019", "DR-020"},
	"ADR-0020": {"DR-021", "DR-022"},
	"ADR-0033": {"DR-035", "DR-036"},
	"ADR-0034": {"DR-037", "DR-038"},
}

func issueTraceIDContract(field string) (prefix, entityType string, pattern *regexp.Regexp) {
	contracts := map[string]struct {
		prefix, entityType, expression string
	}{
		"goals":                  {"GOAL", "goal", `^GOAL-[0-9]{3}$`},
		"functionalRequirements": {"FR", "functional-requirement", `^FR-[0-9]{3}$`},
		"qualityRequirements":    {"QR", "quality-requirement", `^QR-[0-9]{3}$`},
		"constraints":            {"CON", "constraint", `^CON-[0-9]{3}$`},
		"strategies":             {"SOL", "solution-strategy", `^SOL-[0-9]{3}$`},
		"decisionRecords":        {"", "decision-record", `^(ADR-[0-9]{4}|ADR-MA-00[1-9]|DR-[0-9]{3,4})$`},
		"acceptanceScenarios":    {"PA-J", "", `^PA-J[0-9]{2}$`},
	}
	contract := contracts[field]
	return contract.prefix, contract.entityType, regexp.MustCompile(contract.expression)
}

func traceFieldPresent(trace IssueTraceFields, field string) bool {
	return map[string]bool{
		"goals":                  len(trace.Goals) > 0,
		"functionalRequirements": len(trace.FunctionalRequirements) > 0,
		"qualityRequirements":    len(trace.QualityRequirements) > 0,
		"constraints":            len(trace.Constraints) > 0,
		"strategies":             len(trace.Strategies) > 0,
		"decisionRecords":        len(trace.DecisionRecords) > 0,
		"acceptanceScenarios":    len(trace.AcceptanceScenarios) > 0,
		"dependsOnIssues":        len(trace.DependsOnIssues) > 0,
		"parentIssue":            trace.ParentIssue != nil && *trace.ParentIssue > 0,
	}[field]
}

func validateIssueCriteria(raw, expression string, requireUnique bool) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	pattern, err := regexp.Compile(expression)
	if err != nil {
		return fmt.Errorf("invalid acceptance criterion ID pattern: %w", err)
	}
	seen := make(map[string]bool)
	for lineNumber, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		match := acceptanceInputPattern.FindStringSubmatch(line)
		if len(match) != 3 || !pattern.MatchString(match[1]) {
			return fmt.Errorf("acceptance criterion line %d must be ID: text", lineNumber+1)
		}
		if requireUnique && seen[match[1]] {
			return fmt.Errorf("duplicate acceptance criterion ID %s", match[1])
		}
		seen[match[1]] = true
	}
	return nil
}

func renderIssueCriteria(raw string) string {
	var output strings.Builder
	for line := range strings.SplitSeq(strings.TrimSpace(raw), "\n") {
		match := acceptanceInputPattern.FindStringSubmatch(strings.TrimSpace(line))
		if len(match) == 3 {
			fmt.Fprintf(&output, "- **%s** %s\n", match[1], match[2])
		}
	}
	return strings.TrimRight(output.String(), "\n")
}

func headingName(section string) string {
	var result bytes.Buffer
	for index, r := range section {
		if index > 0 && r >= 'A' && r <= 'Z' {
			result.WriteByte(' ')
		}
		if index == 0 {
			if r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			}
			result.WriteRune(r)
		} else {
			result.WriteRune(r)
		}
	}
	return result.String()
}

func containsString(values []string, value string) bool {
	return slices.Contains(values, value)
}
