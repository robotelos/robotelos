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

// vacuum is a household device bought once and delivered: a third kind of offer, with properties it has or has not.
func vacuum(name, price string, features ...Feature) Offer {
	return laptop(name, price, func(o *Offer) { o.Seller, o.Features = "Haushalt", features })
}

func yes(name string) Feature { return Feature{Name: name, Value: "yes"} }
func no(name string) Feature  { return Feature{Name: name, Value: "no"} }

// A property an offer has or has not is needed as "has property": an offer that states no is left out as not meeting it, one that
// states nothing as unknown, and one that states both as unknown. As a wish it only orders. The same rule holds for an internet plan.
func TestAPropertyWithoutAValueIsNeededAsHas(t *testing.T) {
	req := Request{StartsOn: now, Months: 1, Requirements: needs(t, true, "has pet hair brush", "suction >= 5000 Pa")}
	got := compare(req,
		vacuum("Fit", "690", yes("Pet hair brush"), Feature{Name: "suction", Value: "6000", Unit: "Pa"}),
		vacuum("Cheap", "199", no("pet-hair brush"), Feature{Name: "suction", Value: "2500", Unit: "Pa"}),
		vacuum("Silent", "450", Feature{Name: "suction", Value: "7000", Unit: "Pa"}),
		vacuum("Both", "500", yes("pet hair brush"), no("pet hair brush"), Feature{Name: "suction", Value: "7000", Unit: "Pa"}),
		vacuum("A number", "520", Feature{Name: "pet hair brush", Value: "1", Unit: "piece"}, Feature{Name: "suction", Value: "7000", Unit: "Pa"}),
		vacuum("A unit", "530", Feature{Name: "pet hair brush", Value: "yes", Unit: "piece"}, Feature{Name: "suction", Value: "7000", Unit: "Pa"}),
	)
	want := map[string]string{
		"Cheap":    RequirementNotMet + "/pet hair brush",
		"Silent":   RequirementUnknown + "/pet hair brush",
		"Both":     RequirementUnknown + "/pet hair brush",
		"A number": RequirementUnknown + "/pet hair brush",
		"A unit":   RequirementUnknown + "/pet hair brush", // a yes is a feature without a unit
	}
	if !slices.Equal(rankedNames(got.Offers), []string{"Fit"}) || !reflect.DeepEqual(reasons(got.LeftOut), want) {
		t.Fatalf("ranked %v, left out %v", rankedNames(got.Offers), reasons(got.LeftOut))
	}
	if f := got.Offers[0].Features; !reflect.DeepEqual(f, []Feature{{Name: "pet hair brush", Value: "yes"}, {Name: "suction", Value: "6000", Unit: "Pa"}}) {
		t.Errorf("what the offer has is told: %+v", f)
	}

	req = Request{StartsOn: now, Months: 24, Requirements: needs(t, false, "has static IP")}
	got = compare(req, line("Plain", func(o *Offer) { o.Monthly = new("20"); o.Features = []Feature{no("static ip")} }),
		line("Pro", func(o *Offer) { o.Features = []Feature{yes("Static IP")} }), line("Unsaid", nil))
	if !slices.Equal(rankedNames(got.Offers), []string{"Pro", "Unsaid", "Plain"}) || len(got.LeftOut) != 0 ||
		!slices.Equal(got.Offers[2].WishesMissed, []string{"static IP"}) {
		t.Errorf("a wish to have something: %v %+v", rankedNames(got.Offers), got.Offers)
	}
}

