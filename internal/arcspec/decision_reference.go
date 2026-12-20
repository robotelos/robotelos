// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

const canonicalADRURL = "https://github.com/robotelos/robotelos/blob/main/docs/adr/"

var canonicalADRProvenance = regexp.MustCompile(`(?m)^> follows \[\[MADR\]\]\. Mirrors robotelos \[ADR [0-9]{4}\]\(https://github\.com/robotelos/robotelos/blob/main/docs/adr/([0-9]{4}-[a-z0-9-]+\.md)\); the ADR is the authority`)

type adrReference struct {
	file   string
	status string
}

// UseCanonicalADRReferences links documented mirrors to the authoritative
// repository ADRs. Unmapped decisions remain stable IDs in rendered views.
func (model *Model) UseCanonicalADRReferences(adrFiles fs.FS) error {
	references := make(map[string]adrReference)
	for _, entity := range sortedEntities(model, "decision-record") {
		provenance := canonicalADRProvenance.FindAllStringSubmatch(entity.Body, 2)
		if len(provenance) != 1 {
			continue
		}
		file := provenance[0][1]
		data, err := fs.ReadFile(adrFiles, file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read canonical ADR %s: %w", file, err)
		}
		references[entity.ID] = adrReference{file: file, status: readADRStatus(string(data))}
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
