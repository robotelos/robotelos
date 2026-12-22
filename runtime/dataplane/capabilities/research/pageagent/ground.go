// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pageagent

import (
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// page is a page the service returned, as it is compared: its text in one form, and the numbers in it.
type page struct {
	url     string
	at      time.Time
	text    string // its words, with a space at either end
	raw     string // its text in lower case, for signs that are not words
	numbers []*big.Rat
	money   []*big.Rat // the numbers written next to a currency
}

// ground keeps of what the service read only what its pages say. An offer keeps the pages of the site whose text came back; a value that
// does not occur in that text is dropped, so that the comparison leaves the offer out for what it then lacks; what the operator states
// for the site replaces what the service said about tax, fixed prices, the area and a check at the address.
func ground(site Site, a Answer) []research.Offer {
	pages := map[string]page{}
	for _, p := range a.Pages[:min(len(a.Pages), maxPages)] {
		u := strings.TrimSpace(p.URL)
		if !site.owns(u) || p.RetrievedAt.IsZero() || strings.TrimSpace(p.Text) == "" {
			continue
		}
		text := p.Text
		if len(text) > maxText {
			text = text[:maxText]
		}
		t := words(text)
		pages[u] = page{url: u, at: p.RetrievedAt, text: " " + t + " ", raw: strings.ToLower(text), numbers: numbers(text, false), money: numbers(text, true)}
	}
	out := make([]research.Offer, 0, len(a.Offers))
	for _, o := range a.Offers {
		out = append(out, groundOffer(site, o, pages))
	}
	return out
}

func groundOffer(site Site, o research.Offer, pages map[string]page) research.Offer {
	var on []page
	for _, e := range o.Evidence {
		if p, ok := pages[strings.TrimSpace(e.URL)]; ok && !slices.ContainsFunc(on, func(q page) bool { return q.url == p.url }) {
			on = append(on, p)
		}
	}
	g := research.Offer{Seller: o.Seller, Name: o.Name}
	if len(on) == 0 || !says(on, o.Seller) || !says(on, o.Name) {
		return g // without a page that names it, nothing vouches for it
	}
	for _, p := range on {
		g.Evidence = append(g.Evidence, research.Evidence{URL: p.url, Title: site.Name, RetrievedAt: p.at})
	}
	// An amount of money counts only where the page writes it next to a currency: a bare number in a sentence is not a price.
	amount := func(s *string) *string {
		if s != nil && priced(on, *s) {
			return s
		}
		return nil
	}
	whole := func(n *int) *int {
		if n != nil && *n >= 0 && stated(on, strconv.Itoa(*n)) {
			return n
		}
		return nil
	}
	g.OneTime, g.Monthly, g.PerUnit, g.PromoMonthly = amount(o.OneTime), amount(o.Monthly), amount(o.PerUnit), amount(o.PromoMonthly)
	g.MinUsage, g.MaxUsage = o.MinUsage, o.MaxUsage
	for _, u := range []**string{&g.MinUsage, &g.MaxUsage} {
		if *u != nil && !stated(on, **u) {
			*u = nil
		}
	}
	if o.PromoMonths > 0 && stated(on, strconv.Itoa(o.PromoMonths)) {
		g.PromoMonths = o.PromoMonths
	} else {
		g.PromoMonthly = nil // a lower price whose months are not on the page is not counted at all
	}
	g.ContractMonths, g.PriceGuaranteeMonths, g.NoticeDays = whole(o.ContractMonths), whole(o.PriceGuaranteeMonths), whole(o.NoticeDays)
	if says(on, o.Unit) {
		g.Unit = o.Unit
	}
	if g.PerUnit == nil && g.Unit == "" && o.PerUnit != nil && strings.TrimSpace(*o.PerUnit) == "0" {
		g.PerUnit = o.PerUnit // a price for each unit needs a unit: without one, there is none to state
	}
	if currencyOn(on, o.Currency) {
		g.Currency = o.Currency
	}
	for _, b := range o.Bonuses {
		// Whether a bonus is tied to a condition is not a number on a page: it counts as tied, and is never taken off the price.
		nb := research.Bonus{For: b.For}
		if priced(on, b.Amount) {
			nb.Amount = b.Amount
		}
		g.Bonuses = append(g.Bonuses, nb)
	}
	for _, f := range o.Features {
		if stated(on, f.Value) && says(on, f.Unit) {
			g.Features = append(g.Features, f)
		}
	}
	for _, d := range []struct{ from, to *string }{{&o.ValidFrom, &g.ValidFrom}, {&o.ValidUntil, &g.ValidUntil}} {
		if dayOn(on, *d.from) {
			*d.to = *d.from
		}
	}
	g.Everywhere, g.AddressCheck = site.Everywhere, site.AddressCheck
	if !site.Everywhere {
		for _, p := range o.PostalPrefixes {
			if strings.TrimSpace(p) != "" && says(on, p) {
				g.PostalPrefixes = append(g.PostalPrefixes, p)
			}
		}
	}
	if site.TaxIncluded {
		g.TaxIncluded = new(true)
	}
	if site.PriceFixed {
		g.PriceFixed = new(true)
	}
	return g
}

// words is text in one form for comparing: lower case, letters and digits, single spaces.
func words(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// says is whether a page states the words, as whole words.
func says(on []page, s string) bool {
	w := words(s)
	return w != "" && slices.ContainsFunc(on, func(p page) bool { return strings.Contains(p.text, " "+w+" ") })
}

var number = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

// currencyNear is a currency right before or after a number: its sign or its code.
var currencyNear = regexp.MustCompile(`(?i)^\s?(€|\$|£|¥|eur\b|usd\b|gbp\b|chf\b|euro\b)|(€|\$|£|¥|\beur|\busd|\bgbp|\bchf)\s?$`)

// numbers are the numbers of a text, each read both ways where that differs: "1.234,50" and "1,234.50" are 1234.5, and "29,99" is 29.99.
// With money, only those written next to a currency.
func numbers(text string, money bool) []*big.Rat {
	var out []*big.Rat
	for _, at := range number.FindAllStringIndex(text, -1) {
		tok := text[at[0]:at[1]]
		if money && !currencyNear.MatchString(text[at[1]:min(len(text), at[1]+5)]) && !currencyNear.MatchString(text[max(0, at[0]-4):at[0]]) {
			continue
		}
		for _, s := range []string{
			strings.ReplaceAll(strings.ReplaceAll(tok, ".", ""), ",", "."), // a decimal comma
			strings.ReplaceAll(tok, ",", ""),                               // a decimal point
		} {
			if strings.Count(s, ".") > 1 {
				continue
			}
			if r, ok := new(big.Rat).SetString(s); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// stated is whether a page has a number equal to the amount, and priced whether it writes it as money.
func stated(on []page, amount string) bool {
	return has(on, amount, func(p page) []*big.Rat { return p.numbers })
}

func priced(on []page, amount string) bool {
	return has(on, amount, func(p page) []*big.Rat { return p.money })
}

func has(on []page, amount string, of func(page) []*big.Rat) bool {
	v, ok := new(big.Rat).SetString(strings.TrimSpace(amount))
	if !ok || strings.TrimSpace(amount) == "" {
		return false
	}
	return slices.ContainsFunc(on, func(p page) bool {
		return slices.ContainsFunc(of(p), func(n *big.Rat) bool { return n.Cmp(v) == 0 })
	})
}

var symbols = map[string]string{"EUR": "€", "USD": "$", "GBP": "£", "CHF": "chf", "JPY": "¥"}

// currencyOn is whether a page names the currency, by its code or its sign.
func currencyOn(on []page, code string) bool {
	if len(code) != 3 {
		return false
	}
	if says(on, code) {
		return true
	}
	sign, ok := symbols[strings.ToUpper(code)]
	return ok && slices.ContainsFunc(on, func(p page) bool { return strings.Contains(p.raw, sign) })
}

// dayOn is whether a page states the day, as 2027-01-31 or 31.01.2027.
func dayOn(on []page, day string) bool {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return false
	}
	return says(on, t.Format("2006 01 02")) || says(on, t.Format("02 01 2006"))
}
