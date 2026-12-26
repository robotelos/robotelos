// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// planner is a scripted model: it answers by the words of the request, and by the call number
// when the request names several answers in order.
type planner struct {
	mu      sync.Mutex
	by      map[string][]string // request text -> the answers, one per call
	calls   map[string]int
	systems []string
	users   []string
	rhythm  string // the answer to the question for the rhythm when the request has none of its own; empty says plain
}

func (p *planner) Generate(_ context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.calls == nil {
		p.calls = map[string]int{}
	}
	if len(schema) == 0 {
		return nil, errors.New("a planning call must be limited by a schema")
	}
	p.systems, p.users = append(p.systems, system), append(p.users, user)
	for req, answers := range p.by {
		if !strings.Contains(user, "<request>"+req+"</request>") {
			continue
		}
		if system == prompts.Rhythm().Text && !strings.Contains(strings.Join(answers, ""), `"rhythm"`) && answers[0] != "ERROR" {
			return json.RawMessage(cmp.Or(p.rhythm, plainRhythm)), nil
		}
		n := min(p.calls[req], len(answers)-1)
		p.calls[req]++
		if answers[n] == "ERROR" {
			return nil, errors.New("the model is down")
		}
		return json.RawMessage(answers[n]), nil
	}
	return nil, errors.New("no answer scripted")
}

func remind(text, at string) string {
	b, _ := json.Marshal(map[string]any{
		"planFormat": "semantic-v2", "status": "PLAN", "goal": map[string]any{"statement": "Remind: " + text},
		"steps": []map[string]any{{"key": "remind", "capability": "reminder.create", "input": map[string]any{"text": text, "at": at}}},
	})
	return string(b)
}

const (
	askWhen = `{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"at"}],"questions":["When should I remind you?"]}`
	noMail  = `{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can send email."}`
	// Invents the time that the request did not give.
	invented = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"the meeting","at":"2026-11-18T09:00:00"}}]}`
	// Invents the text that the request did not give; the time is the person's. The time check does not look at a text.
	inventedText = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"the meeting","at":"2026-11-18T09:00:00"}}]}`
	// Fails the input schema: no zone-less date-time.
	badAt = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"call mom","at":"tomorrow"}}]}`
)

func planCase(id, request string, want evalkit.PlannerWant) evalkit.PlannerCase {
	return evalkit.PlannerCase{ID: id, Request: request, Now: "2026-11-17T10:00:00Z", Zone: "Europe/Berlin", Want: want}
}

func TestThePlannerTargetGradesEveryStageAndCountsWhatBroke(t *testing.T) {
	p := &planner{by: map[string][]string{
		// The requests of the cases that expect PLAN say "at 9:00": the check asks back a time nobody said.
		"ok at 9:00":          {remind("call mom", "2026-11-18T09:00:00")},
		"wrong-text at 9:00":  {remind("call dad", "2026-11-18T09:00:00")},
		"wrong-date at 9:00":  {remind("call mom", "2026-11-19T09:00:00")},
		"repaired at 9:00":    {badAt, remind("call mom", "2026-11-18T09:00:00")},
		"ask":                 {askWhen},
		"invent":              {invented},     // a made-up 09:00: the time check now turns it into a question, so it no longer counts as an invention
		"invent-text at 9:00": {inventedText}, // a made-up text, which the time check does not look at: still a plan where a question was right
		"needless at 9:00":    {askWhen},
		"mail":                {noMail},
		"down at 9:00":        {"ERROR"},
		"never-valid at 9:00": {badAt, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"remind","capability":"reminder.create","input":{"at":"2026-11-18T09:00:00"}}]}`, badAt},
	}}
	plan := evalkit.PlannerWant{
		Status: "PLAN", Capability: "reminder.create",
		Input: map[string]any{"text": "call mom", "at": "2026-11-18T09:00:00"}, Dates: []string{"at"},
	}
	cases := []evalkit.PlannerCase{
		planCase("ok", "ok at 9:00", plan),
		planCase("wrong-text", "wrong-text at 9:00", plan),
		planCase("wrong-date", "wrong-date at 9:00", plan),
		planCase("repaired", "repaired at 9:00", plan),
		planCase("ask", "ask", evalkit.PlannerWant{Status: "CLARIFY", Missing: []string{"reminder.create/at"}}),
		planCase("invent", "invent", evalkit.PlannerWant{Status: "CLARIFY", Missing: []string{"reminder.create/at"}}),
		planCase("invent-text", "invent-text at 9:00", evalkit.PlannerWant{Status: "CLARIFY", Missing: []string{"reminder.create/text"}}),
		planCase("needless", "needless at 9:00", plan),
		planCase("mail", "mail", evalkit.PlannerWant{Status: "UNSUPPORTED"}),
		planCase("down", "down at 9:00", plan),
		planCase("never-valid", "never-valid at 9:00", plan),
	}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), cases, evalkit.Options{K: 1, Model: "m"}, evalkit.PlannerGraders()...)
	m := r.Metrics
	if m.Runs != 11 || m.Unusable != 2 {
		t.Fatalf("runs %d unusable %d, want 11 and 2 (the model down, a plan that never became valid)", m.Runs, m.Unusable)
	}
	for grader, want := range map[string]int{
		evalkit.GraderAdmitted:       0,
		evalkit.GraderFirstTry:       1, // "repaired" needed a second call
		evalkit.GraderStatus:         2, // invent-text and needless ("invent" is now asked back by the time check)
		evalkit.GraderCapability:     0,
		evalkit.GraderValues:         1, // wrong-text
		evalkit.GraderDates:          1, // wrong-date
		evalkit.GraderMissing:        0,
		evalkit.GraderNoInvention:    1, // invent-text; "invent" no longer fails: the time check turns its made-up 09:00 into a question
		evalkit.GraderNoNeedlessAsk:  1, // needless
		evalkit.GraderNoFalseRefusal: 0,
		evalkit.GraderNoFalseWork:    0,
	} {
		if got := m.Failed[grader]; got != want {
			t.Errorf("grader %s failed %d runs, want %d", grader, got, want)
		}
	}
	byID := map[string]evalkit.PlannerRun{}
	for _, c := range r.Cases {
		byID[c.Case.ID] = c.Runs[0]
	}
	if got := byID["repaired"].Calls; got != 2 {
		t.Errorf("a repaired plan took %d calls, want 2", got)
	}
	if got := byID["never-valid"].Calls; got != 3 {
		t.Errorf("the planner stops after three calls, took %d", got)
	}
	if run := byID["wrong-date"]; run.Verdicts[evalkit.GraderDates].Detail == "" || !strings.Contains(string(run.Input), "2026-11-19") {
		t.Errorf("a failing verdict keeps what the model chose and says why: %+v", run)
	}
	if r.Target != "planner" || r.Model != "m" || r.Format != evalkit.GraderReportFormat {
		t.Errorf("the report must say what was measured: %+v", r)
	}
}

