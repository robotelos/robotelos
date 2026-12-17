// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"fmt"
	"slices"
	"strings"
)

// SharedCall makes a scenario a phone call between the user and another person. They say the lines of Before, both hear Notice, and the
// assistant joins; then the conversation of the spec runs. When it is over the assistant is sent away, and they say the lines of After.
// Over text nothing of it is run. The lines are said as written: the modifiers of the spec do not touch them.
type SharedCall struct {
	Other  CallPerson `json:"other"`
	Before []CallLine `json:"before,omitempty"`
	Notice string     `json:"notice"`
	After  []CallLine `json:"after,omitempty"`
}

// CallPerson is the second person of a shared call.
type CallPerson struct {
	Name string `json:"name"`
	// TTSVoice is the provider voice the person speaks with; empty: the caller's default.
	TTSVoice string `json:"tts_voice,omitempty"`
}

// CallLine is one line that a person says to the other without the assistant.
type CallLine struct {
	By  string `json:"by"` // LineByUser or LineByOther
	Say string `json:"say"`
}

// Who says a line of a shared call.
const (
	LineByUser  = "user"
	LineByOther = "other"
)

// The most lines of a shared call. The lines before must fit the time of the run and the lines after the time of the dismissal.
const (
	maxLinesBefore = 10
	maxLinesAfter  = 4
)

// validateCall checks the call block.
func (s Spec) validateCall() error {
	c := s.Call
	if c == nil {
		return nil
	}
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
	}
	if strings.TrimSpace(c.Other.Name) == "" {
		return bad("call.other.name is required")
	}
	if strings.TrimSpace(c.Notice) == "" {
		return bad("call.notice is required: both people are told that the assistant joins")
	}
	for _, part := range []struct {
		name  string
		lines []CallLine
		most  int
	}{{"before", c.Before, maxLinesBefore}, {"after", c.After, maxLinesAfter}} {
		if len(part.lines) > part.most {
			return bad("call.%s has at most %d lines", part.name, part.most)
		}
		for i, l := range part.lines {
			if l.By != LineByUser && l.By != LineByOther {
				return bad("call.%s[%d]: by is %s or %s, not %q", part.name, i, LineByUser, LineByOther, l.By)
			}
			if strings.TrimSpace(l.Say) == "" {
				return bad("call.%s[%d] needs something to say", part.name, i)
			}
		}
	}
	leaves := func(u Utterance) bool { return u.Hangup || u.Rejoin }
	if leaves(s.Start) || slices.ContainsFunc(s.Branches, func(b Branch) bool { return leaves(b.Then) }) {
		return bad("a spec with a call block has no hangup or rejoin step")
	}
	return nil
}
