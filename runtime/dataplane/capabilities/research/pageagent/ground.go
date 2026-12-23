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
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

// reach is how far around the name of an offer on a page its values are looked for: a price elsewhere on the page (another offer, the
// shipping, a line someone wrote into it) is not this offer's.
const reach = 400

// page is a part of a page the service returned, around one place where it names the offer, as it is compared.
type page struct {
	url  string
	at   time.Time
	raw  string // the text of the part in lower case, with thousands joined
	text string // its words, with a space at either end
	nums []number
}

// number is a number of a text, where it ends, and whether a currency is written next to it.
type number struct {
	value *big.Rat
	end   int
	money bool
}

// ground keeps of what the service read only what its pages say. An offer keeps the pages of the site whose text came back and that name
// it with its seller; a value that is not written near that name is dropped, so that the comparison leaves the offer out for what it then
// lacks; what the operator states for the site replaces what the service said about tax, fixed prices, the area and a check at the address.
func ground(site Site, a Answer) []research.Offer {
	type read struct {
		at    time.Time
		text  string
		comma *bool
	}
	pages := map[string]read{}
	for _, p := range a.Pages[:min(len(a.Pages), maxPages)] {
		u := strings.TrimSpace(p.URL)
		if !site.owns(u) || p.RetrievedAt.IsZero() || strings.TrimSpace(p.Text) == "" {
			continue
		}
		text := p.Text
		if len(text) > maxText {
			cut := maxText
			for cut > maxText-utf8.UTFMax && !utf8.RuneStart(text[cut]) {
				cut--
			}
			text = text[:cut]
		}
		text = flat(text)
		pages[u] = read{at: p.RetrievedAt, text: text, comma: style(text)}
	}
	out := make([]research.Offer, 0, len(a.Offers))
	for _, o := range a.Offers {
		var on []page
		var urls []string
		for _, e := range o.Evidence {
			u := strings.TrimSpace(e.URL)
			r, ok := pages[u]
			if !ok || slices.Contains(urls, u) {
				continue
			}
			urls = append(urls, u)
			for _, part := range around(r.text, o.Seller, o.Name) {
				on = append(on, page{url: u, at: r.at, raw: part, text: " " + words(part) + " ", nums: numbers(part, r.comma)})
			}
		}
		out = append(out, groundOffer(site, o, on))
	}
	return out
}

// around are the parts of a text within reach of each place where it names the offer, where it also names its seller.
// Both are looked for as whole words, so that a short name ("M") is not found inside another word; parts that overlap are one.
func around(text, seller, name string) []string {
	n, s := flat(name), flat(seller)
	if n == "" || s == "" {
		return nil
	}
	type span struct{ lo, hi int }
	var spans []span
	for from := 0; from < len(text); {
		i := strings.Index(text[from:], n)
		if i < 0 {
			break
		}
		at := from + i
		from = at + len(n)
		if !wholeAt(text, at, len(n)) {
			continue
		}
		lo, hi := max(0, at-reach), min(len(text), at+len(n)+reach)
		for lo > 0 && !utf8.RuneStart(text[lo]) {
			lo--
		}
		for hi < len(text) && !utf8.RuneStart(text[hi]) {
			hi++
		}
		if !containsWord(text[lo:hi], s) {
			continue
		}
		if k := len(spans) - 1; k >= 0 && lo <= spans[k].hi {
			spans[k].hi = hi // overlaps the last: one part
		} else {
			spans = append(spans, span{lo, hi})
		}
	}
	out := make([]string, 0, len(spans))
	for _, sp := range spans {
		out = append(out, text[sp.lo:sp.hi])
	}
	return out
}

// flat is text in one form for finding names in it: lower case, single spaces, thousands joined.
func flat(s string) string {
	return joinThousands(strings.Join(strings.Fields(strings.ToLower(s)), " "))
}

// wholeAt is whether the n bytes at i of text are not part of a longer word.
func wholeAt(text string, i, n int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:i])
	after, _ := utf8.DecodeRuneInString(text[i+n:])
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	return (i == 0 || !word(before)) && (i+n == len(text) || !word(after))
}

func containsWord(text, w string) bool {
	for from := 0; from < len(text); {
		i := strings.Index(text[from:], w)
		if i < 0 {
			return false
		}
		if wholeAt(text, from+i, len(w)) {
			return true
		}
		from += i + len(w)
	}
	return false
}

