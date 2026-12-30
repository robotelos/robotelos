// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// watchableDefs are two unrelated capabilities the model may watch, a price and a count of free places, and one it may not.
func watchableDefs() []CapabilityDef {
	price := compareDef()
	price.Outputs = []string{"count", "lowest_total", "source"}
	price.Internal = []string{"source"}
	price.Watchable = &Watchable{MinEverySeconds: 6 * 3600, Fields: []string{"lowest_total"}, Confirm: 2, About: "over the months compared"}
	places := CapabilityDef{
		ID: "course.places.get", Version: "1", Description: "Reads the free places of a course.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"course"},
			"properties": map[string]any{"course": map[string]any{"type": "string", "minLength": 2.0}},
		},
		Outputs: []string{"free"}, Outcome: &Outcome{Field: "free", Op: "exists"},
		Watchable: &Watchable{MinEverySeconds: 900, Fields: []string{"free"}},
	}
	plain := places
	plain.ID, plain.Watchable = "course.info.get", nil
	return []CapabilityDef{price, places, plain}
}

func watchWhen() When {
	return When{Request: "tell me", Now: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC), Zone: "Europe/Berlin"}
}

func watchAnswer(capability, input, watch string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Tell me when it crosses the line"},`+
		`"steps":[{"key":"watch","capability":%q,"input":%s,"provenance":{%s},"watch":%s}]}`, capability, input, provFor(capability), watch))
}

func provFor(capability string) string {
	if capability == "offers.compare" {
		return `"subject":{"source":"user","confidence":1,"quote":"robot vacuum"}`
	}
	return `"course":{"source":"user","confidence":1,"quote":"pottery"}`
}

// A watch the model writes over a watchable capability becomes the step's watch: the end is set by code from the time of the request
// (the default horizon, or the local end the person named), and the readings in a row come from the owner of the capability, for a
// price and for a count of free places alike.
func TestAWatchTheModelWritesIsCompletedByCode(t *testing.T) {
	reg, err := NewRegistry(watchableDefs()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		capability, input, watch string
		until                    string
		confirm                  int
	}{
		"price, no end":  {"offers.compare", `{"subject":"robot vacuum"}`, `{"everySeconds":21600,"field":"lowest_total","op":"lt","value":700}`, "2027-03-22T10:00:00Z", 2},
		"places, an end": {"course.places.get", `{"course":"pottery"}`, `{"everySeconds":900,"field":"free","op":"gte","value":1,"until":"2027-01-10T18:00:00"}`, "2027-01-10T17:00:00Z", 0},
	} {
		d := NextPlanningFor([]json.RawMessage{watchAnswer(c.capability, c.input, c.watch)}, reg, watchWhen())
		if d.Kind != DecidePlan {
			t.Fatalf("%s: %v %v %s", name, d.Kind, d.Feedback, d.Reason)
		}
		w := d.Proposal.Steps[0].Watch
		if w == nil || w.Until != c.until || w.Confirm != c.confirm || w.Op == "" || w.Field == "" {
			t.Errorf("%s: watch %+v, want until %s and %d in a row", name, w, c.until, c.confirm)
		}
		if err := Validate(d.Proposal, reg); err != nil {
			t.Errorf("%s: the completed plan is refused: %v", name, err)
		}
	}
}

// What the owner did not allow is refused and goes back to the model: a period below the least, a field or an operator it does not
// allow, a capability that is not watchable, a value that is no number, and an end that cannot be read, is past or is too far.
func TestAWatchTheOwnerDidNotAllowIsRefused(t *testing.T) {
	reg, err := NewRegistry(watchableDefs()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		capability, input, watch string
		w                        When
		code                     Code
	}{
		"too often":         {"offers.compare", `{"subject":"robot vacuum"}`, `{"everySeconds":3600,"field":"lowest_total","op":"lt","value":700}`, watchWhen(), CodeWatch},
		"another field":     {"offers.compare", `{"subject":"robot vacuum"}`, `{"everySeconds":21600,"field":"count","op":"lt","value":700}`, watchWhen(), CodeWatch},
		"an internal field": {"offers.compare", `{"subject":"robot vacuum"}`, `{"everySeconds":21600,"field":"source","op":"lt","value":700}`, watchWhen(), CodeWatch},
		"another operator":  {"offers.compare", `{"subject":"robot vacuum"}`, `{"everySeconds":21600,"field":"lowest_total","op":"eq","value":700}`, watchWhen(), CodeWatch},
		"not watchable":     {"course.info.get", `{"course":"pottery"}`, `{"everySeconds":900,"field":"free","op":"gte","value":1}`, watchWhen(), CodeWatch},
		"no number":         {"course.places.get", `{"course":"pottery"}`, `{"everySeconds":900,"field":"free","op":"gte","value":"one"}`, watchWhen(), CodeWatch},
		"an unreadable end": {"course.places.get", `{"course":"pottery"}`, `{"everySeconds":900,"field":"free","op":"gte","value":1,"until":"soon"}`, watchWhen(), CodeWatchHorizon},
		"a past end":        {"course.places.get", `{"course":"pottery"}`, `{"everySeconds":900,"field":"free","op":"gte","value":1,"until":"2026-12-01T10:00:00"}`, watchWhen(), CodeWatchHorizon},
		"too far an end":    {"course.places.get", `{"course":"pottery"}`, `{"everySeconds":900,"field":"free","op":"gte","value":1,"until":"2029-12-01T10:00:00"}`, watchWhen(), CodeWatchHorizon},
	} {
		d := NextPlanningFor([]json.RawMessage{watchAnswer(c.capability, c.input, c.watch)}, reg, c.w)
		if d.Kind != DecideAsk || !hasCode(d.Feedback, c.code) {
			t.Errorf("%s: %v %v, want %s", name, d.Kind, d.Feedback, c.code)
		}
	}
}

