// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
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
	// OnMiss says what a late wake-up of a pure wait means: "act" (the default) does what follows the wait, however late; "skip" does
	// not, once more than LateAfterSeconds have passed since Until. A wait that is woken late is a wait whose engine was away.
	OnMiss string `json:"onMiss,omitempty"`
	// LateAfterSeconds is the lateness that OnMiss "skip" still allows. Zero allows none.
	LateAfterSeconds int `json:"lateAfterSeconds,omitempty"`
}

// The values of OnMiss.
const (
	WatchMissAct  = "act"
	WatchMissSkip = "skip"
)

// Late is the lateness that a pure wait allows.
func (w Watch) Late() time.Duration { return time.Duration(w.LateAfterSeconds) * time.Second }

// The operators of a condition.
const (
	WatchLT  = "lt"
	WatchLTE = "lte"
	WatchGT  = "gt"
	WatchGTE = "gte"
	WatchEQ  = "eq"
	WatchNE  = "ne"
	// WatchExists: the path is there and not null. WatchAbsent: it is not. WatchContains: the list has the value as a member, or the
	// text has it as a part. WatchIn: the value is one of a list. WatchChanged: the value is no longer what the first reading had.
	WatchExists   = "exists"
	WatchAbsent   = "absent"
	WatchContains = "contains"
	WatchIn       = "in"
	WatchChanged  = "changed"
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
	switch w.OnMiss {
	case "", WatchMissAct, WatchMissSkip:
	default: // "ask" needs an approval and is not built: a plan that names it is refused, not played as something else
		out = append(out, CodeWatch)
	}
	if w.LateAfterSeconds < 0 || (w.LateAfterSeconds > 0 && w.OnMiss != WatchMissSkip) {
		out = append(out, CodeWatch)
	}
	if w.PureWait() {
		if w.EverySeconds != 0 || w.Op != "" || len(w.Value) != 0 {
			out = append(out, CodeWatch)
		}
		return out
	}
	if w.OnMiss != "" || w.LateAfterSeconds != 0 { // a watch that reads is woken by its own period: lateness is a wait's matter
		out = append(out, CodeWatch)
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
	case WatchExists, WatchAbsent, WatchChanged:
		if len(w.Value) != 0 {
			out = append(out, CodeWatch)
		}
	case WatchContains:
		var scalar any
		if json.Unmarshal(w.Value, &scalar) != nil {
			out = append(out, CodeWatch)
		} else if _, isObject := scalar.(map[string]any); isObject {
			out = append(out, CodeWatch)
		} else if _, isList := scalar.([]any); isList {
			out = append(out, CodeWatch)
		}
	case WatchIn:
		var list []any
		if json.Unmarshal(w.Value, &list) != nil || len(list) == 0 {
			out = append(out, CodeWatch)
		}
	default:
		out = append(out, CodeWatch)
	}
	if segs := strings.Split(w.Field, "."); slices.Contains(segs, "") {
		out = append(out, CodeWatch)
	} else if def != nil {
		// Only a capability that reads can be watched, and the path starts at a field it declares.
		if def.Kind != KindQuery || !contains(def.Outputs, segs[0]) {
			out = append(out, CodeWatch)
		}
	}
	return out
}

// Holds says whether the condition holds for a result. first is the result of the first reading that could be read, for the operator
// "changed" (nil when this is the first). A path that is not there, or a value of another type than the operator needs, is an error:
// it is an observation that cannot be read, not an answer of no. "exists" and "absent" are the two operators for which a path that is
// not there is the answer.
func (w Watch) Holds(result, first json.RawMessage) (bool, error) {
	got, found, err := pathValue(result, w.Field)
	if err != nil {
		return false, err
	}
	switch w.Op {
	case WatchExists:
		return found && string(bytes.TrimSpace(got)) != "null", nil
	case WatchAbsent:
		return !found || string(bytes.TrimSpace(got)) == "null", nil
	}
	if !found {
		return false, fmt.Errorf("the result has no %q", w.Field)
	}
	switch w.Op {
	case WatchChanged:
		if len(first) == 0 {
			return false, nil
		}
		was, wasFound, err := pathValue(first, w.Field)
		if err != nil || !wasFound {
			return false, nil // the first reading had nothing here to change from
		}
		return !equalJSON(got, was), nil
	case WatchEQ, WatchNE:
		return equalJSON(got, w.Value) == (w.Op == WatchEQ), nil
	case WatchIn:
		var list []json.RawMessage
		if err := json.Unmarshal(w.Value, &list); err != nil {
			return false, err
		}
		for _, v := range list {
			if equalJSON(got, v) {
				return true, nil
			}
		}
		return false, nil
	case WatchContains:
		var items []json.RawMessage
		if json.Unmarshal(got, &items) == nil {
			for _, v := range items {
				if equalJSON(v, w.Value) {
					return true, nil
				}
			}
			return false, nil
		}
		var text, part string
		if json.Unmarshal(got, &text) == nil && json.Unmarshal(w.Value, &part) == nil {
			return strings.Contains(text, part), nil
		}
		return false, fmt.Errorf("%q is neither a list nor a text", w.Field)
	}
	var n, want float64
	if err := json.Unmarshal(got, &n); err != nil {
		return false, fmt.Errorf("%q is not a number: %w", w.Field, err)
	}
	if err := json.Unmarshal(w.Value, &want); err != nil {
		return false, err
	}
	switch w.Op {
	case WatchLT:
		return n < want, nil
	case WatchLTE:
		return n <= want, nil
	case WatchGT:
		return n > want, nil
	case WatchGTE:
		return n >= want, nil
	}
	return false, fmt.Errorf("unknown operator %q", w.Op)
}

// pathValue reads the value at a dotted path of a JSON object: the segments are keys of objects, or positions in lists. found is false
// when the path leads nowhere; the error is for a result that is not an object, or a path that goes into a value that has no inside.
func pathValue(result json.RawMessage, path string) (json.RawMessage, bool, error) {
	var cur json.RawMessage = result
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(result, &probe); err != nil {
		return nil, false, fmt.Errorf("the result is not an object: %w", err)
	}
	for _, seg := range strings.Split(path, ".") {
		var obj map[string]json.RawMessage
		if json.Unmarshal(cur, &obj) == nil {
			next, ok := obj[seg]
			if !ok {
				return nil, false, nil
			}
			cur = next
			continue
		}
		var list []json.RawMessage
		if json.Unmarshal(cur, &list) == nil {
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(list) {
				return nil, false, nil
			}
			cur = list[i]
			continue
		}
		return nil, false, fmt.Errorf("%q has no inside to read %q from", path, seg)
	}
	return cur, true, nil
}

// equalJSON compares two JSON values by what they mean, not by how they are written.
func equalJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
