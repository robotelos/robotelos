// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	textm "github.com/yuin/goldmark/text"
)

// WikiLink represents one wiki reference in Markdown text, excluding code.
// Start and End are byte offsets in the original document.
type WikiLink struct {
	Target   string
	Label    string
	Fragment string
	Line     int
	Start    int
	End      int
}

// ParseWikiLinks finds wiki links in Markdown text while ignoring code spans,
// fenced/indented code blocks, and escaped literal delimiters.
func ParseWikiLinks(source []byte) []WikiLink {
	document := goldmark.DefaultParser().Parse(textm.NewReader(source))
	type span struct{ start, end int }
	var spans []span
	_ = ast.Walk(document, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node.(type) {
		case *ast.CodeSpan, *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock, *ast.RawHTML:
			return ast.WalkSkipChildren, nil
		}
		text, ok := node.(*ast.Text)
		if !ok {
			return ast.WalkContinue, nil
		}
		segment := text.Segment
		start, end := segment.Start, segment.Stop
		if start < 0 || end > len(source) || start >= end {
			return ast.WalkContinue, nil
		}
		spans = append(spans, span{start: start, end: end})
		return ast.WalkContinue, nil
	})
	var links []WikiLink
	for index := 0; index < len(spans); {
		start, end := spans[index].start, spans[index].end
		index++
		for index < len(spans) && spans[index].start <= end {
			if spans[index].end > end {
				end = spans[index].end
			}
			index++
		}
		links = append(links, parseWikiLinkText(source, start, end)...)
	}
	return links
}

func parseWikiLinkText(source []byte, start, end int) []WikiLink {
	var links []WikiLink
	for offset := start; offset+1 < end; {
		open := bytes.Index(source[offset:end], []byte("[["))
		if open < 0 {
			break
		}
		open += offset
		if isEscaped(source, open) {
			offset = open + 2
			continue
		}
		closeRelative := bytes.Index(source[open+2:end], []byte("]]"))
		if closeRelative < 0 {
			break
		}
		closeAt := open + 2 + closeRelative
		inside := strings.TrimSpace(string(source[open+2 : closeAt]))
		if inside != "" {
			targetAndFragment, label, hasLabel := strings.Cut(inside, "|")
			target, fragment, hasFragment := strings.Cut(strings.TrimSpace(targetAndFragment), "#")
			target = strings.TrimSpace(target)
			fragment = strings.TrimSpace(fragment)
			if target != "" {
				link := WikiLink{Target: target, Start: open, End: closeAt + 2, Line: bytes.Count(source[:open], []byte{'\n'}) + 1}
				if hasLabel {
					link.Label = strings.TrimSpace(label)
				}
				if hasFragment {
					link.Fragment = fragment
				}
				links = append(links, link)
			}
		}
		offset = closeAt + 2
	}
	return links
}

func isEscaped(source []byte, offset int) bool {
	backslashes := 0
	for index := offset - 1; index >= 0 && source[index] == '\\'; index-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func escapeMarkdownPlaceholders(source []byte) []byte {
	return escapeRawHTML(source, isMarkdownPlaceholder)
}

// escapeRawHTML shows the matching inline HTML tags as text.
func escapeRawHTML(source []byte, matches func([]byte) bool) []byte {
	document := goldmark.DefaultParser().Parse(textm.NewReader(source))
	type replacement struct {
		start, end int
		text       []byte
	}
	var replacements []replacement
	_ = ast.Walk(document, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		raw, ok := node.(*ast.RawHTML)
		if !ok {
			return ast.WalkContinue, nil
		}
		for i := range raw.Segments.Len() {
			segment := raw.Segments.At(i)
			text := segment.Value(source)
			if !matches(text) {
				continue
			}
			replacements = append(replacements, replacement{
				start: segment.Start, end: segment.Stop, text: []byte(html.EscapeString(string(text))),
			})
		}
		return ast.WalkContinue, nil
	})
	if len(replacements) == 0 {
		return source
	}
	var output bytes.Buffer
	position := 0
	for _, replacement := range replacements {
		if replacement.start < position || replacement.end > len(source) {
			continue
		}
		output.Write(source[position:replacement.start])
		output.Write(replacement.text)
		position = replacement.end
	}
	output.Write(source[position:])
	return output.Bytes()
}

func isMarkdownPlaceholder(value []byte) bool {
	switch string(value) {
	case "<account>", "<id>", "<file>":
		return true
	default:
		return false
	}
}
