// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// message is one SIP message that a phone received or sent.
type message struct {
	received bool
	at       time.Time // in the time zone of the container, like every clock of the lab
	text     string
	// transport is how SIPp says it came or went, for example UDP or TCP. size is the length that SIPp wrote: over UDP the
	// length of the datagram.
	transport string
	size      int
}

type header struct{ name, value string }

var callIDNames = []string{"call-id", "i"}

var (
	// SIPp writes a line with 47 hyphens and the time, one with the transport, the direction and the length, an empty line,
	// and the message.
	traceHead  = regexp.MustCompile(`(?m)^-{47} (.*?)\r?\n(\S+) (?:control )?message (received|sent) \[([0-9]{1,9})\] bytes:\r?\n\r?\n`)
	emptyLine  = regexp.MustCompile(`\r?\n\r?\n`)
	foldedLine = regexp.MustCompile(`\r?\n[ \t]+`)
)

// readTrace reads the message trace of SIPp. A time that it cannot read is an error: without it nobody can say what came first.
func readTrace(trace string) ([]message, error) {
	heads := traceHead.FindAllStringSubmatchIndex(trace, -1)
	messages := make([]message, 0, len(heads))
	for i, head := range heads {
		end := len(trace)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		at, err := time.ParseInLocation("2006-01-02T15:04:05", trace[head[2]:head[3]], time.Local)
		if err != nil {
			return nil, fmt.Errorf("read the trace of SIPp: %w", err)
		}
		size, _ := strconv.Atoi(trace[head[8]:head[9]]) // at most nine digits, by the pattern
		messages = append(messages, message{
			received: trace[head[6]:head[7]] == "received", at: at, text: trace[head[1]:end],
			transport: trace[head[4]:head[5]], size: size,
		})
	}
	return messages, nil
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

// values returns the values of the headers with one of these names.
func (m message) values(names ...string) []string {
	var found []string
	for _, h := range m.headers() {
		if slices.Contains(names, h.name) {
			found = append(found, h.value)
		}
	}
	return found
}

// answersInvite says whether the message is an answer to an INVITE. A CANCEL and a BYE have answers of their own.
func (m message) answersInvite() bool {
	return strings.HasPrefix(m.text, "SIP/2.0 ") &&
		slices.ContainsFunc(m.values("cseq"), func(value string) bool { return strings.HasSuffix(value, " INVITE") })
}

// belongsTo says whether the message is part of the call with this token. Its Call-ID is "<token>-1@<address>".
func (m message) belongsTo(token string) bool {
	return slices.ContainsFunc(m.values(callIDNames...), func(id string) bool { return strings.HasPrefix(id, token+"-") })
}

// vias returns the Via entries, the newest first. Every server that passes a request on adds one.
func (m message) vias() []string {
	var entries []string
	for _, value := range m.values("via", "v") {
		for entry := range strings.SplitSeq(value, ",") {
			entries = append(entries, strings.TrimSpace(entry))
		}
	}
	return entries
}
