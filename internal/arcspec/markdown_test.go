// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import "testing"

func TestEscapeMarkdownPlaceholdersKeepsLiteralExamplesWithoutTouchingCode(t *testing.T) {
	got := string(escapeMarkdownPlaceholders([]byte("Run robotelos apply -f <file>; in code use `<account>`.")))
	if got != "Run robotelos apply -f &lt;file&gt;; in code use `<account>`." {
		t.Fatalf("escaped markdown = %q", got)
	}
}

func TestParseWikiLinksIgnoresMarkdownCodeAndEscapedLiterals(t *testing.T) {
	content := []byte("See [[GOAL-1#overview|the goal]] and [[FR-2]].\n\n`[[FR-3]]`\n\n```text\n[[FR-4]]\n```\n\\[[FR-5]]\n")
	links := ParseWikiLinks(content)
	if len(links) != 2 {
		t.Fatalf("got %d links, want 2: %#v", len(links), links)
	}
	first := links[0]
	if first.Target != "GOAL-1" || first.Label != "the goal" || first.Fragment != "overview" || first.Line != 1 {
		t.Fatalf("first link = %#v", first)
	}
	second := links[1]
	if second.Target != "FR-2" || second.Line != 1 {
		t.Fatalf("second link = %#v", second)
	}
}

func TestParseWikiLinksPreservesPathTargetsAndLinkOrder(t *testing.T) {
	content := []byte("[[wiki/goals/GOAL-1-purpose]]\n[[FR-2|requirement]]\n")
	links := ParseWikiLinks(content)
	if len(links) != 2 {
		t.Fatalf("got %d links, want 2", len(links))
	}
	if got := links[0].Target; got != "wiki/goals/GOAL-1-purpose" {
		t.Fatalf("first target = %q", got)
	}
	if got := links[1].Label; got != "requirement" {
		t.Fatalf("second label = %q", got)
	}
}
