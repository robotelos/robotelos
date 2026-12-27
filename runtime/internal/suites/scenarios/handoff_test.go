//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// PA-J04 (robotelos/robotelos#783): work whose next step is the person's own. A warranty claim is prepared from the invoice, the person
// sends it to the retailer themselves and comes back days later with what they were given; the claim is settled only when that is
// evidenced. A building permit is the second, unrelated source of the same thing. Nothing in the engine knows either of them: what they
// share is that the owner of the last capability declared a taskplanner.Handoff.

// office is the simulated outside: it finds invoices, writes drafts and forms, and keeps the documents the person has added. It records
// every call, so that a test reads the effects back independently of the engine.
type office struct {
	mu        sync.Mutex
	calls     []string // capability and input, in order
	documents map[string]string
	settled   map[string]int // completed work, by the document that proves it
}

func newOffice() *office {
	return &office{documents: map[string]string{}, settled: map[string]int{}}
}

// add is the person adding a document to their own store.
func (o *office) add(id, content string) { o.mu.Lock(); defer o.mu.Unlock(); o.documents[id] = content }

func (o *office) called(capability string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, c := range o.calls {
		if strings.HasPrefix(c, capability+" ") {
			n++
		}
	}
	return n
}

func (o *office) settledBy(document string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.settled[document]
}

func (o *office) provider(capability string) engine.Provider {
	return providerFunc(func(_ context.Context, c engine.Call) (json.RawMessage, error) {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.calls = append(o.calls, capability+" "+string(c.Input))
		var in map[string]any
		if err := json.Unmarshal(c.Input, &in); err != nil {
			return nil, fmt.Errorf("office: read the input of %s: %w", capability, err)
		}
		prove := func(document, about, done string) (json.RawMessage, error) {
			if o.documents[document] == "refused" {
				return nil, fmt.Errorf("%s: %w", document, engine.ErrRefused)
			}
			if !strings.Contains(o.documents[document], about) {
				return json.RawMessage(`{"status":"unproven"}`), nil
			}
			o.settled[document]++
			return json.RawMessage(`{"status":"` + done + `"}`), nil
		}
		text := func(k string) string { s, _ := in[k].(string); return s }
		invoice := cmp.Or(text("invoice_id"), "INV-77")
		switch capability {
		case "invoice.find":
			return json.RawMessage(`{"invoice_id":"INV-77","seller":"Kaffee Direkt","purchased_on":"2030-01-10"}`), nil
		case "claim.draft":
			return json.RawMessage(`{"claim_id":"CLM-1","draft":"Dear Kaffee Direkt, my ` + text("product") + ` from invoice ` + invoice + ` stopped working.","checklist":"attach the invoice"}`), nil
		case "claim.close":
			return prove(text("evidence"), "remedy for "+text("claim_id"), "settled")
		case "photo.list":
			return json.RawMessage(`{"letter":"Serial number CM-9, photo attached."}`), nil
		case "form.prepare":
			return json.RawMessage(`{"form":"Form 12 for ` + text("address") + `"}`), nil
		case "cuff.guide":
			return json.RawMessage(`{"guide":"Sit still with the ` + text("device") + ` for five minutes"}`), nil
		case "reading.record":
			return prove("cuff", "calibrated", "recorded")
		case "permit.record":
			return prove(text("notice"), "granted", "granted")
		}
		return nil, errors.New("not a capability of the office")
	})
}

const day = 24 * time.Hour

func seconds(d time.Duration) int64 { return int64(d / time.Second) }

func officeCatalog(t *testing.T) *taskplanner.Registry { return officeCatalogWith(t, nil) }

