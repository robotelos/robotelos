// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// VenueSource reads places that can be booked, with their free times, from a structured source whose operator may use it for that
// (robotelos/robotelos#781). It answers with what the source states: a free time it does not state is not free, and a price it does not
// state is unknown.
type VenueSource interface {
	Venues(ctx context.Context, q VenueQuery) ([]Venue, error)
}

// VenueQuery is what a source of places is asked. It holds no name, address or contact of a person: who comes is never sent.
type VenueQuery struct {
	Date      string   `json:"date"` // YYYY-MM-DD
	Time      string   `json:"time"` // HH:MM
	PartySize int      `json:"party_size"`
	Cuisine   string   `json:"cuisine,omitempty"`
	Diets     []string `json:"diets,omitempty"`
	Area      string   `json:"area,omitempty"`
	// MaxPricePerPerson is a decimal in whole units of Currency; empty when there is no limit.
	MaxPricePerPerson string `json:"max_price_per_person,omitempty"`
	Currency          string `json:"currency,omitempty"`
}

// Venue is one place as a source states it, with the times at which it has a table for a party of PartySize on Date.
type Venue struct {
	Name     string   `json:"name"`
	Area     string   `json:"area"`
	Cuisines []string `json:"cuisines"`
	// Diets are what the place states it serves for people who must eat so (vegetarian, gluten-free).
	Diets []string `json:"diets"`
	// Date and PartySize are what the free times are for; a source that states them for another day or a smaller party has no table here.
	Date      string   `json:"date"`
	PartySize int      `json:"party_size"`
	Times     []string `json:"times"` // HH:MM
	// PricePerPerson is what one person pays on average, a decimal in whole units of Currency.
	PricePerPerson *string    `json:"price_per_person"`
	Currency       string     `json:"currency"`
	Evidence       []Evidence `json:"evidence"`
}

// Why a place was left out, in addition to the reasons of offers (NoEvidence, Stale, PriceUnknown, OtherCurrency, Contradictory).
const (
	NoTable     = "NO_TABLE"     // no free table for the party on the day within the window around the time
	OverBudget  = "OVER_BUDGET"  // one person pays more than the most the request allows
	DietUnknown = "DIET_UNKNOWN" // the place does not state that it serves what someone who comes must eat
)

// TableWindow is how far a free time may lie from the time asked for.
const TableWindow = time.Hour

// maxVenues is how many places a result ranks; maxCuisine bounds the words of a kind of food.
const (
	maxVenues  = 5
	maxCuisine = 40
)

// VenueRequest is what places are chosen for.
type VenueRequest struct {
	Date      string
	Time      time.Duration // since midnight
	PartySize int
	Cuisine   string
	Diets     []string
	MaxPrice  *big.Rat // nil without a limit
	Currency  string
}

// Option is a place with a free table that fits the request. What the source did not state is "unknown".
type Option struct {
	Rank      int    `json:"rank"`
	Name      string `json:"name"`
	Area      string `json:"area"`
	Cuisine   string `json:"cuisine"`
	Date      string `json:"date"`
	Time      string `json:"time"`
	PartySize int    `json:"party_size"`
	PerPerson string `json:"price_per_person"`
	Currency  string `json:"currency"`
	// Match is "preferred" when the place serves the kind of food asked for, "other" when it does not, and empty when none was asked for.
	Match   string       `json:"match,omitempty"`
	Sources []SourceLink `json:"sources"`
}

// Choice is the result: the places that fit, best first, and those left out.
type Choice struct {
	Options []Option
	LeftOut []LeftOut
}

// venue is a place whose statements fit the request.
type venue struct {
	v         Venue
	evidence  []SourceLink
	at        time.Duration // the free time chosen
	price     *big.Rat      // nil when not known
	preferred bool
}