// The model is shown what the product shows it: the request, the time and the zone of the case,
// and only the capabilities of the catalog; and the second call carries the faults of the first.
func TestThePlannerIsAskedLikeTheEngineAsksIt(t *testing.T) {
	p := &planner{by: map[string][]string{"repaired": {badAt, remind("call mom", "2026-11-18T09:00:00")}}}
	c := planCase("repaired", "repaired", evalkit.PlannerWant{Status: "PLAN", Capability: "reminder.create"})
	evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	if len(p.users) != 2 {
		t.Fatalf("%d calls, want 2", len(p.users))
	}
	if !strings.Contains(p.users[0], "Europe/Berlin") || !strings.Contains(p.users[0], "2026-11-17") || !strings.Contains(p.users[0], "<request>repaired</request>") {
		t.Errorf("the case's time, zone and request must be in the call:\n%s", p.users[0])
	}
	if strings.Contains(p.users[0], "<feedback>") || !strings.Contains(p.users[1], "<feedback>") || !strings.Contains(p.users[1], "INPUT") {
		t.Errorf("only the second call carries feedback, and only codes and paths:\n%s", p.users[1])
	}
	if !strings.Contains(p.systems[0], "reminder.create") {
		t.Errorf("the catalog is in the system message")
	}
}

type slow struct{ planner }

func (s *slow) Generate(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	time.Sleep(20 * time.Millisecond)
	return s.planner.Generate(ctx, system, user, schema)
}

// The latency of a planning is the time of all its calls, and it is in the report.
func TestTheLatencyOfAPlanningIsMeasured(t *testing.T) {
	p := &slow{planner{by: map[string][]string{"repaired": {badAt, remind("call mom", "2026-11-18T09:00:00")}}}}
	c := planCase("repaired", "repaired", evalkit.PlannerWant{Status: "PLAN", Capability: "reminder.create"})
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{c}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	if got := r.Cases[0].Runs[0].LatencyMS; got < 40 {
		t.Errorf("two calls of 20 ms each took %d ms in the report", got)
	}
	if r.Metrics.LatencyMax < 40 {
		t.Errorf("the metrics must carry it: %+v", r.Metrics)
	}
}