// officeCatalogWith is the catalog of the office with every definition as edit leaves it.
func officeCatalogWith(t *testing.T, edit func(*taskplanner.CapabilityDef)) *taskplanner.Registry {
	t.Helper()
	word := map[string]any{"type": "string", "minLength": 1.0, "maxLength": 80.0}
	described := func(what string) map[string]any {
		return map[string]any{"type": "string", "minLength": 1.0, "maxLength": 80.0, "description": what}
	}
	object := func(props map[string]any, required ...any) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
	}
	settled := func(v string) *taskplanner.Outcome {
		return &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"` + v + `"`)}
	}
	defs := []taskplanner.CapabilityDef{
		{
			ID: "invoice.find", Version: "1", Description: "Finds the user's invoice for a product.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: object(map[string]any{"product": word}, "product"),
			Outputs:     []string{"invoice_id", "seller", "purchased_on"}, Outcome: &taskplanner.Outcome{Field: "invoice_id", Op: "exists"},
			OutputTypes: map[string]taskplanner.PortType{"invoice_id": {Type: "invoice.id", Of: []string{"product"}}},
		},
		{
			ID: "claim.draft", Version: "1", Description: "Writes a draft of a warranty claim. It sends nothing.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: object(map[string]any{"product": word, "invoice_id": word}, "product", "invoice_id"),
			InputTypes:  map[string]taskplanner.PortType{"invoice_id": {Type: "invoice.id", Of: []string{"product"}}},
			Outputs:     []string{"claim_id", "draft", "checklist"}, Outcome: &taskplanner.Outcome{Field: "draft", Op: "exists"},
			OutputTypes: map[string]taskplanner.PortType{"claim_id": {Type: "claim.id"}},
		},
		{
			ID: "claim.close", Version: "1", Description: "Records the remedy the seller gave for a claim the user sent.", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended,
			InputSchema: object(map[string]any{
				"claim_id": word, "submitted": described("When did you send the claim?"), "remedy": described("What remedy did you get?"),
				"evidence": described("Which document shows it?"),
			}, "claim_id", "submitted", "remedy", "evidence"),
			InputTypes: map[string]taskplanner.PortType{"claim_id": {Type: "claim.id"}},
			Outputs:    []string{"status"}, Outcome: settled("settled"),
			Handoff: &taskplanner.Handoff{WithinSeconds: seconds(60 * day), RemindSeconds: seconds(7 * day), MaxReminders: 3},
		},
		{
			ID: "photo.list", Version: "1", Description: "Writes a reply with the serial number and the photo of a product. It sends nothing.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: object(map[string]any{"product": word}, "product"),
			Outputs:     []string{"letter"}, Outcome: &taskplanner.Outcome{Field: "letter", Op: "exists"},
		},
		{
			ID: "form.prepare", Version: "1", Description: "Fills in the form for a building permit. It files nothing.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: object(map[string]any{"address": word}, "address"),
			Outputs:     []string{"form"}, Outcome: &taskplanner.Outcome{Field: "form", Op: "exists"},
		},
		{
			ID: "cuff.guide", Version: "1", Description: "Says how to measure with a device.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: object(map[string]any{"device": word}, "device"),
			Outputs:     []string{"guide"}, Outcome: &taskplanner.Outcome{Field: "guide", Op: "exists"},
		},
		{
			ID: "reading.record", Version: "1", Description: "Records a blood pressure the user measured.", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended,
			InputSchema: object(map[string]any{
				"arm":         map[string]any{"type": "string", "enum": []any{"left", "right"}, "description": "Which arm?"},
				"measured_on": map[string]any{"type": "string", "format": "date", "description": "When did you measure?"},
				"systolic":    map[string]any{"type": "integer", "minimum": 60.0, "maximum": 260.0, "description": "What was the upper value?"},
			}, "arm", "measured_on", "systolic"),
			Outputs: []string{"status"}, Outcome: settled("recorded"), WrongDateIsCheap: true,
			Handoff: &taskplanner.Handoff{WithinSeconds: seconds(day), RemindSeconds: seconds(4 * time.Hour), MaxReminders: 2, Past: []string{"measured_on"}},
		},
		{
			ID: "visit.book", Version: "1", Description: "Books a visit of a craftsman at an address.", Kind: taskplanner.KindAction, Approval: taskplanner.AskAlways,
			InputSchema: object(map[string]any{"address": word}, "address"), Outputs: []string{"visit"}, Outcome: &taskplanner.Outcome{Field: "visit", Op: "exists"},
		},
		{
			ID: "permit.record", Version: "1", Description: "Records the permit the authority gave the user.", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended,
			InputSchema: object(map[string]any{"notice": described("Which document is the notice?")}, "notice"),
			Outputs:     []string{"status"}, Outcome: settled("granted"),
			Handoff: &taskplanner.Handoff{WithinSeconds: seconds(90 * day), RemindSeconds: seconds(14 * day), MaxReminders: 2},
		},
	}
	if edit != nil {
		for i := range defs {
			edit(&defs[i])
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

const (
	askClaim  = "My coffee machine stopped working. I bought it about nine months ago. Help me resolve the warranty claim"
	askPermit = "Help me get a permit for the shed at Elm Street 4"

	claimPlan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Resolve the warranty claim"},"steps":[` +
		`{"key":"draft","capability":"claim.draft","input":{"product":"coffee machine"},"provenance":{"product":{"source":"user","confidence":1,"quote":"coffee machine"}}},` +
		`{"key":"close","capability":"claim.close","dependsOn":["draft"],"input":{"submitted":"unknown","remedy":"unknown","evidence":"doc-unknown"},` +
		`"provenance":{"submitted":{"source":"default","confidence":0,"quote":""},` +
		`"remedy":{"source":"default","confidence":0,"quote":""},"evidence":{"source":"default","confidence":0,"quote":""}}}]}`
	permitPlan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Get the permit for the shed"},"steps":[` +
		`{"key":"form","capability":"form.prepare","input":{"address":"Elm Street 4"},"provenance":{"address":{"source":"user","confidence":1,"quote":"Elm Street 4"}}},` +
		`{"key":"permit","capability":"permit.record","dependsOn":["form"],"input":{"notice":"doc-unknown"},"provenance":{"notice":{"source":"default","confidence":0,"quote":""}}}]}`
)