// ChooseVenues picks the places for a request. It is a pure function of its arguments: every place either has a free table within
// TableWindow of the time, evidence, every diet asked for and a price within the limit, or is left out with one reason. The kind of food is a preference and
// no filter: the places that serve it come first. Then the nearer time, the lower price and the name decide. Two statements of the
// same place that disagree are a contradiction that nobody here can settle, so neither is listed.
func ChooseVenues(venues []Venue, req VenueRequest, now time.Time, maxAge time.Duration) Choice {
	var out Choice
	leave := func(v Venue, ev []SourceLink, why string) {
		l := LeftOut{Reason: why}
		if why != NoEvidence {
			l.Name = clean(v.Name, maxName)
		}
		if len(ev) > 0 {
			l.URL = ev[0].URL
		}
		out.LeftOut = append(out.LeftOut, l)
	}
	groups := map[string][]venue{}
	var order []string
	for _, v := range venues {
		ev, why := evidenceOf(Offer{Seller: v.Name, Name: v.Name, Evidence: v.Evidence}, now, maxAge)
		if why != "" {
			leave(v, ev, why)
			continue
		}
		c, why := fits(v, req)
		if why != "" {
			leave(v, ev, why)
			continue
		}
		c.evidence = ev
		k := venueIdentity(v)
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], c)
	}
	var kept []venue
	for _, k := range order {
		g := groups[k]
		one, agree := g[0], true
		for _, c := range g[1:] {
			agree = agree && c.at == one.at && samePrice(c.price, one.price) && c.preferred == one.preferred
			one.evidence = append(one.evidence, c.evidence...)
		}
		if !agree {
			for _, c := range g {
				leave(c.v, c.evidence, Contradictory)
			}
			continue
		}
		one.evidence = distinct(one.evidence)
		kept = append(kept, one)
	}
	slices.SortStableFunc(kept, func(a, b venue) int {
		return cmp.Or(-cmp.Compare(btoi(a.preferred), btoi(b.preferred)), cmp.Compare(distance(a.at, req.Time), distance(b.at, req.Time)),
			comparePrice(a.price, b.price), cmp.Compare(venueIdentity(a.v), venueIdentity(b.v)))
	})
	for i, c := range kept {
		out.Options = append(out.Options, c.option(i+1, req))
	}
	return out
}

// fits says why a place has no table for the request, or "" and the place as it fits.
func fits(v Venue, req VenueRequest) (venue, string) {
	c := venue{v: v}
	if v.Date != req.Date || v.PartySize < req.PartySize {
		return c, NoTable
	}
	best, found := time.Duration(0), false
	for _, t := range v.Times {
		at, ok := clock(t)
		if !ok || distance(at, req.Time) > TableWindow {
			continue
		}
		if !found || distance(at, req.Time) < distance(best, req.Time) || (distance(at, req.Time) == distance(best, req.Time) && at < best) {
			best, found = at, true
		}
	}
	if !found {
		return c, NoTable
	}
	c.at = best
	for _, need := range req.Diets {
		if want := foodWord(need); want != "" && !slices.ContainsFunc(v.Diets, func(d string) bool { return foodWord(d) == want }) {
			return c, DietUnknown
		}
	}
	c.price = decimal(v.PricePerPerson)
	if req.MaxPrice != nil {
		switch {
		case c.price == nil:
			return c, PriceUnknown
		case req.Currency != "" && !strings.EqualFold(strings.TrimSpace(v.Currency), req.Currency):
			return c, OtherCurrency
		case c.price.Cmp(req.MaxPrice) > 0:
			return c, OverBudget
		}
	}
	want := foodWord(req.Cuisine)
	c.preferred = want != "" && slices.ContainsFunc(v.Cuisines, func(k string) bool { return foodWord(k) == want })
	return c, ""
}

func (c venue) option(rank int, req VenueRequest) Option {
	o := Option{
		Rank: rank, Name: clean(c.v.Name, maxName), Area: known(clean(c.v.Area, maxName)), Cuisine: Unknown,
		Date: req.Date, Time: hhmm(c.at), PartySize: req.PartySize, PerPerson: Unknown, Currency: known(strings.ToUpper(clean(c.v.Currency, 3))),
		Sources: c.evidence,
	}
	var kinds []string
	for _, k := range c.v.Cuisines {
		if w := clean(k, maxCuisine); w != "" && len(kinds) < 3 {
			kinds = append(kinds, w)
		}
	}
	if len(kinds) > 0 {
		o.Cuisine = strings.Join(kinds, ", ")
	}
	if c.price != nil {
		o.PerPerson = money(c.price)
	}
	switch {
	case foodWord(req.Cuisine) == "":
	case c.preferred:
		o.Match = "preferred"
	default:
		o.Match = "other"
	}
	return o
}

func venueIdentity(v Venue) string {
	return strings.ToLower(clean(v.Name, maxName)) + "\x00" + strings.ToLower(clean(v.Area, maxName))
}

// foodWord is a kind of food as it is compared: one line, lower case.
func foodWord(s string) string { return strings.ToLower(clean(s, maxCuisine)) }

// clock reads HH:MM.
func clock(s string) (time.Duration, bool) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, true
}

func hhmm(d time.Duration) string {
	return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).Add(d).Format("15:04")
}

func distance(a, b time.Duration) time.Duration {
	if a > b {
		return a - b
	}
	return b - a
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// comparePrice orders a known price before an unknown one.
func comparePrice(a, b *big.Rat) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return a.Cmp(b)
}

func samePrice(a, b *big.Rat) bool { return comparePrice(a, b) == 0 }

// Venues is the provider of restaurant.search over any VenueSource.
type Venues struct {
	source VenueSource
	calls  *caller
	zone   *time.Location
}

