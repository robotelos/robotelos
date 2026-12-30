// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package metamodel reads the architecture metamodel (page types, stereotypes,
// relations, framework sections, projections and rules) with its page
// templates. It checks that they agree with each other and with the wiki pages,
// and it assembles new pages from the templates.
//
// The rules follow the Systems42 scripts metamodel-lint.py, new-page.py and
// roadmap.py, which are under the MIT license. Their notice is in
// architecture/LICENSE-Systems42-MIT.txt.
package metamodel

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	metamodelRoot       = "_system/metamodel"
	templateRoot        = "_system/templates"
	customTemplateRoot  = "custom/templates"
	customStereotypes   = "custom/stereotypes"
	anchorRoot          = "_system/anchors"
	wikiConfiguration   = "_system/wiki.yaml"
	fallbackLanguage    = "en"
	maxFileBytes        = 512 << 10
	localAuthoringField = "local-authoring"
)

// Finding is one disagreement between the metamodel, its templates and the pages.
type Finding struct {
	Path    string
	Message string
}

func (finding Finding) String() string { return finding.Path + ": " + finding.Message }

// Field is one frontmatter field that a type or stereotype declares.
type Field struct {
	Name        string   `yaml:"name"`
	Kind        string   `yaml:"kind"`
	Values      []string `yaml:"values"`
	Required    bool     `yaml:"required"`
	Optional    bool     `yaml:"optional"`
	Relation    string   `yaml:"relation"`
	Stereotypes []string `yaml:"stereotypes"`
	Doc         string   `yaml:"doc"`
}

// header holds the keys that every metamodel page shares.
type header struct {
	Type         string   `yaml:"type"`
	Construct    string   `yaml:"construct"`
	Name         string   `yaml:"name"`
	Title        string   `yaml:"title"`
	Aliases      []string `yaml:"aliases"`
	Translations any      `yaml:"translations"`

	path string
}

func (page *header) head() *header { return page }

// Type is one kind of wiki page: a folder, an ID prefix, a template and its fields.
type Type struct {
	header            `yaml:",inline"`
	Prefix            string   `yaml:"prefix"`
	OldPrefixes       []string `yaml:"old-prefixes"`
	Folder            string   `yaml:"folder"`
	Label             string   `yaml:"label"`
	Lifecycle         string   `yaml:"lifecycle"`
	Universal         *bool    `yaml:"universal"`
	Fields            []Field  `yaml:"fields"`
	DefaultStereotype string   `yaml:"default-stereotype"`
	StereotypesOpen   bool     `yaml:"stereotypes-open"`
	Anchors           []string `yaml:"anchors"`
}

func (pageType *Type) universal() bool { return pageType.Universal == nil || *pageType.Universal }

func (pageType *Type) field(name string) *Field {
	for index := range pageType.Fields {
		if pageType.Fields[index].Name == name {
			return &pageType.Fields[index]
		}
	}
	return nil
}

// Stereotype is a kind of page within one type, with its own fields and body.
type Stereotype struct {
	header             `yaml:",inline"`
	Extends            string         `yaml:"extends"`
	Summary            string         `yaml:"summary"`
	Fields             []Field        `yaml:"fields"`
	Rules              []string       `yaml:"rules"`
	Levels             []string       `yaml:"levels"`
	Anchors            []scopedAnchor `yaml:"anchors"`
	ImplementableLevel []string       `yaml:"implementable-levels"`
	SliceFormat        string         `yaml:"slice-format"`
	DeliveryStates     []string       `yaml:"delivery-states"`

	custom bool
}

// scopedAnchor is an anchor name, or a name with the levels it applies to.
type scopedAnchor struct {
	Name   string   `yaml:"name"`
	Levels []string `yaml:"levels"`
}

func (anchor *scopedAnchor) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		anchor.Name = node.Value
		return nil
	}
	type plain scopedAnchor
	if err := node.Decode((*plain)(anchor)); err != nil {
		return fmt.Errorf("decode anchor: %w", err)
	}
	return nil
}

type relation struct {
	header    `yaml:",inline"`
	Field     string `yaml:"field"`
	Direction string `yaml:"direction"`
	Semantics string `yaml:"semantics"`
	Inverse   string `yaml:"inverse"`
	Edges     []struct {
		From        string `yaml:"from"`
		To          string `yaml:"to"`
		Cardinality string `yaml:"cardinality"`
		Note        string `yaml:"note"`
	} `yaml:"edges"`
}

