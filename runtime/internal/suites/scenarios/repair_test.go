//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// PA-J08 (robotelos/robotelos#787, ADR 0057), slice 2: the inquiry and the answer. drafts.write writes a message that the person sends
// themselves, and quotes.record keeps what the service answered, in the person's own words, as a handoff. Two unrelated sources: a leaking
// dishwasher whose type label is read from a photo, where the draft names only what the label writes and never a guess; and a heating
// boiler that shows an error code, where services are compared at the hours each states and the draft carries the person's words.
// Nothing is sent to anybody: every step prepares or records.

// draftWriter is a played writer: it writes the draft from what it is given, and a sloppy one adds a number it was not given, as a model
// that guesses does.
type draftWriter struct {
	mu      sync.Mutex
	queries []research.DraftQuery
	adds    string
}

func (d *draftWriter) Write(_ context.Context, q research.DraftQuery) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.queries = append(d.queries, q)
	return strings.TrimSpace("Guten Tag, " + q.Purpose + ". " + strings.Join(q.Known, "; ") + ". " + strings.Join(q.Said, ". ") + ". " + d.adds), nil
}

func (d *draftWriter) asked() []research.DraftQuery {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.queries)
}

// repairCase is one source: what the person asks, the plan, what the photo or the source holds, the answer they bring back and what is
// kept of it.
type repairCase struct {
	name, ask, statement, plan string
	photo                      []byte
	read                       []research.PhotoFact
	offers                     []research.Offer
	known                      []string // what the draft is written from, of the facts found
	answer, answered           string   // the person's words and the interpreter's answer
	quote                      string   // provider|offered_at|price|currency
	adds                       string   // what the writer adds of its own, without a number: a long draft is handed over whole
}