const (
	askReading  = "Help me take my blood pressure with the cuff"
	readingPlan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Take the blood pressure"},"steps":[` +
		`{"key":"guide","capability":"cuff.guide","input":{"device":"cuff"},"provenance":{"device":{"source":"user","confidence":1,"quote":"cuff"}}},` +
		`{"key":"reading","capability":"reading.record","dependsOn":["guide"],"input":{}}]}`
)

// officeWorld is a world with the office as its only outside.
func officeWorld(t *testing.T, plans ...string) (*world, *office) {
	t.Helper()
	w := newWorld(t, plans...)
	o := newOffice()
	reg := officeCatalog(t)
	w.catalog = reg
	w.providers = map[string]engine.Provider{}
	for _, d := range reg.List() {
		w.providers[d.ID] = o.provider(d.ID)
	}
	w.interp.On(askClaim, InterpretWork).On(askPermit, InterpretWork).On(askReading, InterpretWork)
	return w, o
}

// officeProviders is the office for a spec: the document is in the person's store, and the state shows what the office itself counted.
func officeProviders(document, content string) func(*world, *Source) map[string]engine.Provider {
	return func(w *world, _ *Source) map[string]engine.Provider {
		o := newOffice()
		o.add(document, content)
		w.outside = func() map[string]string {
			o.mu.Lock()
			defer o.mu.Unlock()
			called := map[string]bool{}
			for _, c := range o.calls {
				name, _, _ := strings.Cut(c, " ")
				called[name] = true
			}
			return map[string]string{
				"office_calls": strconv.Itoa(len(o.calls)), "office_called": strings.Join(slices.Sorted(maps.Keys(called)), ","),
				"office_settled": strconv.Itoa(o.settled[document]),
			}
		}
		out := map[string]engine.Provider{}
		for _, d := range officeCatalog(w.t).List() {
			out[d.ID] = o.provider(d.ID)
		}
		return out
	}
}

