// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// trattoria is an Italian place with a table for four at 19:30 on 8 January 2027, at 45 a person.
func trattoria(change func(*Venue)) Venue {
	v := Venue{
		Name: "Da Mario", Area: "Sachsenhausen", Cuisines: []string{"Italian", "Pizza"}, Diets: []string{"Vegetarian", "gluten-free"}, Date: "2027-01-08", PartySize: 4, Times: []string{"17:00", "19:30"},
		PricePerPerson: new("45"), Currency: "EUR", Evidence: []Evidence{seen("https://tables.example.com/da-mario", time.Hour)},
	}
	if change != nil {
		change(&v)
	}
	return v
}

func dinner() VenueRequest {
	return VenueRequest{Date: "2027-01-08", Time: 19 * time.Hour, PartySize: 4, Cuisine: "italian", Diets: []string{"vegetarian", " Gluten-free"}, MaxPrice: decimal(new("60")), Currency: "EUR"}
}

func choose(req VenueRequest, venues ...Venue) Choice {
	return ChooseVenues(venues, req, now, DefaultMaxAge)
}

func names(c Choice) string {
	var out []string
	for _, o := range c.Options {
		out = append(out, fmt.Sprintf("%d %s %s %s %s", o.Rank, o.Name, o.Time, o.PerPerson, o.Match))
	}
	return strings.Join(out, "; ")
}

// The preferred kind of food comes first, whatever the time; then the nearer time, then the lower price, then the name.
func TestThePreferredFoodComesFirstThenTheNearerTimeThenThePrice(t *testing.T) {
	c := choose(dinner(),
		trattoria(func(v *Venue) { v.Name, v.Cuisines, v.Times = "Brasserie", []string{"French"}, []string{"19:00"} }),
		trattoria(nil),
		trattoria(func(v *Venue) { v.Name, v.Times, v.PricePerPerson = "Luigi", []string{"19:30"}, new("30") }),
		trattoria(func(v *Venue) { v.Name, v.Times = "Bella", []string{"19:00", "18:00"} }),
	)
	want := "1 Bella 19:00 45.00 preferred; 2 Luigi 19:30 30.00 preferred; 3 Da Mario 19:30 45.00 preferred; 4 Brasserie 19:00 45.00 other"
	if got := names(c); got != want || len(c.LeftOut) != 0 {
		t.Errorf("got %s (left out %+v), want %s", got, c.LeftOut, want)
	}
	o := c.Options[2]
	if o.Date != "2027-01-08" || o.PartySize != 4 || o.Currency != "EUR" || o.Cuisine != "Italian, Pizza" || o.Area != "Sachsenhausen" || len(o.Sources) != 1 || o.Sources[0].URL != "https://tables.example.com/da-mario" {
		t.Errorf("option = %+v", o)
	}
	// Without a kind of food asked for, nothing is preferred and the time decides.
	req := dinner()
	req.Cuisine = ""
	if got := names(choose(req, trattoria(nil), trattoria(func(v *Venue) { v.Name, v.Cuisines, v.Times = "Brasserie", []string{"French"}, []string{"19:00"} }))); got != "1 Brasserie 19:00 45.00 ; 2 Da Mario 19:30 45.00 " {
		t.Errorf("without a preference: %s", got)
	}
}

