// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing/fstest"

	arcstandard "github.com/robotelos/robotelos/architecture/arc"
	"github.com/robotelos/robotelos/internal/arcspec/metamodel"
)

const (
	specificationRoot = "architecture/arc"
	historyIndexPath  = "architecture/arc-history-index.tsv"
)

var languagePattern = regexp.MustCompile(`^[a-z]{2}$`)

// SpecificationFiles lists what a new specification consists of: the standard
// metamodel, templates and anchors with their licence, a project configuration
// that names nothing of this repository, and the empty folders of every page
// type. Paths are relative to the repository root.
func SpecificationFiles(name, language string) (map[string][]byte, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return nil, errors.New("the system name must be one non-empty line")
	}
	if !languagePattern.MatchString(language) {
		return nil, fmt.Errorf("language %q is not a two-letter ISO 639-1 code", language)
	}
	standard := fstest.MapFS{}
	err := fs.WalkDir(arcstandard.Files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := arcstandard.Files.ReadFile(file)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		standard[file] = &fstest.MapFile{Data: data}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read standard specification: %w", err)
	}
	standard["_system/wiki.yaml"] = &fstest.MapFile{Data: []byte("# Project identity of this specification.\n" +
		"system_name: " + strconv.Quote(name) + "\nlanguage: " + strconv.Quote(language) + "\n")}
	standard["_system/index.md"] = &fstest.MapFile{Data: []byte("# Index\n\nContent catalog, one line per page, grouped by type.\n")}
	pages, err := metamodel.Load(standard)
	if err != nil {
		return nil, fmt.Errorf("load standard metamodel: %w", err)
	}
	files := make(map[string][]byte, len(standard))
	for file, content := range standard {
		files[path.Join(specificationRoot, file)] = content.Data
	}
	folders := []string{"wiki", "raw/sources"}
	for _, typeName := range pages.TypeNames() {
		kind, _ := pages.Type(typeName)
		folders = append(folders, kind.Folder)
	}
	for _, folder := range folders {
		files[path.Join(specificationRoot, folder, ".gitkeep")] = []byte{}
	}
	files[historyIndexPath] = []byte(historicalIDHeader + "\n")
	return files, nil
}

// WriteSpecification writes the files of a new specification below the
// repository root. It refuses a repository that already has any of them and a
// path through a symlink, before it writes anything.
func WriteSpecification(repositoryRoot string, files map[string][]byte) (written []string, retErr error) {
	root, err := os.OpenRoot(repositoryRoot)
	if err != nil {
		return nil, fmt.Errorf("open repository root: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, root.Close()) }()
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := requireFreePath(root, name); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return written, fmt.Errorf("create folder of %s: %w", name, err)
		}
		file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return written, fmt.Errorf("create %s: %w", name, err)
		}
		_, writeErr := file.Write(files[name])
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return written, fmt.Errorf("write %s: %w", name, err)
		}
		written = append(written, name)
	}
	return written, nil
}

// requireFreePath reports whether nothing is at name and every existing folder
// above it is a real folder.
func requireFreePath(root *os.Root, name string) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		current := path.Join(parts[:i+1]...)
		info, err := root.Lstat(current)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return fmt.Errorf("inspect %s: %w", current, err)
		case info.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s is a symlink; symlink paths are not allowed", current)
		case i == len(parts)-1:
			return fmt.Errorf("%s already exists; this command never overwrites a file", current)
		case !info.IsDir():
			return fmt.Errorf("%s is not a folder", current)
		}
	}
	return nil
}