// The least period of a watchable capability holds for an explicit plan too, not only for what the model writes.
func TestTheLeastPeriodHoldsForAnExplicitPlan(t *testing.T) {
	defs := watchableDefs()
	until := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	for _, every := range []int{60, 21599, 21600} {
		w := Watch{EverySeconds: every, Until: until, Field: "lowest_total", Op: WatchLT, Value: json.RawMessage(`700`)}
		got := slices.Contains(w.issues(&defs[0], time.Now().UTC()), CodeWatch)
		if got != (every < 21600) {
			t.Errorf("every %d s: refused %v", every, got)
		}
	}
}

// Only a watchable capability offers the model a watch, in its schema and in its entry of the catalog, with the fields and the least
// period of its owner.
func TestOnlyAWatchableCapabilityOffersAWatch(t *testing.T) {
	defs := watchableDefs()
	schema, err := AnswerSchema(defs)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(schema), `"watch":`); n != 2 {
		t.Errorf("the schema offers %d watches, want 2: %s", n, schema)
	}
	if !strings.Contains(string(schema), `"minimum":21600`) || !strings.Contains(string(schema), `"enum":["lowest_total"]`) {
		t.Errorf("the schema does not bound the watch of the price: %s", schema)
	}
	cat := renderCatalog(defs)
	for line := range strings.SplitSeq(cat, "\n") {
		if strings.HasPrefix(line, " ") {
			continue // a line of the inputs
		}
		watchable := !strings.HasPrefix(line, "course.info.get")
		if strings.Contains(line, "plan this step once with") != watchable {
			t.Errorf("the entry %q tells of a watch: %v", line[:min(len(line), 40)], !watchable)
		}
	}
	if !strings.Contains(cat, "at least 21600") || !strings.Contains(cat, "once lowest_total crosses") || !strings.Contains(cat, "(over the months compared)") {
		t.Errorf("the entry of the price does not name its field and least period: %s", cat)
	}
}

// The owner's allowance is checked when the catalog is built: a capability with an effect, one that may not be watched, a field that is
// no output, an internal one, one named twice, no field, and periods or readings out of range are refused.
func TestARegistryRefusesAWatchableItCannotHonour(t *testing.T) {
	base := watchableDefs()[1]
	for name, change := range map[string]func(*CapabilityDef){
		"an action":     func(d *CapabilityDef) { d.Kind = KindAction },
		"no watch":      func(d *CapabilityDef) { d.NoWatch = true },
		"not an output": func(d *CapabilityDef) { d.Watchable.Fields = []string{"price"} },
		"internal": func(d *CapabilityDef) {
			d.Outputs, d.Internal, d.Watchable.Fields = []string{"free", "row"}, []string{"row"}, []string{"free", "row"}
		},
		"twice":             func(d *CapabilityDef) { d.Watchable.Fields = []string{"free", "free"} },
		"no field":          func(d *CapabilityDef) { d.Watchable.Fields = nil },
		"no period":         func(d *CapabilityDef) { d.Watchable.MinEverySeconds = 0 },
		"too long a period": func(d *CapabilityDef) { d.Watchable.MinEverySeconds = int(MaxWatchHorizon/time.Second) + 1 },
		"negative confirm":  func(d *CapabilityDef) { d.Watchable.Confirm = -1 },
		"too many in a row": func(d *CapabilityDef) { d.Watchable.Confirm = MaxWatchCount + 1 },
		"too long an about": func(d *CapabilityDef) { d.Watchable.About = strings.Repeat("x", MaxWatchableAbout+1) },
	} {
		d := base
		w := *base.Watchable
		w.Fields = append([]string{}, w.Fields...)
		d.Watchable = &w
		change(&d)
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s: the registry took it", name)
		}
	}
	if _, err := NewRegistry(base); err != nil {
		t.Errorf("the allowed one is refused: %v", err)
	}
}

