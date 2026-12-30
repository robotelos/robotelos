// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/robotelos/robotelos/internal/arcspec/metamodel"
)

// DraftInput contains noninteractive inputs for a new local architecture page.
// Kind is a page type of the metamodel. An empty stereotype or level selects
// the default that the metamodel or the project configuration names.
type DraftInput struct {
	Kind       string
	Stereotype string
	Level      string
	Title      string
	Date       string
	Links      map[string][]string
}

// Draft is a validated page. Content is safe to preview or atomically write.
type Draft struct {
	ID      string
	Path    string
	Content []byte
}

var (
	specIDPattern      = regexp.MustCompile(`^([A-Z]+)-(\d+)$`)
	draftStatusPattern = regexp.MustCompile(`(?m)^status: .+$`)
)

// GenerateDraft renders and validates a local draft without writing any files.
func GenerateDraft(architectureRoot, historyIndex string, input DraftInput) (Draft, error) {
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
	pages, closePages, err := openMetamodel(architectureRoot)
	if err != nil {
		return Draft{}, err
	}
	defer closePages()
	if err := checkOwnTemplates(pages); err != nil {
		return Draft{}, err
	}
	content, err := pages.Assemble(input.Kind, input.Stereotype, input.Level)
	if err != nil {
		return Draft{}, fmt.Errorf("assemble %s page: %w", input.Kind, err)
	}
	kind, _ := pages.Type(input.Kind)
	id, err := nextSpecID(kind.Prefix, model, historyIndex)
	if err != nil {
		return Draft{}, err
	}
	content = strings.ReplaceAll(content, "title: {{title}}", "title: "+strconv.Quote(title))
	content = strings.ReplaceAll(content, "# {{title}}", "# "+markdownHeading(title))
	content = strings.ReplaceAll(content, "{{id}}", id)
	content = strings.ReplaceAll(content, "{{date}}", date)
	content = draftStatusPattern.ReplaceAllString(content, "$0\nlocal-authoring: true")
	page, _, _, err := parseModelPage(input.Kind, []byte(content))
	if err != nil {
		return Draft{}, fmt.Errorf("validate generated page: %w", err)
	}
	links, err := renderDraftLinks(input.Kind, pages.Fields(input.Kind, page.Stereotype), input.Links, model)
	if err != nil {
		return Draft{}, err
	}
	for field, value := range links {
		pattern := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(field) + `:[ \t]*(?:\[\]|null)?[ \t]*$`)
		if !pattern.MatchString(content) {
			return Draft{}, fmt.Errorf("template for %s has no %s field", input.Kind, field)
		}
		content = pattern.ReplaceAllLiteralString(content, field+": "+value)
	}
	path := kind.Folder + "/" + id + "-" + draftSlug(title) + ".md"
	entity, _, _, err := parseModelPage(path, []byte(content))
	if err != nil {
		return Draft{}, fmt.Errorf("validate generated page: %w", err)
	}
	if entity.ID != id || entity.Type != kind.Name || entity.Title != title || entity.Status != pages.InitialStatus(kind.Name) || !entity.LocalAuthoring {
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
	pages, closePages, err := openMetamodel(architectureRoot)
	if err != nil {
		return "", err
	}
	defer closePages()
	kind, exists := pages.Type(entity.Type)
	if !exists || entity.ID != draft.ID || entity.Status != pages.InitialStatus(entity.Type) || !entity.LocalAuthoring {
		return "", errors.New("draft metadata does not match a locally authored draft")
	}
	if filepath.ToSlash(filepath.Dir(filepath.FromSlash(draft.Path))) != kind.Folder || filepath.Base(filepath.FromSlash(draft.Path)) != draft.ID+"-"+draftSlug(entity.Title)+".md" {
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
	nextID, err := nextSpecID(kind.Prefix, model, historyIndex)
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
	if err != nil && !errors.Is(err, errEmptyHistory) {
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

// renderDraftLinks resolves the requested links and renders each relation field
// in the form that the metamodel declares for it.
func renderDraftLinks(typeName string, fields []metamodel.Field, links map[string][]string, model *Model) (map[string]string, error) {
	rendered := make(map[string]string, len(links))
	for name, ids := range links {
		index := slices.IndexFunc(fields, func(field metamodel.Field) bool { return field.Name == name && field.Relation != "" })
		if index < 0 {
			return nil, fmt.Errorf("field %q cannot be set for %s", name, typeName)
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("link field %q needs at least one target", name)
		}
		targets := make([]string, 0, len(ids))
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if _, ok := model.Entities[id]; !ok {
				return nil, fmt.Errorf("unresolved %s target %q", name, id)
			}
			target := strconv.Quote("[[" + id + "]]")
			if fields[index].Kind == "structured-list" {
				target = "{to: " + target + "}"
			}
			if slices.Contains(targets, target) {
				return nil, fmt.Errorf("duplicate %s target %q", name, id)
			}
			targets = append(targets, target)
		}
		if fields[index].Kind == "link" {
			if len(targets) > 1 {
				return nil, fmt.Errorf("field %q takes one target", name)
			}
			rendered[name] = targets[0]
			continue
		}
		sort.Strings(targets)
		rendered[name] = "[" + strings.Join(targets, ", ") + "]"
	}
	return rendered, nil
}

func validateDraftModel(model *Model, path string, content []byte) error {
	entity, node, body, err := parseModelPage(path, content)
	if err != nil {
		return fmt.Errorf("validate generated page: %w", err)
	}
	cloned := *model
	cloned.Entities = make(map[string]*Entity, len(model.Entities)+1)
	cloned.aliases = make(map[string]string, len(model.aliases)+1)
	cloned.aliasPaths = make(map[string]string, len(model.aliasPaths)+1)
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

// openMetamodel reads the page types and templates of the architecture tree.
// The returned function closes the tree.
func openMetamodel(architectureRoot string) (*metamodel.Metamodel, func(), error) {
	rooted, err := openArchitectureRoot(architectureRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("open architecture metamodel: %w", err)
	}
	closeRoot := func() { _ = rooted.Close() }
	pages, err := metamodel.Load(rooted.FS())
	if err != nil {
		closeRoot()
		return nil, nil, fmt.Errorf("load architecture metamodel: %w", err)
	}
	return pages, closeRoot, nil
}

// checkOwnTemplates refuses to draft while one of the project's own templates
// is invalid, so that a broken override is not turned into pages.
func checkOwnTemplates(pages *metamodel.Metamodel) error {
	findings, err := pages.Check()
	if err != nil {
		return fmt.Errorf("check templates: %w", err)
	}
	var problems []error
	for _, finding := range findings {
		if strings.HasPrefix(finding.Path, "custom/templates/") {
			problems = append(problems, errors.New(finding.String()))
		}
	}
	return errors.Join(problems...)
}

// CheckMetamodel reports where the metamodel, its templates, the wiki folders
// and the pages do not agree. It finds every problem in one run.
func CheckMetamodel(architectureRoot string) ([]metamodel.Finding, error) {
	pages, closePages, err := openMetamodel(architectureRoot)
	if err != nil {
		return nil, err
	}
	defer closePages()
	findings, err := pages.Check()
	if err != nil {
		return nil, fmt.Errorf("check architecture metamodel: %w", err)
	}
	return findings, nil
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

// headingEntities escapes what Markdown would read as HTML. Quotes stay: their
// numeric entity contains a "#", which markdownHeading escapes.
var headingEntities = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func markdownHeading(title string) string {
	var result strings.Builder
	for _, r := range headingEntities.Replace(title) {
		switch r {
		case '\\', '`', '*', '_', '[', ']', '(', ')', '#', '|', '~', '!':
			result.WriteByte('\\')
		}
		result.WriteRune(r)
	}
	return result.String()
}

// draftSlug keeps the base letter of an accented character, so that "Größe"
// stays readable in a file name.
func draftSlug(title string) string {
	const maxSlugLength = 60
	var result strings.Builder
	separator := false
	for _, r := range norm.NFKD.String(strings.ToLower(title)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			if separator && result.Len() > 0 {
				result.WriteByte('-')
			}
			result.WriteRune(r)
			separator = false
		case r == 'ß':
			result.WriteString("ss")
		case !unicode.Is(unicode.Mn, r):
			separator = true
		}
	}
	slug := result.String()
	if len(slug) > maxSlugLength {
		slug = strings.TrimRight(slug[:maxSlugLength], "-")
	}
	if slug == "" {
		return "draft"
	}
	return slug
}
