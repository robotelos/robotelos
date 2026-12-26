// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
)

const canonicalADRURL = "https://github.com/robotelos/robotelos/blob/main/docs/adr/"

var canonicalADRProvenance = regexp.MustCompile(`(?m)^> follows \[\[MADR\]\]\. Mirrors robotelos \[ADR [0-9]{4}\]\(https://github\.com/robotelos/robotelos/blob/main/docs/adr/([0-9]{4}-[a-z0-9-]+\.md)\); the ADR is the authority`)

type adrReference struct {
	file   string
	number string
	status string
}

// UseCanonicalADRReferences links documented mirrors to the authoritative
// repository ADRs. Unmapped decisions remain stable IDs in rendered views.
func (model *Model) UseCanonicalADRReferences(directory string) error {
	if err := rejectSymlinkAncestors(directory); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("inspect canonical ADR directory: %w", err)
	}
	root, err := os.OpenRoot(directory)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("open canonical ADR directory: %w", err)
	}
	if root != nil {
		defer func() { _ = root.Close() }()
	}
	references := make(map[string]adrReference)
	for _, entity := range sortedEntities(model, "decision-record") {
		provenance := canonicalADRProvenance.FindAllStringSubmatch(entity.Body, 2)
		if len(provenance) != 1 {
			continue
		}
		file := provenance[0][1]
		number, _, _ := strings.Cut(file, "-")
		references[entity.ID] = adrReference{number: number}
		if root == nil {
			continue
		}
		info, err := root.Lstat(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect canonical ADR %s: %w", file, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("canonical ADR %s is not a regular file", file)
		}
		data, err := root.ReadFile(file)
		if err != nil {
			return fmt.Errorf("read canonical ADR %s: %w", file, err)
		}
		references[entity.ID] = adrReference{file: file, number: number, status: readADRStatus(string(data))}
	}
	model.adrReferences = references
	return nil
}

func readADRStatus(document string) string {
	var status []string
	for line := range strings.SplitSeq(document, "\n") {
		if len(status) > 0 {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				break
			}
			status = append(status, trimmed)
			continue
		}
		if strings.HasPrefix(line, "## ") {
			break
		}
		if rest, ok := strings.CutPrefix(line, "- **Status:** "); ok {
			if rest = strings.TrimSpace(rest); rest != "" {
				status = append(status, rest)
			}
		}
	}
	return strings.Join(status, " ")
}
