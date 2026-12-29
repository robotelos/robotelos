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
	"slices"
	"strconv"
	"strings"
)

// DecisionEntryCommand creates the entry of an ADR in the specification.
const DecisionEntryCommand = "go run ./cmd/robotelos-arc spec decision docs/adr/%s --write"

const decisionProvenance = "> follows [[MADR]]. Mirrors robotelos [ADR %s](" + canonicalADRURL + "%s); the ADR is the authority, and this page is generated from it."

// adrSummaryHeading is the section of an ADR that a reader needs first. It
// states the problem, the options and the decision in plain words.
const adrSummaryHeading = "In short"

const repositoryURL = "https://github.com/robotelos/robotelos/"

var (
	adrFilePattern  = regexp.MustCompile(`^(\d{4})-[a-z0-9-]+\.md$`)
	adrTitlePattern = regexp.MustCompile(`^# ADR \d{4}: (.+)$`)
	adrDatePattern  = regexp.MustCompile(`(?m)^- \*\*Date:\*\* (\d{4}-\d{2}-\d{2})\b`)
	adrHeadBullet   = regexp.MustCompile(`^- \*\*([^*:]+):\*\*`)
	adrInlineLink   = regexp.MustCompile(`\]\(([^()\s]+)\)`)
)

// adrDocument is an ADR split into the parts that its page arranges anew.
type adrDocument struct {
	title   string
	head    string // the lines between the title and the first section
	summary string // the text of the section "In short"
	body    string // all other sections
}

func parseADR(document string) adrDocument {
	document = strings.TrimSpace(strings.ReplaceAll(document, "\r\n", "\n"))
	var result adrDocument
	first, rest, _ := strings.Cut(document, "\n")
	if match := adrTitlePattern.FindStringSubmatch(first); match != nil {
		result.title = strings.TrimSpace(match[1])
	}
	if !strings.HasPrefix(first, "# ") {
		rest = document
	}
	section, fenced := -1, false
	var sections []string
	var head strings.Builder
	for line := range strings.Lines(rest) {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "## ") {
			sections = append(sections, "")
			section++
		}
		if section < 0 {
			head.WriteString(line)
			continue
		}
		sections[section] += line
	}
	result.head = strings.TrimSpace(head.String())
	sections = slices.DeleteFunc(sections, func(text string) bool {
		heading, content, _ := strings.Cut(text, "\n")
		if result.summary != "" || strings.TrimSpace(heading) != "## "+adrSummaryHeading {
			return false
		}
		result.summary = strings.TrimSpace(content)
		return result.summary != ""
	})
	result.body = strings.TrimSpace(strings.Join(sections, ""))
	return result
}

// page returns the text of the decision page: the summary first, then what the
// ADR states above its sections, then the ADR itself. The status is left out,
// because the page shows it above the text.
func (document adrDocument) page(routes map[string]string) string {
	var parts []string
	if document.summary != "" {
		parts = append(parts, "## "+adrSummaryHeading, document.summary)
	}
	if head := withoutADRStatus(document.head); head != "" {
		parts = append(parts, "## Scope and state", head)
	}
	if document.body != "" {
		parts = append(parts, document.body)
	}
	return string(escapeRawHTML([]byte(rewriteADRLinks(strings.Join(parts, "\n\n"), routes)), func([]byte) bool { return true }))
}

func withoutADRStatus(head string) string {
	var kept strings.Builder
	skipping := false
	for line := range strings.Lines(head) {
		if match := adrHeadBullet.FindStringSubmatch(line); match != nil {
			skipping = match[1] == "Status"
		} else if line[0] != ' ' && line[0] != '\t' {
			skipping = false
		}
		if !skipping {
			kept.WriteString(line)
		}
	}
	return strings.TrimSpace(kept.String())
}

// rewriteADRLinks points links between ADRs to their pages, and links to other
// files of the repository to GitHub.
func rewriteADRLinks(text string, routes map[string]string) string {
	return adrInlineLink.ReplaceAllStringFunc(text, func(link string) string {
		target := link[2 : len(link)-1]
		if strings.HasPrefix(target, "#") || strings.HasPrefix(target, "/") || strings.Contains(target, ":") {
			return link
		}
		file, fragment, hasFragment := strings.Cut(target, "#")
		if hasFragment {
			fragment = "#" + fragment
		}
		resolved := path.Join("docs/adr", file)
		if route := routes[strings.TrimPrefix(resolved, "docs/adr/")]; route != "" {
			return "](" + route + fragment + ")"
		}
		if strings.HasPrefix(resolved, "../") {
			return link
		}
		kind := "blob/main/"
		if strings.HasSuffix(file, "/") {
			kind = "tree/main/"
		}
		return "](" + repositoryURL + kind + resolved + fragment + ")"
	})
}

