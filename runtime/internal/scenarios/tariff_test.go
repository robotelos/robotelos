//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// PA-J12 (robotelos/robotelos#791): find a cheaper electricity tariff for a household and compare it with the current contract. The real
// offers.compare provider, budget and ledger over a played source of structured tariffs; the person decides and switches by themselves,
// so the catalog the plan is made from can buy, switch and contact nothing.

const (
	tariffSays = "Find a cheaper electricity tariff for my home in 60311. Compare offers with my current contract."
	// The household: 3,500 kWh a year in 60311, paying 12 a month and 0.32 a kWh now.
	tariffInput = `{"subject":"electricity tariff","postal_code":"60311","yearly_usage":3500,"usage_unit":"kWh","currency":"EUR","current_monthly":12,"current_unit_price":0.32}`
)

// tariffOffers is the market of the fixture: two tariffs that can be compared, one only cheaper with a bonus that has a condition, a
// dynamic tariff, one for another region and one seen three days ago.
func tariffOffers() []research.Offer {
	months := func(contract, guarantee int) func(*research.Offer) {
		return func(o *research.Offer) {
			o.ContractMonths, o.PriceGuaranteeMonths, o.NoticeDays = &contract, &guarantee, new(30)
		}
	}
	both := func(fs ...func(*research.Offer)) func(*research.Offer) {
		return func(o *research.Offer) {
			for _, f := range fs {
				f(o)
			}
		}
	}
	return []research.Offer{
		offer("Mainova", "Fix 24", "https://tariffs.example.com/fix24", time.Hour, both(perKWh("0.29"), months(24, 24))),
		offer("Rheinstrom", "Basis", "https://tariffs.example.com/basis", time.Hour, both(perKWh("0.30"), months(1, 0))),
		offer("Bonuswerk", "Neukunde", "https://tariffs.example.com/neu", time.Hour, both(perKWh("0.33"), months(12, 12), func(o *research.Offer) {
			o.Bonuses = []research.Bonus{{Amount: "150", For: "new customers who stay 12 months"}}
		})),
		offer("Spotstrom", "Dynamisch", "https://tariffs.example.com/spot", time.Hour, both(perKWh("0.20"), func(o *research.Offer) { o.PriceFixed = new(false) })),
		offer("Nordlicht", "Regional", "https://tariffs.example.com/nord", time.Hour, both(perKWh("0.18"), func(o *research.Offer) {
			o.Everywhere, o.PostalPrefixes = false, []string{"20", "21", "22"}
		})),
		offer("Altstrom", "Alt", "https://tariffs.example.com/alt", 72*time.Hour, perKWh("0.15")),
	}
}

func init() {
	researchProfiles["research-tariff-household"] = sourceProfile(tariffPlan(tariffInput), func() *scriptedSource { return &scriptedSource{offers: tariffOffers()} })
	researchProfiles["research-tariff-source-down"] = sourceProfile(tariffPlan(tariffInput), func() *scriptedSource {
		return &scriptedSource{fail: 100, err: errors.New("connection reset")}
	})
}