// handoffCase is one source of a handoff, told in its own words.
type handoffCase struct {
	name, ask, plan, prepared, step string
	record                          string // the capability of the step
	asks                            string // the last thing it asks for
	document, content               string
	give                            string // the person's last words, with everything still missing
	values                          []string
	period, within                  time.Duration
	reminders                       int
	statement                       string
}

func handoffCases() []handoffCase {
	return []handoffCase{
		{
			name: "warranty", ask: askClaim, plan: claimPlan, prepared: "Dear Kaffee Direkt, my coffee machine from invoice INV-77", step: "close", record: "claim.close", asks: "Which document shows it?",
			document: "doc-delivery", content: "delivery note: remedy for CLM-1", give: "Sent on Monday, they delivered a new one, see the delivery note",
			values: []string{"submitted", "Monday", "remedy", "replacement", "evidence", "doc-delivery"}, period: 7 * day, within: 60 * day, reminders: 3,
			statement: "Resolve the warranty claim",
		},
		{
			name: "permit", ask: askPermit, plan: permitPlan, prepared: "Form 12 for Elm Street 4", step: "permit", record: "permit.record", asks: "Which document is the notice?",
			document: "doc-notice", content: "the permit is granted", give: "The notice came, it is in my documents",
			values: []string{"notice", "doc-notice"}, period: 14 * day, within: 90 * day, reminders: 2,
			statement: "Get the permit for the shed",
		},
		{
			// Not a document but a number, a day that has been and a choice, within hours and not weeks.
			name: "reading", ask: askReading, plan: readingPlan, prepared: "Sit still with the cuff", step: "reading", record: "reading.record", asks: "What was the upper value?",
			document: "cuff", content: "calibrated", give: "132 on the left arm, measured on the 2nd",
			values: []string{"systolic", "132", "arm", "left", "measured_on", "2025-01-02"}, period: 4 * time.Hour, within: day, reminders: 2,
			statement: "Take the blood pressure",
		},
	}
}

func eachHandoff(t *testing.T, f func(t *testing.T, w *world, o *office, h handoffCase)) {
	for _, h := range handoffCases() {
		t.Run(h.name, func(t *testing.T) {
			w, o := officeWorld(t, h.plan)
			w.interp.On(h.give, InterpretValues(h.values...))
			f(t, w, o, h)
		})
	}
}

// handoffsParked counts the runs whose handoff is told and that sleep until its next reminder: from then on time may go by.
const handoffsParked = `SELECT count(*) FROM robotelos_engine_waits t JOIN robotelos_engine_waits i USING (run_id) JOIN robotelos_engine_runs r USING (run_id)
	WHERE t.kind = 'TIMER' AND t.status = 'OPEN' AND t.expires_at > now() AND i.kind = 'INPUT' AND i.status = 'OPEN' AND r.wake_at IS NOT NULL AND r.wake_at > now()`

// handoffParked waits until the question of the step is told and the run sleeps on its next reminder.
func (w *world) handoffParked(step string) {
	w.t.Helper()
	w.eventually("the run to sleep on the handoff of "+step, func() bool { return w.count(handoffsParked+` AND i.task_key = $1`, step) == 1 })
}

// pass lets time go by for the open questions: everything that is stored with a time moves into the past by d, and the engine looks again.
func (w *world) pass(d time.Duration) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_engine_waits SET expires_at = expires_at - $1 * interval '1 second' WHERE status = 'OPEN'`, seconds(d))
	w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING'`)
}

func (w *world) goalStatus(statement string) string {
	return w.str(`SELECT status FROM robotelos_goals WHERE objective = $1`, statement)
}