// Two sources of one offer that say yes and no to one property contradict each other; yes and yes agree, and one source's yes fills
// the other's silence.
func TestTwoSourcesThatSayYesAndNoContradictEachOther(t *testing.T) {
	req := Request{StartsOn: now, Months: 1, Requirements: needs(t, true, "has mopping")}
	shop := vacuum("Robo", "650", yes("mopping"))
	maker := vacuum("Robo", "650", yes("Mopping"))
	maker.Evidence = []Evidence{seen("https://maker.example.org/robo", time.Hour)}
	silent := maker
	silent.Features = nil
	if got := compare(req, shop, maker); len(got.Offers) != 1 || len(got.Offers[0].Sources) != 2 {
		t.Errorf("yes and yes: %+v", got)
	}
	if got := compare(req, silent, shop); len(got.Offers) != 1 || len(got.Offers[0].Sources) != 2 {
		t.Errorf("silence and yes: %+v", got)
	}
	maker.Features = []Feature{no("mopping")}
	if got := compare(req, shop, maker); len(got.Offers) != 0 || got.LeftOut[0].Reason != Contradictory {
		t.Errorf("yes and no: %+v", got)
	}
	maker.Features = []Feature{{Name: "mopping", Value: "maybe"}}
	if got := compare(req, shop, maker); len(got.Offers) != 0 || got.LeftOut[0].Reason != Contradictory {
		t.Errorf("yes and a word that is neither: %+v", got)
	}
}

func TestAHasNeedIsWrittenInOneForm(t *testing.T) {
	r, err := requirement("  Has  pet hair brush ", true)
	if err != nil || r.Feature != "pet hair brush" || !r.Has || r.Unit != "" || r.AtLeast != nil || r.AtMost != nil {
		t.Errorf("requirement = %+v, %v", r, err)
	}
	for _, bad := range []string{"has", "has ---", "has price", "has total", "hasmopping"} {
		if _, err := requirement(bad, true); err == nil {
			t.Errorf("%q is read", bad)
		}
	}
}

