// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metamodel

import (
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/language"
)

// anyType stands for every page type in relation edges and rules.
const anyType = "any"

var (
	variablePattern    = regexp.MustCompile(`\{\{(?:id|title|date)\}\}`)
	placeholderPattern = regexp.MustCompile(`\{[^{}]+\}`)
	commentPattern     = regexp.MustCompile(`(?s)<!--(.*?)-->`)
	yamlCommentPattern = regexp.MustCompile(`(?m)(^|\s)#`)
	fencePattern       = regexp.MustCompile("^(`{3,}|~{3,})\\s*([\\w+-]*)")
	codeSpanPattern    = regexp.MustCompile("(?s)``.+?``|`[^`]+`")
	citationPattern    = regexp.MustCompile(`(?:^|[^A-Za-z])((?:DR|FR)-\d{3})\b`)
	languagePattern    = regexp.MustCompile(`^[a-z]{2}$`)

	// projectionShapes say what a projection shows, independent of how a tool draws it.
	projectionShapes = []string{"list", "nested-list", "table", "matrix", "tree", "graph", "diagram"}
	ruleActions      = []string{"auto-fix", "ask", "issue"}
)

// Check reports every place where the metamodel, its templates, the wiki
// folders and the pages do not agree. The error is for input that cannot be
// read at all. Links between pages and delivery records are checked with the
// architecture model, not here.
func (model *Metamodel) Check() ([]Finding, error) {
	loaded := len(model.findings)
	defer func() { model.findings = model.findings[:loaded] }()
	anchors, err := model.anchorNames()
	if err != nil {
		return nil, err
	}
	languages, err := subdirectories(model.files, templateRoot)
	if err != nil {
		return nil, err
	}
	if len(languages) == 0 {
		model.report(templateRoot, "has no language folder")
	}
	// A project may have templates in a language that the product has none for.
	// Those files are checked too; a missing one is not a finding there.
	own, err := subdirectories(model.files, customTemplateRoot)
	if err != nil {
		return nil, err
	}
	productLanguages := len(languages)
	for _, code := range own {
		if !slices.Contains(languages, code) {
			languages = append(languages, code)
		}
	}
	model.ownLanguages = languages[productLanguages:]
	bodyless, err := model.checkTypes(anchors, languages)
	if err != nil {
		return nil, err
	}
	if err := model.checkStereotypes(anchors, languages, bodyless); err != nil {
		return nil, err
	}
	if err := model.checkTemplateNames(); err != nil {
		return nil, err
	}
	model.checkConfiguration()
	model.checkRelations()
	if err := model.checkFrameworks(); err != nil {
		return nil, err
	}
	model.checkProjections()
	model.checkRules()
	if err := model.checkCitations(); err != nil {
		return nil, err
	}
	if err := model.checkPages(); err != nil {
		return nil, err
	}
	findings := slices.Clone(model.findings)
	slices.SortStableFunc(findings, func(left, right Finding) int { return strings.Compare(left.Path, right.Path) })
	return slices.Compact(findings), nil
}

func (model *Metamodel) anchorNames() ([]string, error) {
	paths, err := markdownFiles(model.files, anchorRoot)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, filePath := range paths {
		data, err := readFile(model.files, filePath)
		if err != nil {
			return nil, err
		}
		names = append(names, strings.TrimSuffix(path.Base(filePath), ".md"))
		page, problem := parsePage(filePath, data)
		if problem != "" {
			model.report(filePath, "%s", problem)
			continue
		}
		if title := page.text("title"); title != "" {
			names = append(names, title)
		}
		for _, alias := range asList(page.fields["aliases"]) {
			names = append(names, scalarText(alias))
		}
	}
	return names, nil
}

