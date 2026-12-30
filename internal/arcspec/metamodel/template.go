// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metamodel

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const superMarker = "<!-- super -->"

var (
	levelMarkerPattern = regexp.MustCompile(`(?m)^<!--\s*levels:\s*(.*?)\s*-->\s*$`)
	blankLinesPattern  = regexp.MustCompile(`\n{3,}`)
)

// Assemble returns the empty page for a type with the variables {{id}},
// {{title}} and {{date}} still in place. An empty stereotype or level selects
// the default: the project's, then the type's where a stereotype is required,
// and the first level of the stereotype.
func (model *Metamodel) Assemble(typeName, stereotype, level string) (string, error) {
	pageType, ok := model.types[typeName]
	if !ok {
		return "", fmt.Errorf("unknown page type %q; use one of %s", typeName, strings.Join(model.TypeNames(), ", "))
	}
	stereotype, level, err := model.chooseStereotype(pageType, stereotype, level)
	if err != nil {
		return "", err
	}
	frontmatter, body, found, err := model.template(typeName, "")
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("no template for page type %s", typeName)
	}
	lines := make([]string, 0, 32)
	for line := range strings.Lines(frontmatter) {
		line = strings.TrimSuffix(line, "\n")
		key, _, _ := strings.Cut(line, ":")
		if field := pageType.field(strings.TrimSpace(key)); field != nil && len(field.Stereotypes) > 0 && !slices.Contains(field.Stereotypes, stereotype) {
			continue
		}
		switch {
		case key == "stereotype":
			line = strings.TrimSuffix("stereotype: "+stereotype, " ")
		case key == "level" && level != "":
			line = "level: " + level
		}
		lines = append(lines, line)
	}
	if stereotype != "" {
		ownFrontmatter, ownBody, found, err := model.template(typeName, stereotype)
		if err != nil {
			return "", err
		}
		if found {
			for line := range strings.Lines(ownFrontmatter) {
				if strings.TrimSpace(line) != "" {
					lines = append(lines, strings.TrimSuffix(line, "\n"))
				}
			}
			body = strings.ReplaceAll(ownBody, superMarker, strings.Trim(body, "\n"))
		}
	}
	body = strings.Trim(blankLinesPattern.ReplaceAllString(keepLevel(body, level), "\n\n"), "\n")
	return "---\n" + strings.Join(lines, "\n") + "\n---\n\n" + body + "\n", nil
}

func (model *Metamodel) chooseStereotype(pageType *Type, stereotype, level string) (string, string, error) {
	field := pageType.field("stereotype")
	values := model.stereotypeValues(pageType.Name)
	if stereotype == "" && field != nil {
		stereotype = model.defaults[pageType.Name]
		if stereotype == "" && field.Required {
			stereotype = pageType.DefaultStereotype
		}
	}
	if stereotype == "" && field != nil && field.Required {
		return "", "", fmt.Errorf("%s needs a stereotype, one of %s", pageType.Name, strings.Join(values, ", "))
	}
	if stereotype != "" && !slices.Contains(values, stereotype) {
		return "", "", fmt.Errorf("%q is not a stereotype of %s; use one of: %s", stereotype, pageType.Name, strings.Join(values, ", "))
	}
	var levels []string
	if own, ok := model.stereotypes[stereotypeKey{pageType.Name, stereotype}]; ok {
		levels = own.Levels
	}
	if level != "" && !slices.Contains(levels, level) {
		return "", "", fmt.Errorf("%q is not a level of %s %s; use one of: %s", level, pageType.Name, stereotype, strings.Join(levels, ", "))
	}
	if level == "" && len(levels) > 0 {
		level = levels[0]
	}
	return stereotype, level, nil
}

// template reads the project's own or the product's template in the project
// language, or in English where that language has none. A project's file wins.
func (model *Metamodel) template(typeName, stereotype string) (frontmatter, body string, found bool, err error) {
	languages := []string{model.language, fallbackLanguage}
	for _, language := range languages {
		if language == "" {
			continue
		}
		if languageCodeProblem(language) != "" {
			return "", "", false, fmt.Errorf("the project language %q is not a two-letter ISO 639-1 code", language)
		}
		for _, root := range []string{customTemplateRoot, templateRoot} {
			data, err := readFile(model.files, path.Join(root, language, templateName(typeName, stereotype)))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", "", false, err
			}
			frontmatter, body, _ := splitPage(data)
			return frontmatter, body, true, nil
		}
	}
	return "", "", false, nil
}

// templateFile names the template that applies for one language: the project's
// own file where it has one.
func (model *Metamodel) templateFile(language, name string) string {
	custom := path.Join(customTemplateRoot, language, name)
	if _, err := fs.Stat(model.files, custom); err == nil {
		return custom
	}
	return path.Join(templateRoot, language, name)
}

func templateName(typeName, stereotype string) string {
	if stereotype == "" {
		return "template." + typeName + ".md"
	}
	return "template." + typeName + "." + stereotype + ".md"
}

// keepLevel drops the blocks that do not name the level, and all markers.
func keepLevel(body, level string) string {
	var kept []string
	keep := true
	for line := range strings.SplitSeq(body, "\n") {
		if marker := levelMarkerPattern.FindStringSubmatch(line); marker != nil {
			keep = level == "" || slices.Contains(splitNames(marker[1]), level)
			continue
		}
		if keep {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

func splitNames(list string) []string {
	var names []string
	for name := range strings.SplitSeq(list, ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// frontmatterKeys returns the top-level keys of a template. Its variables such
// as {{id}} are replaced first, because they are not valid YAML values.
func frontmatterKeys(frontmatter string) ([]string, error) {
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(variablePattern.ReplaceAllString(frontmatter, "x")), &document); err != nil {
		return nil, fmt.Errorf("decode template frontmatter: %w", err)
	}
	if len(document.Content) == 0 {
		return nil, nil
	}
	var keys []string
	for index := 0; index+1 < len(document.Content[0].Content); index += 2 {
		keys = append(keys, document.Content[0].Content[index].Value)
	}
	return keys, nil
}
