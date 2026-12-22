// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// line is a home internet plan, 30 a month and 50 once; its speed and contract come from change.
func line(name string, change func(*Offer)) Offer {
	o := Offer{
		Seller: "Netzwerk", Name: name, Evidence: []Evidence{seen("https://plans.example.net/"+name, time.Hour)},
		Currency: "EUR", TaxIncluded: new(true), PriceFixed: new(true), OneTime: new("50"), Monthly: new("30"), PerUnit: new("0"), Everywhere: true,
	}
	if change != nil {
		change(&o)
	}
	return o
}

// laptop is a machine bought once: an unrelated kind of offer with its own properties.
func laptop(name, price string, change func(*Offer)) Offer {
	o := Offer{
		Seller: "Rechner", Name: name, Evidence: []Evidence{seen("https://shop.example.com/"+name, time.Hour)},
		Currency: "EUR", TaxIncluded: new(true), PriceFixed: new(true), OneTime: new(price), Monthly: new("0"), PerUnit: new("0"), Everywhere: true,
	}
	if change != nil {
		change(&o)
	}
	return o
}

func needs(t *testing.T, must bool, texts ...string) []Requirement {
	t.Helper()
	var out []Requirement
	for _, s := range texts {
		r, err := requirement(s, must)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		out = append(out, r)
	}
	return out
}

func rankedNames(offers []Ranked) []string {
	var out []string
	for _, o := range offers {
		out = append(out, o.Name)
	}
	return out
}

func reasons(left []LeftOut) map[string]string {
	out := map[string]string{}
	for _, l := range left {
		out[l.Name] = l.Reason + "/" + l.Feature
	}
	return out
}

func TestAnOfferIsComparedOnlyWhenItStatesWhatIsNeeded(t *testing.T) {
	speed := func(v, unit string) func(*Offer) {
		return func(o *Offer) { o.Features = []Feature{{Name: "Download speed", Value: v, Unit: unit}} }
	}
	req := Request{StartsOn: now, Months: 24, Requirements: needs(t, true, "download_speed >= 250 Mbit/s")}
	got := compare(req,
		line("Giga", speed("1000", "Mbit/s")),
		line("Fast", speed("250", "mbit/s")),
		line("Slow", speed("100", "Mbit/s")),
		line("Silent", nil),
		line("Other unit", speed("1", "Gbit/s")),
		line("Twice", func(o *Offer) {
			o.Features = []Feature{{Name: "download speed", Value: "300", Unit: "Mbit/s"}, {Name: "download-speed", Value: "500", Unit: "Mbit/s"}}
		}),
	)
	if !slices.Equal(rankedNames(got.Offers), []string{"Fast", "Giga"}) {
		t.Fatalf("ranked %v", rankedNames(got.Offers))
	}
	want := map[string]string{
		"Slow":       RequirementNotMet + "/download_speed",
		"Silent":     RequirementUnknown + "/download_speed",
		"Other unit": RequirementUnknown + "/download_speed", // no unit is converted: a guess would be a claim
		"Twice":      RequirementUnknown + "/download_speed", // one statement with two values says nothing
	}
	if !reflect.DeepEqual(reasons(got.LeftOut), want) {
		t.Errorf("left out %v", reasons(got.LeftOut))
	}
	if f := got.Offers[1].Features; !reflect.DeepEqual(f, []Feature{{Name: "download_speed", Value: "1000", Unit: "Mbit/s"}}) {
		t.Errorf("what the offer has is told: %+v", f)
	}

	// The same rule for an unrelated kind of offer, with a limit from above and a term of the contract.
	ram := func(gb, kg string) func(*Offer) {
		return func(o *Offer) {
			o.Features = []Feature{{Name: "memory", Value: gb, Unit: "GB"}, {Name: "weight", Value: kg, Unit: "kg"}}
		}
	}
	req = Request{StartsOn: now, Months: 1, Requirements: needs(t, true, "Memory >= 16 GB", "weight <= 1,5 kg")}
	got = compare(req, laptop("Air", "1200", ram("16", "1.2")), laptop("Brick", "900", ram("32", "2.4")), laptop("Small", "700", ram("8", "1.1")))
	if !slices.Equal(rankedNames(got.Offers), []string{"Air"}) || reasons(got.LeftOut)["Brick"] != RequirementNotMet+"/weight" || reasons(got.LeftOut)["Small"] != RequirementNotMet+"/Memory" {
		t.Errorf("ranked %v, left out %v", rankedNames(got.Offers), reasons(got.LeftOut))
	}
}