func (model *Metamodel) checkTypes(anchors, languages []string) (map[string]bool, error) {
	bodyless := make(map[string]bool)
	for _, name := range model.TypeNames() {
		pageType := model.types[name]
		values := model.stereotypeValues(name)
		var declared []string
		for _, field := range pageType.Fields {
			declared = append(declared, field.Name)
			model.checkField(pageType.path, name, field)
			for _, stereotype := range field.Stereotypes {
				if !slices.Contains(values, stereotype) {
					model.report(pageType.path, "field %s names unknown stereotype %s", field.Name, stereotype)
				}
			}
		}
		if pageType.DefaultStereotype != "" && !slices.Contains(values, pageType.DefaultStereotype) {
			model.report(pageType.path, "default-stereotype %s is not one of its stereotypes", pageType.DefaultStereotype)
		}
		if pageType.StereotypesOpen && len(values) == 0 {
			model.report(pageType.path, "stereotypes-open needs a stereotype field")
		}
		var optional []string
		if pageType.universal() {
			for _, field := range model.universal {
				if slices.Contains(declared, field.Name) {
					continue
				}
				if field.Optional {
					optional = append(optional, field.Name)
				} else {
					declared = append(declared, field.Name)
				}
			}
		}
		for _, code := range languages {
			filePath := model.templateFile(code, templateName(name, ""))
			if model.missingOwnLanguage(code, filePath) {
				continue
			}
			frontmatter, body, ok, err := model.readTemplate(filePath)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			if frontmatter == "" {
				model.report(filePath, "no frontmatter")
				continue
			}
			model.checkTemplateIdentity(filePath, frontmatter, name)
			model.checkTemplateKeys(filePath, pageType.path, frontmatter, declared, optional)
			model.checkTemplateText(filePath, frontmatter, body, nil)
			if strings.TrimSpace(body) == "" {
				bodyless[name] = true
			}
		}
		if info, err := fs.Stat(model.files, pageType.Folder); err != nil || !info.IsDir() {
			model.report(pageType.path, "folder %s does not exist", pageType.Folder)
		}
		if _, ok := model.lifecycles[pageType.Lifecycle]; !ok {
			model.report(pageType.path, "unknown lifecycle %s", pageType.Lifecycle)
		}
		for _, anchor := range pageType.Anchors {
			if !slices.Contains(anchors, anchor) {
				model.report(pageType.path, "anchor %s is not in %s", anchor, anchorRoot)
			}
		}
		model.checkTranslations(pageType.path, pageType.Translations)
	}
	return bodyless, nil
}

// missingOwnLanguage reports a template that does not exist in a language that
// only the project has, which is not a finding.
func (model *Metamodel) missingOwnLanguage(code, filePath string) bool {
	if !slices.Contains(model.ownLanguages, code) {
		return false
	}
	_, err := fs.Stat(model.files, filePath)
	return err != nil
}

// checkTemplateIdentity requires the lines that give a page its ID and type.
func (model *Metamodel) checkTemplateIdentity(filePath, frontmatter, typeName string) {
	for _, line := range []string{"id: {{id}}", "type: " + typeName} {
		if !strings.Contains("\n"+frontmatter, "\n"+line+"\n") {
			model.report(filePath, "frontmatter must have the line %q", line)
		}
	}
}

// readTemplate reads a template that must exist. Its absence is a finding.
func (model *Metamodel) readTemplate(filePath string) (frontmatter, body string, ok bool, err error) {
	if _, err := fs.Stat(model.files, filePath); err != nil {
		model.report(filePath, "template is missing")
		return "", "", false, nil
	}
	data, err := readFile(model.files, filePath)
	if err != nil {
		return "", "", false, err
	}
	frontmatter, body, _ = splitPage(data)
	return frontmatter, body, true, nil
}

func (model *Metamodel) checkField(filePath, owner string, field Field) {
	if !slices.Contains(model.fieldKinds, field.Kind) {
		model.report(filePath, "field %s has unknown kind %s", field.Name, field.Kind)
	}
	isLink := field.Kind == "link" || field.Kind == "link-list"
	if field.Relation == "" {
		if isLink {
			model.report(filePath, "link field %s names no relation", field.Name)
		}
		return
	}
	if !isLink && field.Kind != "structured-list" {
		model.report(filePath, "relation field %s must use link, link-list or structured-list", field.Name)
	}
	definition, ok := model.relations[field.Relation]
	if !ok {
		model.report(filePath, "field %s names unknown relation %s", field.Name, field.Relation)
		return
	}
	for _, edge := range definition.Edges {
		if edge.From == owner || edge.From == anyType {
			return
		}
	}
	model.report(filePath, "relation %s has no edge from %s", field.Relation, owner)
}

