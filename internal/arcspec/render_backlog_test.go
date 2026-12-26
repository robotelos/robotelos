// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

func TestBacklogTitleRendersAsPlainText(t *testing.T) {
	title := "See https://example.test/guide, www.example.test or docs@example.test"
	snapshot := IssueSnapshot{Issues: []SnapshotIssue{{Number: 1, URL: "https://github.com/acme/repo/issues/1", Title: title, State: "closed", StateSource: "live"}}}
	page := RenderBacklogView(&Model{}, snapshot, false)
	_, afterStart, _ := bytes.Cut(page, []byte("---\n"))
	_, source, _ := bytes.Cut(afterStart, []byte("\n---\n"))
	var output bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.Linkify)).Convert(source, &output); err != nil {
		t.Fatal(err)
	}
	rendered := output.String()
	if !strings.Contains(rendered, title) || strings.Count(rendered, "<a ") != 1 || !strings.Contains(rendered, `href="https://github.com/acme/repo/issues/1"`) {
		t.Fatalf("issue title should render as text beside the canonical GitHub link: %s", rendered)
	}
}
