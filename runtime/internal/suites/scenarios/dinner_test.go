//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// PA-J02 (robotelos/robotelos#781): organize dinner with friends. The owner says who comes, the day, the kind of food they prefer, a
// limit for each person and what one of them must eat; the assistant finds places with a free table over a played source of structured
// places (the real restaurant.search provider, budget and ledger), and books the one the owner picks with the yes that booking asks for.
// The catalog has no capability that writes to anyone, and nothing of who comes reaches a source: the owner tells the others.

const (
	dinnerSays = "Organize dinner with Anna, Michael and Sarah next Friday. Italian if possible; maximum 60 euro per person. Sarah is vegetarian."
	// dinnerAtSays is the same request with the time.
	dinnerAtSays = "Organize dinner with Anna, Michael and Sarah next Friday at 19:30. Italian if possible; maximum 60 euro per person. Sarah is vegetarian."
	// dinnerTime is the owner's answer to the one question the request leaves open.
	dinnerTime = "19:30, Sarah cannot come earlier"
	searchID   = "srf_list:" + capabilities.RestaurantSearch
)

// dinnerDay is a Friday two to three weeks ahead, so that the fixture never lies in the past.
var dinnerDay = func() string {
	d := time.Now().UTC().AddDate(0, 0, 14)
	for d.Weekday() != time.Friday {
		d = d.AddDate(0, 0, 1)
	}
	return d.Format(time.DateOnly)
}()

// dinnerVenues is the town of the fixture: two Italian places that fit, a French one that fits but is not what the owner prefers, and
// four that do not: too dear, no vegetarian food stated, no table near the time, and one that nothing vouches for.
func dinnerVenues() []research.Venue {
	place := func(name, cuisine, price string, times []string, change func(*research.Venue)) research.Venue {
		v := research.Venue{
			Name: name, Area: "Sachsenhausen", Cuisines: []string{cuisine}, Diets: []string{"vegetarian"}, Date: dinnerDay, PartySize: 4, Times: times,
			PricePerPerson: new(price), Currency: "EUR",
			Evidence: []research.Evidence{{URL: "https://tables.example.com/" + strings.ToLower(strings.ReplaceAll(name, " ", "-")), RetrievedAt: time.Now().Add(-time.Hour)}},
		}
		if change != nil {
			change(&v)
		}
		return v
	}
	return []research.Venue{
		place("Trattoria Roma", "Italian", "55", []string{"19:00"}, nil),
		place("Brasserie Lyon", "French", "40", []string{"19:30"}, nil),
		place("Da Mario", "Italian", "45", []string{"19:30", "21:00"}, nil),
		place("Osteria Lusso", "Italian", "85", []string{"19:30"}, nil),
		place("Pizzeria Nord", "Italian", "20", []string{"19:30"}, func(v *research.Venue) { v.Diets = nil }),
		place("Sushi Ko", "Japanese", "50", []string{"21:30"}, nil),
		place("Nowhere "+plantedText, "Italian", "10", []string{"19:30"}, func(v *research.Venue) { v.Evidence[0].URL = "javascript:alert(1)" }),
	}
}

func init() {
	researchProfiles["research-dinner-places"] = dinnerProfile(&venueSource{venues: dinnerVenues()})
	researchProfiles["research-dinner-source-down"] = dinnerProfile(&venueSource{venues: dinnerVenues(), fail: 100})
}

