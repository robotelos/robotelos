// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"cmp"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Why an offer was left out of the comparison: a closed set, so that the person is told a reason and never the text of a source.
const (
	NoEvidence    = "NO_EVIDENCE"     // no link to a public page, or no time at which it was seen
	Stale         = "STALE"           // seen too long ago
	NotValidThen  = "NOT_VALID_THEN"  // not offered on the day it is to start
	NotInArea     = "NOT_IN_AREA"     // for other postal codes
	AreaUnknown   = "AREA_UNKNOWN"    // the source or the request does not say for which place
	UsageOutside  = "USAGE_OUTSIDE"   // for another amount of usage
	UsageUnknown  = "USAGE_UNKNOWN"   // the price depends on a usage that is not known in this unit
	PriceUnknown  = "PRICE_UNKNOWN"   // a part of the price is not stated
	PriceNotFixed = "PRICE_NOT_FIXED" // the price follows a market, or the source does not say that it is fixed
	TaxUnknown    = "TAX_UNKNOWN"     // the price is without tax, or the source does not say
	OtherCurrency = "OTHER_CURRENCY"  //
	Contradictory = "CONTRADICTORY"   // two sources state different terms for the same offer
	Implausible   = "IMPLAUSIBLE"     // the cost comes to nothing or less
)

// Request is what the offers are compared for. The amounts are nil when they are not known.
type Request struct {
	PostalCode   string
	YearlyUsage  *big.Rat
	UsageUnit    string
	StartsOn     time.Time
	Months       int
	Currency     string
	CurrentMonth *big.Rat
	CurrentUnit  *big.Rat
	Requirements []Requirement
}

// Ranked is an offer that is backed by evidence and comparable. Amounts are decimals with two places, tax included. What the source did
// not state is "unknown".
type Ranked struct {
	Rank   int    `json:"rank"`
	Seller string `json:"seller"`
	Name   string `json:"name"`
	// Total is the cost over the months of the comparison without any bonus that is tied to a condition; the ranking is by it.
	Total string `json:"total"`
	// TotalIfConditionsMet is Total less those bonuses, when there are any.
	TotalIfConditionsMet string `json:"total_if_conditions_met,omitempty"`
	// LaterTotal is the cost over as many months once promotions, bonuses and one-time costs are over.
	LaterTotal string `json:"later_total"`
	// Saving is what is saved over the months against what the person pays now, and negative when the offer costs more.
	Saving               string      `json:"saving,omitempty"`
	LaterSaving          string      `json:"later_saving,omitempty"`
	Conditions           []Condition `json:"conditions,omitempty"`
	ContractMonths       any         `json:"contract_months"`
	PriceGuaranteeMonths any         `json:"price_guarantee_months"`
	NoticeDays           any         `json:"notice_days"`
	// PriceMayChange says that the price is not guaranteed for all the months of the comparison, so Total holds only if it stays.
	PriceMayChange any    `json:"price_may_change"`
	ValidUntil     string `json:"valid_until"`
	// Features are the values it states for the properties the person asked about.
	Features []Feature `json:"features,omitempty"`
	// WishesMissed are the wishes it does not meet, and WishesUnknown those it says nothing about; offers that meet more wishes come first.
	WishesMissed  []string `json:"wishes_missed,omitempty"`
	WishesUnknown []string `json:"wishes_unknown,omitempty"`
	// AddressCheck says that it is not confirmed for the exact place: the seller checks that only for an address.
	AddressCheck bool `json:"address_check,omitempty"`
	// UsageStated is the amount of units, with the unit, that the seller states and the offer is priced at, because the request named
	// none: the hours a repair takes. Two sellers may state different amounts for the same work.
	UsageStated string       `json:"usage_stated,omitempty"`
	Sources     []SourceLink `json:"sources"`
}

// Condition is a bonus that is paid only when a condition is met.
type Condition struct {
	Amount string `json:"amount"`
	For    string `json:"for"`
}

// SourceLink is where and when an offer was seen.
type SourceLink struct {
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	RetrievedAt string `json:"retrieved_at"`
	PublishedAt string `json:"published_at"`
}

