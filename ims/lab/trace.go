// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"regexp"
	"strings"
)

// message is one SIP message that a phone received or sent.
type message struct {
	received bool
	text     string
}

type header struct{ name, value string }

var (
	// SIPp writes a line with 47 hyphens and the time, one with the direction and the length, an empty line, and the message.
	traceHead  = regexp.MustCompile(`(?m)^-{47} .*\r?\n\S+ (?:control )?message (received|sent) \[[0-9]+\] bytes:\r?\n\r?\n`)
	emptyLine  = regexp.MustCompile(`\r?\n\r?\n`)
	foldedLine = regexp.MustCompile(`\r?\n[ \t]+`)
)

// readTrace reads the message trace of SIPp.
func readTrace(trace string) []message {
	heads := traceHead.FindAllStringSubmatchIndex(trace, -1)
	messages := make([]message, 0, len(heads))
	for i, head := range heads {
		end := len(trace)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		messages = append(messages, message{received: trace[head[2]:head[3]] == "received", text: trace[head[1]:end]})
	}
	return messages
}

// name is the method of a request and the status of an answer, for example INVITE or 486.
func (m message) name() string {
	first, rest, _ := strings.Cut(m.text, " ")
	if first != "SIP/2.0" {
		return first
	}
	status, _, _ := strings.Cut(rest, " ")
	return status
}

// headers returns the headers with their names in lower case.
func (m message) headers() []header {
	head := emptyLine.Split(m.text, 2)[0]
	lines := strings.Split(foldedLine.ReplaceAllString(head, " "), "\n")
	var found []header
	for _, line := range lines[1:] {
		name, value, _ := strings.Cut(line, ":")
		found = append(found, header{strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)})
	}
	return found
}

// belongsTo says whether the message is part of the call with this token. Its Call-ID is "<token>-1@<address>".
func (m message) belongsTo(token string) bool {
	for _, h := range m.headers() {
		if (h.name == "call-id" || h.name == "i") && strings.HasPrefix(h.value, token+"-") {
			return true
		}
	}
	return false
}

// vias returns the Via entries, the newest first. Every server that passes a request on adds one.
func (m message) vias() []string {
	var entries []string
	for _, h := range m.headers() {
		if h.name != "via" && h.name != "v" {
			continue
		}
		for entry := range strings.SplitSeq(h.value, ",") {
			entries = append(entries, strings.TrimSpace(entry))
		}
	}
	return entries
}