func repairCases() []repairCase {
	const answered = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[` +
		`{"field":"provider","value":"%s"},{"field":"offered_at","value":"","day":{"weekday":"tuesday"},"time":"10:00"},{"field":"price","value":"%s"},{"field":"currency","value":"EUR"}]}]}`
	fill := func(provider, price string) string {
		return strings.Replace(strings.Replace(answered, "%s", provider, 1), "%s", price, 1)
	}
	label := jpegOf("type label of a leaking dishwasher")
	return []repairCase{{
		name: "dishwasher", statement: "Arrange a repair of the dishwasher",
		ask:   "Meine Spülmaschine leckt. Hier das Typenschild. Schreib mir eine Anfrage an einen Reparaturdienst, ich bin werktags ab 16:00 zu Hause. Ich schicke sie selbst und sage dir, was sie antworten.",
		photo: label,
		read: []research.PhotoFact{
			{Name: "maker", Value: "Bosch", How: research.HowLabel, Text: "BOSCH"},
			{Name: "model", Value: "SMV 4HTX 24E", How: research.HowLabel, Text: "E-Nr. SMV4HTX24E/12"},
			{Name: "damage", Value: "seal 26 cm torn", How: research.HowSeen},
		},
		// The planner copies the guess into the draft's facts; code drops it, and binds what the label writes.
		plan: `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Arrange a repair of the dishwasher"},"steps":[` +
			`{"key":"read","capability":"photos.read","input":{"facts":["maker","model","damage"]},"provenance":{"facts":{"source":"inferred","confidence":0.9,"quote":""}}},` +
			`{"key":"write","capability":"drafts.write","dependsOn":["read"],"input":{"purpose":"ask for a repair of a leaking dishwasher and when they can come","to":"a repair service","language":"de",` +
			`"known":["damage: seal 26 cm torn"],"said":["werktags ab 16:00 zu Hause"]},"provenance":{"purpose":{"source":"inferred","confidence":0.9,"quote":""},"to":{"source":"inferred","confidence":0.9,"quote":""},` +
			`"language":{"source":"inferred","confidence":0.9,"quote":""},"known":{"source":"inferred","confidence":0.6,"quote":""},"said":{"source":"user","confidence":1,"quote":"werktags ab 16:00 zu Hause"}}},` +
			`{"key":"answer","capability":"quotes.record","dependsOn":["write"],"input":{"provider":"unknown","offered_at":"2030-06-15T00:00:00"},` +
			`"provenance":{"provider":{"source":"default","confidence":0,"quote":""},"offered_at":{"source":"default","confidence":0,"quote":""}}}]}`,
		known: []string{"maker: Bosch", "model: SMV 4HTX 24E"},
		adds: "Das Wasser tritt unten an der Tür aus, sobald das Programm abpumpt, und der Boden davor ist danach jedes Mal nass. " +
			"Wir haben das Gerät seitdem nicht mehr benutzt und den Wasserhahn zugedreht. Bitte teilen Sie uns mit, wann Sie kommen könnten, " +
			"was die Anfahrt und die Arbeitszeit ungefähr kosten und ob Sie die Ersatzteile für dieses Gerät vorrätig haben oder bestellen müssen. " +
			"Falls Sie vorab noch ein Foto der Tür oder des Bodens brauchen, schicken wir es gern. Vielen Dank und freundliche Grüße.",
		answer: "Kaltwasser kann am Dienstag um 10:00 kommen, 89 EUR.", answered: fill("Kaltwasser", "89"),
		quote: "Kaltwasser|2026-12-01T10:00:00+01:00|89|EUR",
	}, {
		name: "boiler", statement: "Arrange a repair of the boiler",
		ask: "Die Heizung zeigt Fehlercode F.28, Vaillant. Such einen Heizungsdienst für 60311 und schreib mir eine Anfrage, die ich selbst schicke. Dann sag ich dir, was sie antworten.",
		offers: []research.Offer{
			repairOffer("Waermewerk", "49", "72", "1.5", true), repairOffer("Heizfix", "35", "68", "3", true),
			repairOffer("Alleskoenner", "19", "39", "1", false), // serves no Vaillant: left out
		},
		plan: `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Arrange a repair of the boiler"},"steps":[` +
			`{"key":"compare","capability":"offers.compare","input":{"subject":"repair of a Vaillant boiler","postal_code":"60311","needs":["has Vaillant service"]},` +
			`"provenance":{"subject":{"source":"inferred","confidence":0.9,"quote":""},"postal_code":{"source":"user","confidence":1,"quote":"60311"}}},` +
			`{"key":"write","capability":"drafts.write","dependsOn":["compare"],"input":{"purpose":"ask for a repair of a Vaillant boiler and when they can come","to":"a heating service","language":"de",` +
			`"said":["Fehlercode F.28","60311","Kessel VCW 194"]},"provenance":{"purpose":{"source":"inferred","confidence":0.9,"quote":""},"to":{"source":"inferred","confidence":0.9,"quote":""},` +
			`"language":{"source":"inferred","confidence":0.9,"quote":""},"said":{"source":"user","confidence":1,"quote":"Fehlercode F.28"}}},` +
			`{"key":"answer","capability":"quotes.record","dependsOn":["write"],"input":{"provider":"unknown","offered_at":"2030-06-15T00:00:00"},` +
			`"provenance":{"provider":{"source":"default","confidence":0,"quote":""},"offered_at":{"source":"default","confidence":0,"quote":""}}}]}`,
		answer: "Heizfix hat Dienstag um 10:00 frei, Anfahrt 35 EUR.", answered: fill("Heizfix", "35"),
		quote: "Heizfix|2026-12-01T10:00:00+01:00|35|EUR",
	}}
}

// repairOffer is a heating service: a call-out paid once and an hourly rate, at the hours it states, and whether it serves the brand.
func repairOffer(seller, callOut, hourly, hours string, vaillant bool) research.Offer {
	return offer(seller, "Repair", "https://services.example.net/"+strings.ToLower(seller), time.Hour, func(o *research.Offer) {
		o.OneTime, o.Monthly, o.PerUnit, o.Unit, o.StatedUsage = new(callOut), new("0"), new(hourly), "hour", new(hours)
		yes := "no"
		if vaillant {
			yes = "yes"
		}
		o.Features = []research.Feature{{Name: "Vaillant service", Value: yes}}
	})
}

// repairWorld is a world in Berlin on Thursday 2026-11-26, with the real photos.read, offers.compare, drafts.write and quotes.record over
// a played reader, source and writer, and a message to others that nothing may use.
func repairWorld(t *testing.T, rc repairCase, writer *draftWriter) (*world, *photoReader) {
	t.Helper()
	w := newWorld(t, rc.plan)
	reader := &photoReader{answers: map[string][]research.PhotoFact{string(rc.photo): rc.read}}
	w.catalog = familyCatalog(t)
	w.providers = repairProviders(w, reader, &scriptedSource{offers: rc.offers}, writer)
	w.interp.On(rc.ask+" "+goalagent.PhotoNote, InterpretWork).On(rc.ask, InterpretWork).On(rc.answer, rc.answered).On("Ja", InterpretApprove)
	clock := &testClock{}
	clock.set(answeredAt)
	w.zone, w.now, w.agent.Now = "Europe/Berlin", func() time.Time { return answeredAt }, clock.now
	return w, reader
}