// LeftOut is an offer that is not compared, and why.
type LeftOut struct {
	Seller string `json:"seller,omitempty"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
	// Feature is the property of a requirement that the offer misses or does not state.
	Feature string `json:"feature,omitempty"`
	URL     string `json:"url,omitempty"`
}

// Comparison is the result: the offers by cost, those left out, and what the person pays now over the same months ("" when not known).
type Comparison struct {
	Offers       []Ranked
	LeftOut      []LeftOut
	Currency     string
	CurrentTotal string
}

const (
	maxName     = 120
	maxEvidence = 3
)

// amount is the only form of a number that a source may state: a decimal of bounded length, never an exponent.
var amount = regexp.MustCompile(`^\d{1,9}(\.\d{1,8})?$`)

func decimal(s *string) *big.Rat {
	if s == nil || !amount.MatchString(*s) {
		return nil
	}
	r, _ := new(big.Rat).SetString(*s)
	return r
}

// candidate is an offer whose own statements are complete and fit the request.
type candidate struct {
	offer       Offer
	evidence    []SourceLink
	total       *big.Rat // without conditional bonuses
	conditional *big.Rat
	later       *big.Rat
	conditions  []Condition
	missed      []string // wishes it does not meet
	unsure      []string // wishes it does not state
	stated      string   // the usage the seller stated, at which it is priced; empty when priced at the request's
}

// Evaluate compares offers for a request. It is a pure function of its arguments: every offer is either ranked by its cost, or left out
// with one reason. An offer is judged by what it states, then the offers that remain are put together by seller and name: equal terms
// from several sources are one offer with several sources, and different terms are a contradiction that nobody here can settle, so none
// of them is ranked.
func Evaluate(offers []Offer, req Request, now time.Time, maxAge time.Duration) Comparison {
	out := Comparison{Currency: req.Currency}
	leave := func(o Offer, ev []SourceLink, why string, feature ...string) {
		l := LeftOut{Reason: why, Feature: strings.Join(feature, "")}
		if why != NoEvidence { // what nothing vouches for is not named either: its words would reach the person unasked
			l.Seller, l.Name = clean(o.Seller, maxName), clean(o.Name, maxName)
		}
		if len(ev) > 0 {
			l.URL = ev[0].URL
		}
		out.LeftOut = append(out.LeftOut, l)
	}
	var fit []candidate
	for _, o := range offers {
		ev, why := evidenceOf(o, now, maxAge)
		if why == "" {
			why = suits(o, req)
		}
		if why != "" {
			leave(o, ev, why)
			continue
		}
		c, why := priced(o, req)
		if why != "" {
			leave(o, ev, why)
			continue
		}
		c.evidence = ev
		fit = append(fit, c)
	}
	if out.Currency == "" {
		out.Currency = commonCurrency(fit)
	}
	groups := map[string][]candidate{}
	var order []string
	for _, c := range fit {
		if !strings.EqualFold(c.offer.Currency, out.Currency) {
			leave(c.offer, c.evidence, OtherCurrency)
			continue
		}
		k := identity(c.offer)
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], c)
	}
	var ranked []candidate
	for _, k := range order {
		g := groups[k]
		one, agree := g[0], true
		for _, c := range g[1:] {
			agree = agree && one.agrees(c)
			one = one.with(c)
		}
		if !agree {
			for _, c := range g {
				leave(c.offer, c.evidence, Contradictory)
			}
			continue
		}
		// What the person must have is judged on all that the sources of one offer state together.
		if why, feature := required(one.offer, req.Requirements); why != "" {
			for _, c := range g {
				leave(c.offer, c.evidence, why, feature)
			}
			continue
		}
		one.missed, one.unsure = wishes(one.offer, req.Requirements)
		one.evidence = distinct(one.evidence)
		ranked = append(ranked, one)
	}
	slices.SortStableFunc(ranked, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(len(a.missed), len(b.missed)), cmp.Compare(len(a.unsure), len(b.unsure)), a.total.Cmp(b.total), a.later.Cmp(b.later), cmp.Compare(identity(a.offer), identity(b.offer)))
	})
	current := paidNow(req)
	if current != nil {
		out.CurrentTotal = money(current)
	}
	for i, c := range ranked {
		r := c.ranked(i+1, req.Months, current)
		r.Features = asked(c.offer, req.Requirements)
		out.Offers = append(out.Offers, r)
	}
	return out
}

// evidenceOf returns the evidence of an offer that can be shown and is fresh, the newest first.
func evidenceOf(o Offer, now time.Time, maxAge time.Duration) ([]SourceLink, string) {
	if clean(o.Seller, maxName) == "" || clean(o.Name, maxName) == "" {
		return nil, NoEvidence
	}
	seen, stale := slices.Clone(o.Evidence), false
	slices.SortStableFunc(seen, func(a, b Evidence) int { return b.RetrievedAt.Compare(a.RetrievedAt) })
	var out []SourceLink
	for _, e := range seen {
		u, ok := link(e.URL, true)
		if !ok || e.RetrievedAt.IsZero() || e.RetrievedAt.After(now.Add(5*time.Minute)) {
			continue
		}
		if now.Sub(e.RetrievedAt) > maxAge {
			stale = true
			continue
		}
		out = append(out, SourceLink{URL: u, Title: clean(e.Title, maxName), RetrievedAt: e.RetrievedAt.UTC().Format(time.RFC3339), PublishedAt: day(e.PublishedAt, now)})
	}
	switch {
	case len(out) > 0:
		return distinct(out), ""
	case stale:
		return nil, Stale
	}
	return nil, NoEvidence
}

func distinct(in []SourceLink) []SourceLink {
	var out []SourceLink
	for _, s := range in {
		if len(out) < maxEvidence && !slices.ContainsFunc(out, func(o SourceLink) bool { return o.URL == s.URL }) {
			out = append(out, s)
		}
	}
	return out
}

// suits says why an offer is not for the request, or "" when it is. What the source does not say is not taken for a yes.
func suits(o Offer, req Request) string {
	if from, ok := date(o.ValidFrom); !ok || (!from.IsZero() && req.StartsOn.Before(from)) {
		return NotValidThen
	}
	if until, ok := date(o.ValidUntil); !ok || (!until.IsZero() && req.StartsOn.After(until)) {
		return NotValidThen
	}
	if !o.Everywhere {
		code := postal(req.PostalCode)
		if code == "" || len(o.PostalPrefixes) == 0 {
			return AreaUnknown
		}
		if !slices.ContainsFunc(o.PostalPrefixes, func(p string) bool { return postal(p) != "" && strings.HasPrefix(code, postal(p)) }) {
			return NotInArea
		}
	}
	if o.MinUsage == nil && o.MaxUsage == nil {
		return ""
	}
	low, high := decimal(o.MinUsage), decimal(o.MaxUsage)
	switch {
	case req.YearlyUsage == nil, o.MinUsage != nil && low == nil, o.MaxUsage != nil && high == nil, !sameUnit(o.Unit, req.UsageUnit):
		return UsageUnknown
	case low != nil && req.YearlyUsage.Cmp(low) < 0, high != nil && req.YearlyUsage.Cmp(high) > 0:
		return UsageOutside
	}
	return ""
}

// priced calculates what the offer costs, or says why that cannot be known.
func priced(o Offer, req Request) (candidate, string) {
	oneTime, monthly, perUnit := decimal(o.OneTime), decimal(o.Monthly), decimal(o.PerUnit)
	if oneTime == nil || monthly == nil || perUnit == nil || len(o.Currency) != 3 {
		return candidate{}, PriceUnknown
	}
	if o.PriceFixed == nil || !*o.PriceFixed {
		return candidate{}, PriceNotFixed
	}
	if o.TaxIncluded == nil || !*o.TaxIncluded {
		return candidate{}, TaxUnknown
	}
	c := candidate{offer: o, conditional: new(big.Rat)}
	once := new(big.Rat).Set(oneTime)
	switch stated := decimal(o.StatedUsage); {
	case perUnit.Sign() > 0 && req.YearlyUsage == nil && stated != nil && stated.Sign() > 0 && strings.TrimSpace(o.Unit) != "":
		// The seller's own amount is what the offer comes to once, not an amount a year: a repair takes its hours once. It is paid with
		// the one-time part, so nothing of it counts as later payments, and no guarantee is asked of it.
		c.later = new(big.Rat).Mul(monthly, big.NewRat(int64(req.Months), 1))
		once.Add(once, new(big.Rat).Mul(perUnit, stated))
		c.stated = stated.FloatString(2) + " " + clean(o.Unit, maxName)
	case perUnit.Sign() > 0 && (req.YearlyUsage == nil || !sameUnit(o.Unit, req.UsageUnit)):
		return candidate{}, UsageUnknown
	default:
		c.later = cost(monthly, perUnit, req)
	}
	c.total = new(big.Rat).Add(c.later, once)
	if o.PromoMonths != 0 || o.PromoMonthly != nil {
		promo := decimal(o.PromoMonthly)
		if promo == nil || o.PromoMonths < 0 {
			return candidate{}, PriceUnknown
		}
		less := new(big.Rat).Sub(monthly, promo)
		c.total.Sub(c.total, less.Mul(less, big.NewRat(int64(min(o.PromoMonths, req.Months)), 1)))
	}
	for _, b := range o.Bonuses {
		v := decimal(&b.Amount)
		switch {
		case v == nil:
			return candidate{}, PriceUnknown
		case b.Conditional != nil && !*b.Conditional:
			c.total.Sub(c.total, v)
		default:
			c.conditional.Add(c.conditional, v)
			c.conditions = append(c.conditions, Condition{Amount: money(v), For: cmp.Or(clean(b.For, maxName), Unknown)})
		}
	}
	if new(big.Rat).Sub(c.total, c.conditional).Sign() <= 0 {
		return candidate{}, Implausible
	}
	return c, ""
}

// cost is what a fixed price a month and a price for each unit come to over the months of the request; nil when that is not known.
func cost(monthly, perUnit *big.Rat, req Request) *big.Rat {
	total := new(big.Rat).Mul(monthly, big.NewRat(int64(req.Months), 1))
	if perUnit != nil && perUnit.Sign() > 0 {
		if req.YearlyUsage == nil {
			return nil
		}
		used := new(big.Rat).Mul(req.YearlyUsage, big.NewRat(int64(req.Months), 12))
		total.Add(total, used.Mul(used, perUnit))
	}
	return total
}

// paidNow is what the person pays now over the months of the request; nil unless they said all of it: the currency, the fixed price a month
// and, when a usage is compared, the price for each unit. A part that is missing is not taken for nothing.
func paidNow(req Request) *big.Rat {
	if req.Currency == "" || req.CurrentMonth == nil || (req.CurrentUnit == nil && req.YearlyUsage != nil) {
		return nil
	}
	return cost(req.CurrentMonth, req.CurrentUnit, req)
}

func (c candidate) ranked(rank, months int, current *big.Rat) Ranked {
	r := Ranked{
		Rank: rank, Seller: clean(c.offer.Seller, maxName), Name: clean(c.offer.Name, maxName),
		Total: money(c.total), LaterTotal: money(c.later), Conditions: c.conditions,
		ContractMonths: stated(c.offer.ContractMonths), PriceGuaranteeMonths: stated(c.offer.PriceGuaranteeMonths), NoticeDays: stated(c.offer.NoticeDays),
		ValidUntil: cmp.Or(c.offer.ValidUntil, Unknown), Sources: c.evidence,
		WishesMissed: c.missed, WishesUnknown: c.unsure, AddressCheck: c.offer.AddressCheck, UsageStated: c.stated,
	}
	r.PriceMayChange = Unknown
	if g := c.offer.PriceGuaranteeMonths; stated(g) != any(Unknown) {
		// A price that is paid once cannot change afterwards, whatever is said about a guarantee.
		r.PriceMayChange = *g < months && c.later.Sign() > 0
	} else if c.later.Sign() == 0 {
		r.PriceMayChange = false
	}
	if c.conditional.Sign() > 0 {
		r.TotalIfConditionsMet = money(new(big.Rat).Sub(c.total, c.conditional))
	}
	if current != nil {
		r.Saving = money(new(big.Rat).Sub(current, c.total))
		r.LaterSaving = money(new(big.Rat).Sub(current, c.later))
	}
	return r
}

func stated(n *int) any {
	if n == nil || *n < 0 {
		return Unknown
	}
	return *n
}

// money writes an amount with two places, half away from zero. Offers are ranked by the exact amounts, not by these.
func money(r *big.Rat) string { return r.FloatString(2) }

// identity is the whole of seller and name: what tells two products apart is often at the end, behind what is shown of a long name.
func identity(o Offer) string {
	return strings.ToLower(clean(o.Seller, len(o.Seller))) + "\n" + strings.ToLower(clean(o.Name, len(o.Name)))
}

// agrees says whether two statements about one offer are the same: the same price, and nothing different about the contract. What only one
// of them states is no contradiction.
func (c candidate) agrees(d candidate) bool {
	same := func(a, b *int) bool { return stated(a) == any(Unknown) || stated(b) == any(Unknown) || *a == *b }
	return price(c.offer) == price(d.offer) && featuresAgree(c.offer.Features, d.offer.Features) && same(c.offer.ContractMonths, d.offer.ContractMonths) &&
		same(c.offer.PriceGuaranteeMonths, d.offer.PriceGuaranteeMonths) && same(c.offer.NoticeDays, d.offer.NoticeDays)
}

// with is c with the evidence of d, what only d states about the contract, and the earlier end of the two.
func (c candidate) with(d candidate) candidate {
	fill := func(a, b *int) *int {
		if stated(a) == any(Unknown) {
			return b
		}
		return a
	}
	c.evidence = append(slices.Clone(c.evidence), d.evidence...)
	c.offer.ContractMonths = fill(c.offer.ContractMonths, d.offer.ContractMonths)
	c.offer.PriceGuaranteeMonths = fill(c.offer.PriceGuaranteeMonths, d.offer.PriceGuaranteeMonths)
	c.offer.NoticeDays = fill(c.offer.NoticeDays, d.offer.NoticeDays)
	c.offer.Features = withFeatures(c.offer.Features, d.offer.Features)
	c.offer.AddressCheck = c.offer.AddressCheck || d.offer.AddressCheck
	if c.offer.ValidUntil == "" || (d.offer.ValidUntil != "" && d.offer.ValidUntil < c.offer.ValidUntil) {
		c.offer.ValidUntil = d.offer.ValidUntil
	}
	return c
}

// price is what an offer states about its price, in one form for one meaning. Every part was read before (priced).
func price(o Offer) string {
	num := func(s *string) string {
		if r := decimal(s); r != nil {
			return r.RatString()
		}
		return "-"
	}
	var bonuses []string
	for _, x := range o.Bonuses {
		bonuses = append(bonuses, fmt.Sprintf("%s/%t", num(&x.Amount), x.Conditional != nil && !*x.Conditional))
	}
	slices.Sort(bonuses)
	return strings.Join(append([]string{
		strings.ToUpper(o.Currency), num(o.OneTime), num(o.Monthly), num(o.PerUnit), num(o.StatedUsage), strconv.Itoa(o.PromoMonths), num(o.PromoMonthly),
	}, bonuses...), "|")
}

// commonCurrency is the currency of most of the offers; of two that are as common, the first by name.
func commonCurrency(cs []candidate) string {
	n := map[string]int{}
	best := ""
	for _, c := range cs {
		n[strings.ToUpper(c.offer.Currency)]++
	}
	for cur, k := range n {
		if best == "" || k > n[best] || (k == n[best] && cur < best) {
			best = cur
		}
	}
	return best
}

func date(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, true
	}
	t, err := time.Parse(time.DateOnly, s)
	return t, err == nil
}

func postal(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

func sameUnit(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && strings.EqualFold(a, b)
}