func (model *Metamodel) checkTemplateKeys(filePath, metamodelPath, frontmatter string, declared, optional []string) {
	keys, err := frontmatterKeys(frontmatter)
	if err != nil {
		model.report(filePath, "%s", err)
		return
	}
	for _, name := range declared {
		if !slices.Contains(keys, name) {
			model.report(filePath, "field %s of %s is missing", name, metamodelPath)
		}
	}
	for _, key := range keys {
		if !slices.Contains(declared, key) && !slices.Contains(optional, key) {
			model.report(filePath, "field %s is not declared by %s", key, metamodelPath)
		}
	}
}

// checkTemplateText checks what a template may hold besides the page itself.
// Only a stereotype template may insert the body of its type.
func (model *Metamodel) checkTemplateText(filePath, frontmatter, body string, stereotype *Stereotype) {
	if placeholderPattern.MatchString(variablePattern.ReplaceAllString(frontmatter, "")) {
		model.report(filePath, "placeholder in frontmatter; placeholders belong in the body")
	}
	if yamlCommentPattern.MatchString(frontmatter) {
		model.report(filePath, "comment in frontmatter; explanations belong on the metamodel page")
	}
	depth := 0
	for _, character := range variablePattern.ReplaceAllString(stripCode(body), "") {
		if character == '{' {
			depth++
		} else if character == '}' && depth > 0 {
			depth--
		}
		if depth > 1 {
			model.report(filePath, "nested placeholder")
			break
		}
	}
	supers, levelSeen, superAfterLevel := 0, false, false
	for _, comment := range commentPattern.FindAllStringSubmatch(body, -1) {
		text := strings.TrimSpace(comment[1])
		list, isLevels := strings.CutPrefix(text, "levels:")
		switch {
		case text == "super":
			supers++
			superAfterLevel = superAfterLevel || levelSeen
		case isLevels:
			levelSeen = true
			if stereotype == nil || len(stereotype.Levels) == 0 {
				model.report(filePath, "levels marker, but no levels are declared")
				continue
			}
			for _, level := range splitNames(list) {
				if !slices.Contains(stereotype.Levels, level) {
					model.report(filePath, "levels marker names unknown level %s", level)
				}
			}
		default:
			model.report(filePath, "comment other than an assembly marker: %s", comment[0])
		}
	}
	switch {
	case supers > 0 && stereotype == nil:
		model.report(filePath, "%s belongs only in a stereotype template", superMarker)
	case supers > 1:
		model.report(filePath, "%s appears %d times", superMarker, supers)
	case superAfterLevel:
		model.report(filePath, "%s must stand before the first levels marker", superMarker)
	}
	if stereotype != nil && len(stereotype.Levels) > 0 && !levelMarkerPattern.MatchString(body) {
		model.report(filePath, "has no levels markers")
	}
}