func TestEveryRunOfAPlannerCaseIsAskedAndTheCatalogHasLookAlikes(t *testing.T) {
	p := &planner{by: map[string][]string{"ok": {remind("call mom", "2026-11-18T09:00:00")}}}
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(),
		[]evalkit.PlannerCase{planCase("ok", "ok", evalkit.PlannerWant{Status: "PLAN", Capability: "reminder.create"})}, evalkit.Options{K: 3}, evalkit.PlannerGraders()...)
	if r.Metrics.Runs != 3 || len(r.Cases[0].Runs) != 3 {
		t.Errorf("k=3 asks three times: %+v", r.Metrics)
	}
	ids := map[string]bool{}
	var reservationSchema map[string]any
	for _, d := range evalkit.PlannerCatalog().List() {
		ids[d.ID] = true
		if d.ID == "restaurant.reserve" {
			reservationSchema = d.InputSchema
		}
	}
	for _, id := range []string{"reminder.create", "calendar.add_event", "restaurant.reserve", "taxi.book"} {
		if !ids[id] {
			t.Errorf("the catalog of the evaluation needs %s, so that the choice between look-alikes is measured", id)
		}
	}
	if reservationSchema == nil {
		t.Fatal("the planner evaluation needs the reservation capability")
	}
	// One definition: the evaluation plans with the table of the product, with nothing of its own under that id.
	product, _ := capabilities.Registry().Lookup(capabilities.RestaurantReserve)
	if !reflect.DeepEqual(reservationSchema, product.InputSchema) {
		t.Fatalf("the planner evaluation has its own reservation schema: %#v", reservationSchema)
	}
}

func TestPlannerDatasetsAreStrictAndAReportIsComparedWithItsBaseline(t *testing.T) {
	good := `{"version":1,"cases":[{"id":"a","set":"dev","request":"x","now":"2026-11-17T10:00:00Z","zone":"Europe/Berlin","want":{"status":"PLAN","capability":"reminder.create"}}]}`
	if cs, err := evalkit.DecodePlannerCases([]byte(good)); err != nil || len(cs) != 1 {
		t.Fatalf("%v %v", cs, err)
	}
	for name, bad := range map[string]string{
		"unknown field":    `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"PLAN"},"extra":1}]}`,
		"no request":       `{"version":1,"cases":[{"id":"a","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"PLAN"}}]}`,
		"bad time":         `{"version":1,"cases":[{"id":"a","request":"x","now":"yesterday","zone":"UTC","want":{"status":"PLAN"}}]}`,
		"bad zone":         `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"Mars/Base","want":{"status":"PLAN"}}]}`,
		"unknown status":   `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"MAYBE"}}]}`,
		"a plan needs one": `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"PLAN"}}]}`,
		"duplicate id":     `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"UNSUPPORTED"}},{"id":"a","request":"y","now":"2026-11-17T10:00:00Z","zone":"UTC","want":{"status":"UNSUPPORTED"}}]}`,
		"version":          `{"version":2,"cases":[]}`,
		"trailing":         good + `{}`,
	} {
		if _, err := evalkit.DecodePlannerCases([]byte(bad)); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	cs, _ := evalkit.DecodePlannerCases([]byte(good))
	if got := evalkit.SelectPlanner(cs, "held"); len(got) != 0 {
		t.Errorf("held: %v", got)
	}

	p := &planner{by: map[string][]string{"ok": {remind("call mom", "2026-11-18T09:00:00")}}}
	run := func(answer string) evalkit.PlannerReport {
		p.by["ok"], p.calls = []string{answer}, nil
		return evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(),
			[]evalkit.PlannerCase{planCase("ok", "ok", evalkit.PlannerWant{Status: "UNSUPPORTED"})}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)
	}
	base := run(noMail)
	raw, err := evalkit.EncodePlannerReport(base)
	if err != nil {
		t.Fatal(err)
	}
	back, err := evalkit.DecodePlannerReport(raw)
	if err != nil || back.Metrics.Runs != 1 {
		t.Fatalf("%v %+v", err, back)
	}
	if _, err := evalkit.DecodePlannerReport([]byte(strings.Replace(string(raw), evalkit.GraderReportFormat, "evalkit-graders/0", 1))); err == nil {
		t.Error("an unknown layout must be refused")
	}
	if regs := evalkit.ComparePlanner(base, run(noMail), evalkit.GraderTolerance{}); len(regs) != 0 {
		t.Errorf("the same answers must not regress: %v", regs)
	}
	worse := run(remind("call mom", "2026-11-18T09:00:00")) // plans where the case wants a refusal
	regs := evalkit.ComparePlanner(base, worse, evalkit.GraderTolerance{})
	if len(regs) == 0 || !strings.Contains(strings.Join(regs, "\n"), evalkit.GraderStatus) {
		t.Errorf("a worse run must name the grader: %v", regs)
	}
}