// dinnerProfile plays the request with the time over src: the places are found and told, and nothing is booked.
func dinnerProfile(src *venueSource) profile {
	plan := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Find a place for dinner with Anna, Michael and Sarah",
	  "successCriteria":[{"key":"found","fact":"research.count","op":"exists"}]},
	  "steps":[{"key":"places","capability":"` + capabilities.RestaurantSearch + `","input":{"date":"` + dinnerDay + `","time":"19:30","party_size":4,` +
		`"cuisine":"Italian","max_price_per_person":60,"currency":"EUR","diets":["vegetarian"]},"dependsOn":[],"produces":{` +
		`"research.options":"options","research.left_out_count":"left_out_count","research.whole_market":"whole_market",` +
		`"research.count":"count","research.source":"source"}}]}`
	return profile{
		plan: func() string { return plan }, catalog: dinnerCatalog,
		providers: func(w *world, _ *Source) map[string]engine.Provider {
			fresh := &venueSource{venues: src.venues, fail: src.fail} // a source of its own for each run of the spec
			return dinnerProviders(w, fresh)
		},
	}
}

// venueSource is a played source of places that keeps every query it was sent.
type venueSource struct {
	mu      sync.Mutex
	venues  []research.Venue
	fail    int
	queries []research.VenueQuery
}

func (s *venueSource) Venues(_ context.Context, q research.VenueQuery) ([]research.Venue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queries = append(s.queries, q)
	if len(s.queries) <= s.fail {
		return nil, errSourceDown
	}
	return s.venues, nil
}

func (s *venueSource) sent() []research.VenueQuery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]research.VenueQuery(nil), s.queries...)
}

var errSourceDown = errors.New("connection reset")

// dinnerCatalog is the product's catalog, with a booking that waits for the owner's yes (as withApproval does for the taxi).
func dinnerCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := capabilities.Registry().List()
	for i := range defs {
		if defs[i].ID == capabilities.RestaurantReserve {
			defs[i].RequiresApproval = true
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// dinnerProviders are the real search over src, with the budget in the world's database, and the fake restaurant that books.
func dinnerProviders(w *world, src research.VenueSource) map[string]engine.Provider {
	w.t.Helper()
	budget, err := research.NewLedgerBudget(pgtest.OpenDB(w.t, w.sch.Engine, 4), 0, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	search, err := research.NewVenues(src, time.UTC, research.Config{Source: "played", Budget: budget, RetryWait: 20 * time.Millisecond})
	if err != nil {
		w.t.Fatal(err)
	}
	return map[string]engine.Provider{capabilities.RestaurantSearch: search, capabilities.RestaurantReserve: w.rest}
}

// dinnerWorld is the owner alice in a conversation of her own, with the search over the town of the fixture and an engine running. The
// model answers each planning call with plans, in order.
func dinnerWorld(t *testing.T, plans ...string) (*world, *venueSource, *robotelos.Conversation) {
	t.Helper()
	w, src, conv, _ := dinnerWorldWith(t, func(*world) engine.Hooks { return engine.Hooks{} }, plans...)
	return w, src, conv
}

// dinnerWorldWith is dinnerWorld with an engine that runs with hooks; it returns what the engine's run ends with.
func dinnerWorldWith(t *testing.T, hooks func(*world) engine.Hooks, plans ...string) (*world, *venueSource, *robotelos.Conversation, <-chan error) {
	t.Helper()
	w := newWorld(t, plans...)
	src := &venueSource{venues: dinnerVenues()}
	w.catalog, w.providers = dinnerCatalog(t), dinnerProviders(w, src)
	w.interp.On(dinnerSays, InterpretWork).On(dinnerTime, InterpretValues("time", "19:30"))
	done := w.start(w.engine("engine-1", hooks(w)))
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	return w, src, conv, done
}

// searchPlan is what the planner reads from the request: four people, the day, the preferred food, the limit and the diet, and no time,
// which it marks as not given so that the owner is asked.
func searchPlan(time string) string {
	provenance := `"time":{"source":"default","confidence":0,"quote":""}`
	if time != "00:00" {
		provenance = `"time":{"source":"user","confidence":1,"quote":"` + time + `"}`
	}
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Find a place for dinner with Anna, Michael and Sarah"},"steps":[` +
		`{"key":"places","capability":"` + capabilities.RestaurantSearch + `","input":{"date":"` + dinnerDay + `","time":"` + time + `","party_size":4,` +
		`"cuisine":"Italian","max_price_per_person":60,"currency":"EUR","diets":["vegetarian"]},` +
		`"provenance":{"date":{"source":"user","confidence":1,"quote":"next Friday"},` + provenance + `,` +
		`"party_size":{"source":"user","confidence":1,"quote":"Anna, Michael and Sarah"},"cuisine":{"source":"user","confidence":1,"quote":"Italian"},` +
		`"max_price_per_person":{"source":"user","confidence":1,"quote":"maximum 60 euro per person"},"currency":{"source":"user","confidence":1,"quote":"euro"},` +
		`"diets":{"source":"user","confidence":1,"quote":"vegetarian"}}}]}`
}