type framework struct {
	header   `yaml:",inline"`
	Links    map[string]string `yaml:"links"`
	Sections []struct {
		ID           string   `yaml:"id"`
		Number       string   `yaml:"number"`
		Title        string   `yaml:"title"`
		Translations any      `yaml:"translations"`
		Types        []string `yaml:"types"`
		Projections  []string `yaml:"projections"`
		Note         string   `yaml:"note"`
		Docs         []string `yaml:"docs"`
	} `yaml:"sections"`
}

type projection struct {
	header `yaml:",inline"`
	Reads  []struct {
		Type   string   `yaml:"type"`
		Fields []string `yaml:"fields"`
	} `yaml:"reads"`
	Output string `yaml:"output"`
	Anchor string `yaml:"anchor"`
}

type rule struct {
	header    `yaml:",inline"`
	AppliesTo struct {
		Type       string     `yaml:"type"`
		Stereotype string     `yaml:"stereotype"`
		Level      stringList `yaml:"level"`
	} `yaml:"applies-to"`
	Check       string `yaml:"check"`
	Confidence  string `yaml:"confidence"`
	Action      string `yaml:"action"`
	DerivedFrom string `yaml:"derived-from"`
}

// stringList accepts one value or a list of them.
type stringList []string

func (list *stringList) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*list = stringList{node.Value}
		return nil
	}
	var values []string
	if err := node.Decode(&values); err != nil {
		return fmt.Errorf("decode list: %w", err)
	}
	*list = values
	return nil
}

type stereotypeKey struct{ typeName, name string }

// Metamodel is the loaded metamodel of one architecture source tree.
type Metamodel struct {
	// ownLanguages are the template languages that only the project has.
	ownLanguages []string
	files        fs.FS
	types        map[string]*Type
	stereotypes  map[stereotypeKey]*Stereotype
	relations    map[string]*relation
	frameworks   map[string]*framework
	projections  map[string]*projection
	rules        map[string]*rule
	universal    []Field
	lifecycles   map[string][]string
	fieldKinds   []string
	language     string
	defaults     map[string]string
	configured   bool
	findings     []Finding
}

// Load reads the metamodel from the architecture source tree. A page that does
// not have the declared shape is a finding that Check reports, not an error, so
// that one run names every problem.
func Load(files fs.FS) (*Metamodel, error) {
	model := &Metamodel{files: files, stereotypes: make(map[stereotypeKey]*Stereotype), lifecycles: make(map[string][]string)}
	var meta struct {
		header          `yaml:",inline"`
		UniversalFields []Field             `yaml:"universal-fields"`
		Lifecycles      map[string][]string `yaml:"lifecycles"`
		FieldKinds      []string            `yaml:"field-kinds"`
		Constructs      []string            `yaml:"constructs"`
	}
	metaPath := path.Join(metamodelRoot, "meta-metamodel.md")
	data, err := readFile(files, metaPath)
	if err != nil {
		return nil, err
	}
	if model.decode(metaPath, data, &meta) {
		model.universal, model.lifecycles, model.fieldKinds = meta.UniversalFields, meta.Lifecycles, meta.FieldKinds
	}
	if model.types, err = loadConstruct[Type](model, "type"); err != nil {
		return nil, err
	}
	if model.relations, err = loadConstruct[relation](model, "relation"); err != nil {
		return nil, err
	}
	if model.frameworks, err = loadConstruct[framework](model, "framework"); err != nil {
		return nil, err
	}
	if model.projections, err = loadConstruct[projection](model, "projection"); err != nil {
		return nil, err
	}
	if model.rules, err = loadConstruct[rule](model, "rule"); err != nil {
		return nil, err
	}
	if err := model.loadStereotypes(path.Join(metamodelRoot, "stereotypes"), false); err != nil {
		return nil, err
	}
	if err := model.loadStereotypes(customStereotypes, true); err != nil {
		return nil, err
	}
	if err := model.loadConfiguration(); err != nil {
		return nil, err
	}
	return model, nil
}

func (model *Metamodel) report(filePath, format string, arguments ...any) {
	model.findings = append(model.findings, Finding{Path: filePath, Message: fmt.Sprintf(format, arguments...)})
}

