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
	// Plausible are conditions, in the language of the main one, that every reading must satisfy before it is believed. A reading that
	// does not satisfy them is one that cannot be read: it never achieves anything and, three times in a row, ends the watch as
	// unobservable.
	Plausible []Cond `json:"plausible,omitempty"`
	// Confirm is how many readings in a row must satisfy the condition before it counts. Zero and one mean a single reading.
	Confirm int `json:"confirm,omitempty"`
	// FrozenAfter ends the watch as frozen when the value at Field is the same in this many readings in a row. Zero never does.
	FrozenAfter int `json:"frozenAfter,omitempty"`
	// Keys are observation keys: an event about one of them calls the capability before the period is up. The event only brings the
	// next reading forward; the reading decides, never the event.
	Keys []string `json:"keys,omitempty"`
	// GapSeconds is the least time between a reading and the next one that an event may bring forward. Zero is MinWakeGap.
	GapSeconds int `json:"gapSeconds,omitempty"`
}

// Cond is one condition on a result: Field Op Value, with the path and operators of Watch.
type Cond struct {
	Field string          `json:"field"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value,omitempty"`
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
	// MaxWatchCount bounds Confirm, FrozenAfter and the number of Plausible conditions.
	MaxWatchCount = 100
	// MaxWatchKeys bounds the keys of a watch; MaxKeyLength the length of one.
	MaxWatchKeys = 8
	MaxKeyLength = 200
	// MinWakeGap is the least time between two readings that events cause, so that a storm of events is one reading per window.
	MinWakeGap = time.Second
)

// PureWait says that the watch only waits for its time.
func (w Watch) PureWait() bool { return w.Field == "" }

// WakeGap is the least time between a reading and the next that an event may bring forward.
func (w Watch) WakeGap() time.Duration {
	if w.GapSeconds <= 0 {
		return MinWakeGap
	}
	return time.Duration(w.GapSeconds) * time.Second
}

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
	// A wake-up is never exactly on time (the poll, the lease, the clock of the database), so skipping with no lateness allowed would
	// skip what is merely not instant.
	if w.LateAfterSeconds < 0 || (w.LateAfterSeconds > 0 && w.OnMiss != WatchMissSkip) || (w.OnMiss == WatchMissSkip && w.LateAfterSeconds == 0) {
		out = append(out, CodeWatch)
	}
	if w.PureWait() {
		if w.EverySeconds != 0 || w.Op != "" || len(w.Value) != 0 || len(w.Plausible) != 0 || w.Confirm != 0 || w.FrozenAfter != 0 ||
			len(w.Keys) != 0 || w.GapSeconds != 0 {
			out = append(out, CodeWatch)
		}
		return out
	}
	if w.OnMiss != "" || w.LateAfterSeconds != 0 { // a watch that reads is woken by its own period: lateness is a wait's matter
		out = append(out, CodeWatch)
	}
	if w.Every() < MinWatchEvery || (def != nil && (def.NoWatch || (def.Watchable != nil && w.Every() < def.Watchable.MinEvery()))) {
		out = append(out, CodeWatch)
	}
	out = append(out, Cond{Field: w.Field, Op: w.Op, Value: w.Value}.issues(def)...)
	if len(w.Keys) > MaxWatchKeys || w.GapSeconds < 0 || w.GapSeconds > 3600 {
		out = append(out, CodeWatch)
	}
	seen := map[string]bool{}
	for _, k := range w.Keys {
		if k == "" || len(k) > MaxKeyLength || seen[k] || strings.ContainsRune(k, 0) {
			out = append(out, CodeWatch)
		}
		seen[k] = true
	}
	if w.FrozenAfter != 0 && w.Confirm > w.FrozenAfter { // a watch that gives up before it could be sure would never achieve
		out = append(out, CodeWatch)
	}
	if w.Confirm < 0 || w.Confirm > MaxWatchCount || w.FrozenAfter < 0 || w.FrozenAfter == 1 || w.FrozenAfter > MaxWatchCount ||
		len(w.Plausible) > MaxWatchCount {
		out = append(out, CodeWatch)
	}
	for _, p := range w.Plausible {
		if p.Op == WatchChanged { // it needs a first reading, and a guard must not depend on the history
			out = append(out, CodeWatch)
		}
		out = append(out, p.issues(def)...)
	}
	return out
}

// issues lists what is wrong with a condition, against the capability it reads (nil when unknown).
func (c Cond) issues(def *CapabilityDef) []Code {
	var out []Code
	switch c.Op {
	case WatchLT, WatchLTE, WatchGT, WatchGTE:
		var f float64
		if json.Unmarshal(c.Value, &f) != nil {
			out = append(out, CodeWatch)
		}
	case WatchEQ, WatchNE:
		if !json.Valid(c.Value) {
			out = append(out, CodeWatch)
		}
	case WatchExists, WatchAbsent, WatchChanged:
		if len(c.Value) != 0 {
			out = append(out, CodeWatch)
		}
	case WatchContains:
		var scalar any
		if json.Unmarshal(c.Value, &scalar) != nil {
			out = append(out, CodeWatch)
		} else {
			switch scalar.(type) {
			case map[string]any, []any:
				out = append(out, CodeWatch)
			}
		}
	case WatchIn:
		var list []any
		if json.Unmarshal(c.Value, &list) != nil || len(list) == 0 {
			out = append(out, CodeWatch)
		}
	default:
		out = append(out, CodeWatch)
	}
	if segs := strings.Split(c.Field, "."); slices.Contains(segs, "") {
		out = append(out, CodeWatch)
	} else if def != nil {
		// Only a capability that reads can be watched, and the path starts at a field it declares.
		if def.Kind != KindQuery || !contains(def.Outputs, segs[0]) {
			out = append(out, CodeWatch)
		}
	}
	return out
}

