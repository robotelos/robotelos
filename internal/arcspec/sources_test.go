// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCapturedOriginalsStayUnchanged(t *testing.T) {
	root := t.TempDir()
	record := func(id, origin, content string) {
		writeModelFixture(t, root, "raw/sources/"+id+"-source.md", "---\nid: "+id+"\ntype: source\ntitle: Source\nstatus: ingested\norigin: "+origin+
			fmt.Sprintf("\nsha256: %x\n---\n", sha256.Sum256([]byte(content))))
	}
	writeModelFixture(t, root, "wiki/goals/GOAL-1.md", "---\nid: GOAL-1\ntype: goal\ntitle: Goal\n---\n")
	record("SRC-1", "raw/ingested/interview.md", "as captured\n")
	record("SRC-2", "https://example.org/issue", "")
	writeModelFixture(t, root, "raw/ingested/interview.md", "as captured\n")
	findings, err := CheckCapturedOriginals(root)
	if err != nil || len(findings) != 0 {
		t.Fatalf("unchanged originals: %v, %v", findings, err)
	}

	writeModelFixture(t, root, "raw/ingested/interview.md", "edited\n")
	writeModelFixture(t, root, "raw/ingested/unknown.md", "new\n")
	record("SRC-3", "raw/ingested/gone.md", "")
	if err := os.Symlink("interview.md", filepath.Join(root, "raw", "ingested", "link.md")); err != nil {
		t.Fatal(err)
	}
	record("SRC-4", "raw/ingested/link.md", "edited\n")
	findings, err = CheckCapturedOriginals(root)
	if err != nil {
		t.Fatal(err)
	}
	report := strings.Join(findings, "\n")
	for _, want := range []string{
		"raw/ingested/interview.md: differs from the sha256 in raw/sources/SRC-1-source.md",
		"raw/ingested/unknown.md: no source record",
		"SRC-3-source.md: raw/ingested/gone.md does not exist",
		"raw/ingested/link.md: not a regular file",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report does not contain %q:\n%s", want, report)
		}
	}
	if len(findings) != 4 {
		t.Errorf("%d findings, want 4:\n%s", len(findings), report)
	}
}

func TestRepositoryKeepsItsCapturedOriginals(t *testing.T) {
	findings, err := CheckCapturedOriginals(filepath.Join("..", "..", "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		t.Error(finding)
	}
}
