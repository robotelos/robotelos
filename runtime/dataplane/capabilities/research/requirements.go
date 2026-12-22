// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Why an offer was left out for a requirement of the person.
const (
	RequirementNotMet  = "REQUIREMENT_NOT_MET" // the offer states a value outside what the person needs
	RequirementUnknown = "REQUIREMENT_UNKNOWN" // the offer does not state that value, or states it in another unit
)

// Feature is a property of an offer that a source states as a number with its unit, such as a speed, a size or an amount of data.
type Feature struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Unit  string `json:"unit"`
}

// Requirement is what the person needs of one property: at least, at most, or both. A requirement that is not Must is a wish: an offer that
// misses it is still compared, after those that meet it.
type Requirement struct {
	Feature string
	Unit    string
	AtLeast *big.Rat
	AtMost  *big.Rat
	// Has is a property an offer has or has not, such as a mopping function, rather than a value: the offer must state that it has it.
	Has  bool
	Must bool
}

// requirementForm is how a need or a wish is written: the property, ">=" or "<=", a number and its unit.
var requirementForm = regexp.MustCompile(`^\s*(.*?\S)\s*(>=|<=)\s*(\d{1,9}(?:[.,]\d{1,6})?)\s*([^\s\d.,].*?)\s*$`)

// exponent is a unit that is the rest of a number written with an exponent, such as the "e9" of 1e9.
var exponent = regexp.MustCompile(`^[eE][+-]?\d`)

// hasForm is how a need or a wish for a property without a value is written: "has" and the property, such as "has mopping function".
var hasForm = regexp.MustCompile(`(?i)^[\s\p{Zs}]*has[\s\p{Zs}]+(\S.*?)[\s\p{Zs}]*$`)

// requirement reads a need (must) or a wish.
func requirement(text string, must bool) (Requirement, error) {
	if m := hasForm.FindStringSubmatch(text); len(m) == 2 && !strings.ContainsAny(m[1], "<>=") {
		if featureName(m[1]) == "" {
			return Requirement{}, errors.New(`research: a need or a wish for a property without a value is written as "has property"`)
		}
		if costTerms[featureName(m[1])] {
			return Requirement{}, errors.New("research: what an offer costs is compared by the comparison itself, not as a need or a wish")
		}
		return Requirement{Feature: m[1], Has: true, Must: must}, nil
	}
	m := requirementForm.FindStringSubmatch(text)
	if len(m) != 5 || featureName(m[1]) == "" || exponent.MatchString(m[4]) {
		return Requirement{}, errors.New(`research: a need or a wish is written as "property >= number unit", "property <= number unit" or "has property"`)
	}
	// 1,000 and 1.000 are a thousand in some places and one in others; 0,329 and 1.25 are not.
	if whole, frac, ok := strings.Cut(strings.Replace(m[3], ",", ".", 1), "."); ok && len(frac) == 3 && whole != "0" {
		return Requirement{}, errors.New("research: write a number of a need or a wish without thousands separators, such as 1000, and with a decimal point")
	}
	if costTerms[featureName(m[1])] || currencyUnit(m[4]) {
		return Requirement{}, errors.New("research: what an offer costs is compared by the comparison itself, not as a need or a wish")
	}
	v, _ := new(big.Rat).SetString(strings.Replace(m[3], ",", ".", 1))
	r := Requirement{Feature: m[1], Unit: m[4], Must: must}
	if m[2] == ">=" {
		r.AtLeast = v
	} else {
		r.AtMost = v
	}
	return r, nil
}

// costTerms are names of what an offer costs: the comparison works that out from its prices, and no source states it as a property.
var costTerms = map[string]bool{"price": true, "cost": true, "costs": true, "total": true, "monthly": true, "monthly price": true, "price per month": true, "one time": true, "fee": true}

// currencyUnit is whether a unit is money: a need in money is about the cost, which the comparison works out.
func currencyUnit(u string) bool {
	u = strings.ToLower(strings.TrimSpace(u))
	if strings.ContainsAny(u, "€$£¥") {
		return true
	}
	head, _, _ := strings.Cut(u, "/")
	return len(head) == 3 && unicode.IsLetter(rune(head[0])) && slices.Contains(currencyCodes, strings.ToUpper(head)) || head == "euro" || head == "euros"
}

// currencyCodes are the codes of the currencies prices are most often stated in; other codes are left to the description of the input.
var currencyCodes = []string{"EUR", "USD", "GBP", "CHF", "JPY", "SEK", "NOK", "DKK", "PLN", "CZK", "CAD", "AUD"}

// termUnits are the properties every offer may state in its terms, by the names a requirement can use for them, with the units they are in.
var termUnits = map[string][]string{
	"contract months":        {"month", "months"},
	"price guarantee months": {"month", "months"},
	"notice days":            {"day", "days"},
}

// featureName is a name in one form, so that "Download speed", "download_speed" and "download-speed" are one property.
func featureName(s string) string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Join(f, " ")
}