// onlyTheOwner asserts that nothing left for anybody but the person: every Operation is a capability of the plans, which prepare or
// record, the model, or a message in the person's own conversation.
func (w *world) onlyTheOwner(conversations int) {
	w.t.Helper()
	got := w.str(`SELECT string_agg(DISTINCT capability, ',' ORDER BY capability) FROM robotelos_engine_operations WHERE capability NOT LIKE 'model%'`)
	allowed := []string{engine.ReportCapability, "planner", "progress.emit", "invoice.find", "claim.draft", "claim.close", "photo.list", "form.prepare", "permit.record", "cuff.guide", "reading.record"}
	for c := range strings.SplitSeq(got, ",") {
		if !slices.Contains(allowed, c) {
			w.t.Errorf("the capability %q was used: %s", c, got)
		}
	}
	if n := w.count(`SELECT count(DISTINCT conversation_id) FROM robotelos_conversation_events`); n != conversations {
		w.t.Errorf("%d conversations hold messages, want %d: the person's own", n, conversations)
	}
}

// The journey, for both sources: the draft is made and handed over, the person comes back with everything after an engine restart, and
// the goal is achieved once, on the evidence.
func TestHO1_TheWorkIsPreparedHandedOverAndFinishedWithWhatThePersonBringsBack(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		said := c.say(h.ask, "Over to you")
		if last := said[len(said)-1]; !strings.Contains(last, h.prepared) {
			t.Errorf("the draft is handed over with the question, the person heard %q", last)
		}
		w.handoffParked(h.step)
		if got := w.goalStatus(h.statement); got != "ACTIVE" {
			t.Errorf("goal %s after the draft, want ACTIVE: a draft is no submission", got)
		}
		stop()
		o.add(h.document, h.content)
		w.start(w.engine("engine-2", engine.Hooks{}))
		c.say(h.give, "Done: "+h.statement)
		w.eventually("the run to complete", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
		})
		if got := w.goalStatus(h.statement); got != "ACHIEVED" {
			t.Errorf("goal %s, want ACHIEVED", got)
		}
		if n := o.settledBy(h.document); n != 1 {
			t.Errorf("recorded %d times, want once", n)
		}
		if n := w.saidTimes(nil, "Over to you"); n != 1 {
			t.Errorf("handed over %d times, want once", n)
		}
		w.onlyTheOwner(1)
	})
}

// PA-J04 as the issue tells it: what the person did is kept, the retailer's request for more is prepared beside the claim, a promise is
// no remedy, and the evidence finishes it.
func TestHO2_TheWarrantyClaimFromTheDraftToTheEvidence(t *testing.T) {
	const (
		sent    = "I sent it on Monday"
		reply   = "They want the serial number and a photo of the coffee machine, prepare that"
		promise = "They promised a replacement"
		arrived = "It arrived, the delivery note is in my documents"
		photo   = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Prepare the reply to the retailer"},"steps":[` +
			`{"key":"reply","capability":"photo.list","input":{"product":"coffee machine"},"provenance":{"product":{"source":"user","confidence":1,"quote":"coffee machine"}}}]}`
	)
	w, o := officeWorld(t, claimPlan, photo)
	w.interp.On(sent, InterpretValues("submitted", "Monday")).On(reply, InterpretWork).
		On(promise, InterpretValues("remedy", "replacement")).On(arrived, InterpretValues("evidence", "doc-delivery")).On("Nice weather today", InterpretChat())
	stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askClaim, "Over to you")
	w.handoffParked("close")

	c.say(sent, "Quick question")
	if got := w.lastAsked(); !slices.Equal(got, []string{"evidence", "remedy"}) {
		t.Errorf("asked for %v after the submission, want what is still missing", got)
	}
	if got := w.goalStatus("Resolve the warranty claim"); got != "ACTIVE" || o.called("claim.close") != 0 {
		t.Fatalf("goal %s, %d closings after the submission alone", got, o.called("claim.close"))
	}
	// Talk about something else is not answered with the open question.
	if said := c.say("Nice weather today", "Hello"); strings.Contains(strings.Join(said, " "), "uestion") {
		t.Errorf("small talk was answered with the open question: %q", said)
	}
	// The retailer wants more: a piece of work of its own, while the claim stays open.
	c.say(reply, "Done: Prepare the reply to the retailer")
	if got := w.goalStatus("Resolve the warranty claim"); got != "ACTIVE" || w.openObligations() != 1 {
		t.Fatalf("goal %s with %d open questions beside the reply", got, w.openObligations())
	}
	stop()
	w.start(w.engine("engine-2", engine.Hooks{}))
	c.say(promise, "Quick question")
	if got := w.lastAsked(); !slices.Equal(got, []string{"evidence"}) {
		t.Errorf("asked for %v after the promise, want the evidence", got)
	}
	if got := w.goalStatus("Resolve the warranty claim"); got != "ACTIVE" || o.called("claim.close") != 0 {
		t.Fatalf("goal %s, %d closings on a promise", got, o.called("claim.close"))
	}
	o.add("doc-delivery", "delivery note: remedy for CLM-1")
	c.say(arrived, "Done: Resolve the warranty claim")
	if got := w.goalStatus("Resolve the warranty claim"); got != "ACHIEVED" || o.settledBy("doc-delivery") != 1 {
		t.Errorf("goal %s, settled %d times", got, o.settledBy("doc-delivery"))
	}
	if got := w.opInput("close"); !strings.Contains(got, "Monday") || !strings.Contains(got, "replacement") {
		t.Errorf("the values given over the days are used together: %s", got)
	}
	if o.called("invoice.find") != 1 || o.called("claim.draft") != 1 || o.called("claim.close") != 1 {
		t.Errorf("each step ran once, the calls were %v", o.calls)
	}
	w.onlyTheOwner(1)
}

