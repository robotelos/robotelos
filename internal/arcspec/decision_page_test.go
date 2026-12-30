// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testADR = `# ADR 0002: Tokens are short-lived

- **Status:** Accepted, 2026-12-01. It
  continues here.
- **Date:** 2026-11-30
- **Depends on:** [ADR 0001](0001-first.md#decision)

## In short

**Problem.** A stolen token worked for ever.

**Decision.** A token ends after an hour, see <tenant>.

## Context

See [the plan](../architecture/plan.md#two), [the folder](../architecture/), [this](#decision) and [the web](https://example.org/a).

` + "```\n## not a heading\n```" + `

## Decision

An hour.
`

func TestDecisionPageStartsWithTheSummaryOfItsADR(t *testing.T) {
	document := parseADR(testADR)
	if document.title != "Tokens are short-lived" {
		t.Fatalf("title = %q", document.title)
	}
	page := document.page(map[string]string{"0001-first.md": "/page/decisions/DR-001-first/"})
	want := `## In short

**Problem.** A stolen token worked for ever.

**Decision.** A token ends after an hour, see &lt;tenant&gt;.

## Scope and state

- **Date:** 2026-11-30
- **Depends on:** [ADR 0001](/page/decisions/DR-001-first/#decision)

## Context

See [the plan](https://github.com/robotelos/robotelos/blob/main/docs/architecture/plan.md#two), [the folder](https://github.com/robotelos/robotelos/tree/main/docs/architecture), [this](#decision) and [the web](https://example.org/a).

` + "```\n## not a heading\n```" + `

## Decision

An hour.`
	if page != want {
		t.Fatalf("page:\n%s\n\nwant:\n%s", page, want)
	}
}

func decisionEntry(id, adr, extra string) string {
	return "---\nid: " + id + "\ntype: decision-record\ntitle: Decision\nstatus: draft\n---\n\n# Decision\n\n" +
		"> follows [[MADR]]. Mirrors robotelos [ADR " + adr[:4] + "](" + canonicalADRURL + adr + "); the ADR is the authority\n" + extra
}

func TestCheckDecisionEntriesNamesEveryGap(t *testing.T) {
	root, adrs := t.TempDir(), t.TempDir()
	for id, content := range map[string]string{
		"DR-001": decisionEntry("DR-001", "0001-good.md", ""),
		"DR-002": decisionEntry("DR-002", "0002-more-text.md", "\n## Context\n\nA copy.\n"),
		"DR-003": decisionEntry("DR-003", "0003-twice.md", ""),
		"DR-004": decisionEntry("DR-004", "0003-twice.md", ""),
		"DR-005": decisionEntry("DR-005", "0005-gone.md", ""),
		"DR-006": "---\nid: DR-006\ntype: decision-record\ntitle: Own\nstatus: draft\n---\n\n# Own\n\nA decision of its own.\n",
	} {
		writeModelFixture(t, root, "wiki/decisions/"+id+"-decision.md", content)
	}
	good := "# ADR 0001: Good\n\n## In short\n\n**Problem.** One.\n"
	for name, content := range map[string]string{
		"0001-good.md": good, "0002-more-text.md": good, "0003-twice.md": good,
		"0006-no-entry.md": "# Something else\n\n## Context\n\n{{< youtube x >}}\n", "README.md": "not an ADR",
	} {
		if err := os.WriteFile(filepath.Join(adrs, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	model, err := LoadModel(root)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckDecisionEntries(model, adrs)
	if err != nil {
		t.Fatal(err)
	}
	report := strings.Join(findings, "\n")
	for _, want := range []string{
		"DR-002-decision.md: a decision entry holds only its title",
		"docs/adr/0003-twice.md: more than one entry: DR-003, DR-004",
		"DR-005: docs/adr/0005-gone.md does not exist",
		"DR-006-decision.md: a decision entry names its ADR in one line",
		"run: go run ./cmd/robotelos-arc spec decision docs/adr/0006-no-entry.md --write",
		`docs/adr/0006-no-entry.md: the first line must be`,
		`docs/adr/0006-no-entry.md: no section "## In short"`,
		"docs/adr/0006-no-entry.md: Hugo shortcode delimiters",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report does not contain %q", want)
		}
	}
	if len(findings) != 8 {
		t.Errorf("%d findings, want 8:\n%s", len(findings), report)
	}
	findings, err = CheckDecisionEntries(&Model{}, filepath.Join(adrs, "missing"))
	if err != nil || len(findings) != 0 {
		t.Errorf("a repository without decisions: %v, %v", findings, err)
	}
}

func TestEveryADRHasItsEntryAndIsPublished(t *testing.T) {
	root := filepath.Join("..", "..")
	model, err := LoadModel(filepath.Join(root, "architecture", "arc"))
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(root, "docs", "adr")
	findings, err := CheckDecisionEntries(model, directory)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		t.Error(finding)
	}
	if err := model.UseLegacyPublicRoutes(strings.NewReader("public_route_custom_domain\tartifact_path\n/decisions/\tdecisions/index.html\n")); err != nil {
		t.Fatal(err)
	}
	if err := model.UseCanonicalADRReferences(directory); err != nil {
		t.Fatal(err)
	}
	files, err := RenderViews(model)
	if err != nil {
		t.Fatal(err)
	}
	const name = "page/decisions/DR-053-metering-allowances-and-billing-use-openmeter-s-data-model-a.md"
	page := string(files[name])
	if !strings.Contains(page, "## In short") || !strings.Contains(page, "/page/decisions/") {
		t.Errorf("a decision written here has no generated page: %s", page)
	}
	if got, want := len(publicEntitiesOfType(model, "decision-record")), strings.Count(string(files["decisions/_index.md"]), "[ADR "); want == 0 || got != want {
		t.Errorf("the site counts %d decisions and lists %d", got, want)
	}
}

func TestGenerateDecisionEntryTakesItsFieldsFromTheADR(t *testing.T) {
	root := filepath.Join("..", "..", "architecture")
	adr := filepath.Join(t.TempDir(), "9999-tokens-are-short-lived.md")
	if err := os.WriteFile(adr, []byte(testADR), 0o644); err != nil {
		t.Fatal(err)
	}
	history := filepath.Join(root, "arc-history-index.tsv")
	draft, err := GenerateDecisionEntry(filepath.Join(root, "arc"), history, adr, "2026-12-29", map[string][]string{"drivers": {"FR-107"}})
	if err != nil {
		t.Fatal(err)
	}
	content := string(draft.Content)
	for _, want := range []string{
		"local-authoring: true\n", "title: \"Tokens are short-lived\"\n", "decided: 2026-11-30\n", "created: 2026-12-29\n",
		"tags: [decision-record, adr-9999]\n", "aliases: [\"ADR 9999\"]\n", "kind: architecture\n", "drivers: [\"[[FR-107]]\"]\n",
		"/docs/adr/9999-tokens-are-short-lived.md); the ADR is the authority",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("entry does not contain %q:\n%s", want, content)
		}
	}
	existing := filepath.Join("..", "..", "docs", "adr", "0041-metering-and-billing-on-the-openmeter-data-model.md")
	if _, err := GenerateDecisionEntry(filepath.Join(root, "arc"), history, existing, "", nil); err == nil || !strings.Contains(err.Error(), "already has the entry DR-053") {
		t.Errorf("second entry for one ADR: %v", err)
	}
	if _, err := GenerateDecisionEntry(filepath.Join(root, "arc"), history, "notes.md", "", nil); err == nil {
		t.Error("a file that is no ADR was accepted")
	}
}

func TestDraftHeadingKeepsAnApostrophe(t *testing.T) {
	if got := markdownHeading("The person's <id> & more"); got != "The person's &lt;id&gt; &amp; more" {
		t.Errorf("heading = %q", got)
	}
}