// CheckDecisionEntries reports every ADR without exactly one entry in the
// specification, every entry without its ADR, every entry with a text of its
// own, and every ADR that cannot be read without knowing the code.
func CheckDecisionEntries(model *Model, directory string) ([]string, error) {
	entries := make(map[string][]string)
	var findings []string
	for _, entity := range sortedEntities(model, "decision-record") {
		match := canonicalADRProvenance.FindAllStringSubmatch(entity.Body, 2)
		if len(match) != 1 {
			findings = append(findings, entity.Path+": a decision entry names its ADR in one line; the decision itself belongs to docs/adr")
			continue
		}
		file := match[0][1]
		entries[file] = append(entries[file], entity.ID)
		if body := strings.TrimSpace(entity.Body); strings.Count(body, "\n") != 2 || !strings.HasPrefix(body, "# ") {
			findings = append(findings, entity.Path+": a decision entry holds only its title and the line that names its ADR; move other text to docs/adr/"+file)
		}
	}
	documents, err := os.ReadDir(directory)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read ADR directory: %w", err)
	}
	known := make(map[string]bool, len(documents))
	for _, document := range documents {
		file := document.Name()
		if !adrFilePattern.MatchString(file) {
			continue
		}
		known[file] = true
		switch ids := entries[file]; {
		case len(ids) == 0:
			findings = append(findings, fmt.Sprintf("docs/adr/%s: no entry in the architecture specification; run: "+DecisionEntryCommand, file, file))
		case len(ids) > 1:
			findings = append(findings, fmt.Sprintf("docs/adr/%s: more than one entry: %s", file, strings.Join(ids, ", ")))
		}
		data, err := os.ReadFile(path.Join(directory, file))
		if err != nil {
			return nil, fmt.Errorf("read ADR: %w", err)
		}
		content := parseADR(string(data))
		if content.title == "" {
			findings = append(findings, "docs/adr/"+file+`: the first line must be "# ADR NNNN: title"`)
		}
		if content.summary == "" {
			findings = append(findings, "docs/adr/"+file+`: no section "## In short" with the problem, the options and the decision in plain words`)
		}
		if strings.Contains(string(data), "{{<") || strings.Contains(string(data), "{{%") {
			findings = append(findings, "docs/adr/"+file+": Hugo shortcode delimiters are not allowed")
		}
	}
	for file, ids := range entries {
		if !known[file] {
			findings = append(findings, fmt.Sprintf("%s: docs/adr/%s does not exist", strings.Join(ids, ", "), file))
		}
	}
	slices.Sort(findings)
	return findings, nil
}

// GenerateDecisionEntry renders and validates the entry of an ADR without
// writing it. The entry holds the stable ID, the ADR and the links; the text of
// the decision stays in the ADR.
func GenerateDecisionEntry(architectureRoot, historyIndex, adrFile, date string, links map[string][]string) (Draft, error) {
	file := path.Base(strings.ReplaceAll(adrFile, `\`, "/"))
	match := adrFilePattern.FindStringSubmatch(file)
	if match == nil {
		return Draft{}, fmt.Errorf("%s is not an ADR file name such as 0001-short-title.md", file)
	}
	data, err := os.ReadFile(adrFile)
	if err != nil {
		return Draft{}, fmt.Errorf("read ADR: %w", err)
	}
	title := parseADR(string(data)).title
	if title == "" {
		return Draft{}, fmt.Errorf(`%s: the first line must be "# ADR %s: title"`, file, match[1])
	}
	model, err := LoadModel(architectureRoot)
	if err != nil {
		return Draft{}, fmt.Errorf("load architecture model: %w", err)
	}
	for _, entity := range sortedEntities(model, "decision-record") {
		if reference := canonicalADRProvenance.FindStringSubmatch(entity.Body); len(reference) > 1 && reference[1] == file {
			return Draft{}, fmt.Errorf("%s already has the entry %s", file, entity.ID)
		}
	}
	draft, err := GenerateDraft(architectureRoot, historyIndex, DraftInput{Kind: "decision-record", Title: title, Date: date, Links: links})
	if err != nil {
		return Draft{}, err
	}
	front, _, found := strings.Cut(strings.TrimPrefix(string(draft.Content), "---\n"), "\n---\n")
	if !found {
		return Draft{}, errors.New("the decision template has no front matter")
	}
	decided := ""
	if match := adrDatePattern.FindStringSubmatch(string(data)); match != nil {
		decided = match[1]
	}
	for field, value := range map[string]string{
		"kind": "architecture", "tags": "[decision-record, adr-" + match[1] + "]",
		"aliases": "[" + strconv.Quote("ADR "+match[1]) + "]", "decided": decided,
	} {
		if value == "" {
			continue
		}
		pattern := regexp.MustCompile(`(?m)^` + field + `:.*$`)
		if !pattern.MatchString(front) {
			return Draft{}, fmt.Errorf("the decision template has no %s field", field)
		}
		front = pattern.ReplaceAllLiteralString(front, field+": "+value)
	}
	draft.Content = fmt.Appendf(nil, "---\n%s\n---\n\n# %s\n\n"+decisionProvenance+"\n", front, markdownHeading(title), match[1], file)
	if err := validateDraftModel(model, draft.Path, draft.Content); err != nil {
		return Draft{}, err
	}
	return draft, nil
}