func (model *Metamodel) checkStereotypes(anchors, languages []string, bodyless map[string]bool) error {
	for _, key := range model.stereotypeKeys() {
		stereotype := model.stereotypes[key]
		filePath := stereotype.path
		pageType, ok := model.types[key.typeName]
		if !ok {
			model.report(filePath, "extends names no type (%s)", key.typeName)
			continue
		}
		var product []string
		if field := pageType.field("stereotype"); field != nil {
			product = field.Values
		}
		switch isProduct := slices.Contains(product, key.name); {
		case stereotype.custom && !pageType.StereotypesOpen:
			model.report(filePath, "%s is not open to project stereotypes", key.typeName)
		case stereotype.custom && isProduct:
			model.report(filePath, "%s is already a product stereotype of %s", key.name, key.typeName)
		case !stereotype.custom && !isProduct:
			model.report(filePath, "%s is not one of the stereotype values of %s", key.name, key.typeName)
		}
		for _, anchor := range stereotype.Anchors {
			if !slices.Contains(anchors, anchor.Name) {
				model.report(filePath, "anchor %s is not in %s", anchor.Name, anchorRoot)
			}
			for _, level := range anchor.Levels {
				if !slices.Contains(stereotype.Levels, level) {
					model.report(filePath, "anchor %s names unknown level %s", anchor.Name, level)
				}
			}
		}
		for _, level := range stereotype.ImplementableLevel {
			if !slices.Contains(stereotype.Levels, level) {
				model.report(filePath, "implementable level %s is not in levels", level)
			}
		}
		var declared []string
		for _, field := range stereotype.Fields {
			isUniversal := slices.ContainsFunc(model.universal, func(other Field) bool { return other.Name == field.Name })
			switch {
			case field.Name == "":
				model.report(filePath, "each stereotype field needs a name")
				continue
			case slices.Contains(declared, field.Name):
				model.report(filePath, "duplicate field %s", field.Name)
			case pageType.field(field.Name) != nil || isUniversal:
				model.report(filePath, "field %s is already declared by %s", field.Name, key.typeName)
			}
			declared = append(declared, field.Name)
			model.checkField(filePath, key.typeName, field)
		}
		var deliveryValues []string
		if field := pageType.field("delivery"); field != nil {
			deliveryValues = field.Values
		}
		for _, state := range stereotype.DeliveryStates {
			if !slices.Contains(deliveryValues, state) {
				model.report(filePath, "delivery state %s is not a %s delivery value", state, key.typeName)
			}
		}
		if stereotype.SliceFormat != "" && (stereotype.SliceFormat != cockburnSlices || !slices.Contains(stereotype.DeliveryStates, "partial")) {
			model.report(filePath, "slice-format must be %s, on a stereotype with partial delivery", cockburnSlices)
		}
		model.checkTranslations(filePath, stereotype.Translations)

		for _, code := range languages {
			templatePath := model.templateFile(code, templateName(key.typeName, key.name))
			if stereotype.custom {
				templatePath = path.Join(customTemplateRoot, code, templateName(key.typeName, key.name))
			}
			if model.missingOwnLanguage(code, templatePath) {
				continue
			}
			if _, err := fs.Stat(model.files, templatePath); err != nil && len(declared) == 0 && !bodyless[key.typeName] {
				continue // the type's template is enough
			}
			frontmatter, body, ok, err := model.readTemplate(templatePath)
			if err != nil {
				return err
			}
			if ok {
				model.checkTemplateKeys(templatePath, filePath, frontmatter, declared, nil)
				model.checkTemplateText(templatePath, frontmatter, body, stereotype)
			}
		}
	}
	return nil
}

// hasStandardTemplate reports whether the product has a template of that name
// in any language.
func (model *Metamodel) hasStandardTemplate(name string) bool {
	matches, err := fs.Glob(model.files, path.Join(templateRoot, "*", name))
	return err == nil && len(matches) > 0
}

// checkTemplateNames finds template files that no type or stereotype uses.
func (model *Metamodel) checkTemplateNames() error {
	for _, root := range []string{templateRoot, customTemplateRoot} {
		languages, err := subdirectories(model.files, root)
		if err != nil {
			return err
		}
		for _, code := range languages {
			paths, err := markdownFiles(model.files, path.Join(root, code))
			if err != nil {
				return err
			}
			for _, filePath := range paths {
				parts := strings.Split(strings.TrimSuffix(path.Base(filePath), ".md"), ".")
				if parts[0] != "template" || len(parts) < 2 || len(parts) > 3 {
					model.report(filePath, "file name must be template.<type>[.<stereotype>].md")
					continue
				}
				if _, ok := model.types[parts[1]]; !ok {
					model.report(filePath, "there is no type %s", parts[1])
				} else if len(parts) == 2 && root == customTemplateRoot && !model.hasStandardTemplate(path.Base(filePath)) {
					model.report(filePath, "a project replaces type templates that exist; it does not add them")
				} else if len(parts) == 3 {
					if _, ok := model.stereotypes[stereotypeKey{parts[1], parts[2]}]; !ok {
						model.report(filePath, "there is no stereotype %s of %s", parts[2], parts[1])
					}
				}
			}
		}
	}
	return nil
}