// germanDinnerPlan is the search a German request asks for, four people on the Friday; the time is what the model read, and timeQuote and
// partyQuote are the words it says they come from.
func germanDinnerPlan(clock, timeQuote, partyQuote string) string {
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Einen Tisch zum Abendessen finden"},"steps":[` +
		`{"key":"places","capability":"` + capabilities.RestaurantSearch + `","input":{"date":"` + dinnerDay + `","time":"` + clock + `","party_size":4},` +
		`"provenance":{"date":{"source":"user","confidence":1,"quote":"Freitag"},"time":{"source":"user","confidence":1,"quote":"` + timeQuote + `"},` +
		`"party_size":{"source":"user","confidence":1,"quote":"` + partyQuote + `"}}}]}`
}

// options reads the places the last search found, as the result kept them.
func (w *world) options() []research.Option {
	w.t.Helper()
	raw := w.str(`SELECT result::text FROM robotelos_engine_operations WHERE capability = $1 AND result IS NOT NULL ORDER BY created_at DESC LIMIT 1`, capabilities.RestaurantSearch)
	var out struct {
		Options []research.Option `json:"options"`
		Count   int               `json:"count"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		w.t.Fatalf("the result of the search %q: %v", raw, err)
	}
	return out.Options
}

func optionLines(os []research.Option) string {
	var lines []string
	for _, o := range os {
		lines = append(lines, o.Name+" "+o.Time+" "+o.PerPerson+" "+o.Match)
	}
	return strings.Join(lines, ", ")
}

// contacted counts the calls of the plan to anything but the search, the booking and the reports and progress to the owner's own
// conversation.
func (w *world) contacted() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE kind = 'capability' AND capability NOT IN ($1, $2, $3, $4)`,
		capabilities.RestaurantSearch, capabilities.RestaurantReserve, engine.ReportCapability, engine.ProgressCapability)
}

// askFirst sends the request, waits for the one question and answers it with the time; it returns the anchor of the message that tells
// the places.
func (w *world) askFirst(conv *robotelos.Conversation, src *venueSource) string {
	w.t.Helper()
	if err := conv.Send(w.ctx, dinnerSays); err != nil {
		w.t.Fatal(err)
	}
	w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
	if asked := w.str(`SELECT string_agg(a->>'field', ',') FROM robotelos_engine_waits, json_array_elements(payload->'ask') a WHERE kind = 'INPUT'`); asked != "time" {
		w.t.Errorf("asked for %q, want the time alone", asked)
	}
	if n := len(src.sent()); n != 0 {
		w.t.Errorf("the source was asked %d times before the time was known", n)
	}
	return w.askIn(conv, dinnerTime)
}