// Evidence that does not show the result does not achieve the goal, and the person is not told that it did.
func TestHO3_EvidenceThatDoesNotShowTheResultAchievesNothing(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		o.add(h.document, "an advertisement")
		w.start(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		if err := c.conv.Send(w.ctx, h.give); err != nil {
			t.Fatal(err)
		}
		w.eventually("the run to stop", func() bool { return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED'`) == 1 })
		if got := w.goalStatus(h.statement); got == "ACHIEVED" || o.settledBy(h.document) != 0 {
			t.Errorf("goal %s, settled %d times", got, o.settledBy(h.document))
		}
		if n := w.saidTimes(nil, "Done:"); n != 0 {
			t.Errorf("told %d times that it is done", n)
		}
	})
}

// Two pieces of work wait on the person at once, in one conversation: what the person brings goes to the one it is about.
func TestHO4_AnUpdateReachesTheWorkItIsAbout(t *testing.T) {
	cases := handoffCases()[:2]
	for i, first := range cases {
		other := cases[1-i]
		t.Run(first.name, func(t *testing.T) {
			w, o := officeWorld(t, claimPlan, permitPlan)
			w.interp.On(first.give, InterpretValues(first.values...))
			o.add(first.document, first.content)
			stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(askClaim, "Over to you")
			w.handoffParked("close")
			c.say(askPermit, "Over to you")
			w.handoffParked("permit")
			stop()
			w.start(w.engine("engine-2", engine.Hooks{}))
			said := c.say(first.give, "Done: "+first.statement)
			if strings.Contains(strings.Join(said, " "), "Quick question") {
				t.Errorf("the other question was put again with the answer: %q", said)
			}
			if got := w.goalStatus(other.statement); got != "ACTIVE" {
				t.Errorf("the other goal is %s, want ACTIVE", got)
			}
			if got := w.openOf(); !strings.Contains(got, other.step+":[") || strings.Contains(got, first.step+":[") {
				t.Errorf("open questions %s, want those of %s only", got, other.step)
			}
		})
	}
}

// Reminders: due while no engine ran, only the latest is made; no more than declared; the work stays the person's.
func TestHO5_ThePersonIsRemindedABoundedNumberOfTimes(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, _ *office, h handoffCase) {
		stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		w.pass(h.period - time.Hour)
		w.handoffParked(h.step)
		if n := w.saidTimes(nil, "A reminder"); n != 0 {
			t.Fatalf("%d reminders before the first is due", n)
		}
		// The engine is away while the first and the second fall due.
		stop()
		w.pass(h.period + 2*time.Hour)
		w.start(w.engine("engine-2", engine.Hooks{}))
		c.hear("A reminder")
		if n := w.saidTimes(nil, "A reminder"); n != 1 {
			t.Fatalf("%d reminders after two were due while no engine ran, want the latest only", n)
		}
		for k := 3; k <= h.reminders+1; k++ {
			if k <= h.reminders {
				w.handoffParked(h.step)
			}
			w.pass(h.period)
			if k <= h.reminders {
				c.hear("A reminder")
			}
		}
		if n, want := w.saidTimes(nil, "A reminder"), h.reminders-1; n != want {
			t.Errorf("%d reminders in all, want %d: %d are allowed and one was missed", n, want, h.reminders)
		}
		if got := w.goalStatus(h.statement); got != "ACTIVE" {
			t.Errorf("goal %s, want ACTIVE", got)
		}
		w.onlyTheOwner(1)
	})
}