func TestAWishPutsOffersFirstAndLeavesNoneOut(t *testing.T) {
	months := func(n int) func(*Offer) { return func(o *Offer) { o.ContractMonths = new(n) } }
	cheapLong := line("Long", func(o *Offer) { o.Monthly = new("25"); o.ContractMonths = new(24) })
	req := Request{StartsOn: now, Months: 24, Requirements: needs(t, false, "contract months <= 12 months")}
	got := compare(req, cheapLong, line("Monthly", months(1)), line("Unsaid", nil))
	// One that misses the wish comes after one that does not say: what is known to miss it is worse than what may meet it.
	if !slices.Equal(rankedNames(got.Offers), []string{"Monthly", "Unsaid", "Long"}) || len(got.LeftOut) != 0 {
		t.Fatalf("ranked %v, left out %v", rankedNames(got.Offers), got.LeftOut)
	}
	if o := got.Offers[2]; !slices.Equal(o.WishesMissed, []string{"contract months"}) || len(o.WishesUnknown) != 0 || o.Total != "650.00" {
		t.Errorf("a missed wish is told: %+v", o)
	}
	if o := got.Offers[1]; !slices.Equal(o.WishesUnknown, []string{"contract months"}) || len(o.WishesMissed) != 0 {
		t.Errorf("an unknown wish is told apart from a missed one: %+v", o)
	}
	if o := got.Offers[0]; len(o.WishesMissed)+len(o.WishesUnknown) != 0 || !reflect.DeepEqual(o.Features, []Feature{{Name: "contract months", Value: "1", Unit: "months"}}) {
		t.Errorf("the offer that meets the wish: %+v", o)
	}
	// A term in another unit is not read: days are not months.
	req.Requirements = needs(t, true, "contract months <= 12 days")
	if got := compare(req, line("Monthly", months(1))); len(got.Offers) != 0 || got.LeftOut[0].Reason != RequirementUnknown {
		t.Errorf("a term in a unit it is not stated in: %+v", got)
	}
	req.Requirements = needs(t, true, "notice days <= 30 days")
	if got := compare(req, line("Notice", func(o *Offer) { o.NoticeDays = new(30) })); len(got.Offers) != 1 {
		t.Errorf("notice days are read from the terms: %+v", got)
	}
}

func TestTwoSourcesOfOneOfferAreJudgedTogetherOnItsProperties(t *testing.T) {
	req := Request{StartsOn: now, Months: 24, Requirements: needs(t, true, "download speed >= 250 Mbit/s")}
	page := line("Giga", nil)
	sheet := line("Giga", func(o *Offer) {
		o.Evidence = []Evidence{seen("https://docs.example.net/giga.pdf", time.Hour)}
		o.Features = []Feature{{Name: "download speed", Value: "1000", Unit: "Mbit/s"}}
		o.AddressCheck = true
	})
	got := compare(req, page, sheet)
	if len(got.Offers) != 1 || len(got.Offers[0].Sources) != 2 || !got.Offers[0].AddressCheck {
		t.Fatalf("what one source states is enough when the other is silent: %+v", got)
	}
	advert := line("Giga", func(o *Offer) { o.Features = []Feature{{Name: "Download speed", Value: "1200", Unit: "Mbit/s"}} })
	got = compare(req, advert, sheet)
	if len(got.Offers) != 0 || len(got.LeftOut) != 2 || got.LeftOut[0].Reason != Contradictory {
		t.Errorf("an advertised speed that the contract does not state is a contradiction: %+v", got)
	}
	// The same holds without any requirement: the properties are part of what an offer states.
	if got := compare(Request{StartsOn: now, Months: 24}, advert, sheet); len(got.Offers) != 0 {
		t.Errorf("contradiction without requirement: %+v", got)
	}
}