var _ engine.Provider = (*Venues)(nil)

// NewVenues builds the provider. zone is where "today" is.
func NewVenues(s VenueSource, zone *time.Location, cfg Config) (*Venues, error) {
	if s == nil || zone == nil {
		return nil, errors.New("research: restaurant.search needs a source of places and a time zone")
	}
	c, err := newCaller(cfg)
	if err != nil {
		return nil, err
	}
	return &Venues{source: s, calls: c, zone: zone}, nil
}

type venuesInput struct {
	Date      string      `json:"date"`
	Time      string      `json:"time"`
	PartySize int         `json:"party_size"`
	Cuisine   string      `json:"cuisine"`
	Diets     []string    `json:"diets"`
	MaxPrice  json.Number `json:"max_price_per_person"`
	Currency  string      `json:"currency"`
	Area      string      `json:"area"`
}

// Invoke implements engine.Provider.
func (p *Venues) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in venuesInput
	if err := read(capabilities.RestaurantSearch, c, &in); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(append([]string{in.Cuisine, in.Area}, in.Diets...), identifies) {
		return nil, refuse(errIdentifier)
	}
	req, err := p.request(in)
	if err != nil {
		return nil, refuse(err)
	}
	q := VenueQuery{
		Date: req.Date, Time: hhmm(req.Time), PartySize: req.PartySize, Cuisine: strings.TrimSpace(in.Cuisine), Diets: req.Diets, Area: strings.TrimSpace(in.Area),
		MaxPricePerPerson: plain(req.MaxPrice), Currency: req.Currency,
	}
	var venues []Venue
	if err := p.calls.do(ctx, c, func(ctx context.Context) (err error) {
		venues, err = p.source.Venues(ctx, q)
		return err
	}); err != nil {
		return nil, err
	}
	now := p.calls.cfg.Now().UTC()
	choice := ChooseVenues(venues[:min(len(venues), maxRead)], req, now, p.calls.cfg.MaxAge)
	return encode(venueResult(choice, q, now, p.calls.cfg.Source))
}

// Lookup implements engine.Provider: a search has no effect, so there is no evidence of an earlier one; the engine asks again.
func (p *Venues) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (p *Venues) request(in venuesInput) (VenueRequest, error) {
	req := VenueRequest{Date: in.Date, PartySize: in.PartySize, Cuisine: in.Cuisine, Currency: strings.ToUpper(strings.TrimSpace(in.Currency))}
	for _, d := range in.Diets {
		if d = strings.TrimSpace(d); d != "" {
			req.Diets = append(req.Diets, d)
		}
	}
	y, m, d := p.calls.cfg.Now().In(p.zone).Date()
	day, err := time.Parse(time.DateOnly, in.Date)
	if err != nil || day.Before(time.Date(y, m, d, 0, 0, 0, 0, time.UTC)) {
		return VenueRequest{}, errors.New("research: the day of the table has passed")
	}
	at, ok := clock(in.Time)
	if !ok {
		return VenueRequest{}, errors.New("research: the time of the table cannot be read")
	}
	req.Time = at
	if in.MaxPrice != "" {
		// Written out with six places first, as an amount of offers.compare is.
		f, err := in.MaxPrice.Float64()
		if err != nil {
			return VenueRequest{}, errors.New("research: the price limit is not a number")
		}
		req.MaxPrice, _ = new(big.Rat).SetString(strconv.FormatFloat(f, 'f', 6, 64))
		// A limit is compared with prices in its own currency only: without one, 60 would let 55 of any currency through.
		if req.Currency == "" {
			return VenueRequest{}, errors.New("research: a price limit needs its currency")
		}
	}
	return req, nil
}

// venueResult is what the search says to the plan and to the person. whole_market is always false: a source knows its own places.
func venueResult(c Choice, q VenueQuery, now time.Time, source string) map[string]any {
	reasons := map[string]int{}
	for _, l := range c.LeftOut {
		reasons[l.Reason]++
	}
	basis := map[string]any{
		"date": q.Date, "time": q.Time, "party_size": q.PartySize, "window_minutes": int(TableWindow / time.Minute),
		"cuisine": known(q.Cuisine), "diets": append([]string{}, q.Diets...), "area": known(q.Area), "max_price_per_person": known(q.MaxPricePerPerson), "currency": known(q.Currency),
	}
	return map[string]any{
		"options": append([]Option{}, c.Options[:min(len(c.Options), maxVenues)]...), "count": len(c.Options),
		"left_out": append([]LeftOut{}, c.LeftOut[:min(len(c.LeftOut), maxLeftOut)]...), "left_out_count": reasons,
		"basis": basis, "whole_market": false, "retrieved_at": now.Format(time.RFC3339), "source": source,
	}
}