// A null at the watched path is a source saying it has no value now, such as no offer that fits: an order operator does not hold for it,
// and it is a reading, not one that cannot be read. Decoded as a number it would be zero, below every price.
func TestANullIsNeverBelowALine(t *testing.T) {
	for _, op := range []string{WatchLT, WatchLTE, WatchGT, WatchGTE} {
		w := Watch{Field: "lowest_total", Op: op, Value: json.RawMessage(`700`)}
		ok, err := w.Holds(json.RawMessage(`{"lowest_total":null}`), nil)
		if ok || err != nil {
			t.Errorf("%s on null: %v %v", op, ok, err)
		}
	}
	w := Watch{Field: "lowest_total", Op: WatchLT, Value: json.RawMessage(`700`)}
	if _, err := w.Holds(json.RawMessage(`{"count":0}`), nil); err == nil {
		t.Error("a missing path was read as an answer")
	}
	if ok, err := w.Holds(json.RawMessage(`{"lowest_total":699.5}`), nil); !ok || err != nil {
		t.Errorf("a number below: %v %v", ok, err)
	}
}

// A revision keeps the watch of a step that stays exactly as it was planned: a watch under way never becomes a single reading. The new step
// gets its own watch, completed by code.
func TestARevisionKeepsTheWatchOfAStepThatStays(t *testing.T) {
	reg, err := NewRegistry(watchableDefs()...)
	if err != nil {
		t.Fatal(err)
	}
	first := NextPlanningFor([]json.RawMessage{watchAnswer("offers.compare", `{"subject":"robot vacuum"}`, `{"everySeconds":21600,"field":"lowest_total","op":"lt","value":700}`)}, reg, watchWhen())
	if first.Kind != DecidePlan {
		t.Fatalf("%v %v", first.Kind, first.Feedback)
	}
	old, err := Compile(first.Proposal, nil)
	if err != nil {
		t.Fatal(err)
	}
	more := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Also the pottery course"},"steps":[{"key":"places","capability":"course.places.get",` +
		`"input":{"course":"pottery"},"provenance":{"course":{"source":"user","confidence":1,"quote":"pottery"}},"watch":{"everySeconds":900,"field":"free","op":"gte","value":1}}]}`)
	w := watchWhen()
	w.Request = "and tell me when the pottery course has a free place"
	d := NextRevisionFor([]json.RawMessage{more}, reg, w, old, []string{"watch"})
	if d.Kind != DecidePlan {
		t.Fatalf("%v %v %s", d.Kind, d.Feedback, d.Reason)
	}
	tooOften := json.RawMessage(strings.Replace(string(more), `"everySeconds":900`, `"everySeconds":60`, 1))
	if d := NextRevisionFor([]json.RawMessage{tooOften}, reg, w, old, []string{"watch"}); d.Kind != DecideAsk || !hasCode(d.Feedback, CodeWatch) {
		t.Errorf("a new watch too often in a revision: %v %v", d.Kind, d.Feedback)
	}
	for _, s := range d.Proposal.Steps {
		switch {
		case s.Key == "watch" && (s.Watch == nil || !sameWatch(*s.Watch, *first.Proposal.Steps[0].Watch)):
			t.Errorf("the kept watch is %+v, want %+v", s.Watch, first.Proposal.Steps[0].Watch)
		case s.Key == "places" && (s.Watch == nil || s.Watch.Until == ""):
			t.Errorf("the new watch is %+v", s.Watch)
		}
	}
}

func sameWatch(a, b Watch) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// A guard on a watch does not judge a reading whose watched value is null: the source says it has none now, which is a reading of no, not
// one that cannot be believed.
func TestAGuardDoesNotJudgeANullReading(t *testing.T) {
	w := Watch{
		Field: "lowest_total", Op: WatchLT, Value: json.RawMessage(`700`),
		Plausible: []Cond{{Field: "lowest_total", Op: WatchGT, Value: json.RawMessage(`0`)}},
	}
	if ok, err := w.Holds(json.RawMessage(`{"lowest_total":null}`), nil); ok || err != nil {
		t.Errorf("null with a guard: %v %v", ok, err)
	}
	if ok, err := (Cond{Field: "amount", Op: WatchLTE, Value: json.RawMessage(`100`)}).holds(json.RawMessage(`{"amount":null}`), nil); ok || err != nil {
		t.Errorf("a condition on null: %v %v", ok, err)
	}
	if _, err := w.Holds(json.RawMessage(`{"lowest_total":-5}`), nil); err == nil {
		t.Error("a value the guard refuses was believed")
	}
}

// A request without its time is completed against the clock admission uses, never sent back to the model, which could not fix it.
func TestAWatchWithoutTheTimeOfTheRequestIsCompletedByTheClock(t *testing.T) {
	reg, err := NewRegistry(watchableDefs()...)
	if err != nil {
		t.Fatal(err)
	}
	d := NextPlanningFor([]json.RawMessage{watchAnswer("course.places.get", `{"course":"pottery"}`, `{"everySeconds":900,"field":"free","op":"gte","value":1}`)}, reg, When{})
	if d.Kind != DecidePlan || d.Proposal.Steps[0].Watch.Until == "" {
		t.Fatalf("%v %v", d.Kind, d.Feedback)
	}
}
