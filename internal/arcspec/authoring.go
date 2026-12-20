// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// DraftInput contains noninteractive inputs for a new local architecture page.
type DraftInput struct {
	Kind  string
	Title string
	Date  string
	Links map[string][]string
}

// Draft is a validated page. Content is safe to preview or atomically write.
type Draft struct {
	ID      string
	Path    string
	Content []byte
}

type specKind struct {
	typeName  string
	prefix    string
	directory string
	template  string
	links     map[string]bool
}

var specKinds = map[string]specKind{
	"goal":                   {typeName: "goal", prefix: "GOAL", directory: "goals", template: "template.goal.md", links: map[string]bool{"beneficiary": true}},
	"functional-requirement": {typeName: "functional-requirement", prefix: "FR", directory: "functional-requirements", template: "template.functional-requirement.md", links: map[string]bool{"goal": true, "parent": true, "building-blocks": true, "sources": true}},
	"quality-requirement":    {typeName: "quality-requirement", prefix: "QR", directory: "quality-requirements", template: "template.quality-requirement.md", links: map[string]bool{"sources": true}},
	"constraint":             {typeName: "constraint", prefix: "CON", directory: "constraints", template: "template.constraint.md", links: map[string]bool{"sources": true}},
	"solution-strategy":      {typeName: "solution-strategy", prefix: "SOL", directory: "solution-strategy", template: "template.solution-strategy.md", links: map[string]bool{"drivers": true, "decisions": true, "sources": true}},
}