// Believed says whether a reading passes every plausible condition. A reading that is not believed is no baseline for "changed" and no
// part of a frozen window.
func (w Watch) Believed(result json.RawMessage) bool {
	for _, p := range w.Plausible {
		if ok, err := p.holds(result, nil); err != nil || !ok {
			return false
		}
	}
	return true
}

// Holds says whether the condition holds for a result, once the result is believed: every Plausible condition must hold on it, or it is
// an error, an observation that cannot be read. first is the result of the first reading that could be read, for the operator
// "changed" (nil when this is the first). A path that is not there, or a value of another type than the operator needs, is an error as
// well: it is an observation that cannot be read, not an answer of no. "exists" and "absent" are the two operators for which a path
// that is not there is the answer. A path that is there with null is a source saying it has no value now: an order operator does not
// hold for it, and the reading counts.
func (w Watch) Holds(result, first json.RawMessage) (bool, error) {
	// A source that has no value now is believed: there is nothing for a guard to judge, and an order operator does not hold for it.
	if got, found, err := pathValue(result, w.Field); err == nil && found && string(bytes.TrimSpace(got)) == "null" && isOrder(w.Op) {
		return false, nil
	}
	for _, p := range w.Plausible {
		ok, err := p.holds(result, nil)
		if err != nil {
			return false, fmt.Errorf("a reading cannot be believed: %w", err)
		}
		if !ok {
			return false, fmt.Errorf("a reading cannot be believed: %q is not plausible", p.Field)
		}
	}
	return Cond{Field: w.Field, Op: w.Op, Value: w.Value}.holds(result, first)
}

func isOrder(op string) bool {
	return op == WatchLT || op == WatchLTE || op == WatchGT || op == WatchGTE
}

func (c Cond) holds(result, first json.RawMessage) (bool, error) {
	got, found, err := pathValue(result, c.Field)
	if err != nil {
		return false, err
	}
	switch c.Op {
	case WatchExists:
		return found && string(bytes.TrimSpace(got)) != "null", nil
	case WatchAbsent:
		return !found || string(bytes.TrimSpace(got)) == "null", nil
	}
	if !found {
		return false, fmt.Errorf("the result has no %q", c.Field)
	}
	switch c.Op {
	case WatchChanged:
		if len(first) == 0 {
			return false, nil
		}
		was, wasFound, err := pathValue(first, c.Field)
		if err != nil || !wasFound {
			return false, nil // the first reading had nothing here to change from
		}
		return !equalJSON(got, was), nil
	case WatchEQ, WatchNE:
		return equalJSON(got, c.Value) == (c.Op == WatchEQ), nil
	case WatchIn:
		var list []json.RawMessage
		if err := json.Unmarshal(c.Value, &list); err != nil {
			return false, fmt.Errorf("the value of %q is not a list: %w", c.Field, err)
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
				if equalJSON(v, c.Value) {
					return true, nil
				}
			}
			return false, nil
		}
		var text, part string
		if json.Unmarshal(got, &text) == nil && json.Unmarshal(c.Value, &part) == nil {
			return strings.Contains(text, part), nil
		}
		return false, fmt.Errorf("%q is neither a list nor a text", c.Field)
	}
	// A null is a source saying that there is no value now (no offer fits, nothing is listed): a reading of no, never a number. Decoding it
	// would read it as zero, which is below every price.
	if string(bytes.TrimSpace(got)) == "null" {
		return false, nil
	}
	var n, want float64
	if err := json.Unmarshal(got, &n); err != nil {
		return false, fmt.Errorf("%q is not a number: %w", c.Field, err)
	}
	if err := json.Unmarshal(c.Value, &want); err != nil {
		return false, fmt.Errorf("the value of %q is not a number: %w", c.Field, err)
	}
	switch c.Op {
	case WatchLT:
		return n < want, nil
	case WatchLTE:
		return n <= want, nil
	case WatchGT:
		return n > want, nil
	case WatchGTE:
		return n >= want, nil
	}
	return false, fmt.Errorf("unknown operator %q", c.Op)
}

// pathValue reads the value at a dotted path of a JSON object: the segments are keys of objects, or positions in lists. found is false
// when the path leads nowhere; the error is for a result that is not an object, or a path that goes into a value that has no inside.
func pathValue(result json.RawMessage, path string) (json.RawMessage, bool, error) {
	cur := result
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(result, &probe); err != nil {
		return nil, false, fmt.Errorf("the result is not an object: %w", err)
	}
	for seg := range strings.SplitSeq(path, ".") {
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

// Reading is the value at the field of the watch in a result, and whether it was there.
func (w Watch) Reading(result json.RawMessage) (json.RawMessage, bool, error) {
	return pathValue(result, w.Field)
}

// SameReading says whether two values read from the field of a watch mean the same.
func (w Watch) SameReading(a, b json.RawMessage) bool { return equalJSON(a, b) }

// ValidateConds says whether a list of conditions can be evaluated on a document: a known operator, a value of the right kind, and no
// operator that needs an earlier reading.
func ValidateConds(conds []Cond) error {
	if len(conds) > MaxWatchCount {
		return fmt.Errorf("taskplanner: more than %d conditions", MaxWatchCount)
	}
	for i, c := range conds {
		if c.Field == "" || c.Op == WatchChanged || len(c.issues(nil)) != 0 {
			return fmt.Errorf("taskplanner: condition %d cannot be evaluated", i+1)
		}
	}
	return nil
}

// CondsHold says whether every condition holds on the document. A document that cannot be read, or a path that is not there for an
// operator that needs it, does not hold.
func CondsHold(conds []Cond, doc json.RawMessage) (bool, error) {
	for _, c := range conds {
		ok, err := c.holds(doc, nil)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}
