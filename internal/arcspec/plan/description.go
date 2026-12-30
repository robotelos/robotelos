// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// A task description holds the implementation detail of a task and may have several lines.

// NormalizeDescription gives a description the line endings and margins it is stored with.
func NormalizeDescription(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.TrimRight(strings.TrimLeft(value, "\n"), " \t\n")
}

func validateDescription(value string) error {
	if !strings.Contains(value, "\n") {
		return nil
	}
	if value != NormalizeDescription(value) {
		return errors.New("description has Windows line endings or empty lines at its start or end")
	}
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return errors.New("description holds a control character")
	}
	// The parser finds the plan by these markers, and a code block does not escape them.
	if strings.Contains(value, "<!-- robotelos-") {
		return errors.New("description must not hold a robotelos marker comment")
	}
	return nil
}

// writeDescription projects one line as text, as before, and several lines as a code block below
// the task. In a code block nothing turns into a check box, a heading or a mention.
func writeDescription(out *strings.Builder, value string) {
	if value == "" {
		return
	}
	if !strings.Contains(value, "\n") {
		fmt.Fprintf(out, "  %s\n", markdownText(value))
		return
	}
	fence := "```"
	for strings.Contains(value, fence) {
		fence += "`"
	}
	fmt.Fprintf(out, "  %smarkdown\n", fence)
	for line := range strings.SplitSeq(value, "\n") {
		if line != "" {
			out.WriteString("  " + line)
		}
		out.WriteByte('\n')
	}
	fmt.Fprintf(out, "  %s\n", fence)
}