func (model *Metamodel) checkConfiguration() {
	if !model.configured {
		return // loading it already reported why
	}
	if model.language == "" {
		model.report(wikiConfiguration, "names no project language; add language: <ISO 639-1 code>")
	} else if problem := languageCodeProblem(model.language); problem != "" {
		model.report(wikiConfiguration, "language %s", problem)
	}
	for _, typeName := range sortedKeys(model.defaults) {
		if _, ok := model.types[typeName]; !ok {
			model.report(wikiConfiguration, "default_stereotypes names unknown type %s", typeName)
		} else if !slices.Contains(model.stereotypeValues(typeName), model.defaults[typeName]) {
			model.report(wikiConfiguration, "default_stereotypes.%s %s is not one of its stereotypes", typeName, model.defaults[typeName])
		}
	}
}

// declares reports whether any page of the type can carry the field.
func (model *Metamodel) declares(typeName, field string) bool {
	isField := func(candidate Field) bool { return candidate.Name == field }
	pageType, ok := model.types[typeName]
	if !ok {
		return false
	}
	if slices.ContainsFunc(pageType.Fields, isField) || pageType.universal() && slices.ContainsFunc(model.universal, isField) {
		return true
	}
	for key, stereotype := range model.stereotypes {
		if key.typeName == typeName && slices.ContainsFunc(stereotype.Fields, isField) {
			return true
		}
	}
	return false
}

func (model *Metamodel) checkRelations() {
	for _, name := range sortedKeys(model.relations) {
		definition := model.relations[name]
		if definition.Direction != "directed" && definition.Direction != "symmetric" {
			model.report(definition.path, "direction must be directed or symmetric")
		}
		for _, edge := range definition.Edges {
			for _, end := range []string{edge.From, edge.To} {
				if _, ok := model.types[end]; !ok && end != anyType {
					model.report(definition.path, "edge end %s is not a type", end)
				}
			}
			if _, ok := model.types[edge.From]; ok && !model.declares(edge.From, definition.Field) {
				model.report(definition.path, "type %s declares no field %s", edge.From, definition.Field)
			}
		}
		model.checkTranslations(definition.path, definition.Translations)
	}
}

func (model *Metamodel) checkFrameworks() error {
	sectionOwner := make(map[string]string)
	typeSection := make(map[string]string)
	for _, name := range sortedKeys(model.frameworks) {
		page := model.frameworks[name]
		for _, key := range sortedKeys(page.Links) {
			if !strings.HasPrefix(page.Links[key], "https://") {
				model.report(page.path, "links.%s is not an https:// URL", key)
			}
		}
		for _, section := range page.Sections {
			if owner, exists := sectionOwner[section.ID]; exists {
				model.report(page.path, "section %s is declared by both %s and %s", section.ID, owner, name)
			}
			sectionOwner[section.ID] = name
			for _, link := range section.Docs {
				if !strings.HasPrefix(link, "https://") {
					model.report(page.path, "section %s docs must be https:// URLs", section.ID)
				}
			}
			for _, projectionName := range section.Projections {
				if _, ok := model.projections[projectionName]; !ok {
					model.report(page.path, "section %s lists unknown projection %s", section.ID, projectionName)
				}
			}
			for _, typeName := range section.Types {
				if _, ok := model.types[typeName]; !ok {
					model.report(page.path, "section %s lists unknown type %s", section.ID, typeName)
				} else if owner, exists := typeSection[typeName]; exists {
					model.report(page.path, "type %s is in sections %s and %s", typeName, owner, section.ID)
				}
				typeSection[typeName] = section.ID
			}
			model.checkTranslations(page.path+" section "+section.ID, section.Translations)
		}
		model.checkTranslations(page.path, page.Translations)
	}
	folders, err := subdirectories(model.files, "wiki")
	if err != nil {
		return err
	}
	for _, folder := range folders {
		owned := false
		for typeName := range typeSection {
			pageType := model.types[typeName]
			owned = owned || pageType != nil && pageType.Folder == "wiki/"+folder
		}
		if !owned {
			model.report("wiki/"+folder, "belongs to no framework section")
		}
	}
	return nil
}