// decode reads the frontmatter into target. It rejects undeclared keys, so a
// key that the metamodel language does not define cannot be ignored silently.
func (model *Metamodel) decode(filePath string, data []byte, target any) bool {
	frontmatter, _, ok := splitPage(data)
	if !ok {
		model.report(filePath, "no frontmatter")
		return false
	}
	// The line break stands for the opening delimiter, so that the lines in an
	// error message are those of the file.
	decoder := yaml.NewDecoder(strings.NewReader("\n" + frontmatter))
	decoder.KnownFields(true)
	err := decoder.Decode(target)
	if err == nil {
		return true
	}
	// A type error names each unknown key or wrong value and leaves the rest of
	// the page usable. Going on avoids findings on every page that refers to it.
	if mismatch, ok := errors.AsType[*yaml.TypeError](err); ok {
		for _, problem := range mismatch.Errors {
			model.report(filePath, "frontmatter %s", problem)
		}
		return true
	}
	model.report(filePath, "cannot read the frontmatter: %s", strings.ReplaceAll(err.Error(), "\n", " "))
	return false
}

type constructPage[T any] interface {
	*T
	head() *header
}

func loadConstruct[T any, P constructPage[T]](model *Metamodel, construct string) (map[string]*T, error) {
	pages := make(map[string]*T)
	paths, err := markdownFiles(model.files, path.Join(metamodelRoot, construct+"s"))
	if err != nil {
		return nil, err
	}
	for _, filePath := range paths {
		data, err := readFile(model.files, filePath)
		if err != nil {
			return nil, err
		}
		page := P(new(T))
		if !model.decode(filePath, data, page) {
			continue
		}
		head := page.head()
		if head.Type != "metamodel" || head.Construct != construct || head.Name == "" {
			model.report(filePath, "expected type: metamodel, construct: %s and a name", construct)
			continue
		}
		if want := construct + "." + head.Name + ".md"; path.Base(filePath) != want {
			model.report(filePath, "file name must be %s", want)
		}
		if _, exists := pages[head.Name]; exists {
			model.report(filePath, "duplicate %s %s", construct, head.Name)
			continue
		}
		head.path = filePath
		pages[head.Name] = page
	}
	return pages, nil
}

func (model *Metamodel) loadStereotypes(directory string, custom bool) error {
	paths, err := markdownFiles(model.files, directory)
	if err != nil {
		return err
	}
	for _, filePath := range paths {
		data, err := readFile(model.files, filePath)
		if err != nil {
			return err
		}
		page := &Stereotype{custom: custom}
		if !model.decode(filePath, data, page) {
			continue
		}
		if page.Type != "metamodel" || page.Construct != "stereotype" || page.Name == "" {
			model.report(filePath, "expected type: metamodel, construct: stereotype and a name")
			continue
		}
		if want := "stereotype." + page.Extends + "." + page.Name + ".md"; path.Base(filePath) != want {
			model.report(filePath, "file name must be %s", want)
		}
		key := stereotypeKey{page.Extends, page.Name}
		if _, exists := model.stereotypes[key]; exists {
			model.report(filePath, "duplicate stereotype %s of %s", page.Name, page.Extends)
			continue
		}
		page.path = filePath
		model.stereotypes[key] = page
	}
	return nil
}

func (model *Metamodel) loadConfiguration() error {
	data, err := readFile(model.files, wikiConfiguration)
	if errors.Is(err, fs.ErrNotExist) {
		model.report(wikiConfiguration, "missing")
		return nil
	}
	if err != nil {
		return err
	}
	var configuration struct {
		Language string            `yaml:"language"`
		Defaults map[string]string `yaml:"default_stereotypes"`
	}
	if err := yaml.Unmarshal(data, &configuration); err != nil {
		model.report(wikiConfiguration, "cannot read the configuration: %s", strings.ReplaceAll(err.Error(), "\n", " "))
		return nil
	}
	model.language, model.defaults, model.configured = configuration.Language, configuration.Defaults, true
	return nil
}

// Type returns the page type with this name.
func (model *Metamodel) Type(name string) (*Type, bool) {
	pageType, ok := model.types[name]
	return pageType, ok
}

