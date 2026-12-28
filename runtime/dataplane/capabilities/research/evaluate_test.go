// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"testing"
	"time"
)

var now = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

func seen(url string, ago time.Duration) Evidence {
	return Evidence{URL: url, Title: "Price sheet", RetrievedAt: now.Add(-ago), PublishedAt: "2026-12-01"}
}

// power is an electricity tariff for 3500 kWh in 60311: 12 x 10.90 + 3500 x 0.2850 = 1128.30.
func power(change func(*Offer)) Offer {
	o := Offer{
		Seller: "Mainstrom", Name: "Fix 12", Evidence: []Evidence{seen("https://tariffs.example.com/fix12", time.Hour)},
		Currency: "EUR", TaxIncluded: new(true), PriceFixed: new(true), OneTime: new("0"), Monthly: new("10.90"), PerUnit: new("0.2850"), Unit: "kWh",
		PostalPrefixes: []string{"603"}, ContractMonths: new(12), PriceGuaranteeMonths: new(12), NoticeDays: new(30), ValidUntil: "2027-01-31",
	}
	if change != nil {
		change(&o)
	}
	return o
}

// phone is a mobile plan that does not depend on a place or a usage: 5 for six months, then 15, and 20 once.
func phone(change func(*Offer)) Offer {
	o := Offer{
		Seller: "Funkwerk", Name: "Flat 20 GB", Evidence: []Evidence{seen("https://plans.example.org/flat20", time.Hour)},
		Currency: "EUR", TaxIncluded: new(true), PriceFixed: new(true), OneTime: new("20"), Monthly: new("15"), PerUnit: new("0"), Everywhere: true,
		PromoMonths: 6, PromoMonthly: new("5"),
	}
	if change != nil {
		change(&o)
	}
	return o
}

func household() Request {
	return Request{PostalCode: "60311", YearlyUsage: decimal(new("3500")), UsageUnit: "kWh", StartsOn: now.Truncate(24 * time.Hour), Months: 12}
}

func compare(req Request, offers ...Offer) Comparison {
	return Evaluate(offers, req, now, DefaultMaxAge)
}

func TestAnOfferIsRankedByWhatItCostsWithoutConditionalBonuses(t *testing.T) {
	bonusOnly := power(func(o *Offer) { // 1210.80 without the bonus, 1010.80 with it: the bonus never lifts it over the honest one
		o.Name, o.PerUnit = "Bonus", new("0.3086")
		o.Bonuses = []Bonus{{Amount: "200", For: "new customers after 12 months"}}
		o.Monthly = new("10.8916666")
		o.PriceGuaranteeMonths = new(6)
	})
	certain := power(func(o *Offer) { // 1178.30 less 100 that nothing is tied to
		o.Name, o.OneTime = "Welcome", new("50")
		o.Bonuses = []Bonus{{Amount: "100", Conditional: new(false)}}
	})
	req := household()
	req.Currency = "EUR"
	req.CurrentMonth, req.CurrentUnit = decimal(new("12")), decimal(new("0.34"))
	got := compare(req, bonusOnly, power(nil), certain)
	if len(got.Offers) != 3 || len(got.LeftOut) != 0 || got.Currency != "EUR" || got.CurrentTotal != "1334.00" {
		t.Fatalf("comparison = %+v", got)
	}
	for i, want := range []struct{ name, total, met, later, saving, laterSaving string }{
		{"Welcome", "1078.30", "", "1128.30", "255.70", "205.70"},
		{"Fix 12", "1128.30", "", "1128.30", "205.70", "205.70"},
		{"Bonus", "1210.80", "1010.80", "1210.80", "123.20", "123.20"},
	} {
		o := got.Offers[i]
		if o.Rank != i+1 || o.Name != want.name || o.Total != want.total || o.TotalIfConditionsMet != want.met || o.LaterTotal != want.later || o.Saving != want.saving || o.LaterSaving != want.laterSaving {
			t.Errorf("offer %d = %+v, want %+v", i, o, want)
		}
	}
	if b := got.Offers[2]; len(b.Conditions) != 1 || b.Conditions[0] != (Condition{Amount: "200.00", For: "new customers after 12 months"}) || b.PriceMayChange != any(true) {
		t.Errorf("the bonus is told apart, and that the price is guaranteed for a part of the time only: %+v", b)
	}
	if s := got.Offers[1].Sources; len(s) != 1 || s[0].URL != "https://tariffs.example.com/fix12" || s[0].RetrievedAt != "2026-12-22T09:00:00Z" || s[0].PublishedAt != "2026-12-01" {
		t.Errorf("sources = %+v", s)
	}
}

