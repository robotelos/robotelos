// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	arcstandard "github.com/robotelos/robotelos/architecture/arc"
	backlogv1 "github.com/robotelos/robotelos/architecture/backlog/v1"
)

const (
	catalogPath        = "architecture/backlog/v1/template-catalog.yaml"
	catalogName        = "issues"
	pageTemplatePrefix = "template."
	// StandardSource marks a template that comes with the CLI.
	StandardSource = "standard"
)

// Template is one template and where it comes from.
type Template struct {
	// Name is "issues" for the whole issue catalog, "issue/<kind>" for one kind
	// and "page/<type>[.<stereotype>]" for a page template.
	Name string
	// Source is StandardSource or the path in the repository.
	Source  string
	content []byte
}

// Content returns the text of the template.
func (template Template) Content() []byte { return template.content }

// ProjectLanguage is the language that the repository's specification names,
// and English where it has none.
func ProjectLanguage(repositoryRoot string) (string, error) {
	data, err := os.ReadFile(filepath.Join(repositoryRoot, specificationRoot, "_system", "wiki.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return "en", nil
	}
	if err != nil {
		return "", fmt.Errorf("read project language: %w", err)
	}
	var configuration struct {
		Language string `yaml:"language"`
	}
	if err := yaml.Unmarshal(data, &configuration); err != nil {
		return "", fmt.Errorf("decode _system/wiki.yaml: %w", err)
	}
	if configuration.Language == "" {
		return "en", nil
	}
	return configuration.Language, nil
}

// Templates lists every template that applies in the repository. Page templates
// are those of the given language, with English where it has none.
func Templates(repositoryRoot, language string) (templates []Template, retErr error) {
	if !languagePattern.MatchString(language) {
		return nil, fmt.Errorf("language %q is not a two-letter ISO 639-1 code", language)
	}
	root, err := os.OpenRoot(repositoryRoot)
	if err != nil {
		return nil, fmt.Errorf("open repository root: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, root.Close()) }()
	issues, err := issueTemplates(root)
	if err != nil {
		return nil, err
	}
	pages, err := pageTemplates(root, language)
	if err != nil {
		return nil, err
	}
	return append(issues, pages...), nil
}

func issueTemplates(root *os.Root) ([]Template, error) {
	source := catalogPath
	data, err := readRepositoryTemplate(root, catalogPath)
	if errors.Is(err, fs.ErrNotExist) {
		source = StandardSource
		data, err = backlogv1.Files.ReadFile(path.Base(catalogPath))
	}
	if err != nil {
		return nil, fmt.Errorf("read issue catalog: %w", err)
	}
	var catalog struct {
		IssueKinds map[string]yaml.Node `yaml:"issueKinds"`
	}
	if err := yaml.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("decode %s: %w", source, err)
	}
	templates := []Template{{Name: catalogName, Source: source, content: data}}
	for kind, node := range catalog.IssueKinds {
		var out bytes.Buffer
		encoder := yaml.NewEncoder(&out)
		encoder.SetIndent(2)
		if err := errors.Join(encoder.Encode(map[string]yaml.Node{kind: node}), encoder.Close()); err != nil {
			return nil, fmt.Errorf("encode issue kind %s: %w", kind, err)
		}
		templates = append(templates, Template{Name: "issue/" + kind, Source: source, content: out.Bytes()})
	}
	sort.Slice(templates, func(i, j int) bool { return templates[i].Name < templates[j].Name })
	return templates, nil
}

// pageTemplates applies the same order as the metamodel: the project's own
// template, the specification's, and the standard one where the repository has
// no specification. The project language wins over English.
func pageTemplates(root *os.Root, language string) ([]Template, error) {
	found := make(map[string]Template)
	add := func(files fs.FS, folder, source string) error {
		entries, err := fs.ReadDir(files, folder)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("list %s: %w", folder, err)
		}
		for _, entry := range entries {
			file := entry.Name()
			if !strings.HasPrefix(file, pageTemplatePrefix) || !strings.HasSuffix(file, ".md") {
				continue
			}
			name := "page/" + strings.TrimSuffix(strings.TrimPrefix(file, pageTemplatePrefix), ".md")
			if _, exists := found[name]; exists {
				continue
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("%s is not a regular file", path.Join(folder, file))
			}
			data, err := fs.ReadFile(files, path.Join(folder, file))
			if err != nil {
				return fmt.Errorf("read %s: %w", path.Join(folder, file), err)
			}
			from := source
			if source != StandardSource {
				from = path.Join(folder, file)
			}
			found[name] = Template{Name: name, Source: from, content: data}
		}
		return nil
	}
	languages := []string{language, "en"}
	for _, current := range languages {
		for _, folder := range []string{"custom/templates", "_system/templates"} {
			if err := add(root.FS(), path.Join(specificationRoot, folder, current), ""); err != nil {
				return nil, err
			}
		}
		if _, err := root.Lstat(path.Join(specificationRoot, "_system")); errors.Is(err, fs.ErrNotExist) {
			if err := add(arcstandard.Files, path.Join("_system/templates", current), StandardSource); err != nil {
				return nil, err
			}
		}
	}
	templates := make([]Template, 0, len(found))
	for _, template := range found {
		templates = append(templates, template)
	}
	sort.Slice(templates, func(i, j int) bool { return templates[i].Name < templates[j].Name })
	return templates, nil
}

func readRepositoryTemplate(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return data, nil
}

// ExportTemplate copies the template that applies into the place where the
// repository changes it. It never overwrites a file. A page template comes with
// the licence and notice of its source.
func ExportTemplate(repositoryRoot, language, name string) ([]string, error) {
	templates, err := Templates(repositoryRoot, language)
	if err != nil {
		return nil, err
	}
	for _, template := range templates {
		if template.Name != name {
			continue
		}
		files := make(map[string][]byte)
		switch {
		case name == catalogName:
			files[catalogPath] = template.content
		case strings.HasPrefix(name, "page/"):
			folder := path.Join(specificationRoot, "custom", "templates")
			files[path.Join(folder, language, pageTemplatePrefix+strings.TrimPrefix(name, "page/")+".md")] = template.content
			if err := addLicence(repositoryRoot, folder, files); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("%s is part of the issue catalog; export %q and change the kind there", name, catalogName)
		}
		return WriteSpecification(repositoryRoot, files)
	}
	return nil, fmt.Errorf("no template %q; `templates list` names them", name)
}

// addLicence adds the licence text and the notice below folder, unless they are
// there already.
func addLicence(repositoryRoot, folder string, files map[string][]byte) error {
	for _, file := range []string{"NOTICE.md", "LICENSE-CC-BY-SA-4.0.txt"} {
		target := path.Join(folder, file)
		if _, err := os.Lstat(path.Join(repositoryRoot, target)); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("inspect %s: %w", target, err)
		}
		data, err := arcstandard.Files.ReadFile(path.Join("_system", file))
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		files[target] = data
	}
	return nil
}