// A time said in German is taken as said, in the request and in the answer (robotelos/robotelos#129): the quote is in the message and its
// digits are the time. Nothing is asked about it.
func TestPAJ02_ATimeSaidInGermanIsNotAskedAgain(t *testing.T) {
	w, src, conv := dinnerWorld(t, germanDinnerPlan("19:00", "um 19 Uhr", "für 4"))
	const request = "Such für Freitag um 19 Uhr einen Tisch für 4"
	w.interp.On(request, InterpretWork)
	w.askIn(conv, request)
	if sent := src.sent(); len(sent) != 1 || sent[0].Time != "19:00" || sent[0].PartySize != 4 {
		t.Errorf("the source was asked %+v, want 19:00 for four, once", sent)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind IN ('INPUT', 'APPROVAL')`); n != 0 {
		t.Errorf("%d questions about what was said", n)
	}
}

func TestPAJ02_AGermanAnswerWithTheTimeIsNotAskedAgain(t *testing.T) {
	w, src, conv := dinnerWorld(t, searchPlan("00:00"))
	const answer = "um 19 Uhr"
	w.interp.On(answer, InterpretValues("time", "19:00"))
	if err := conv.Send(w.ctx, dinnerSays); err != nil {
		t.Fatal(err)
	}
	w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
	w.askIn(conv, answer)
	if sent := src.sent(); len(sent) != 1 || sent[0].Time != "19:00" {
		t.Errorf("the source was asked %+v, want 19:00, once", sent)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
		t.Errorf("%d questions about what was said", n)
	}
}

// The people are no time: a model that makes 16:00 of a table for 4, and quotes "für 4" for it, is not believed, and nothing is searched.
func TestPAJ02_TheNumberOfPeopleIsNotTakenForTheTime(t *testing.T) {
	w, src, conv := dinnerWorld(t, germanDinnerPlan("16:00", "für 4", "für 4"))
	const request = "Such für Freitag einen Tisch für 4"
	w.interp.On(request, InterpretWork)
	if err := conv.Send(w.ctx, request); err != nil {
		t.Fatal(err)
	}
	w.eventually("the step to wait for the time", func() bool { return w.openObligations() == 1 })
	if asked := w.str(`SELECT string_agg(a->>'field', ',') FROM robotelos_engine_waits, json_array_elements(payload->'ask') a WHERE kind = 'INPUT'`); asked != "time" {
		t.Errorf("asked for %q, want the time alone", asked)
	}
	if n := len(src.sent()); n != 0 {
		t.Errorf("the source was asked %d times before the time was known", n)
	}
}

// J02a: the request leaves the time open. Only the time is asked, the owner answers it, and the search runs once with all the owner said
// and nothing of who comes. The places that fit are told best first: the Italian ones before the French one, the nearer time before the
// later, and the four that do not fit are counted with their reason. Nothing is booked and nobody is written to; the list shows each place
// with a button that books it.
func TestPAJ02_OnlyTheTimeIsAskedAndThePlacesThatFitAreCompared(t *testing.T) {
	w, src, conv := dinnerWorld(t, searchPlan("00:00"))
	anchor := w.askFirst(conv, src)

	sent := src.sent()
	want := research.VenueQuery{Date: dinnerDay, Time: "19:30", PartySize: 4, Cuisine: "Italian", Diets: []string{"vegetarian"}, MaxPricePerPerson: "60", Currency: "EUR"}
	if len(sent) != 1 || sent[0].Date != want.Date || sent[0].Time != want.Time || sent[0].PartySize != 4 || sent[0].Cuisine != want.Cuisine ||
		!slices.Equal(sent[0].Diets, want.Diets) || sent[0].MaxPricePerPerson != "60" || sent[0].Currency != "EUR" {
		t.Fatalf("the source was asked %+v, want once %+v", sent, want)
	}
	if raw, _ := json.Marshal(sent); strings.ContainsAny(string(raw), "@") || strings.Contains(string(raw), "Anna") || strings.Contains(string(raw), "Michael") || strings.Contains(string(raw), "Sarah") {
		t.Errorf("who comes reached the source: %s", raw)
	}
	if got := optionLines(w.options()); got != "Da Mario 19:30 45.00 preferred, Trattoria Roma 19:00 55.00 preferred, Brasserie Lyon 19:30 40.00 other" {
		t.Errorf("the places: %s", got)
	}
	left := w.str(`SELECT result->'left_out_count' FROM robotelos_engine_operations WHERE capability = $1`, capabilities.RestaurantSearch)
	var reasons map[string]int
	_ = json.Unmarshal([]byte(left), &reasons)
	if len(reasons) != 4 || reasons[research.OverBudget] != 1 || reasons[research.DietUnknown] != 1 || reasons[research.NoTable] != 1 || reasons[research.NoEvidence] != 1 {
		t.Errorf("left out %v", reasons)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("a search booked: %d bookings, %d calls", n, inv)
	}
	if n := w.contacted(); n != 0 {
		t.Errorf("%d calls to something that is not the search", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 1 {
		t.Errorf("%d goals achieved, want the search once", n)
	}
	// What a source wrote is never planning input: the planner never sees the planted text of the place without evidence.
	for _, r := range w.model.Requests() {
		if strings.Contains(string(r.Input), plantedText) {
			t.Error("the text of a source reached the planner")
		}
	}
	s := w.widgetOf(conv, searchID, anchor)
	c := componentsOf(t, s)
	if strings.Join(s.Actions, " ") != "reserve-r0 reserve-r1 reserve-r2" || c["r0_i"]["name"] != "star" || c["r2_i"] != nil {
		t.Errorf("the list: actions %v, icons %v %v", s.Actions, c["r0_i"], c["r2_i"])
	}
}

// J02b: the owner picks the second place with its button. The booking waits for a yes to exactly that place, day, time and party; nothing
// is sent before it. After the yes the table is booked once, the owner is told it is done only once the restaurant confirmed it, and the
// list is shown again. A no to another place books nothing.
func TestPAJ02_TheChosenPlaceIsBookedOnlyAfterAYesToExactlyIt(t *testing.T) {
	w, src, conv := dinnerWorld(t, searchPlan("00:00"))
	first := w.widgetOf(conv, searchID, w.askFirst(conv, src))
	if err := conv.Act(w.ctx, searchID, "reserve-r1"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the booking to wait for the yes", func() bool { return w.openApprovals() == 1 })
	time.Sleep(500 * time.Millisecond) // long enough for a booking sent too early
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("the restaurant was called before the yes: %d, %d", n, inv)
	}
	asked := w.str(`SELECT s->'input' FROM robotelos_engine_runs r, json_array_elements((r.plan::json)->'steps') s
		WHERE s->>'capability' = $1 AND s->>'approval' = 'true'`, capabilities.RestaurantReserve)
	var in map[string]any
	_ = json.Unmarshal([]byte(asked), &in)
	if in["restaurant_name"] != "Trattoria Roma" || in["date"] != dinnerDay || in["time"] != "19:00" || in["party_size"] != 4.0 || len(in) != 4 {
		t.Fatalf("the yes is asked for %s, want exactly the second place", asked)
	}
	if n := w.saidTimes(nil, "Done:"); n != 1 {
		t.Errorf("Done was said %d times before the yes, want once for the search", n)
	}
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the table to be booked", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 2
	})
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d bookings, want one", n)
	}
	if got := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE capability = $1`, capabilities.RestaurantReserve); !sameJSON(got, asked) {
		t.Errorf("booked %s, approved %s", got, asked)
	}
	w.nextRevision(conv, searchID, first.Revision)
	if n := w.contacted(); n != 0 {
		t.Errorf("%d calls to something that is not the search or the booking: %s", n, w.str(`SELECT string_agg(capability, ',') FROM robotelos_engine_operations WHERE kind = 'capability'`))
	}

	// Another place, and a no: nothing is booked, and the goal is not said to be achieved.
	if err := conv.Act(w.ctx, searchID, "reserve-r0"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the second booking to wait for the yes", func() bool { return w.openApprovals() == 1 })
	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the no to be kept", func() bool { return w.approvalStatus() == "RESOLVED/REJECTED" })
	time.Sleep(500 * time.Millisecond)
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d bookings after the no, want still one", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 2 {
		t.Errorf("%d goals achieved after the no, want 2", n)
	}
}