func repairProviders(w *world, reader *photoReader, offers research.OfferSource, writer *draftWriter) map[string]engine.Provider {
	w.t.Helper()
	budget, err := research.NewLedgerBudget(pgtest.OpenDB(w.t, w.sch.Engine, 4), 0, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	cfg := research.Config{Source: "played", Budget: budget, RetryWait: 20 * time.Millisecond}
	photos, err := research.NewPhotos(reader, cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	photos.WithPhotos(capabilities.ConversationPhotos(w.conv))
	compare, err := research.NewOffers(offers, time.UTC, cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	drafts, err := research.NewDrafts(writer, cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	quotes, err := capabilities.NewQuotes("Europe/Berlin")
	if err != nil {
		w.t.Fatal(err)
	}
	return map[string]engine.Provider{
		capabilities.PhotosRead: photos, capabilities.OffersCompare: compare, capabilities.DraftsWrite: drafts, capabilities.QuotesRecord: quotes,
		"message.send": &Writer{},
	}
}

// keptQuote is the recorded quote as provider|offered_at|price|currency.
func (w *world) keptQuote() string {
	var out map[string]any
	if err := json.Unmarshal([]byte(w.str(`SELECT result::text FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED'`, capabilities.QuotesRecord)), &out); err != nil {
		return ""
	}
	return fmt.Sprintf("%v|%v|%v|%v", out["provider"], out["offered_at"], out["price"], out["currency"])
}

// The draft is handed over with the question, the person sends it themselves and comes back with the answer, and the answer is kept once,
// after the engine went down between the two. The draft names what was found and what the person said, never a guess; nothing is sent.
func TestPAJ08_TheInquiryIsHandedOverAndTheAnswerIsKeptInThePersonsWords(t *testing.T) {
	for _, rc := range repairCases() {
		t.Run(rc.name, func(t *testing.T) {
			writer := &draftWriter{adds: rc.adds}
			w, reader := repairWorld(t, rc, writer)
			stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			var opts []robotelos.SendOption
			if rc.photo != nil {
				opts = append(opts, robotelos.Photo(protocol.MediaJPEG, rc.photo))
			}
			if err := c.conv.Send(w.ctx, rc.ask, opts...); err != nil {
				t.Fatal(err)
			}
			said := c.hear("Over to you")
			w.handoffParked("answer")
			asked := writer.asked()
			if len(asked) != 1 || !slices.Equal(asked[0].Known, rc.known) || asked[0].Language != "de" {
				t.Fatalf("the writer was asked %+v, want the facts %q", asked, rc.known)
			}
			// Of what the person said, only the words the request writes reach the writer: the boiler's plan adds a type they never named.
			for _, words := range asked[0].Said {
				if !strings.Contains(rc.ask, words) {
					t.Errorf("the writer was given %q as the person's words", words)
				}
			}
			draft := w.str(`SELECT result::jsonb->>'draft' FROM robotelos_engine_operations WHERE capability = $1`, capabilities.DraftsWrite)
			if last := said[len(said)-1]; draft == "" || !strings.Contains(last, draft) {
				t.Errorf("the draft %q is not handed over word for word: %q", draft, last)
			}
			if strings.Contains(draft, "26") {
				t.Errorf("the draft names a guess: %q", draft)
			}
			// What the draft was made from is not handed over with it: the person is handed the draft, never the guess behind it.
			if n := w.saidTimes(nil, "26 cm"); n != 0 {
				t.Errorf("the guess reached the person %d times", n)
			}
			if rc.adds != "" && len([]rune(draft)) < 600 {
				t.Errorf("a draft of %d characters, want a long one handed over whole", len([]rune(draft)))
			}
			if rc.photo != nil && len(reader.asked()) != 1 {
				t.Errorf("the photo was read %d times", len(reader.asked()))
			}
			if rc.offers != nil {
				var ranked []string
				var out []map[string]any
				_ = json.Unmarshal([]byte(w.str(`SELECT result::jsonb->>'offers' FROM robotelos_engine_operations WHERE capability = $1`, capabilities.OffersCompare)), &out)
				for _, o := range out {
					ranked = append(ranked, o["seller"].(string)+"="+o["total"].(string)+"@"+o["usage_stated"].(string))
				}
				if got := strings.Join(ranked, " "); got != "Waermewerk=157.00@1.50 hour Heizfix=239.00@3.00 hour" {
					t.Errorf("ranked %q", got)
				}
			}
			if got := w.goalStatus(rc.statement); got != "ACTIVE" {
				t.Errorf("goal %s after the draft: a draft is no inquiry sent", got)
			}
			stop()
			w.start(w.engine("engine-2", engine.Hooks{}))
			// The day of the time they offer is read from a weekday, so the person confirms it before it is kept.
			c.say(rc.answer, "Shall I go ahead")
			c.say("Ja", "Done: "+rc.statement)
			w.eventually("the run to complete", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
			})
			if got := w.keptQuote(); got != rc.quote {
				t.Errorf("kept %q, want %q", got, rc.quote)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1`, capabilities.QuotesRecord); n != 1 {
				t.Errorf("the quote was recorded %d times", n)
			}
			if n := w.saidTimes(nil, "Over to you"); n != 1 {
				t.Errorf("handed over %d times", n)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'message.send'`); n != 0 {
				t.Errorf("%d messages to others", n)
			}
		})
	}
}

// A writer that puts a number into the draft that nothing it was given holds, such as the guess of a size, has its draft refused: the
// person is never handed it, and the answer is not asked for.
func TestPAJ08_ADraftWithANumberNothingGaveIsNeverHandedOver(t *testing.T) {
	rc := repairCases()[0]
	writer := &draftWriter{adds: "Die Dichtung ist 26 cm lang."}
	w, _ := repairWorld(t, rc, writer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	if err := c.conv.Send(w.ctx, rc.ask, robotelos.Photo(protocol.MediaJPEG, rc.photo)); err != nil {
		t.Fatal(err)
	}
	w.eventually("the draft to be refused and the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1 AND state = 'FAILED'`, capabilities.DraftsWrite) == 1 &&
			w.str(`SELECT status FROM robotelos_engine_runs`) != "RUNNING"
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT'`); n != 0 {
		t.Errorf("%d questions: a refused draft hands nothing over", n)
	}
	if n := w.saidTimes(nil, "26 cm"); n != 0 {
		t.Errorf("the made-up number reached the person %d times", n)
	}
	if n := w.count(`SELECT max(attempt) FROM robotelos_engine_operations WHERE capability = $1`, capabilities.DraftsWrite); n != 1 {
		t.Errorf("the draft was written %d times: a refusal is not retried", n)
	}
}

// The specs hand the inquiry over, answer it, confirm the day, and read back what was kept.
func init() {
	for _, rc := range repairCases() {
		id := map[string]string{"dishwasher": "proactive-repair-dishwasher", "boiler": "proactive-repair-boiler"}[rc.name]
		proactiveProfiles[id] = profile{
			plan: func() string { return rc.plan }, catalog: familyCatalog, photo: rc.photo, zone: "Europe/Berlin",
			replies: map[string]string{rc.answer: rc.answered, "Ja": InterpretApprove},
			providers: func(w *world, _ *Source) map[string]engine.Provider {
				reader := &photoReader{answers: map[string][]research.PhotoFact{string(rc.photo): rc.read}}
				writer := &draftWriter{}
				w.outside = func() map[string]string {
					var known string
					if asked := writer.asked(); len(asked) == 1 {
						known = strings.Join(asked[0].Known, " | ")
					}
					return map[string]string{"draft_known": known, "quote_kept": w.keptQuoteOnWeekday()}
				}
				return repairProviders(w, reader, &scriptedSource{offers: rc.offers}, writer)
			},
		}
	}
}

// keptQuoteOnWeekday is the recorded quote with its time as a weekday and a time of day in Berlin, which holds whatever day the spec runs.
func (w *world) keptQuoteOnWeekday() string {
	raw := w.str(`SELECT coalesce((SELECT result::text FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED'), '')`, capabilities.QuotesRecord)
	var m map[string]any
	if raw == "" || json.Unmarshal([]byte(raw), &m) != nil {
		return ""
	}
	at, err := time.Parse(time.RFC3339, fmt.Sprint(m["offered_at"]))
	if err != nil {
		return ""
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	return fmt.Sprintf("%v|%s|%v|%v", m["provider"], at.In(berlin).Format("Monday 15:04"), m["price"], m["currency"])
}