// TypeNames returns the names of all page types in alphabetical order.
func (model *Metamodel) TypeNames() []string { return sortedKeys(model.types) }

// InitialStatus is the first status of the type's lifecycle.
func (model *Metamodel) InitialStatus(typeName string) string {
	if pageType, ok := model.types[typeName]; ok {
		if statuses := model.lifecycles[pageType.Lifecycle]; len(statuses) > 0 {
			return statuses[0]
		}
	}
	return ""
}

// stereotypeValues are the values of the type's stereotype field, plus the
// project's own stereotypes on a type that is open to them.
func (model *Metamodel) stereotypeValues(typeName string) []string {
	pageType, ok := model.types[typeName]
	if !ok {
		return nil
	}
	var values []string
	if field := pageType.field("stereotype"); field != nil {
		values = slices.Clone(field.Values)
	}
	if pageType.StereotypesOpen {
		for _, key := range model.stereotypeKeys() {
			if key.typeName == typeName && model.stereotypes[key].custom && !slices.Contains(values, key.name) {
				values = append(values, key.name)
			}
		}
	}
	return values
}

func (model *Metamodel) stereotypeKeys() []stereotypeKey {
	keys := make([]stereotypeKey, 0, len(model.stereotypes))
	for key := range model.stereotypes {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(left, right stereotypeKey) int {
		return strings.Compare(left.typeName+"\x00"+left.name, right.typeName+"\x00"+right.name)
	})
	return keys
}

// Fields returns the fields a page of this type and stereotype may carry: the
// universal ones, those of the type that apply to the stereotype, and the
// stereotype's own.
func (model *Metamodel) Fields(typeName, stereotype string) []Field {
	pageType, ok := model.types[typeName]
	if !ok {
		return nil
	}
	var fields []Field
	for _, field := range pageType.Fields {
		if len(field.Stereotypes) == 0 || slices.Contains(field.Stereotypes, stereotype) {
			fields = append(fields, field)
		}
	}
	if own, ok := model.stereotypes[stereotypeKey{typeName, stereotype}]; ok {
		fields = append(fields, own.Fields...)
	}
	if pageType.universal() {
		for _, field := range model.universal {
			if !slices.ContainsFunc(fields, func(declared Field) bool { return declared.Name == field.Name }) {
				fields = append(fields, field)
			}
		}
	}
	return fields
}

// readFile reads one regular file of bounded size.
func readFile(files fs.FS, filePath string) ([]byte, error) {
	info, err := fs.Lstat(files, filePath)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", filePath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file (symlinks are not allowed)", filePath)
	}
	if info.Size() > maxFileBytes {
		return nil, fmt.Errorf("%s exceeds %d bytes", filePath, maxFileBytes)
	}
	data, err := fs.ReadFile(files, filePath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filePath, err)
	}
	return data, nil
}

// markdownFiles lists the pages directly in a directory, without its README. A
// directory that does not exist holds no pages.
func markdownFiles(files fs.FS, directory string) ([]string, error) {
	entries, err := fs.ReadDir(files, directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", directory, err)
	}
	var paths []string
	for _, entry := range entries {
		filePath := path.Join(directory, entry.Name())
		if entry.Type()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s: symlink entries are not allowed", filePath)
		}
		if !entry.IsDir() && path.Ext(entry.Name()) == ".md" && entry.Name() != "README.md" {
			paths = append(paths, filePath)
		}
	}
	return paths, nil
}

func subdirectories(files fs.FS, directory string) ([]string, error) {
	entries, err := fs.ReadDir(files, directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", directory, err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// splitPage separates the frontmatter from the body. Unlike a wiki page, a
// template may have an empty frontmatter block.
func splitPage(data []byte) (frontmatter, body string, ok bool) {
	text := string(bytes.ReplaceAll(bytes.TrimPrefix(data, []byte("\ufeff")), []byte("\r\n"), []byte("\n")))
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", text, false
	}
	if body, ok := strings.CutPrefix(rest, "---\n"); ok {
		return "", body, true
	}
	if frontmatter, body, ok := strings.Cut(rest, "\n---\n"); ok {
		return frontmatter + "\n", body, true
	}
	if frontmatter, ok := strings.CutSuffix(rest, "\n---"); ok {
		return frontmatter + "\n", "", true
	}
	return "", text, false
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