// Things bought once and priced once go through the same rules, and two models of one seller stay two, however long their names begin alike.
func TestAPurchaseIsPaidOnceAndLongNamesStayApart(t *testing.T) {
	const machine = "Waschmaschine Serie 6 Frontlader 9 kg 1400 U/min mit Fleckenautomatik und leisem Antrieb, Energieklasse A, Farbe weiss mit Chromtuer "
	once := func(model, price string) Offer {
		return phone(func(o *Offer) {
			o.Name, o.OneTime, o.Monthly, o.PromoMonths, o.PromoMonthly = machine+model, new(price), new("0"), 0, nil
		})
	}
	got := compare(Request{StartsOn: now, Months: 12}, once("WGG244A20", "549"), once("WUU28T48", "499"), once("WUU28T48", "499.00"))
	if len(got.Offers) != 2 || len(got.LeftOut) != 0 {
		t.Fatalf("comparison = %+v", got)
	}
	if o := got.Offers[0]; o.Total != "499.00" || o.LaterTotal != "0.00" || o.PriceMayChange != any(false) || got.Offers[1].Total != "549.00" {
		t.Errorf("offers = %+v", got.Offers)
	}
}

// A service is priced as a call-out paid once and an hourly rate: at the hours the request names, or else at those each seller states,
// which the offer then says. Without either it cannot be priced, and two sources that state other hours for one offer contradict each
// other.
func TestAServiceIsPricedAtTheHoursTheRequestOrTheSellerNames(t *testing.T) {
	repair := func(seller, callOut, hourly string, hours *string) Offer {
		return phone(func(o *Offer) {
			o.Seller, o.Name, o.OneTime, o.Monthly, o.PerUnit, o.Unit, o.PromoMonths, o.PromoMonthly = seller, "Repair", new(callOut), new("0"), new(hourly), "hour", 0, nil
			o.StatedUsage = hours
			o.Evidence = []Evidence{seen("https://services.example.net/"+seller, time.Hour)}
		})
	}
	offers := []Offer{repair("Kaltwasser", "39", "65", new("2")), repair("Spuelfix", "59", "49", new("1.5")), repair("Ohnezeit", "29", "55", nil)}
	got := compare(Request{StartsOn: now, Months: 12}, offers...)
	if len(got.Offers) != 2 || len(got.LeftOut) != 1 || got.LeftOut[0].Reason != UsageUnknown {
		t.Fatalf("comparison = %+v", got)
	}
	for i, want := range []struct{ seller, total, later, stated string }{{"Spuelfix", "132.50", "0.00", "1.50 hour"}, {"Kaltwasser", "169.00", "0.00", "2.00 hour"}} {
		if o := got.Offers[i]; o.Seller != want.seller || o.Total != want.total || o.LaterTotal != want.later || o.UsageStated != want.stated {
			t.Errorf("offer %d = %+v, want %+v", i, o, want)
		}
		// Paid once: nothing is paid later, so no price can change afterwards.
		if o := got.Offers[i]; o.PriceMayChange != any(false) {
			t.Errorf("offer %d: price may change = %v", i, o.PriceMayChange)
		}
	}
	// The hours the request names count for every offer, the stated ones for none.
	got = compare(Request{StartsOn: now, Months: 12, YearlyUsage: decimal(new("6")), UsageUnit: "hour"}, offers...)
	if len(got.Offers) != 3 || got.Offers[1].Seller != "Ohnezeit" || got.Offers[1].Total != "359.00" || got.Offers[0].Total != "353.00" || got.Offers[0].UsageStated != "" {
		t.Errorf("at the request's hours: %+v", got.Offers)
	}
	// A seller's hours are taken once, whatever the months of the comparison.
	if got = compare(Request{StartsOn: now, Months: 24}, offers[0]); len(got.Offers) != 1 || got.Offers[0].Total != "169.00" {
		t.Errorf("over 24 months: %+v", got.Offers)
	}
	// A stated amount without a unit, or of nothing, prices nothing.
	for name, o := range map[string]Offer{
		"no unit": func() Offer { o := repair("Kaltwasser", "39", "65", new("2")); o.Unit = ""; return o }(),
		"zero":    repair("Kaltwasser", "39", "65", new("0")),
	} {
		if got := compare(Request{StartsOn: now, Months: 12}, o); len(got.Offers) != 0 || len(got.LeftOut) != 1 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	twice := repair("Kaltwasser", "39", "65", new("3"))
	twice.Evidence = []Evidence{seen("https://other.example.net/k", time.Hour)}
	if got := compare(Request{StartsOn: now, Months: 12}, offers[0], twice); len(got.Offers) != 0 {
		t.Errorf("other hours for one offer are a contradiction: %+v", got)
	}
}

// A saving needs all of what the person pays now: a part that is not known is not nothing, and an amount without a currency is not in the
// currency of the source.
func TestNoSavingIsWorkedOutFromAPartOfThePrice(t *testing.T) {
	month, unit := decimal(new("12")), decimal(new("0.34"))
	for name, req := range map[string]Request{
		"no unit price":    {Currency: "EUR", CurrentMonth: month},
		"no monthly price": {Currency: "EUR", CurrentUnit: unit},
		"no currency":      {CurrentMonth: month, CurrentUnit: unit},
	} {
		full := household()
		full.Currency, full.CurrentMonth, full.CurrentUnit = req.Currency, req.CurrentMonth, req.CurrentUnit
		got := compare(full, power(nil))
		if len(got.Offers) != 1 || got.CurrentTotal != "" || got.Offers[0].Saving != "" || got.Offers[0].LaterSaving != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Without a usage a fixed price a month is all of it.
	got := compare(Request{StartsOn: now, Months: 24, Currency: "EUR", CurrentMonth: decimal(new("20"))}, phone(nil))
	if got.CurrentTotal != "480.00" || got.Offers[0].Saving != "160.00" {
		t.Errorf("comparison = %+v", got)
	}
}

// The same rules for something unrelated: no place, no usage, a promotion, and nothing said about the contract.
func TestAPromotionEndsAndWhatIsNotStatedIsUnknown(t *testing.T) {
	got := compare(Request{StartsOn: now, Months: 24}, phone(nil))
	if len(got.Offers) != 1 {
		t.Fatalf("comparison = %+v", got)
	}
	o := got.Offers[0]
	if o.Total != "320.00" || o.LaterTotal != "360.00" { // 6 x 5 + 18 x 15 + 20; 24 x 15
		t.Errorf("total %s, later %s", o.Total, o.LaterTotal)
	}
	if o.ContractMonths != any(Unknown) || o.PriceGuaranteeMonths != any(Unknown) || o.NoticeDays != any(Unknown) || o.ValidUntil != Unknown || o.PriceMayChange != any(Unknown) || o.Saving != "" || got.CurrentTotal != "" {
		t.Errorf("what is not known must be said to be unknown: %+v", o)
	}
	if short := compare(Request{StartsOn: now, Months: 3}, phone(nil)); short.Offers[0].Total != "35.00" {
		t.Errorf("the promotion counts for the months compared only: %+v", short.Offers[0])
	}
	once := compare(Request{StartsOn: now, Months: 12}, phone(func(o *Offer) {
		o.Monthly, o.OneTime, o.PromoMonths, o.PromoMonthly = new("0"), new("799"), 0, nil
	}))
	if once.Offers[0].Total != "799.00" || once.Offers[0].PriceMayChange != any(false) {
		t.Errorf("a price that is paid once does not change: %+v", once.Offers[0])
	}
}

func TestAnOfferWithoutWhatItTakesIsLeftOutWithItsReason(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Offer)
		req    func(*Request)
		want   string
	}{
		"no source":                       {func(o *Offer) { o.Evidence = nil }, nil, NoEvidence},
		"a link that is not https":        {func(o *Offer) { o.Evidence[0].URL = "http://tariffs.example.com/x" }, nil, NoEvidence},
		"a script as a link":              {func(o *Offer) { o.Evidence[0].URL = "javascript:alert(1)" }, nil, NoEvidence},
		"credentials in the link":         {func(o *Offer) { o.Evidence[0].URL = "https://bank.example.com@evil.example.net/" }, nil, NoEvidence},
		"a bare address":                  {func(o *Offer) { o.Evidence[0].URL = "https://10.0.0.1/x" }, nil, NoEvidence},
		"never seen":                      {func(o *Offer) { o.Evidence[0].RetrievedAt = time.Time{} }, nil, NoEvidence},
		"seen in the future":              {func(o *Offer) { o.Evidence[0].RetrievedAt = now.Add(time.Hour) }, nil, NoEvidence},
		"no name":                         {func(o *Offer) { o.Name = "\u200b\n" }, nil, NoEvidence},
		"seen last week":                  {func(o *Offer) { o.Evidence[0].RetrievedAt = now.AddDate(0, 0, -7) }, nil, Stale},
		"over":                            {func(o *Offer) { o.ValidUntil = "2026-12-21" }, nil, NotValidThen},
		"not yet":                         {func(o *Offer) { o.ValidFrom = "2027-02-01" }, nil, NotValidThen},
		"an end that cannot be read":      {func(o *Offer) { o.ValidUntil = "soon" }, nil, NotValidThen},
		"over when it is to start":        {nil, func(r *Request) { r.StartsOn = now.AddDate(0, 3, 0) }, NotValidThen},
		"another place":                   {func(o *Offer) { o.PostalPrefixes = []string{"10", "604"} }, nil, NotInArea},
		"an empty prefix":                 {func(o *Offer) { o.PostalPrefixes = []string{" "} }, nil, NotInArea},
		"no word about the place":         {func(o *Offer) { o.PostalPrefixes = nil }, nil, AreaUnknown},
		"a place we do not know":          {nil, func(r *Request) { r.PostalCode = "" }, AreaUnknown},
		"for big households":              {func(o *Offer) { o.MinUsage = new("5000") }, nil, UsageOutside},
		"for small ones":                  {func(o *Offer) { o.MaxUsage = new("2000") }, nil, UsageOutside},
		"a limit that cannot be read":     {func(o *Offer) { o.MaxUsage = new("lots") }, nil, UsageUnknown},
		"a usage we do not know":          {nil, func(r *Request) { r.YearlyUsage = nil }, UsageUnknown},
		"another unit":                    {func(o *Offer) { o.Unit = "m3" }, nil, UsageUnknown},
		"no fixed fee stated":             {func(o *Offer) { o.Monthly = nil }, nil, PriceUnknown},
		"no one-time cost stated":         {func(o *Offer) { o.OneTime = nil }, nil, PriceUnknown},
		"a huge number":                   {func(o *Offer) { o.PerUnit = new("1e999999999") }, nil, PriceUnknown},
		"a negative price":                {func(o *Offer) { o.PerUnit = new("-0.2") }, nil, PriceUnknown},
		"a bonus without an amount":       {func(o *Offer) { o.Bonuses = []Bonus{{For: "loyalty"}} }, nil, PriceUnknown},
		"a promotion without a price":     {func(o *Offer) { o.PromoMonths = 3 }, nil, PriceUnknown},
		"no currency":                     {func(o *Offer) { o.Currency = "" }, nil, PriceUnknown},
		"a price that follows the market": {func(o *Offer) { o.PriceFixed = new(false) }, nil, PriceNotFixed},
		"no word about a fixed price":     {func(o *Offer) { o.PriceFixed = nil }, nil, PriceNotFixed},
		"without tax":                     {func(o *Offer) { o.TaxIncluded = new(false) }, nil, TaxUnknown},
		"no word about tax":               {func(o *Offer) { o.TaxIncluded = nil }, nil, TaxUnknown},
		"another currency":                {nil, func(r *Request) { r.Currency = "CHF" }, OtherCurrency},
		"money back beyond the price":     {func(o *Offer) { o.Bonuses = []Bonus{{Amount: "5000"}} }, nil, Implausible},
	} {
		t.Run(name, func(t *testing.T) {
			req := household()
			if tc.req != nil {
				tc.req(&req)
			}
			got := compare(req, power(tc.change))
			if len(got.Offers) != 0 || len(got.LeftOut) != 1 || got.LeftOut[0].Reason != tc.want {
				t.Fatalf("got %+v, want one left out as %s", got, tc.want)
			}
			if l := got.LeftOut[0]; (l.Seller+l.Name+l.URL == "") != (tc.want == NoEvidence) {
				t.Errorf("only an offer that nothing vouches for is not named: %+v", l)
			}
		})
	}
}

