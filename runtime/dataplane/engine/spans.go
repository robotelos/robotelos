// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// maxOverlaps bounds what one report lists: a day with more clashes than this is told in part, the earliest first.
const maxOverlaps = 20

// span is one time that something takes up, as a goal recorded it: from which fact, the thing's words, and when.
type span struct {
	fact  string
	index int
	label string
	start time.Time
	end   time.Time
}

// overlaps compares every span that the goal recorded with every other and lists the pairs that overlap (robotelos/robotelos#780): a
// dentist's appointment during a meeting, a delivery while the person is away, a journey that arrives after the thing it leads to
// begins. Which outputs are spans is the capability owner's declaration (taskplanner.Span); the comparison is code, not the model's,
// and knows nothing of what the spans are. Each entry names both sides by their fact and their words, and the time they share.
func (e *Engine) overlaps(plan *taskplanner.Plan, recorded map[string]json.RawMessage) []map[string]any {
	if plan == nil {
		return nil
	}
	var all []span
	for _, s := range plan.Steps {
		def, ok := e.cfg.Catalog.Lookup(s.Capability)
		if !ok || len(def.Spans) == 0 {
			continue
		}
		for fact, output := range s.Produces {
			shape, ok := def.Spans[output]
			if !ok {
				continue
			}
			if raw, ok := recorded[fact]; ok {
				all = append(all, spansOf(fact, raw, shape)...)
			}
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
	var out []map[string]any
	for i := range all {
		for j := i + 1; j < len(all) && all[j].start.Before(all[i].end); j++ {
			a, b := all[i], all[j]
			from, until := b.start, a.end
			if b.end.Before(until) {
				until = b.end
			}
			out = append(out, map[string]any{
				"a": side(a), "b": side(b),
				"from": from.Format(time.RFC3339), "until": until.Format(time.RFC3339),
			})
			if len(out) == maxOverlaps {
				return out
			}
		}
	}
	return out
}

func side(s span) map[string]any {
	m := map[string]any{"fact": s.fact, "start": s.start.Format(time.RFC3339), "end": s.end.Format(time.RFC3339)}
	if s.label != "" {
		m["label"] = s.label
	}
	return m
}

// spansOf reads the spans of one recorded output: one object or a list of objects. An entry without a readable start and a later end is
// no span and is left out: what cannot be compared is not called a clash.
func spansOf(fact string, raw json.RawMessage, shape taskplanner.Span) []span {
	var list []map[string]any
	if json.Unmarshal(raw, &list) != nil {
		var one map[string]any
		if json.Unmarshal(raw, &one) != nil {
			return nil
		}
		list = []map[string]any{one}
	}
	var out []span
	for i, item := range list {
		start, ok1 := timeOf(item[shape.Start])
		end, ok2 := timeOf(item[shape.End])
		if !ok1 || !ok2 || !end.After(start) {
			continue
		}
		s := span{fact: fact, index: i, start: start, end: end}
		if shape.Label != "" {
			s.label, _ = item[shape.Label].(string)
		}
		out = append(out, s)
	}
	return out
}

func timeOf(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}