// A comparison gives the lowest total of the offers that fit as a number, whatever their rank, so that a watch can wait for it; null when
// none fits, never zero.
func TestAComparisonGivesTheLowestTotalForAWatch(t *testing.T) {
	answer := []Offer{vacuum("Fit", "690.50", yes("mopping")), vacuum("Cheap", "199", no("mopping")), vacuum("Dear", "899", yes("mopping"))}
	o, err := NewOffers(offersFunc(func(context.Context, OfferQuery) ([]Offer, error) { return answer, nil }), time.UTC, config(&fakeBudget{}))
	if err != nil {
		t.Fatal(err)
	}
	read := func(in string) map[string]any {
		t.Helper()
		raw, err := o.Invoke(context.Background(), call(capabilities.OffersCompare, in, 1))
		if err != nil {
			t.Fatal(err)
		}
		declared(t, capabilities.OffersCompare, raw)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := read(`{"subject":"robot vacuum","needs":["has mopping"],"wishes":["suction >= 9000 Pa"]}`)
	if out["lowest_total"] != 690.5 {
		t.Errorf("lowest total %v", out["lowest_total"])
	}
	if req := out["basis"].(map[string]any)["requirements"]; !reflect.DeepEqual(req, []any{
		map[string]any{"feature": "mopping", "has": true, "must": true}, map[string]any{"feature": "suction", "unit": "Pa", "at_least": "9000", "must": false},
	}) {
		t.Errorf("basis %v", req)
	}
	answer = []Offer{vacuum("Cheap", "199", no("mopping"))}
	if out := read(`{"subject":"robot vacuum","needs":["has mopping"]}`); out["lowest_total"] != nil || out["count"] != 0.0 {
		t.Errorf("none fits: %v", out)
	}
	if _, ok := read(`{"subject":"robot vacuum","needs":["has mopping"]}`)["lowest_total"]; !ok {
		t.Error("the lowest total is left out instead of null")
	}
}

// Two sources that state the same text without a unit for one offer (a colour, a class) are not read as a contradiction: only a yes or a
// no is compared. A text and a yes are.
func TestTextsWithoutAUnitAreNotCompared(t *testing.T) {
	a := vacuum("Robo", "650", Feature{Name: "colour", Value: "black"}, Feature{Name: "energy class", Value: "A"})
	b := vacuum("Robo", "650", Feature{Name: "Colour", Value: "Black"}, Feature{Name: "energy class", Value: "B"})
	b.Evidence = []Evidence{seen("https://maker.example.org/robo", time.Hour)}
	if got := compare(Request{StartsOn: now, Months: 1}, a, b); len(got.Offers) != 1 || len(got.Offers[0].Sources) != 2 {
		t.Errorf("texts without a unit: %+v", got)
	}
	b.Features = []Feature{yes("colour")}
	if got := compare(Request{StartsOn: now, Months: 1}, a, b); len(got.Offers) != 0 {
		t.Errorf("a text and a yes: %+v", got)
	}
}

func TestAHasNeedMayBeWrittenWithAnyBlank(t *testing.T) {
	if r, err := requirement("has\u00a0mopping", true); err != nil || featureName(r.Feature) != "mopping" || !r.Has {
		t.Errorf("requirement = %+v, %v", r, err)
	}
}

// A comparison gives the largest saving of the offers that fit against what the person pays now, for a watch: a bonus that depends on a
// condition is not part of it, and it is null when what is paid now is not known.
func TestAComparisonGivesTheLargestSavingForAWatch(t *testing.T) {
	answer := []Offer{
		line("Plain", nil), // 50 once and 30 a month: 410 over 12 months
		line("Bonus", func(o *Offer) {
			o.Monthly = new("52")
			o.Bonuses = []Bonus{{Amount: "300", For: "new customers"}}
		}),
		line("Slow", func(o *Offer) {
			o.Monthly = new("10")
			o.Features = []Feature{{Name: "download speed", Value: "16", Unit: "Mbit/s"}}
		}),
	}
	o, err := NewOffers(offersFunc(func(context.Context, OfferQuery) ([]Offer, error) { return answer, nil }), time.UTC, config(&fakeBudget{}))
	if err != nil {
		t.Fatal(err)
	}
	read := func(in string) map[string]any {
		t.Helper()
		raw, err := o.Invoke(context.Background(), call(capabilities.OffersCompare, in, 1))
		if err != nil {
			t.Fatal(err)
		}
		declared(t, capabilities.OffersCompare, raw)
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := read(`{"subject":"home internet","months":12,"currency":"EUR","current_monthly":49.99,"needs":["download speed >= 50 Mbit/s"]}`)
	if out["best_saving"] != nil {
		t.Errorf("no offer states a speed: %v", out["best_saving"])
	}
	for i := range answer[:2] {
		answer[i].Features = []Feature{{Name: "download speed", Value: "100", Unit: "Mbit/s"}}
	}
	out = read(`{"subject":"home internet","months":12,"currency":"EUR","current_monthly":49.99,"needs":["download speed >= 50 Mbit/s"]}`)
	if out["best_saving"] != 189.88 {
		t.Errorf("largest saving %v, want 189.88: 599.88 now against 410, the bonus not counted", out["best_saving"])
	}
	// A promotion saves only while it lasts: the lower saving, after it, counts. A price that may change within the year counts not at all.
	answer = []Offer{
		line("Teaser", func(o *Offer) {
			o.Monthly, o.PromoMonths, o.PromoMonthly = new("45"), 6, new("5")
			o.Features = []Feature{{Name: "download speed", Value: "100", Unit: "Mbit/s"}}
		}),
		line("Short", func(o *Offer) {
			o.Monthly, o.PriceGuaranteeMonths = new("20"), new(3)
			o.Features = []Feature{{Name: "download speed", Value: "100", Unit: "Mbit/s"}}
		}),
	}
	out = read(`{"subject":"home internet","months":12,"currency":"EUR","current_monthly":49.99,"needs":["download speed >= 50 Mbit/s"]}`)
	if out["best_saving"] != 59.88 {
		t.Errorf("largest lasting saving %v, want 59.88: 599.88 now against 45 a month after the promotion", out["best_saving"])
	}
	if out := read(`{"subject":"home internet","months":12,"currency":"EUR"}`); out["best_saving"] != nil {
		t.Errorf("without what is paid now: %v", out["best_saving"])
	}
}
