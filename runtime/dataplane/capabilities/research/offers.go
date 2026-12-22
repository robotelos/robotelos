// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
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

const (
	defaultMonths = 12
	maxOffers     = 5   // ranked offers in a result
	maxLeftOut    = 5   // offers left out that are named in a result; the reasons are counted for all
	maxRead       = 500 // offers of one answer that are looked at
)

// Offers is the provider of offers.compare over any OfferSource.
type Offers struct {
	source OfferSource
	calls  *caller
	zone   *time.Location
}

var _ engine.Provider = (*Offers)(nil)

// NewOffers builds the provider. zone is where "today" is.
func NewOffers(s OfferSource, zone *time.Location, cfg Config) (*Offers, error) {
	if s == nil || zone == nil {
		return nil, errors.New("research: offers.compare needs a source of offers and a time zone")
	}
	c, err := newCaller(cfg)
	if err != nil {
		return nil, err
	}
	return &Offers{source: s, calls: c, zone: zone}, nil
}

type offersInput struct {
	Subject      string      `json:"subject"`
	PostalCode   string      `json:"postal_code"`
	YearlyUsage  json.Number `json:"yearly_usage"`
	UsageUnit    string      `json:"usage_unit"`
	StartsOn     string      `json:"starts_on"`
	Months       int         `json:"months"`
	Currency     string      `json:"currency"`
	CurrentMonth json.Number `json:"current_monthly"`
	CurrentUnit  json.Number `json:"current_unit_price"`
}

// Invoke implements engine.Provider.
func (p *Offers) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in offersInput
	if err := read(capabilities.OffersCompare, c, &in); err != nil {
		return nil, err
	}
	if slices.ContainsFunc([]string{in.Subject, in.PostalCode, in.UsageUnit}, identifies) {
		return nil, refuse(errIdentifier)
	}
	req, err := p.request(in)
	if err != nil {
		return nil, refuse(err)
	}
	q := OfferQuery{
		Subject: strings.TrimSpace(in.Subject), PostalCode: strings.TrimSpace(in.PostalCode), YearlyUsage: plain(req.YearlyUsage), UsageUnit: strings.TrimSpace(in.UsageUnit),
		StartsOn: req.StartsOn.Format(time.DateOnly), Months: req.Months, Currency: req.Currency,
	}
	var offers []Offer
	if err := p.calls.do(ctx, c, func(ctx context.Context) (err error) {
		offers, err = p.source.Offers(ctx, q)
		return err
	}); err != nil {
		return nil, err
	}
	now := p.calls.cfg.Now().UTC()
	return encode(result(Evaluate(offers[:min(len(offers), maxRead)], req, now, p.calls.cfg.MaxAge), q, now, p.calls.cfg.Source))
}

// Lookup implements engine.Provider: a comparison has no effect, so there is no evidence of an earlier one; the engine asks again.
func (p *Offers) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (p *Offers) request(in offersInput) (Request, error) {
	req := Request{PostalCode: in.PostalCode, UsageUnit: in.UsageUnit, Months: in.Months, Currency: strings.ToUpper(in.Currency)}
	if req.Months == 0 {
		req.Months = defaultMonths
	}
	y, m, d := p.calls.cfg.Now().In(p.zone).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	req.StartsOn = today
	if in.StartsOn != "" {
		t, err := time.Parse(time.DateOnly, in.StartsOn)
		if err != nil || t.Before(today) {
			return Request{}, errors.New("research: the day on which the offer is to start has passed")
		}
		req.StartsOn = t
	}
	for _, n := range []struct {
		from json.Number
		to   **big.Rat
	}{{in.YearlyUsage, &req.YearlyUsage}, {in.CurrentMonth, &req.CurrentMonth}, {in.CurrentUnit, &req.CurrentUnit}} {
		if n.from == "" {
			continue
		}
		// Written out with six places first: a number such as 1e-999999999 passes the contract and must not become a fraction of that size.
		f, err := n.from.Float64()
		if err != nil {
			return Request{}, errors.New("research: an amount of the request is not a number")
		}
		r, _ := new(big.Rat).SetString(strconv.FormatFloat(f, 'f', 6, 64))
		*n.to = r
	}
	return req, nil
}

// plain writes a number as a decimal without an exponent and without trailing zeros; "" for none.
func plain(r *big.Rat) string {
	if r == nil {
		return ""
	}
	s := r.FloatString(6)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// result is what the comparison says to the plan and to the person. whole_market is always false: a source knows its own offers, so no
// result supports the claim that an offer is the cheapest there is.
func result(cmp Comparison, q OfferQuery, now time.Time, source string) map[string]any {
	reasons := map[string]int{}
	for _, l := range cmp.LeftOut {
		reasons[l.Reason]++
	}
	basis := map[string]any{"months": q.Months, "starts_on": q.StartsOn, "tax_included": true, "currency": known(cmp.Currency), "postal_code": known(q.PostalCode), "yearly_usage": known(strings.TrimSpace(q.YearlyUsage + " " + q.UsageUnit))}
	return map[string]any{
		"offers": append([]Ranked{}, cmp.Offers[:min(len(cmp.Offers), maxOffers)]...), "count": len(cmp.Offers),
		"left_out": append([]LeftOut{}, cmp.LeftOut[:min(len(cmp.LeftOut), maxLeftOut)]...), "left_out_count": reasons,
		"basis": basis, "current_total": known(cmp.CurrentTotal), "whole_market": false,
		"retrieved_at": now.Format(time.RFC3339), "source": source,
	}
}

func known(s string) string {
	if s == "" {
		return Unknown
	}
	return s
}