func TestTwoSourcesOfOneOfferAgreeOrCancelEachOther(t *testing.T) {
	second := func(change func(*Offer)) Offer {
		return power(func(o *Offer) {
			o.Seller, o.Evidence = "MAINSTROM ", []Evidence{seen("https://other.example.net/mainstrom", 2*time.Hour)}
			if change != nil {
				change(o)
			}
		})
	}
	same := compare(household(), power(func(o *Offer) { o.NoticeDays = nil }), second(func(o *Offer) { o.Monthly, o.ValidUntil = new("10.9"), "2026-12-31" }))
	if len(same.Offers) != 1 || len(same.Offers[0].Sources) != 2 || same.Offers[0].NoticeDays != any(30) || same.Offers[0].ValidUntil != "2026-12-31" {
		t.Fatalf("one offer with two sources, what one of them adds and the earlier end: %+v", same)
	}
	for name, change := range map[string]func(*Offer){
		"the price":    func(o *Offer) { o.PerUnit = new("0.2500") },
		"the bonus":    func(o *Offer) { o.Bonuses = []Bonus{{Amount: "50"}} },
		"the contract": func(o *Offer) { o.ContractMonths = new(24) },
	} {
		got := compare(household(), power(nil), second(change), power(func(o *Offer) { o.Name = "Other" }))
		if len(got.Offers) != 1 || got.Offers[0].Name != "Other" || len(got.LeftOut) != 2 || got.LeftOut[0].Reason != Contradictory || got.LeftOut[1].Reason != Contradictory {
			t.Errorf("%s: sources that contradict each other are not ranked: %+v", name, got)
		}
	}
	// What was seen long ago is no contradiction of what is seen now, and what is for another place is none either.
	old := compare(household(), power(nil),
		second(func(o *Offer) { o.PerUnit, o.Evidence[0].RetrievedAt = new("0.25"), now.AddDate(0, -1, 0) }),
		second(func(o *Offer) { o.PerUnit, o.PostalPrefixes = new("0.20"), []string{"10"} }))
	if len(old.Offers) != 1 || old.Offers[0].Total != "1128.30" || len(old.LeftOut) != 2 {
		t.Errorf("comparison = %+v", old)
	}
}

func TestWithoutACurrencyTheMostCommonOneIsCompared(t *testing.T) {
	chf := phone(func(o *Offer) { o.Name, o.Currency = "Swiss", "CHF" })
	got := compare(Request{StartsOn: now, Months: 12}, chf, phone(nil), phone(func(o *Offer) { o.Name = "Second" }))
	if got.Currency != "EUR" || len(got.Offers) != 2 || len(got.LeftOut) != 1 || got.LeftOut[0].Reason != OtherCurrency {
		t.Errorf("comparison = %+v", got)
	}
}

func TestTextOfASourceIsOneBoundedLineWithoutHiddenCharacters(t *testing.T) {
	if got := clean(" Fix\u202e\u200b 12\r\n\tnow\x00 ", 80); got != "Fix 12 now" {
		t.Errorf("clean = %q", got)
	}
	if got := clean("äöüß abc", 4); got != "äöüß" {
		t.Errorf("clean = %q", got)
	}
	if got := clean("ab cd", 3); got != "ab" {
		t.Errorf("clean = %q", got)
	}
}