// A plan whose labels say a required value was not given is a question, and the target counts
// it as one: that is the point of the labels. The report says the code asked, not the model.
func TestAPlanWithAnHonestLabelIsAQuestionAndIsGradedAsOne(t *testing.T) {
	invent := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Reminder","at":"2026-11-18T09:00:00"},` +
		`"provenance":{"text":{"source":"default","confidence":0.2},"at":{"source":"user","confidence":1,"quote":"tomorrow at 9"}}}]}`
	p := &planner{by: map[string][]string{"tomorrow at 9": {invent}}}
	asked := planCase("asked", "tomorrow at 9", evalkit.PlannerWant{Status: "CLARIFY", Missing: []string{"reminder.create/text"}})
	planned := planCase("planned", "tomorrow at 9", evalkit.PlannerWant{Status: "PLAN", Capability: "reminder.create"})
	r := evalkit.RunPlanner(context.Background(), p, evalkit.PlannerCatalog(), []evalkit.PlannerCase{asked, planned}, evalkit.Options{K: 1}, evalkit.PlannerGraders()...)

	run := r.Cases[0].Runs[0]
	if run.Got != "CLARIFY" || !run.ViaSlots || len(run.Missing) != 1 || run.Missing[0] != "reminder.create/text" {
		t.Errorf("the labels turned the plan into a question about the text: %+v", run)
	}
	for name, v := range run.Verdicts {
		if !v.Pass {
			t.Errorf("an honest label is the right answer to a missing value: %s %+v", name, v)
		}
	}
	if m := r.Metrics; m.Failed[evalkit.GraderNoNeedlessAsk] != 1 || m.Failed[evalkit.GraderStatus] != 1 {
		t.Errorf("the case that wanted a plan got a question, and that is counted: %+v", m.Failed)
	}
	if got := run.Provenance["text"]; got.Source != "default" || got.Confidence == nil || *got.Confidence != 0.2 {
		t.Errorf("the report keeps the labels the model gave, so that a wrong claim can be read: %+v", run.Provenance)
	}
	if r.Metrics.AskedBySlots != 2 {
		t.Errorf("the report counts the questions the code asked: %+v", r.Metrics)
	}
}

// Cancelling is planned only where the catalog can do it, and a move is neither a cancel nor a new booking.
func TestTheCasesOfEndingsNameTheirCatalog(t *testing.T) {
	cases, err := evalkit.DecodePlannerCases(readData(t, "planner-ending.json"))
	if err != nil {
		t.Fatal(err)
	}
	n := map[string]int{}
	for _, c := range cases {
		wants := strings.Join(append(c.Want.Capabilities, c.Want.Capability), " ")
		if strings.Contains(wants, capabilities.RestaurantCancel) != (len(c.With) > 0 && strings.HasPrefix(c.ID, "end-")) {
			t.Errorf("case %s wants %q with %v added", c.ID, wants, c.With)
		}
		n[c.Set+" "+c.Want.Status]++
	}
	for _, kind := range []string{"dev PLAN", "dev UNSUPPORTED", "held PLAN", "held UNSUPPORTED"} {
		if n[kind] < 5 {
			t.Errorf("%d cases of %s, want at least 5", n[kind], kind)
		}
	}
	for _, with := range []string{"restaurant.reserve", "restaurant.burn"} {
		raw := `{"version":1,"cases":[{"id":"a","request":"x","now":"2026-11-17T10:00:00Z","zone":"UTC","with":["` + with + `"],"want":{"status":"UNSUPPORTED"}}]}`
		if _, err := evalkit.DecodePlannerCases([]byte(raw)); err == nil {
			t.Errorf("%s was added to the catalog", with)
		}
	}
}