func groundOffer(site Site, o research.Offer, on []page) research.Offer {
	g := research.Offer{Seller: o.Seller, Name: o.Name}
	if len(on) == 0 {
		return g // without a page that names it with its seller, nothing vouches for it
	}
	for _, p := range on {
		if !slices.ContainsFunc(g.Evidence, func(e research.Evidence) bool { return e.URL == p.url }) {
			g.Evidence = append(g.Evidence, research.Evidence{URL: p.url, Title: site.Name, RetrievedAt: p.at})
		}
	}
	// An amount of money counts only where the page writes it next to a currency: a bare number in a sentence is not a price.
	amount := func(s *string) *string {
		if s != nil && has(on, *s, func(n number, _ page) bool { return n.money }) {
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
	if o.MinUsage != nil && stated(on, *o.MinUsage) {
		g.MinUsage = o.MinUsage
	}
	if o.MaxUsage != nil && stated(on, *o.MaxUsage) {
		g.MaxUsage = o.MaxUsage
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
		if amount(&b.Amount) != nil {
			nb.Amount = b.Amount
		}
		g.Bonuses = append(g.Bonuses, nb)
	}
	for _, f := range o.Features {
		if measured(on, f.Value, f.Unit) {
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

// says is whether a page states the words, as whole words; a sign that has no words (%, €) is looked for as it is written.
func says(on []page, s string) bool {
	w := words(s)
	if w == "" {
		sign := strings.ToLower(strings.TrimSpace(s))
		return sign != "" && slices.ContainsFunc(on, func(p page) bool { return strings.Contains(p.raw, sign) })
	}
	return slices.ContainsFunc(on, func(p page) bool { return strings.Contains(p.text, " "+w+" ") })
}

const gap = `[\s\x{00a0}\x{202f}\x{2009}]?`

var (
	digits = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	// thousands are groups of three digits set apart by an apostrophe or a narrow or non-breaking space (1'299, 1 299), or by a space when a
	// decimal part follows (1 299,00).
	thousands      = regexp.MustCompile(`(\d)['’\x{00a0}\x{202f}\x{2009}](\d{3})\b`)
	spaceThousands = regexp.MustCompile(`\b(\d{1,3}) (\d{3}[.,]\d{1,2})\b`)
	currencyAfter  = regexp.MustCompile(`(?i)^` + gap + `(€|\$|£|¥|eur\b|euro\b|usd\b|gbp\b|chf\b|fr\.)`)
	currencyBefore = regexp.MustCompile(`(?i)(€|\$|£|¥|\beur|\busd|\bgbp|\bchf|\bfr\.)` + gap + `$`)
)

func joinThousands(s string) string {
	for range 3 { // 1'234'567 needs its groups joined one after the other
		s = thousands.ReplaceAllString(s, "$1$2")
	}
	return spaceThousands.ReplaceAllString(s, "$1$2")
}

// style says whether a text writes decimals with a comma (true), a point (false), or does not show it (nil), from the prices that can
// be read only one way: 29,99 € and 1.234,50 € write a comma; 29.99 € and 1,234.50 € a point. Only prices count: days (31.12.) and times
// (18.00 Uhr) are written with points where decimals are not.
func style(text string) *bool {
	comma, point := 0, 0
	for _, at := range digits.FindAllStringIndex(text, -1) {
		if !moneyAt(text, at) {
			continue
		}
		switch dec, ok := decimalMark(text[at[0]:at[1]]); {
		case !ok:
		case dec == ',':
			comma++
		default:
			point++
		}
	}
	switch {
	case comma > point:
		return new(true)
	case point > comma:
		return new(false)
	}
	return nil
}

// decimalMark is the mark a number token writes its decimals with, when the token alone shows it.
func decimalMark(tok string) (byte, bool) {
	i := strings.LastIndexAny(tok, ".,")
	switch {
	case i < 0:
		return 0, false
	case strings.Contains(tok, ".") && strings.Contains(tok, ","):
		return tok[i], true // of two kinds of mark, the last is the decimal one
	case strings.Count(tok, tok[i:i+1]) > 1:
		return 0, false // 1.234.567: thousands only
	case len(tok)-i-1 != 3 || tok[:i] == "0":
		return tok[i], true // 29,99 or 0,329: thousands are never written so
	}
	return 0, false // 1.299 or 1,299: either
}

// numbers are the numbers of a text. A number that could be read two ways (1.299) is read the way the text writes its decimals, and left
// out when the text does not show that.
func numbers(text string, decimalComma *bool) []number {
	var out []number
	for _, at := range digits.FindAllStringIndex(text, -1) {
		tok := text[at[0]:at[1]]
		dec, known := decimalMark(tok)
		var plain string
		switch {
		case !strings.ContainsAny(tok, ".,"):
			plain = tok
		case !known && strings.Count(tok, ".")+strings.Count(tok, ",") > 1:
			plain = strings.NewReplacer(".", "", ",", "").Replace(tok) // thousands only
		case !known && decimalComma == nil:
			continue
		default:
			if !known {
				dec = map[bool]byte{true: ',', false: '.'}[*decimalComma]
			}
			other := map[byte]string{',': ".", '.': ","}[dec]
			plain = strings.ReplaceAll(strings.ReplaceAll(tok, other, ""), string(dec), ".")
		}
		v, ok := new(big.Rat).SetString(plain)
		if !ok {
			continue
		}
		out = append(out, number{value: v, end: at[1], money: moneyAt(text, at)})
	}
	return out
}

// moneyAt is whether the number at [at[0], at[1]) of text is written next to a currency.
func moneyAt(text string, at []int) bool {
	lo := max(0, at[0]-8)
	for lo > 0 && !utf8.RuneStart(text[lo]) {
		lo--
	}
	return currencyAfter.MatchString(text[at[1]:min(len(text), at[1]+8)]) || currencyBefore.MatchString(text[lo:at[0]])
}

// stated is whether a page has a number equal to the amount.
func stated(on []page, amount string) bool {
	return has(on, amount, func(number, page) bool { return true })
}

// measured is whether a page writes the value right before its unit, as in "500 Mbit/s": a number in one place and the unit in another
// are no measure.
func measured(on []page, value, unit string) bool {
	u := strings.ToLower(strings.TrimSpace(unit))
	if u == "" {
		return false
	}
	return has(on, value, func(n number, p page) bool {
		rest := strings.TrimLeft(p.raw[n.end:], " \u00a0\u202f\u2009")
		return strings.HasPrefix(rest, u) && wholeAt(rest, 0, len(u))
	})
}

func has(on []page, amount string, ok func(number, page) bool) bool {
	v, valid := new(big.Rat).SetString(strings.TrimSpace(amount))
	if !valid || strings.TrimSpace(amount) == "" {
		return false
	}
	return slices.ContainsFunc(on, func(p page) bool {
		return slices.ContainsFunc(p.nums, func(n number) bool { return n.value.Cmp(v) == 0 && ok(n, p) })
	})
}

var symbols = map[string]string{"EUR": "€", "USD": "$", "GBP": "£", "JPY": "¥"}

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
