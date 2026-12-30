// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The tools archive carries the licence text and the attribution of the specification templates (ADR 0068).
// GoReleaser writes a single file as dst itself unless strip_parent is set, so without it one of the two is
// dropped with no more than a log line.
func TestTheToolsArchiveKeepsBothSystems42Notices(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Archives []struct {
			Files []yaml.Node `yaml:"files"`
		} `yaml:"archives"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	var shipped []string
	for _, archive := range doc.Archives {
		for _, node := range archive.Files {
			var file struct {
				Src         string `yaml:"src"`
				Dst         string `yaml:"dst"`
				StripParent bool   `yaml:"strip_parent"`
			}
			// A plain string entry has no destination of its own.
			if node.Decode(&file) != nil || file.Dst != "third-party/systems42" {
				continue
			}
			if !file.StripParent {
				t.Errorf("%s needs strip_parent: true", file.Src)
			}
			shipped = append(shipped, filepath.Base(file.Src))
		}
	}
	slices.Sort(shipped)
	if want := []string{"LICENSE-CC-BY-SA-4.0.txt", "NOTICE.md"}; !slices.Equal(shipped, want) {
		t.Errorf("third-party/systems42 holds %v, want %v", shipped, want)
	}
}
