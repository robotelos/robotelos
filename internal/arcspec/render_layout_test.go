// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"strings"
	"testing"
)

func TestHideFoldersKeepsWrittenAndGeneratedIndexPages(t *testing.T) {
	site := t.TempDir()
	writeModelFixture(t, site, "product/_index.md", "---\ntitle: Product\n---\n")
	files := map[string][]byte{
		"product/backlog.md":   []byte("backlog"),
		"goals/_index.md":      []byte("goals"),
		"page/goals/GOAL-1.md": []byte("goal"),
	}
	if err := HideFolders(files, site); err != nil {
		t.Fatal(err)
	}
	if _, exists := files["product/_index.md"]; exists {
		t.Error("the written product page was replaced by a hidden one")
	}
	if string(files["goals/_index.md"]) != "goals" {
		t.Error("the generated goal index was replaced")
	}
	for _, name := range []string{"page/_index.md", "page/goals/_index.md"} {
		if !strings.Contains(string(files[name]), "render: never") {
			t.Errorf("%s is not hidden: %q", name, files[name])
		}
	}
}