// Every place that cannot be booked as asked is left out with one reason, and what nothing vouches for is not named.
func TestAPlaceWithoutATableEvidenceOrAPriceWithinTheLimitIsLeftOut(t *testing.T) {
	for name, tc := range map[string]struct {
		v   Venue
		why string
	}{
		"no evidence":            {trattoria(func(v *Venue) { v.Evidence = nil }), NoEvidence},
		"a link without TLS":     {trattoria(func(v *Venue) { v.Evidence = []Evidence{seen("http://tables.example.com/x", time.Hour)} }), NoEvidence},
		"seen two days ago":      {trattoria(func(v *Venue) { v.Evidence = []Evidence{seen("https://tables.example.com/x", 48*time.Hour)} }), Stale},
		"no name":                {trattoria(func(v *Venue) { v.Name = " " }), NoEvidence},
		"another day":            {trattoria(func(v *Venue) { v.Date = "2027-01-09" }), NoTable},
		"a smaller party":        {trattoria(func(v *Venue) { v.PartySize = 2 }), NoTable},
		"too late":               {trattoria(func(v *Venue) { v.Times = []string{"20:01", "21:00"} }), NoTable},
		"too early":              {trattoria(func(v *Venue) { v.Times = []string{"17:59"} }), NoTable},
		"no time at all":         {trattoria(func(v *Venue) { v.Times = nil }), NoTable},
		"a time that is no time": {trattoria(func(v *Venue) { v.Times = []string{"7 pm"} }), NoTable},
		"over the limit":         {trattoria(func(v *Venue) { v.PricePerPerson = new("60.01") }), OverBudget},
		"no price":               {trattoria(func(v *Venue) { v.PricePerPerson = nil }), PriceUnknown},
		"a price that is words":  {trattoria(func(v *Venue) { v.PricePerPerson = new("cheap") }), PriceUnknown},
		"another currency":       {trattoria(func(v *Venue) { v.Currency = "CHF" }), OtherCurrency},
		"no gluten-free food":    {trattoria(func(v *Venue) { v.Diets = []string{"vegetarian", "gluten free"} }), DietUnknown},
		"no word on diets":       {trattoria(func(v *Venue) { v.Diets = nil }), DietUnknown},
	} {
		c := choose(dinner(), tc.v)
		if len(c.Options) != 0 || len(c.LeftOut) != 1 || c.LeftOut[0].Reason != tc.why {
			t.Errorf("%s: options %s, left out %+v, want %s", name, names(c), c.LeftOut, tc.why)
			continue
		}
		if named := c.LeftOut[0].Name != ""; named != (tc.why != NoEvidence) {
			t.Errorf("%s: named %q", name, c.LeftOut[0].Name)
		}
	}
	// The edges of the window and of the limit are in, and without a limit a place without a price is listed with it unknown.
	edge := choose(dinner(), trattoria(func(v *Venue) { v.Times, v.PricePerPerson = []string{"20:00", "18:00"}, new("60") }))
	if got := names(edge); got != "1 Da Mario 18:00 60.00 preferred" {
		t.Errorf("at the edges: %s", got)
	}
	free := dinner()
	free.MaxPrice, free.Currency = nil, ""
	if got := names(choose(free, trattoria(func(v *Venue) { v.PricePerPerson, v.Currency = nil, "" }))); got != "1 Da Mario 19:30 unknown preferred" {
		t.Errorf("without a limit: %s", got)
	}
	// A larger party's table also seats a smaller one.
	if got := names(choose(dinner(), trattoria(func(v *Venue) { v.PartySize = 6 }))); got != "1 Da Mario 19:30 45.00 preferred" {
		t.Errorf("a table for six: %s", got)
	}
}

// Two statements of one place are one option with both sources when they agree, and neither when they do not.
func TestTwoStatementsOfOnePlaceAgreeOrCancelEachOther(t *testing.T) {
	other := trattoria(func(v *Venue) { v.Evidence = []Evidence{seen("https://guide.example.org/da-mario", 2*time.Hour)} })
	c := choose(dinner(), trattoria(nil), other)
	if got := names(c); got != "1 Da Mario 19:30 45.00 preferred" || len(c.Options[0].Sources) != 2 {
		t.Errorf("agreeing: %s %+v", got, c.Options)
	}
	cheaper := trattoria(func(v *Venue) { v.PricePerPerson = new("40") })
	c = choose(dinner(), trattoria(nil), cheaper, trattoria(func(v *Venue) { v.Area = "Bornheim" }))
	if got := names(c); got != "1 Da Mario 19:30 45.00 preferred" || len(c.LeftOut) != 2 || c.LeftOut[0].Reason != Contradictory {
		t.Errorf("disagreeing: %s, left out %+v; the place of the same name elsewhere is another place", got, c.LeftOut)
	}
}