func TestANeedIsWrittenInOneForm(t *testing.T) {
	r, err := requirement("  Download speed>=250,5 Mbit/s ", true)
	if err != nil || r.Feature != "Download speed" || r.Unit != "Mbit/s" || r.AtLeast.RatString() != "501/2" || r.AtMost != nil || !r.Must {
		t.Errorf("requirement = %+v, %v", r, err)
	}
	if r, err := requirement("data volume <= 40 GB", false); err != nil || r.AtMost.RatString() != "40" || r.AtLeast != nil || r.Must {
		t.Errorf("requirement = %+v, %v", r, err)
	}
	if r, err := requirement("weight <= 0,329 kg", true); err != nil || r.AtMost.RatString() != "329/1000" {
		t.Errorf("requirement = %+v, %v", r, err)
	}
	for _, bad := range []string{
		"fast internet", ">= 250 Mbit/s", "speed >= 250", "speed > 250 Mbit/s", "speed >= -1 Mbit/s", "speed >= 1e9 Mbit/s", "-- >= 3 x",
		"speed >= 1,000 Mbit/s", "speed >= 1.000 Mbit/s", "Price <= 40 EUR", "monthly-price <= 30 EUR", "total <= 900 EUR", "monthly fee <= 30 EUR", "setup <= 50 €", "cost per year <= 400 eur/year", "price <= 40 per month",
	} {
		if _, err := requirement(bad, true); err == nil {
			t.Errorf("%q is read", bad)
		}
	}
	if featureName("Data-volume (GB)") != "data volume gb" {
		t.Error(featureName("Data-volume (GB)"))
	}
}

func TestAComparisonSaysWhatWasNeeded(t *testing.T) {
	o, err := NewOffers(offersFunc(func(context.Context, OfferQuery) ([]Offer, error) {
		return []Offer{
			line("Giga", func(o *Offer) { o.Features = []Feature{{Name: "download speed", Value: "1000", Unit: "Mbit/s"}} }),
			line("Slow", func(o *Offer) { o.Features = []Feature{{Name: "download speed", Value: "50", Unit: "Mbit/s"}} }),
		}, nil
	}), time.UTC, config(&fakeBudget{}))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := o.Invoke(context.Background(), call(capabilities.OffersCompare, `{"subject":"home internet","months":24,"needs":["download speed >= 250 Mbit/s"],"wishes":["contract months <= 12 months"]}`, 1))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Offers  []Ranked  `json:"offers"`
		LeftOut []LeftOut `json:"left_out"`
		Basis   struct {
			Requirements []map[string]any `json:"requirements"`
		} `json:"basis"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"feature": "download speed", "unit": "Mbit/s", "at_least": "250", "must": true},
		{"feature": "contract months", "unit": "months", "at_most": "12", "must": false},
	}
	if !reflect.DeepEqual(out.Basis.Requirements, want) || len(out.Offers) != 1 || out.LeftOut[0].Feature != "download speed" ||
		!slices.Equal(out.Offers[0].WishesUnknown, []string{"contract months"}) {
		t.Errorf("result = %s", raw)
	}
	declared(t, capabilities.OffersCompare, raw)

	for name, in := range map[string]string{
		"a need in no form":      `{"subject":"home internet","needs":["fast please"]}`,
		"a wish in no form":      `{"subject":"home internet","wishes":["short"]}`,
		"a need that identifies": `{"subject":"home internet","needs":["max@example.com >= 1 x"]}`,
	} {
		if _, err := o.Invoke(context.Background(), call(capabilities.OffersCompare, in, 1)); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