// After the time the person had, the question lapses: the work stops, nothing is achieved, and the person is told once.
func TestHO6_WithoutAnAnswerTheWorkStopsAndIsNotAchieved(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		w.start(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		w.pass(h.within + time.Hour)
		c.hear("did not get an answer in time")
		if got := w.goalStatus(h.statement); got == "ACHIEVED" {
			t.Errorf("goal %s", got)
		}
		if n := w.saidTimes(nil, "A reminder"); n != 0 {
			t.Errorf("%d reminders of a question that is over", n)
		}
		if n := o.called(h.record); n != 0 {
			t.Errorf("%d records without an answer", n)
		}
	})
}

// Nobody is reminded of work that is stopped or that waits because the person said so, and such work does not keep the engine busy.
func TestHO7_NoReminderWhileTheWorkIsPausedOrAfterItIsStopped(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, _ *office, h handoffCase) {
		w.interp.On("Put that on hold", InterpretSuspend).On("Go on with it", InterpretResume).On("Forget it", InterpretCancel)
		w.start(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		if err := c.conv.Send(w.ctx, "Put that on hold"); err != nil {
			t.Fatal(err)
		}
		w.eventually("the work to be on hold", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs r JOIN robotelos_goals g USING (goal_id) WHERE g.status = 'SUSPENDED'`) == 1
		})
		w.pass(h.period + time.Hour)
		if n := w.saidTimes(nil, "A reminder"); n != 0 {
			t.Fatalf("%d reminders while the work is on hold", n)
		}
		before := w.count(`SELECT epoch FROM robotelos_engine_runs`)
		time.Sleep(600 * time.Millisecond)
		if after := w.count(`SELECT epoch FROM robotelos_engine_runs`); after-before > 1 {
			t.Errorf("the held run was claimed %d times in 0.6 s, want it to sleep", after-before)
		}
		if err := c.conv.Send(w.ctx, "Go on with it"); err != nil {
			t.Fatal(err)
		}
		c.hear("A reminder") // the one that is due now
		w.handoffParked(h.step)
		c.say("Forget it", "Stopped")
		w.pass(h.period)
		if n := w.saidTimes(nil, "A reminder"); n != 1 {
			t.Errorf("%d reminders, want none after the stop", n)
		}
	})
}

// The engine dies between deciding a reminder and sending it: the person hears it once, or not at all when they answered meanwhile.
func TestHO8_ACrashedReminderIsToldOnceAndNotAfterTheAnswer(t *testing.T) {
	for _, answered := range []bool{false, true} {
		eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
			var once sync.Once
			crashed := w.start(w.engine("engine-1", engine.Hooks{AfterIntent: func(key string) error {
				var err error
				if strings.HasPrefix(key, "r/ask/remind/") {
					once.Do(func() { err = engine.ErrCrash })
				}
				return err
			}}))
			c := w.converse()
			c.say(h.ask, "Over to you")
			w.handoffParked(h.step)
			w.pass(h.period + time.Hour)
			w.crashed(crashed)
			want := 1
			if answered {
				want = 0
				o.add(h.document, h.content)
				if err := c.conv.Send(w.ctx, h.give); err != nil {
					t.Fatal(err)
				}
				w.eventually("the answer to be recorded", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE status = 'PENDING'`) == 1
				})
			}
			w.start(w.engine("engine-2", engine.Hooks{}))
			if answered {
				c.hear("Done: " + h.statement)
			} else {
				c.hear("A reminder")
			}
			if n := w.saidTimes(nil, "A reminder"); n != want {
				t.Errorf("answered %v: %d reminders, want %d", answered, n, want)
			}
		})
	}
}