// valueOf is what an offer states for a property in a unit: nil when it does not state it, states it in another unit, or states two
// different values for it.
func valueOf(o Offer, name, unit string) *big.Rat {
	n := featureName(name)
	if units, ok := termUnits[n]; ok {
		if !slices.ContainsFunc(units, func(u string) bool { return sameUnit(u, unit) }) {
			return nil
		}
		var v *int
		switch n {
		case "contract months":
			v = o.ContractMonths
		case "price guarantee months":
			v = o.PriceGuaranteeMonths
		default:
			v = o.NoticeDays
		}
		if stated(v) == any(Unknown) {
			return nil
		}
		return big.NewRat(int64(*v), 1)
	}
	var found *big.Rat
	for _, f := range o.Features {
		if featureName(f.Name) != n || n == "" || !sameUnit(f.Unit, unit) {
			continue
		}
		v := decimal(&f.Value)
		if v == nil || (found != nil && found.Cmp(v) != 0) {
			return nil
		}
		found = v
	}
	return found
}

// yesNo is a value that says whether an offer has a property: yes or no, in the words sources use for it; known is false for any other.
func yesNo(value string) (has, known bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "yes", "true":
		return true, true
	case "no", "false":
		return false, true
	}
	return false, false
}

// hasOf is whether an offer states that it has a property, as a feature without a unit whose value is yes or no; not known when it does not
// state it, or states both.
func hasOf(o Offer, name string) (has, known bool) {
	n := featureName(name)
	for _, f := range o.Features {
		if featureName(f.Name) != n || n == "" || strings.TrimSpace(f.Unit) != "" {
			continue
		}
		v, ok := yesNo(f.Value)
		if !ok || (known && v != has) {
			return false, false
		}
		has, known = v, true
	}
	return has, known
}

// meets says whether an offer meets a requirement, and whether it states the value at all.
func (r Requirement) meets(o Offer) (met, known bool) {
	if r.Has {
		return hasOf(o, r.Feature)
	}
	v := valueOf(o, r.Feature, r.Unit)
	if v == nil {
		return false, false
	}
	return (r.AtLeast == nil || v.Cmp(r.AtLeast) >= 0) && (r.AtMost == nil || v.Cmp(r.AtMost) <= 0), true
}

// required says why an offer is left out for what the person must have, and for which property; "" when it meets all of it.
func required(o Offer, reqs []Requirement) (reason, feature string) {
	for _, r := range reqs {
		if !r.Must {
			continue
		}
		switch met, known := r.meets(o); {
		case !known:
			return RequirementUnknown, clean(r.Feature, maxName)
		case !met:
			return RequirementNotMet, clean(r.Feature, maxName)
		}
	}
	return "", ""
}

// wishes are the wishes an offer misses and those it does not state.
func wishes(o Offer, reqs []Requirement) (missed, unknown []string) {
	for _, r := range reqs {
		if r.Must {
			continue
		}
		switch met, known := r.meets(o); {
		case !known:
			unknown = append(unknown, clean(r.Feature, maxName))
		case !met:
			missed = append(missed, clean(r.Feature, maxName))
		}
	}
	return missed, unknown
}

// asked are the values an offer states for the properties of the requirements, so that the person sees what an offer has, not only that
// it fits.
func asked(o Offer, reqs []Requirement) []Feature {
	var out []Feature
	for _, r := range reqs {
		if r.Has {
			if has, known := hasOf(o, r.Feature); known && !slices.ContainsFunc(out, func(f Feature) bool {
				return featureName(f.Name) == featureName(r.Feature) && strings.TrimSpace(f.Unit) == ""
			}) {
				out = append(out, Feature{Name: clean(r.Feature, maxName), Value: map[bool]string{true: "yes", false: "no"}[has]})
			}
			continue
		}
		if v := valueOf(o, r.Feature, r.Unit); v != nil && !slices.ContainsFunc(out, func(f Feature) bool {
			return featureName(f.Name) == featureName(r.Feature) && sameUnit(f.Unit, r.Unit)
		}) {
			out = append(out, Feature{Name: clean(r.Feature, maxName), Value: plain(v), Unit: clean(r.Unit, 16)})
		}
	}
	return out
}

// featuresAgree says whether two statements about one offer state the same value wherever both state a property in the same unit.
func featuresAgree(a, b []Feature) bool {
	for _, x := range a {
		for _, y := range b {
			if !sameFeature(x, y) {
				continue
			}
			if strings.TrimSpace(x.Unit) == "" {
				// Only a yes or a no is compared: two texts without a unit (a colour, a class) are not read, as before.
				hx, kx := yesNo(x.Value)
				_, ky := yesNo(y.Value)
				if (kx || ky) && (!kx || !sameYesNo(y.Value, hx)) {
					return false
				}
			} else if vx, vy := decimal(&x.Value), decimal(&y.Value); vx == nil || vy == nil || vx.Cmp(vy) != 0 {
				return false
			}
		}
	}
	return true
}

// sameFeature is whether two features state one property: the same name, and the same unit or both none (a yes or a no).
func sameFeature(x, y Feature) bool {
	if featureName(x.Name) != featureName(y.Name) {
		return false
	}
	ux, uy := strings.TrimSpace(x.Unit), strings.TrimSpace(y.Unit)
	return (ux == "" && uy == "") || sameUnit(ux, uy)
}

func sameYesNo(value string, has bool) bool {
	v, ok := yesNo(value)
	return ok && v == has
}

// withFeatures is a with the properties only b states.
func withFeatures(a, b []Feature) []Feature {
	out := slices.Clone(a)
	for _, y := range b {
		if !slices.ContainsFunc(out, func(x Feature) bool { return sameFeature(x, y) }) {
			out = append(out, y)
		}
	}
	return out
}