// The search sends what the table is for and never who comes, answers in the declared shape, and claims no whole market.
func TestASearchForATableSaysItsBasisAndSendsNobody(t *testing.T) {
	var asked VenueQuery
	v, err := NewVenues(venuesFunc(func(_ context.Context, q VenueQuery) ([]Venue, error) {
		asked = q
		out := []Venue{{}, trattoria(func(v *Venue) { v.Times = []string{"22:00"} })}
		for i := range 7 {
			out = append(out, trattoria(func(v *Venue) { v.Name = fmt.Sprintf("Trattoria %d", i) }))
		}
		return out, nil
	}), time.FixedZone("far east", 14*3600), config(&fakeBudget{}))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := v.Invoke(context.Background(), call(capabilities.RestaurantSearch, `{"date":"2027-01-08","time":"19:00","party_size":4,"cuisine":"Italian","diets":["vegetarian","  "],"max_price_per_person":60,"currency":"eur","area":"Frankfurt"}`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asked, VenueQuery{Date: "2027-01-08", Time: "19:00", PartySize: 4, Cuisine: "Italian", Diets: []string{"vegetarian"}, Area: "Frankfurt", MaxPricePerPerson: "60", Currency: "EUR"}) {
		t.Errorf("asked %+v", asked)
	}
	var out struct {
		Options      []Option       `json:"options"`
		Count        int            `json:"count"`
		LeftOutCount map[string]int `json:"left_out_count"`
		Basis        map[string]any `json:"basis"`
		WholeMarket  *bool          `json:"whole_market"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Options) != maxVenues || out.Count != 7 || out.LeftOutCount[NoEvidence] != 1 || out.LeftOutCount[NoTable] != 1 || out.WholeMarket == nil || *out.WholeMarket {
		t.Errorf("result = %s", raw)
	}
	if out.Basis["party_size"] != 4.0 || out.Basis["max_price_per_person"] != "60" || out.Basis["window_minutes"] != 60.0 || out.Basis["cuisine"] != "Italian" {
		t.Errorf("basis = %v", out.Basis)
	}
	declared(t, capabilities.RestaurantSearch, raw)

	for name, in := range map[string]string{
		"a day that has passed":   `{"date":"2026-12-22","time":"19:00","party_size":4}`,
		"who comes":               `{"date":"2027-01-08","time":"19:00","party_size":4,"guests":"Anna, Michael, Sarah"}`,
		"a telephone number":      `{"date":"2027-01-08","time":"19:00","party_size":4,"area":"call +49 170 1234567"}`,
		"a mail in a diet":        `{"date":"2027-01-08","time":"19:00","party_size":4,"diets":["ask anna@example.com"]}`,
		"no party":                `{"date":"2027-01-08","time":"19:00"}`,
		"a capability of others":  `{}`,
		"a price that is nothing": `{"date":"2027-01-08","time":"19:00","party_size":4,"max_price_per_person":0}`,
		"a limit in no currency":  `{"date":"2027-01-08","time":"19:00","party_size":4,"max_price_per_person":60}`,
	} {
		if _, err := v.Invoke(context.Background(), call(capabilities.RestaurantSearch, in, 1)); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := NewVenues(nil, time.UTC, config(&fakeBudget{})); err == nil {
		t.Error("no source of places")
	}
	if _, err := NewVenues(venuesFunc(nil), time.UTC, Config{Budget: &fakeBudget{}}); err == nil {
		t.Error("no name of the source")
	}
}

type venuesFunc func(context.Context, VenueQuery) ([]Venue, error)

func (f venuesFunc) Venues(ctx context.Context, q VenueQuery) ([]Venue, error) { return f(ctx, q) }