// tariffPlan compares the offers and keeps what the person is told: the ranked offers with their saving, what was left out and why,
// what they pay now and that the comparison is not of the whole market.
func tariffPlan(input string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Find a cheaper electricity tariff",
	  "successCriteria":[{"key":"found","fact":"research.count","op":"exists"}]},
	  "steps":[{"key":"look","capability":"` + capabilities.OffersCompare + `","input":` + input + `,"dependsOn":[],"produces":{` +
		`"research.offers":"offers","research.left_out_count":"left_out_count","research.current_total":"current_total",` +
		`"research.whole_market":"whole_market","research.count":"count","research.source":"source"}}]}`
}

// recordingSource is a source of tariffs that keeps every query it was sent.
type recordingSource struct {
	scriptedSource
	mu      sync.Mutex
	queries []research.OfferQuery
}

func (s *recordingSource) Offers(ctx context.Context, q research.OfferQuery) ([]research.Offer, error) {
	s.mu.Lock()
	s.queries = append(s.queries, q)
	s.mu.Unlock()
	return s.scriptedSource.Offers(ctx, q)
}

func (s *recordingSource) sent() []research.OfferQuery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]research.OfferQuery(nil), s.queries...)
}

// The usage is not in the request: it alone is asked, once, and the comparison runs with the answer and with the postal code and the
// current price the person gave. The source is asked nothing before the usage is known, and the plan buys or switches nothing. The
// usage is optional for offers.compare, which also compares what is bought once; it is asked because the capability declares it
// askable and the planner says that this request needs it.
func TestPAJ12_OnlyWhatIsMissingIsAsked(t *testing.T) {
	const (
		says   = "Find a cheaper electricity tariff for my home in 60311. I pay 12 euro a month and 0.32 per kWh."
		answer = "about 3500 kWh a year"
	)
	plan := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Find a cheaper electricity tariff"},"steps":[` +
		`{"key":"look","capability":"` + capabilities.OffersCompare + `","input":{"subject":"electricity tariff","postal_code":"60311","yearly_usage":0,"usage_unit":"kWh","currency":"EUR","current_monthly":12,"current_unit_price":0.32},` +
		`"provenance":{"subject":{"source":"user","confidence":1,"quote":"electricity tariff"},"postal_code":{"source":"user","confidence":1,"quote":"60311"},` +
		`"usage_unit":{"source":"user","confidence":1,"quote":"kWh"},"current_monthly":{"source":"user","confidence":1,"quote":"12 euro a month"},"current_unit_price":{"source":"user","confidence":1,"quote":"0.32 per kWh"},` +
		`"yearly_usage":{"source":"default","confidence":0,"quote":""}}}]}`
	w := newWorld(t, plan)
	src := &recordingSource{offers: tariffOffers()}
	w.research(src, src, 0)
	w.interp.On(says, InterpretWork).On(answer, InterpretValues("yearly_usage", "3500"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	said := c.say(says, "Quick question")
	w.eventually("the step to wait for the usage", func() bool { return w.openObligations() == 1 })
	if asked := w.str(`SELECT string_agg(a->>'field', ',') FROM robotelos_engine_waits, json_array_elements(payload->'ask') a WHERE kind = 'INPUT'`); asked != "yearly_usage" {
		t.Errorf("asked for %q, want the usage alone", asked)
	}
	if n := len(src.sent()); n != 0 {
		t.Errorf("the source was asked %d times before the usage was known", n)
	}
	said = append(said, c.say(answer, "Done:")...)
	w.achieved()
	sent := src.sent()
	if len(sent) != 1 || sent[0].PostalCode != "60311" || sent[0].YearlyUsage != "3500" || sent[0].UsageUnit != "kWh" {
		t.Errorf("the source was sent %+v, want one query for 60311 and 3500 kWh", sent)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT'`); n != 1 {
		t.Errorf("%d questions, want one: %q", n, said)
	}
}

// What names the person or their contract never reaches the source: a plan that puts the meter number into what is compared is refused
// before anything is sent, and the goal is not reached. Postal code and usage alone are sent.
func TestPAJ12_NoMeterOrContractNumberReachesTheSource(t *testing.T) {
	for name, subject := range map[string]string{
		"a meter number":    "electricity meter 1ESY1160612345",
		"a contract number": "electricity contract 4711 0815 2233",
		"an e-mail address": "electricity for alice@example.org",
	} {
		t.Run(name, func(t *testing.T) {
			input := strings.Replace(tariffInput, `"electricity tariff"`, `"`+subject+`"`, 1)
			w := newWorld(t, tariffPlan(input))
			src := &recordingSource{offers: tariffOffers()}
			w.research(src, src, 0)
			w.interp.On(tariffSays, InterpretWork)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(tariffSays, "")
			w.eventually("the run to end", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status NOT IN ('RUNNING', 'PENDING')`) == 1
			})
			if n := len(src.sent()); n != 0 {
				t.Errorf("the source was sent %d queries: %+v", n, src.sent())
			}
			if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 0 {
				t.Error("the goal was reached without a comparison")
			}
		})
	}
}
