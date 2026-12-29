// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"
)

// Watchable is what the owner of a capability that only reads allows the planner's model to watch: which numeric outputs, how often at
// most, and how many readings in a row must agree before the condition counts. The model writes only the field, the operator, the number,
// the period and an end; code writes the rest of the Watch and checks the period against MinEverySeconds. Nothing of it is a use case: a
// price, a count of free places and a speed are watched alike.
type Watchable struct {
	// MinEverySeconds is the shortest period between two readings, also for an explicit plan: a reading that costs money at a source is
	// not repeated more often than this, whatever a plan asks.
	MinEverySeconds int `json:"minEverySeconds"`
	// Fields are the outputs the model may watch, each a number (or null when the source has none now, which never holds).
	Fields []string `json:"fields"`
	// Confirm is how many readings in a row must hold before the condition counts, so that a value that jumps for one reading does not
	// end the watch. Zero and one mean a single reading.
	Confirm int `json:"confirm,omitempty"`
	// About says what the fields mean, in one sentence the model reads with the entry: over which span a number is, what it leaves out.
	About string `json:"about,omitempty"`
}

// MaxWatchableAbout bounds Watchable.About.
const MaxWatchableAbout = 300

// MinEvery is the least period as a duration.
func (w Watchable) MinEvery() time.Duration { return time.Duration(w.MinEverySeconds) * time.Second }

// DefaultWatchHorizon is how long a watch the model wrote runs when the person names no end.
const DefaultWatchHorizon = 90 * 24 * time.Hour

// watchOps are the operators the model may write: a watch it writes waits for a number to cross a line.
var watchOps = []string{WatchLT, WatchLTE, WatchGT, WatchGTE}

func (w Watchable) check(d CapabilityDef) error {
	switch {
	case d.Kind != KindQuery || d.NoWatch:
		return errors.New("only a capability that reads and may be watched is watchable")
	case w.MinEverySeconds < int(MinWatchEvery/time.Second) || w.MinEvery() > MaxWatchHorizon:
		return errors.New("the least period of a watch is outside one second and the longest horizon")
	case len(w.Fields) == 0:
		return errors.New("a watchable capability names the outputs that may be watched")
	case w.Confirm < 0 || w.Confirm > MaxWatchCount:
		return fmt.Errorf("the readings in a row of a watch are outside 0 and %d", MaxWatchCount)
	case utf8.RuneCountInString(w.About) > MaxWatchableAbout:
		return fmt.Errorf("what the watched outputs mean is longer than %d characters", MaxWatchableAbout)
	}
	for i, f := range w.Fields {
		if !slices.Contains(d.Outputs, f) || slices.Contains(d.Internal, f) || slices.Contains(w.Fields[:i], f) {
			return fmt.Errorf("the watched output %q is not an output for the person, or is named twice", f)
		}
	}
	return nil
}

// AnswerWatch is the watch a model writes on a step: wait until Field Op Value holds, reading every EverySeconds, at most until Until, a
// local date and time without a zone (empty: DefaultWatchHorizon from now).
type AnswerWatch struct {
	EverySeconds int             `json:"everySeconds"`
	Field        string          `json:"field"`
	Op           string          `json:"op"`
	Value        json.RawMessage `json:"value"`
	Until        string          `json:"until,omitempty"`
}

// watchSchema is the part of a step's schema for a watch over a watchable capability.
func watchSchema(w Watchable) ordered {
	return ordered{
		{"type", "object"},
		{"required", []string{"everySeconds", "field", "op", "value"}},
		{"additionalProperties", false},
		{"properties", ordered{
			{"everySeconds", ordered{{"type", "integer"}, {"minimum", w.MinEverySeconds}, {"maximum", int(MaxWatchHorizon / time.Second)}}},
			{"field", enum(w.Fields...)},
			{"op", enum(watchOps...)},
			{"value", ordered{{"type", "number"}}},
			{"until", bounded(32)},
		}},
	}
}

// proposedWatch is the Watch of a step that the model gave one, without its end, which ApplyWatches sets from the time of the request.
func proposedWatch(a *AnswerWatch, def CapabilityDef) *Watch {
	if a == nil {
		return nil
	}
	w := &Watch{EverySeconds: a.EverySeconds, Field: a.Field, Op: a.Op, Value: a.Value}
	if def.Watchable != nil {
		w.Confirm = def.Watchable.Confirm
	}
	return w
}

// ApplyWatches sets the end of every watch the model wrote, from the time and zone of the request, and refuses one over a capability the
// owner did not make watchable, a field or an operator it does not allow, and an end that cannot be read. The rest of a watch is checked
// with every plan (Validate). answer is the plan as the model wrote it, so that the paths of the issues are its own; in a revision it holds
// only new steps, and a step that stays keeps its watch (ReviseStale).
func ApplyWatches(w When, answer PlanAnswer, p *Proposal, cat Catalog) []Issue {
	var issues []Issue
	byKey := map[string]*ProposedStep{}
	for i := range p.Steps {
		byKey[p.Steps[i].Key] = &p.Steps[i]
	}
	loc := time.UTC
	if l, err := time.LoadLocation(w.Zone); err == nil && w.Zone != "" {
		loc = l
	}
	for i, s := range answer.Steps {
		if s.Watch == nil {
			continue
		}
		path := fmt.Sprintf("steps[%d].watch", i)
		def, ok := cat.Lookup(s.Capability)
		step := byKey[s.Key]
		if !ok || def.Watchable == nil || step == nil || !slices.Contains(def.Watchable.Fields, s.Watch.Field) ||
			!slices.Contains(watchOps, s.Watch.Op) {
			issues = append(issues, Issue{Code: CodeWatch, Path: path})
			continue
		}
		var n float64
		if json.Unmarshal(s.Watch.Value, &n) != nil {
			issues = append(issues, Issue{Code: CodeWatch, Path: path + ".value"})
			continue
		}
		now := w.Now
		if now.IsZero() { // a caller without the time of the request: the clock that admission checks the end against
			now = time.Now().UTC()
		}
		until := now.Add(DefaultWatchHorizon)
		if s.Watch.Until != "" {
			t, err := readUntil(s.Watch.Until, loc)
			if err != nil {
				issues = append(issues, Issue{Code: CodeWatchHorizon, Path: path + ".until"})
				continue
			}
			until = t
		}
		if step.Watch == nil {
			step.Watch = proposedWatch(s.Watch, def)
		}
		step.Watch.Until = until.UTC().Format(time.RFC3339)
		for _, c := range step.Watch.issues(&def, now.UTC()) {
			issues = append(issues, Issue{Code: c, Path: path})
		}
	}
	return issues
}