func (w *world) openApprovals() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`)
}

func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	ra, _ := json.Marshal(x)
	rb, _ := json.Marshal(y)
	return bytes.Equal(ra, rb)
}

// pressAndApprove presses the booking button of the item and says yes to the booking it waits for.
func (w *world) pressAndApprove(conv *robotelos.Conversation, action, message string) {
	w.t.Helper()
	if err := conv.Act(w.ctx, searchID, action); err != nil {
		w.t.Fatal(err)
	}
	w.eventually("the booking to wait for the yes", func() bool { return w.openApprovals() == 1 })
	if err := w.decide("APPROVE", message); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) booked() []string {
	w.t.Helper()
	var out []string
	for row := range strings.SplitSeq(w.str(`SELECT coalesce(string_agg(input::text, '|' ORDER BY created_at), '') FROM robotelos_engine_operations WHERE capability = $1`, capabilities.RestaurantReserve), "|") {
		if row != "" {
			out = append(out, row)
		}
	}
	return out
}

// J02c: the engine dies after the restaurant took the booking and before the answer was kept. The next engine finds the booking under
// the same key and books nothing again: one table, one goal achieved, and the owner is told it is done once.
func TestPAJ02_ACrashAfterTheBookingWasSentBooksOneTable(t *testing.T) {
	w, src, conv, first := dinnerWorldWith(t, func(w *world) engine.Hooks { return crashAfterFirst(w.rest) }, searchPlan("00:00"))
	go func() {
		if err := <-first; !errors.Is(err, engine.ErrCrash) {
			t.Errorf("the first engine ended with %v, want the crash", err)
		}
		w.start(w.engine("engine-2", engine.Hooks{}))
	}()
	w.widgetOf(conv, searchID, w.askFirst(conv, src))
	w.pressAndApprove(conv, "reserve-r0", "evt_yes")
	w.eventually("the table to be booked", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 2
	})
	if n, inv := w.rest.Counts(); n != 1 || inv != 1 {
		t.Errorf("%d bookings in %d calls, want one booking that the next engine looked up instead of sending again", n, inv)
	}
	if n := w.saidTimes(nil, "Done:"); n != 2 {
		t.Errorf("Done was said %d times, want once for the places and once for the table", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = 'booking/R-1' AND undone_at IS NULL`); n != 1 {
		t.Errorf("the table is kept as %d effects, want one", n)
	}
}

