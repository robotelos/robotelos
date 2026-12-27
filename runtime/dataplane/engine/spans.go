// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// maxOverlaps bounds what one report lists: with more, the earliest are listed and the rest are counted.
const maxOverlaps = 20

// span is one time that something takes up, as a goal recorded it: from which fact, what it takes up, its words, and when.
type span struct {
	fact   string
	index  int
	holder string
	label  string
	start  time.Time
	end    time.Time // equal to start for a point in time
}

// overlapReport is what the engine found about the spans of a goal.
type overlapReport struct {
	list       []map[string]any
	more       int // overlaps found beyond maxOverlaps
	unreadable int // items of a span output whose times could not be read
}

// hasSpans says whether a step of the plan uses a capability whose outputs hold spans: without one there is nothing to compare, and the
// facts of the goal are not read for it.
func (e *Engine) hasSpans(plan *taskplanner.Plan) bool {
	if plan == nil {
		return false
	}
	for _, s := range plan.Steps {
		if def, ok := e.cfg.Catalog.Lookup(s.Capability); ok && len(def.Spans) > 0 {
			return true
		}
	}
	return false
}

// overlaps compares the spans that the goal recorded and lists each pair that takes up the same holder at the same time
// (robotelos/robotelos#780). Which outputs are spans, where their times are, and what they take up is the capability owner's
// declaration (taskplanner.Span); the comparison is code, not the model's, and knows nothing of what the spans are. Each entry names both
// sides by their fact and their words, and the time they share, in the person's zone.
func (e *Engine) overlaps(plan *taskplanner.Plan, recorded map[string]json.RawMessage) overlapReport {
	var r overlapReport
	if plan == nil {
		return r
	}
	loc := time.UTC
	if l, err := time.LoadLocation(e.cfg.Zone); err == nil && e.cfg.Zone != "" {
		loc = l
	}
	var all []span
	seen := map[string]bool{} // a fact that two steps produce is read once
	for _, s := range plan.Steps {
		def, ok := e.cfg.Catalog.Lookup(s.Capability)
		if !ok || len(def.Spans) == 0 {
			continue
		}
		facts := make([]string, 0, len(s.Produces))
		for fact := range s.Produces {
			facts = append(facts, fact)
		}
		sort.Strings(facts)
		for _, fact := range facts {
			shape, ok := def.Spans[s.Produces[fact]]
			raw, recordedOK := recorded[fact]
			if !ok || !recordedOK || seen[fact] {
				continue
			}
			seen[fact] = true
			got, bad := spansOf(fact, raw, shape, loc)
			all, r.unreadable = append(all, got...), r.unreadable+bad
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].start.Equal(all[j].start) {
			return all[i].start.Before(all[j].start)
		}
		if all[i].fact != all[j].fact {
			return all[i].fact < all[j].fact
		}
		return all[i].index < all[j].index
	})
	for i := range all {
		a := all[i]
		// Sorted by start, a later span b overlaps a when it begins before a ends, or when both begin at once (two points in time, or a
		// point at the start of a span). Once one begins later and not before a ends, none after it can overlap a.
		for j := i + 1; j < len(all); j++ {
			b := all[j]
			if !b.start.Before(a.end) && !b.start.Equal(a.start) {
				break
			}
			if a.holder != b.holder || sameThing(a, b) {
				continue
			}
			until := a.end
			if b.end.Before(until) {
				until = b.end
			}
			if len(r.list) == maxOverlaps {
				r.more++
				continue
			}
			entry := map[string]any{"a": side(a, loc), "b": side(b, loc), "from": b.start.In(loc).Format(time.RFC3339), "until": until.In(loc).Format(time.RFC3339)}
			if a.holder != "" {
				entry["holder"] = a.holder[strings.IndexByte(a.holder, '=')+1:]
			}
			r.list = append(r.list, entry)
		}
	}
	return r
}

// sameThing is one thing that two sources report, such as one meeting in two calendars: the same times and the same words.
func sameThing(a, b span) bool {
	return a.label != "" && a.label == b.label && a.start.Equal(b.start) && a.end.Equal(b.end)
}

func side(s span, loc *time.Location) map[string]any {
	m := map[string]any{"fact": s.fact, "start": s.start.In(loc).Format(time.RFC3339), "end": s.end.In(loc).Format(time.RFC3339)}
	if s.label != "" {
		m["label"] = s.label
	}
	return m
}

// spansOf reads the spans of one recorded output: one object or a list of them. An item whose times cannot be read, or that ends
// before it starts, is no span: it is counted as unreadable and not called a clash. A list item that is no object is unreadable too.
func spansOf(fact string, raw json.RawMessage, shape taskplanner.Span, loc *time.Location) (out []span, unreadable int) {
	var items []any
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, 1
	}
	switch x := v.(type) {
	case []any:
		items = x
	case map[string]any:
		items = []any{x}
	default:
		return nil, 1
	}
	for i, it := range items {
		item, ok := it.(map[string]any)
		if !ok {
			unreadable++
			continue
		}
		start, ok := timeOf(member(item, shape.Start), loc)
		if !ok {
			unreadable++
			continue
		}
		end := start
		if shape.End != "" {
			if end, ok = timeOf(member(item, shape.End), loc); !ok {
				unreadable++
				continue
			}
			if !end.After(start) && isDate(member(item, shape.End)) {
				end = start.AddDate(0, 0, 1) // an all-day item that names one day both times takes up the whole day
			}
		}
		if end.Before(start) {
			unreadable++
			continue
		}
		s := span{fact: fact, index: i, start: start, end: end}
		if shape.Label != "" {
			s.label, _ = member(item, shape.Label).(string)
		}
		if shape.Holder != "" {
			h := member(item, shape.Holder)
			if h == nil {
				unreadable++
				continue
			}
			s.holder = shape.Holder + "=" + fmt.Sprint(h)
		}
		out = append(out, s)
	}
	return out, unreadable
}

// member reads a member of an object by its name, or by a dotted path into nested objects ("time.start").
func member(item map[string]any, path string) any {
	var cur any = item
	for part := range strings.SplitSeq(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}

func isDate(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// timeOf reads an RFC 3339 time, or a date, which is midnight in the person's zone.
func timeOf(v any, loc *time.Location) (time.Time, bool) {
	s, ok := v.(string)
	if !ok {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation(time.DateOnly, s, loc); err == nil {
		return t, true
	}
	return time.Time{}, false
}