func (model *Metamodel) checkProjections() {
	for _, name := range sortedKeys(model.projections) {
		page := model.projections[name]
		if !slices.Contains(projectionShapes, page.Output) {
			model.report(page.path, "output %s is no shape; name one of %s and leave the format to the tool", page.Output, strings.Join(projectionShapes, ", "))
		}
		for _, read := range page.Reads {
			if _, ok := model.types[read.Type]; !ok {
				model.report(page.path, "reads unknown type %s", read.Type)
				continue
			}
			for _, field := range read.Fields {
				if !model.declares(read.Type, field) {
					model.report(page.path, "reads %s.%s, which is not declared", read.Type, field)
				}
			}
		}
		model.checkTranslations(page.path, page.Translations)
	}
}

func (model *Metamodel) checkRules() {
	for _, name := range sortedKeys(model.rules) {
		page := model.rules[name]
		scope := page.AppliesTo
		if _, ok := model.types[scope.Type]; !ok && scope.Type != anyType {
			model.report(page.path, "applies to unknown type %s", scope.Type)
		}
		if scope.Stereotype != "" {
			stereotype, ok := model.stereotypes[stereotypeKey{scope.Type, scope.Stereotype}]
			if !ok {
				model.report(page.path, "applies to unknown stereotype %s of %s", scope.Stereotype, scope.Type)
			} else {
				for _, level := range scope.Level {
					if !slices.Contains(stereotype.Levels, level) {
						model.report(page.path, "applies to unknown level %s of %s", level, scope.Stereotype)
					}
				}
			}
		}
		if !slices.Contains(ruleActions, page.Action) {
			model.report(page.path, "action must be one of %s", strings.Join(ruleActions, ", "))
		}
		model.checkTranslations(page.path, page.Translations)
	}
}

// checkCitations keeps the metamodel free of references to numbered decisions
// and requirements: it is method, and must stay true when they change.
func (model *Metamodel) checkCitations() error {
	paths, err := markdownFiles(model.files, metamodelRoot)
	if err != nil {
		return err
	}
	for _, folder := range []string{"types", "relations", "frameworks", "projections", "rules", "stereotypes"} {
		found, err := markdownFiles(model.files, path.Join(metamodelRoot, folder))
		if err != nil {
			return err
		}
		paths = append(paths, found...)
	}
	for _, filePath := range paths {
		data, err := readFile(model.files, filePath)
		if err != nil {
			return err
		}
		for index, line := range strings.Split(string(data), "\n") {
			for _, citation := range citationPattern.FindAllStringSubmatch(line, -1) {
				model.report(filePath, "line %d cites %s; state the rule or reason in words", index+1, citation[1])
			}
		}
	}
	return nil
}

func (model *Metamodel) checkTranslations(filePath string, value any) {
	if value == nil {
		return
	}
	entries, ok := value.(map[string]any)
	if !ok {
		model.report(filePath, "translations must map language codes to text, such as {de: Ziel}")
		return
	}
	for _, code := range sortedKeys(entries) {
		if problem := languageCodeProblem(code); problem != "" {
			model.report(filePath, "translations key %s", problem)
		} else if text, ok := entries[code].(string); !ok || strings.TrimSpace(text) == "" {
			model.report(filePath, "translations.%s must be non-empty text", code)
		}
	}
}

// languageCodeProblem says why a code is not a two-letter ISO 639-1 code.
func languageCodeProblem(code string) string {
	if languagePattern.MatchString(code) {
		if base, err := language.ParseBase(code); err == nil && len(base.String()) == 2 {
			return ""
		}
	}
	return code + " is not a two-letter language code (ISO 639-1)"
}

// stripCode removes fenced blocks and code spans, which hold literal text.
func stripCode(text string) string {
	var kept strings.Builder
	fence := ""
	for line := range strings.SplitSeq(text, "\n") {
		match := fencePattern.FindStringSubmatch(strings.TrimSpace(line))
		switch {
		case fence == "" && match != nil:
			fence = match[1]
		case fence == "":
			kept.WriteString(line + "\n")
		case closesFence(match, fence):
			fence = ""
		}
	}
	return codeSpanPattern.ReplaceAllString(kept.String(), "")
}

func closesFence(match []string, fence string) bool {
	return len(match) > 2 && match[1][0] == fence[0] && len(match[1]) >= len(fence) && match[2] == ""
}