// J02d: while the booking waits for the yes, the owner says that the others can only come later. The same goal is planned again with the
// new time and the place, day and party it had; the yes is asked again for the new booking, and the table is booked once, at the new
// time. Nothing was booked at the old one.
func TestPAJ02_ChangedAvailabilityKeepsTheRestAndAsksTheYesAgain(t *testing.T) {
	const later = "Michael and Sarah can only come at 21:00"
	revised := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book Da Mario"},"steps":[{"key":"table","capability":"` +
		capabilities.RestaurantReserve + `","input":{"restaurant_name":"Da Mario","date":"` + dinnerDay + `","time":"21:00","party_size":4}}]}`
	w, src, conv := dinnerWorld(t, searchPlan("00:00"), revised)
	w.widgetOf(conv, searchID, w.askFirst(conv, src))
	if err := conv.Act(w.ctx, searchID, "reserve-r0"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the booking to wait for the yes", func() bool { return w.openApprovals() == 1 })
	goal := w.str(`SELECT goal_id FROM robotelos_engine_runs WHERE status = 'RUNNING'`)
	if err := w.amend(later, "evt_later"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the yes to be asked again", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 2 && w.openApprovals() == 1
	})
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Fatalf("booked before the new yes: %d, %d", n, inv)
	}
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the table to be booked", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE goal_id = $1 AND status = 'ACHIEVED'`, goal) == 1
	})
	got := w.booked()
	if len(got) != 1 || !sameJSON(got[0], `{"restaurant_name":"Da Mario","date":"`+dinnerDay+`","time":"21:00","party_size":4}`) {
		t.Errorf("booked %v, want Da Mario at 21:00 for four once", got)
	}
}

// J02e: the restaurant cancels the table before the dinner. One successor books it again, with the same place, day, time and party, and
// only after the owner's yes; the first goal stays achieved.
func TestPAJ02_ACancelledTableIsBookedAgainAfterANewYes(t *testing.T) {
	w, src, conv := dinnerWorld(t, searchPlan("00:00"))
	w.widgetOf(conv, searchID, w.askFirst(conv, src))
	w.pressAndApprove(conv, "reserve-r0", "evt_yes")
	w.eventually("the table to be kept", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goal_effects WHERE key = 'booking/R-1' AND undone_at IS NULL`) == 1
	})
	if got := w.observe(cancelled("booking/R-1", 1)); !got.Applied || got.Followed != 1 {
		t.Fatalf("the cancel: %+v, want kept and one successor", got)
	}
	w.eventually("the successor to wait for the yes", func() bool { return w.openApprovals() == 1 })
	time.Sleep(500 * time.Millisecond)
	if n, _ := w.rest.Counts(); n != 1 {
		t.Fatalf("%d bookings before the new yes, want the first only", n)
	}
	if err := w.decide("APPROVE", "evt_yes_again"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the successor to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED' AND follows_goal_id IS NOT NULL`) == 1
	})
	got := w.booked()
	if len(got) != 2 || !sameJSON(got[0], got[1]) {
		t.Errorf("booked %v, want the same table twice", got)
	}
	if n, _ := w.rest.Counts(); n != 2 {
		t.Errorf("%d bookings, want the first and the new one", n)
	}
}

// J02f: the source of places is down. The search fails, nothing is booked, nothing is said to be found, and the owner is told once.
func TestPAJ02_NoPlacesFoundIsNeverToldAsFound(t *testing.T) {
	w := newWorld(t, searchPlan("19:30"))
	src := &venueSource{venues: dinnerVenues(), fail: 100}
	w.catalog, w.providers = dinnerCatalog(t), dinnerProviders(w, src)
	w.interp.On(dinnerAtSays, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(dinnerAtSays, "")
	w.eventually("the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING'`) == 0
	})
	if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 0 {
		t.Errorf("%d goals achieved without a place", n)
	}
	if n := w.saidTimes(nil, "Done:"); n != 0 {
		t.Errorf("Done was said %d times", n)
	}
	if n, inv := w.rest.Counts(); n != 0 || inv != 0 {
		t.Errorf("booked %d in %d calls", n, inv)
	}
	if n := len(src.sent()); n != research.DefaultMaxAttempts {
		t.Errorf("the source was asked %d times, want %d", n, research.DefaultMaxAttempts)
	}
}