var (
	specIDPattern       = regexp.MustCompile(`^([A-Z]+)-(\d+)$`)
	safeLanguagePattern = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-z0-9]{2,8})*$`)
)

// GenerateDraft renders and validates a local draft without writing any files.
func GenerateDraft(architectureRoot, historyIndex string, input DraftInput) (Draft, error) {
	kind, ok := specKinds[input.Kind]
	if !ok {
		return Draft{}, fmt.Errorf("unsupported specification type %q", input.Kind)
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return Draft{}, errors.New("title must be a non-empty single line")
	}
	if strings.Contains(title, "{{") || strings.Contains(title, "}}") {
		return Draft{}, errors.New("title cannot contain Hugo shortcode delimiters")
	}
	date := input.Date
	if date == "" {
		date = time.Now().UTC().Format("2006-01-02")
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return Draft{}, errors.New("date must use YYYY-MM-DD format")
	}
	model, err := LoadModel(architectureRoot)
	if err != nil {
		return Draft{}, fmt.Errorf("load architecture model: %w", err)
	}
	if err := model.Validate(); err != nil {
		return Draft{}, fmt.Errorf("validate architecture model: %w", err)
	}
	id, err := nextSpecID(kind.prefix, model, historyIndex)
	if err != nil {
		return Draft{}, err
	}
	links, err := validateDraftLinks(kind, input.Links, model)
	if err != nil {
		return Draft{}, err
	}
	language, err := readWikiLanguage(filepath.Join(architectureRoot, "_system", "wiki.yaml"))
	if err != nil {
		return Draft{}, err
	}
	templatePath := filepath.Join(architectureRoot, "_system", "templates", language, kind.template)
	if _, err := os.Lstat(templatePath); os.IsNotExist(err) && language != "en" {
		templatePath = filepath.Join(architectureRoot, "_system", "templates", "en", kind.template)
	}
	templateFile, err := openRegularFileNoSymlinks(templatePath)
	if err != nil {
		return Draft{}, fmt.Errorf("read %s template: %w", input.Kind, err)
	}
	const maxTemplateBytes = 1 << 20
	info, err := templateFile.Stat()
	if err != nil {
		_ = templateFile.Close()
		return Draft{}, fmt.Errorf("stat %s template: %w", input.Kind, err)
	}
	if info.Size() > maxTemplateBytes {
		_ = templateFile.Close()
		return Draft{}, fmt.Errorf("%s template exceeds %d bytes", input.Kind, maxTemplateBytes)
	}
	template, err := io.ReadAll(io.LimitReader(templateFile, maxTemplateBytes+1))
	closeErr := templateFile.Close()
	if err != nil {
		return Draft{}, fmt.Errorf("read %s template: %w", input.Kind, err)
	}
	if closeErr != nil {
		return Draft{}, fmt.Errorf("close %s template: %w", input.Kind, closeErr)
	}
	if len(template) > maxTemplateBytes {
		return Draft{}, fmt.Errorf("%s template exceeds %d bytes", input.Kind, maxTemplateBytes)
	}
	content := string(template)
	content = strings.ReplaceAll(content, "title: {{title}}", "title: "+strconv.Quote(title))
	content = strings.ReplaceAll(content, "# {{title}}", "# "+markdownHeading(title))
	content = strings.ReplaceAll(content, "{{id}}", id)
	content = strings.ReplaceAll(content, "{{date}}", date)
	content = strings.Replace(content, "status: draft", "status: draft\nlocal-authoring: true", 1)
	for field, values := range links {
		replacement := field + ": " + yamlWikiLinks(values)
		pattern := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(field) + `:\s*(?:\[\]|null)?\s*$`)
		if pattern.FindStringIndex(content) == nil {
			return Draft{}, fmt.Errorf("template for %s has no %s field", input.Kind, field)
		}
		content = pattern.ReplaceAllString(content, replacement)
	}
	path := filepath.ToSlash(filepath.Join("wiki", kind.directory, id+"-"+draftSlug(title)+".md"))
	entity, _, _, err := parseModelPage(path, []byte(content))
	if err != nil {
		return Draft{}, fmt.Errorf("validate generated page: %w", err)
	}
	if entity.ID != id || entity.Type != kind.typeName || entity.Title != title || entity.Status != "draft" || !entity.LocalAuthoring {
		return Draft{}, fmt.Errorf("%s template does not produce the expected local draft schema", input.Kind)
	}
	if err := validateDraftModel(model, path, []byte(content)); err != nil {
		return Draft{}, err
	}
	return Draft{ID: id, Path: path, Content: []byte(content)}, nil
}

// WriteDraft writes a previously validated draft without replacing an existing page.
func WriteDraft(architectureRoot, historyIndex string, draft Draft) (outputPath string, retErr error) {
	if !filepath.IsLocal(filepath.FromSlash(draft.Path)) || len(draft.Content) == 0 {
		return "", errors.New("draft has an invalid path or empty content")
	}
	cleanPath := filepath.ToSlash(filepath.Clean(filepath.FromSlash(draft.Path)))
	if cleanPath != draft.Path {
		return "", errors.New("draft path must be clean and repository-relative")
	}
	entity, _, _, err := parseModelPage(draft.Path, draft.Content)
	if err != nil {
		return "", fmt.Errorf("validate draft before writing: %w", err)
	}
	kind, exists := specKinds[entity.Type]
	if !exists || entity.ID != draft.ID || entity.Status != "draft" || !entity.LocalAuthoring {
		return "", errors.New("draft metadata does not match a locally authored draft")
	}
	expectedDirectory := filepath.ToSlash(filepath.Join("wiki", kind.directory))
	if filepath.ToSlash(filepath.Dir(filepath.FromSlash(draft.Path))) != expectedDirectory || filepath.Base(filepath.FromSlash(draft.Path)) != draft.ID+"-"+draftSlug(entity.Title)+".md" {
		return "", errors.New("draft path does not match its type, ID and title")
	}
	root, err := filepath.Abs(architectureRoot)
	if err != nil {
		return "", fmt.Errorf("resolve architecture root: %w", err)
	}
	releaseLock, err := acquireDraftWriterLock(root)
	if err != nil {
		return "", err
	}
	defer releaseLock()
	destination := filepath.Join(root, filepath.FromSlash(draft.Path))
	parent := filepath.Dir(destination)
	if err := rejectSymlinkAncestors(parent); err != nil {
		return "", fmt.Errorf("draft destination: %w", err)
	}
	if err := requireRealDirectory(parent); err != nil {
		return "", fmt.Errorf("draft directory: %w", err)
	}
	model, err := LoadModel(root)
	if err != nil {
		return "", fmt.Errorf("reload architecture before writing draft: %w", err)
	}
	if err := model.Validate(); err != nil {
		return "", fmt.Errorf("validate architecture before writing draft: %w", err)
	}
	if _, exists := model.Entities[draft.ID]; exists {
		return "", fmt.Errorf("draft ID %s is already in use", draft.ID)
	}
	nextID, err := nextSpecID(kind.prefix, model, historyIndex)
	if err != nil {
		return "", err
	}
	if nextID != draft.ID {
		return "", fmt.Errorf("draft ID %s is stale; next available ID is %s", draft.ID, nextID)
	}
	if err := validateDraftModel(model, draft.Path, draft.Content); err != nil {
		return "", fmt.Errorf("validate draft against current architecture: %w", err)
	}
	temporary, err := os.CreateTemp(parent, ".draft-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create draft temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		if err := os.Remove(temporaryPath); err != nil && !os.IsNotExist(err) {
			retErr = errors.Join(retErr, fmt.Errorf("remove draft temporary file: %w", err))
		}
	}()
	if err := temporary.Chmod(0o644); err != nil {
		_ = temporary.Close()
		return "", fmt.Errorf("set draft permissions: %w", err)
	}
	if _, err := temporary.Write(draft.Content); err != nil {
		_ = temporary.Close()
		return "", fmt.Errorf("write draft temporary file: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return "", fmt.Errorf("sync draft temporary file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close draft temporary file: %w", err)
	}
	if err := os.Link(temporaryPath, destination); err != nil {
		return "", fmt.Errorf("create draft without replacing existing content: %w", err)
	}
	return destination, nil
}

func nextSpecID(prefix string, model *Model, historyIndex string) (string, error) {
	used := make(map[int]bool)
	for id := range model.Entities {
		parts := specIDPattern.FindStringSubmatch(id)
		if len(parts) == 3 && parts[1] == prefix {
			value, _ := strconv.Atoi(parts[2])
			used[value] = true
		}
	}
	index, err := openRegularFileNoSymlinks(historyIndex)
	if err != nil {
		return "", fmt.Errorf("open historical ID index: %w", err)
	}
	records, err := ReadHistoricalIDIndex(index)
	closeErr := index.Close()
	if err != nil {
		return "", fmt.Errorf("read historical ID index: %w", err)
	}
	if closeErr != nil {
		return "", fmt.Errorf("close historical ID index: %w", closeErr)
	}
	for _, record := range records {
		parts := specIDPattern.FindStringSubmatch(record.ID)
		if len(parts) == 3 && parts[1] == prefix {
			value, _ := strconv.Atoi(parts[2])
			used[value] = true
		}
	}
	for number := 1; number < 1_000_000; number++ {
		if !used[number] {
			return fmt.Sprintf("%s-%03d", prefix, number), nil
		}
	}
	return "", fmt.Errorf("no available %s identifiers", prefix)
}

func validateDraftLinks(kind specKind, links map[string][]string, model *Model) (map[string][]string, error) {
	validated := make(map[string][]string, len(links))
	for field, ids := range links {
		if !kind.links[field] {
			return nil, fmt.Errorf("field %q cannot be set for %s", field, kind.typeName)
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("link field %q needs at least one target", field)
		}
		seen := make(map[string]bool, len(ids))
		for _, rawID := range ids {
			id := strings.TrimSpace(rawID)
			entity, ok := model.Entities[id]
			if !ok {
				return nil, fmt.Errorf("unresolved %s target %q", field, id)
			}
			if seen[id] {
				return nil, fmt.Errorf("duplicate %s target %q", field, id)
			}
			seen[id] = true
			validated[field] = append(validated[field], entity.ID)
		}
		sort.Strings(validated[field])
	}
	return validated, nil
}

func validateDraftModel(model *Model, path string, content []byte) error {
	entity, node, body, err := parseModelPage(path, content)
	if err != nil {
		return fmt.Errorf("validate generated page: %w", err)
	}
	cloned := &Model{Entities: make(map[string]*Entity, len(model.Entities)+1), Backlinks: model.Backlinks, aliases: make(map[string]string, len(model.aliases)+1), aliasPaths: make(map[string]string, len(model.aliasPaths)+1), relations: model.relations}
	maps.Copy(cloned.Entities, model.Entities)
	for alias, id := range model.aliases {
		cloned.aliases[alias] = id
		cloned.aliasPaths[alias] = model.aliasPaths[alias]
	}
	if _, exists := cloned.Entities[entity.ID]; exists {
		return fmt.Errorf("generated ID %s is already in use", entity.ID)
	}
	if err := cloned.addAlias(entity.ID, entity.ID, path); err != nil {
		return err
	}
	entity.GoalState, entity.Goals, err = relation(node, "goal", cloned.aliases)
	if err != nil {
		return fmt.Errorf("validate generated goal links: %w", err)
	}
	entity.ParentState, entity.Parents, err = relationAllowScalar(node, "parent", cloned.aliases)
	if err != nil {
		return fmt.Errorf("validate generated parent links: %w", err)
	}
	entity.SourcesState, entity.Sources, err = relation(node, "sources", cloned.aliases)
	if err != nil {
		return fmt.Errorf("validate generated source links: %w", err)
	}
	entity.TypedEdges, err = relationEdges(node, cloned.relations, cloned.aliases)
	if err != nil {
		return fmt.Errorf("validate generated typed links: %w", err)
	}
	entity.Body = string(body)
	entity.Links = ParseWikiLinks(body)
	cloned.Entities[entity.ID] = entity
	if err := cloned.Validate(); err != nil {
		return fmt.Errorf("generated page does not validate: %w", err)
	}
	return nil
}

func yamlWikiLinks(ids []string) string {
	values := make([]string, len(ids))
	for index, id := range ids {
		values[index] = strconv.Quote("[[" + id + "]]")
	}
	return "[" + strings.Join(values, ", ") + "]"
}

func readWikiLanguage(path string) (string, error) {
	file, err := openRegularFileNoSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("open architecture language configuration: %w", err)
	}
	var config struct {
		Language string `yaml:"language"`
	}
	decodeErr := yaml.NewDecoder(file).Decode(&config)
	if closeErr := file.Close(); closeErr != nil {
		return "", fmt.Errorf("close architecture language configuration: %w", closeErr)
	}
	if decodeErr != nil {
		return "", fmt.Errorf("decode architecture language configuration: %w", decodeErr)
	}
	if language := strings.TrimSpace(config.Language); language != "" {
		if !safeLanguagePattern.MatchString(language) {
			return "", fmt.Errorf("architecture language %q is not a safe language tag", language)
		}
		return language, nil
	}
	return "en", nil
}

func openRegularFileNoSymlinks(path string) (*os.File, error) {
	if err := rejectSymlinkAncestors(path); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect authoring path: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open authoring path: %w", err)
	}
	return file, nil
}

func acquireDraftWriterLock(root string) (func(), error) {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	lockPath := filepath.Join(os.TempDir(), "robotelos-arc-authoring-"+hex.EncodeToString(sum[:12])+".lock")
	if err := os.Mkdir(lockPath, 0o700); err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("another draft writer is active or a stale lock exists at %s; remove it only after confirming no writer is running", lockPath)
		}
		return nil, fmt.Errorf("acquire draft writer lock: %w", err)
	}
	return func() { _ = os.Remove(lockPath) }, nil
}

func markdownHeading(title string) string {
	var result strings.Builder
	for _, r := range html.EscapeString(title) {
		switch r {
		case '\\', '`', '*', '_', '[', ']', '(', ')', '#', '|', '~', '!':
			result.WriteByte('\\')
		}
		result.WriteRune(r)
	}
	return result.String()
}

func draftSlug(title string) string {
	var result strings.Builder
	separator := false
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if separator && result.Len() > 0 {
				result.WriteByte('-')
			}
			result.WriteRune(r)
			separator = false
		} else {
			separator = true
		}
	}
	if result.Len() == 0 {
		return "draft"
	}
	return result.String()
}
