// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The day, then the time, of one date-and-time field (docs/architecture/design-reminder-day-then-time.md). A person often gives the
// two halves of a moment in two messages: "tomorrow", then "at 9". A half that is valid on its own is kept on the open question in the
// payload member parts, never in given: an engine from before parts reads given as "this field is answered", which a half is not. Such
// an engine ignores parts, asks the whole field, and refuses a half as it did. The field stays asked until the other half completes it.

// partValue is one half of a local-date-time field: the day as the person said it, with the instant it was said, from which it is
// counted; or the time of day. Unshown says that the time was not in the words of the message that gave it (timeInDoubt): the step then
// waits for the person's yes when the field is complete. It is absent, and so false, for a time that was shown.
type partValue struct {
	Day     *taskplanner.DaySpec `json:"day,omitempty"`
	Time    string               `json:"time,omitempty"`
	At      time.Time            `json:"at"`
	Trigger string               `json:"trigger"`
	Unshown bool                 `json:"unshown,omitempty"`
}

// formatOf is the format the contract the question keeps names for a field, or "".
func (o Obligation) formatOf(field string) string {
	props, _ := o.Schema["properties"].(map[string]any)
	spec, _ := props[field].(map[string]any)
	format, _ := spec["format"].(string)
	return format
}

// half reads a value as one half of an asked local-date-time field: exactly one of the day and the time, and valid on its own. A time is
// HH:MM; a day resolves in the question's zone at the instant it was said. Anything else is no half.
func (o Obligation) half(ask taskplanner.Ask, raw json.RawMessage, at time.Time) (partValue, bool) {
	raw = bytes.TrimSpace(raw)
	if o.formatOf(ask.Field) != "local-date-time" || len(raw) == 0 || raw[0] != '{' {
		return partValue{}, false
	}
	var spoken spokenWhen
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&spoken) != nil || (spoken.Day == nil) == (spoken.Time == "") {
		return partValue{}, false
	}
	if spoken.Time != "" {
		if !isClock(spoken.Time) {
			return partValue{}, false
		}
		return partValue{Time: spoken.Time, At: at}, true
	}
	loc, err := time.LoadLocation(o.Zone)
	if err != nil || o.Zone == "" || at.IsZero() {
		return partValue{}, false
	}
	if _, ok := spoken.Day.ResolveIn(at.In(loc), ask.Past); !ok {
		return partValue{}, false
	}
	return partValue{Day: spoken.Day, At: at}, true
}

// isClock says that a time of day is HH:MM on the 24-hour clock.
func isClock(s string) bool {
	_, err := time.Parse("15:04", s)
	return err == nil && len(s) == len("15:04")
}

// leavesOpen says that a half leaves its field incomplete: the other half is neither kept nor known. A day said in the first request, or
// the day of a guess on offer, is known; a time is never known.
func (o Obligation) leavesOpen(ask taskplanner.Ask, p partValue) bool {
	kept := o.parts[ask.Field]
	if p.Day != nil {
		return kept.Time == ""
	}
	return kept.Day == nil && o.knownDay(ask) == ""
}

// LeavesHalf says that the values give one half of an asked date-and-time field that is valid on its own and leaves the field
// incomplete. Such a message is kept (KeepPartial), not recorded as an answer: as an answer it would be refused, and the half lost. An
// invalid half is no half: recorded as an answer, it is refused with its reason. It reads nothing but the question and the values.
func (o Obligation) LeavesHalf(values map[string]json.RawMessage, at time.Time) bool {
	for _, ask := range o.Asks {
		raw, ok := values[ask.Field]
		if !ok {
			continue
		}
		if p, ok := o.half(ask, raw, at); ok && o.leavesOpen(ask, p) {
			return true
		}
	}
	return false
}

// keptDay is the day a kept half says for a field, resolved at the instant it was said, or "" when no day is kept. ok is false when the
// kept day cannot be worked out.
func (o Obligation) keptDay(ask taskplanner.Ask) (day string, ok bool) {
	p := o.parts[ask.Field]
	if p.Day == nil {
		return "", true
	}
	loc, err := time.LoadLocation(o.Zone)
	if err != nil || o.Zone == "" || p.At.IsZero() {
		return "", false
	}
	return p.Day.ResolveIn(p.At.In(loc), ask.Past)
}

// otherHalfAlone says that a value gives only the half of a field that the kept part does not hold.
func otherHalfAlone(p partValue, raw json.RawMessage) bool {
	var spoken spokenWhen
	if json.Unmarshal(raw, &spoken) != nil {
		return false
	}
	if p.Day != nil {
		return spoken.Day == nil && spoken.Time != ""
	}
	return spoken.Time == "" && spoken.Day != nil
}

// keptAfterRefusal is what a question keeps after a refusal of the answer values (restoreKept). A refusal that names no field of the
// question drops everything kept. One that names fields drops their kept values, and their kept halves unless the refused answer gave only
// the other half: then the time was refused, not the day ("tomorrow", "at 25:00"). changed says that anything was dropped.
func keptAfterRefusal(o Obligation, refused []string, values map[string]json.RawMessage) (kept map[string]keptValue, parts map[string]partValue, changed bool) {
	named := false
	dropKept, dropPart := map[string]bool{}, map[string]bool{}
	for _, ask := range o.asked {
		if !slices.Contains(refused, ask.Field) {
			continue
		}
		named = true
		if _, ok := o.kept[ask.Field]; ok {
			dropKept[ask.Field] = true
		}
		if p, ok := o.parts[ask.Field]; ok && !otherHalfAlone(p, values[ask.Field]) {
			dropPart[ask.Field] = true
		}
	}
	for field, k := range o.kept {
		if named && !dropKept[field] {
			if kept == nil {
				kept = map[string]keptValue{}
			}
			kept[field] = k
		} else {
			changed = true
		}
	}
	for field, p := range o.parts {
		if named && !dropPart[field] {
			if parts == nil {
				parts = map[string]partValue{}
			}
			parts[field] = p
		} else {
			changed = true
		}
	}
	return kept, parts, changed
}

// rewritePayload is the payload of a question with what it keeps: the kept values under given and the kept halves under parts. An empty
// member is not written. The rest of the payload, the asks too, stays.
func rewritePayload(id, payload string, kept map[string]keptValue, parts map[string]partValue) (string, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		return "", fmt.Errorf("engine: the asks of %s cannot be read: %w", id, err)
	}
	delete(doc, "given")
	delete(doc, "parts")
	var err error
	if len(kept) > 0 {
		if doc["given"], err = json.Marshal(kept); err != nil {
			return "", fmt.Errorf("engine: encode the kept values of %s: %w", id, err)
		}
	}
	if len(parts) > 0 {
		if doc["parts"], err = json.Marshal(parts); err != nil {
			return "", fmt.Errorf("engine: encode the kept halves of %s: %w", id, err)
		}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("engine: encode the question %s: %w", id, err)
	}
	return string(body), nil
}
