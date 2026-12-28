// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// A calendar repeats in every week. For "every second Friday" a small model writes every Friday, and code cannot see it: the number is a
// word, and code holds no word of any language. So a schedule that repeats every day or every week is asked about once more, in a small
// question of its own that says nothing of schedules and their fields (robotelos/robotelos#931): does the request name such a rhythm at all?

// The answers to the question for the rhythm.
const (
	RhythmPlain = "plain" // every day, the same weekdays of every week, every so many minutes or hours
	RhythmOther = "other" // days, weeks or months are left out or counted
)

// UnsupportedRhythm is the reason that is told when the request names a rhythm that a schedule cannot have.
const UnsupportedRhythm = "a schedule with a time of day repeats every day or on the same weekdays of every week and cannot leave out days or weeks; without a time of day it can repeat every so many hours, days or weeks; it cannot follow the date of a month"

// maxRhythmEnglish bounds the translation, which only leads the model to its answer and is not used.
const maxRhythmEnglish = 300

// NeedsRhythm says whether the schedule claims a rhythm of every day or every week, which the request may not mean. A period in minutes or
// hours, or of several days or weeks, claims none.
func (s Standing) NeedsRhythm() bool {
	const day = 24 * time.Hour
	return s.Calendar != nil || s.Every == day || s.Every == 7*day
}

// RhythmInput is what the question for the rhythm is asked with: the words of the person, answers included. The words that the plan quotes
// are not enough, because the plan may leave out the one that matters.
type RhythmInput struct {
	Request string `json:"request"`
}

// RenderRhythm builds the prompt of the question.
func RenderRhythm(in RhythmInput) (system, user string, err error) {
	if strings.TrimSpace(in.Request) == "" {
		return "", "", errors.New("taskplanner: the rhythm of no request")
	}
	return prompts.Rhythm().Text, "<request>" + escape(in.Request) + "</request>\n", nil
}

// RhythmSchema limits the answer. The translation comes first, so that the rhythm is decided from it.
func RhythmSchema() (json.RawMessage, error) {
	raw, err := json.Marshal(ordered{
		{"type", "object"},
		{"required", []string{AnswerKey}},
		{"additionalProperties", false},
		{"properties", ordered{{AnswerKey, ordered{
			{"type", "object"},
			{"required", []string{"english", "rhythm"}},
			{"additionalProperties", false},
			{"properties", ordered{{"english", bounded(maxRhythmEnglish)}, {"rhythm", enum(RhythmPlain, RhythmOther)}}},
		}}}},
	})
	if err != nil {
		return nil, fmt.Errorf("taskplanner: encode the rhythm schema: %w", err)
	}
	return raw, nil
}

// DecodeRhythm reads the answer: RhythmPlain or RhythmOther. Anything else is malformed.
func DecodeRhythm(raw json.RawMessage) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var a struct {
		English string `json:"english"`
		Rhythm  string `json:"rhythm"`
	}
	if err := dec.Decode(&a); err != nil {
		return "", fmt.Errorf("%w: the rhythm: %w", ErrMalformed, err)
	}
	if a.Rhythm != RhythmPlain && a.Rhythm != RhythmOther {
		return "", fmt.Errorf("%w: %q is not a rhythm", ErrMalformed, a.Rhythm)
	}
	return a.Rhythm, nil
}
