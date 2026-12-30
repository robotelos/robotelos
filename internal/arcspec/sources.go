// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

const capturedOriginals = "raw/ingested"

// CheckCapturedOriginals reports every captured original that differs from the
// hash in its source record, and every file without such a record. The originals
// are the evidence of the requirements, so nobody edits them after the capture.
func CheckCapturedOriginals(architectureRoot string) ([]string, error) {
	root, err := openArchitectureRoot(architectureRoot)
	if err != nil {
		return nil, fmt.Errorf("open architecture sources: %w", err)
	}
	defer func() { _ = root.Close() }()
	model, err := LoadModel(architectureRoot)
	if err != nil {
		return nil, fmt.Errorf("load architecture sources: %w", err)
	}
	var findings []string
	recorded := make(map[string]bool)
	for _, source := range sortedEntities(model, "source") {
		record, err := root.ReadFile(source.Path)
		if err != nil {
			return nil, fmt.Errorf("read source record: %w", err)
		}
		origin, hash := sourceField(record, "origin"), sourceField(record, "sha256")
		if !strings.HasPrefix(origin, capturedOriginals+"/") {
			continue
		}
		recorded[origin] = true
		info, err := root.Lstat(origin)
		if errors.Is(err, fs.ErrNotExist) {
			findings = append(findings, source.Path+": "+origin+" does not exist")
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect captured original: %w", err)
		}
		if !info.Mode().IsRegular() {
			findings = append(findings, origin+": not a regular file")
			continue
		}
		data, err := root.ReadFile(origin)
		if err != nil {
			return nil, fmt.Errorf("read captured original: %w", err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != hash {
			findings = append(findings, origin+": differs from the sha256 in "+source.Path+"; a captured original is never edited, capture the new version as a new source")
		}
	}
	files, err := fs.ReadDir(root.FS(), capturedOriginals)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read captured originals: %w", err)
	}
	for _, file := range files {
		if name := path.Join(capturedOriginals, file.Name()); !recorded[name] && !strings.HasPrefix(file.Name(), ".") {
			findings = append(findings, name+": no source record in raw/sources names this file as its origin")
		}
	}
	slices.Sort(findings)
	return findings, nil
}

// sourceField returns a scalar of the front matter of a source record.
func sourceField(record []byte, field string) string {
	front, _, _ := strings.Cut(strings.TrimPrefix(string(record), "---\n"), "\n---")
	for line := range strings.Lines(front) {
		if value, found := strings.CutPrefix(line, field+":"); found {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return ""
}
