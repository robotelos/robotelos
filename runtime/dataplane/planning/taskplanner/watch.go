// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

// Watch makes a step an observation over time instead of one call. The capability of the step, which only reads, is called every
// Every seconds until Field of its result satisfies Op against Value, or until Until, the horizon. A step with a Watch and no Field
// is a pure wait: it is done when Until has passed, and calls nothing.
//
// Everything in it is typed and decided by code: the planner picks the capability and the numbers, and Validate bounds them. The
// words of a request never reach it, and a page or a tool result is read only through Field, never as an instruction.
type Watch struct {
	// EverySeconds is the period between two observations. Zero for a pure wait.
	EverySeconds int `json:"everySeconds,omitempty"`
	// Until is the horizon, an RFC 3339 time in UTC. A watch has no end without it, and none is accepted.
	Until string `json:"until"`
	// Field, Op and Value are the condition on the result: it holds when result[Field] Op Value. Empty for a pure wait.
	Field string          `json:"field,omitempty"`
	Op    string          `json:"op,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// The operators of a condition.
const (
	WatchLT  = "lt"
	WatchLTE = "lte"
	WatchGT  = "gt"
	WatchGTE = "gte"
	WatchEQ  = "eq"
	WatchNE  = "ne"
)

// Bounds of a watch. The floor of the period is a hard minimum of the platform; a product sets its own, higher.
const (
	MinWatchEvery   = time.Second
	MaxWatchHorizon = 400 * 24 * time.Hour
)

// PureWait says that the watch only waits for its time.
func (w Watch) PureWait() bool { return w.Field == "" }

// Horizon is the parsed Until.
func (w Watch) Horizon() (time.Time, error) {
	t, err := time.Parse(time.RFC3339, w.Until)
	if err != nil {
		return time.Time{}, fmt.Errorf("the horizon of a watch: %w", err)
	}
	return t.UTC(), nil
}

// Every is the period as a duration.
func (w Watch) Every() time.Duration { return time.Duration(w.EverySeconds) * time.Second }

// issues lists what is wrong with a watch, against the capability that it uses (nil when that is unknown) and the time now.
func (w Watch) issues(def *CapabilityDef, now time.Time) []Code {
	var out []Code
	h, err := w.Horizon()
	if err != nil || !h.After(now) || h.Sub(now) > MaxWatchHorizon {
		out = append(out, CodeWatchHorizon)
	}
	if w.PureWait() {
		if w.EverySeconds != 0 || w.Op != "" || len(w.Value) != 0 {
			out = append(out, CodeWatch)
		}
		return out
	}
	if w.Every() < MinWatchEvery {
		out = append(out, CodeWatch)
	}
	switch w.Op {
	case WatchLT, WatchLTE, WatchGT, WatchGTE:
		var f float64
		if json.Unmarshal(w.Value, &f) != nil {
			out = append(out, CodeWatch)
		}
	case WatchEQ, WatchNE:
		if !json.Valid(w.Value) {
			out = append(out, CodeWatch)
		}
	default:
		out = append(out, CodeWatch)
	}
	if def != nil {
		if def.Kind != KindQuery || !contains(def.Outputs, w.Field) {
			out = append(out, CodeWatch) // only a capability that reads can be watched, and the field must be one it returns
		}
	}
	return out
}

// Holds says whether the condition holds for a result. A result without the field, or of another type, is an error: it is an
// observation that cannot be read, not an answer of no.
func (w Watch) Holds(result json.RawMessage) (bool, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(result, &fields); err != nil {
		return false, fmt.Errorf("the result is not an object: %w", err)
	}
	raw, ok := fields[w.Field]
	if !ok {
		return false, fmt.Errorf("the result has no field %q", w.Field)
	}
	switch w.Op {
	case WatchEQ, WatchNE:
		var got, want any
		if err := json.Unmarshal(raw, &got); err != nil {
			return false, err
		}
		if err := json.Unmarshal(w.Value, &want); err != nil {
			return false, err
		}
		same := reflect.DeepEqual(got, want)
		return same == (w.Op == WatchEQ), nil
	}
	var got, want float64
	if err := json.Unmarshal(raw, &got); err != nil {
		return false, fmt.Errorf("field %q is not a number: %w", w.Field, err)
	}
	if err := json.Unmarshal(w.Value, &want); err != nil {
		return false, err
	}
	switch w.Op {
	case WatchLT:
		return got < want, nil
	case WatchLTE:
		return got <= want, nil
	case WatchGT:
		return got > want, nil
	case WatchGTE:
		return got >= want, nil
	}
	return false, fmt.Errorf("unknown operator %q", w.Op)
}