// Only the person the work is for can bring the values: neither someone else in the account nor another account moves the work.
func TestHO9_AnotherPersonCannotFinishTheHandoff(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		o.add(h.document, h.content)
		w.start(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		account, conversation, starter, q := w.waiting()
		values := map[string]string{}
		for i := 0; i+1 < len(h.values); i += 2 {
			values[h.values[i]] = jsonString(h.values[i+1])
		}
		if _, err := w.answer(account, conversation, q, "usr_mallory", "ev_mallory", q.Version, values); err == nil {
			t.Error("someone else's answer was taken")
		}
		if _, err := w.answer("acct_other", conversation, q, starter, "ev_other", q.Version, values); err == nil {
			t.Error("an answer from another account was taken")
		}
		time.Sleep(300 * time.Millisecond)
		if n := o.settledBy(h.document); n != 0 || w.goalStatus(h.statement) != "ACTIVE" {
			t.Errorf("settled %d times, goal %s", n, w.goalStatus(h.statement))
		}
	})
}

// A handoff that is open for weeks does not hold back other work of the conversation: that can still be changed.
func TestHO10_OtherWorkCanBeChangedWhileAHandoffIsOpen(t *testing.T) {
	visit := func(key, address string) string {
		return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a visit"},"steps":[` +
			`{"key":"` + key + `","capability":"visit.book","input":{"address":"` + address + `"},"provenance":{"address":{"source":"user","confidence":1,"quote":"` + address + `"}}}]}`
	}
	const other = "Book a visit at Birch Road 1"
	for _, handoffFirst := range []bool{true, false} {
		eachHandoff(t, func(t *testing.T, w *world, _ *office, h handoffCase) {
			plans := []string{visit("birch", "Birch Road 1"), h.plan, visit("oak", "Oak Street 9")}
			if handoffFirst {
				plans = []string{h.plan, visit("birch", "Birch Road 1"), visit("oak", "Oak Street 9")}
			}
			w.model.answers = nil
			for _, p := range plans {
				w.model.answers = append(w.model.answers, json.RawMessage(p))
			}
			w.interp.On(other, InterpretWork).On("Make it Oak Street 9 instead", InterpretAmend)
			// The person names the visit; the goal that waits on them can be changed as well, so the words have to say which.
			ref := "g1"
			if handoffFirst {
				ref = "g2"
			}
			w.chooser.On("Make it Oak Street 9 instead", ref)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			handOver := func() {
				c.say(h.ask, "Over to you")
				w.handoffParked(h.step)
			}
			if handoffFirst {
				handOver()
			}
			c.say(other, "yes or no") // the other work waits for a yes
			if !handoffFirst {
				handOver()
			}
			if err := c.conv.Send(w.ctx, "Make it Oak Street 9 instead"); err != nil {
				t.Fatal(err)
			}
			w.eventually("the other work to be changed", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE plan::text LIKE '%Oak Street 9%' AND plan_revision > 1`) == 1
			})
			if got := w.goalStatus(h.statement); got != "ACTIVE" || w.openObligations() != 1 {
				t.Errorf("goal %s with %d open questions", got, w.openObligations())
			}
		})
	}
}
