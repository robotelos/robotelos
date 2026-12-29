// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package research runs the read-only capabilities web.search and offers.compare (robotelos/robotelos#779) over a search service and a
// source of offers that it knows only as interfaces. What such a service answers is untrusted data: it is bounded, cleaned and typed
// here, and what it says about money is only ranked when the offer carries the evidence for it (Evaluate). Nothing here has an effect in
// the world, so a call that cannot be answered ends as a refusal and nothing has to be undone.
package research

import (
	"context"
	"time"
)

// Searcher finds public pages. An implementation adapts one search service (package perplexity); it sends the query and nothing about
// the account, the person or the run, and says why it failed with ErrRejected or a RateLimitedError where it knows.
type Searcher interface {
	Search(ctx context.Context, q Query) ([]Page, error)
}

// Query is what is searched for.
type Query struct {
	Text    string
	Country string // ISO 3166-1 alpha-2, upper case; empty for no preference
	Recency string // day, week, month or year; empty for any age
	Max     int
}

// Page is one hit as the service gave it. Published is empty when the service does not know it.
type Page struct {
	Title, URL, Text, Published string
}

// OfferSource reads offers from a structured source whose operator may use it for that. It answers with what the source states and
// leaves out what the source does not state: Evaluate treats a missing field as unknown and never as zero.
type OfferSource interface {
	Offers(ctx context.Context, q OfferQuery) ([]Offer, error)
}

// OfferQuery is what a source of offers is asked. It holds no name, address or contract of a person.
type OfferQuery struct {
	Subject    string `json:"subject"`
	PostalCode string `json:"postal_code,omitempty"`
	// YearlyUsage is a decimal; empty when it was not given.
	YearlyUsage string `json:"yearly_usage,omitempty"`
	UsageUnit   string `json:"usage_unit,omitempty"`
	StartsOn    string `json:"starts_on"` // YYYY-MM-DD
	Months      int    `json:"months"`
	Currency    string `json:"currency,omitempty"`
}

// Offer is one offer as a source states it. A nil or empty field was not stated. Amounts are decimals in whole units of Currency; a
// component that does not apply is stated as "0". The cost is OneTime + Monthly for each month + PerUnit for each unit used, and a source
// states every price in these three: a yearly price or a price for each seat as the Monthly it comes to, and what is bought once (a
// machine with its shipping, a stay, a delivery) as the OneTime for all that was asked.
type Offer struct {
	Seller string `json:"seller"`
	// Name tells the variants of one seller apart (the model, the rate): two prices for one name contradict each other.
	Name     string     `json:"name"`
	Evidence []Evidence `json:"evidence"`

	Currency    string `json:"currency"`
	TaxIncluded *bool  `json:"tax_included"`
	// PriceFixed says that the price is known in advance; false is a price that follows a market.
	PriceFixed *bool   `json:"price_fixed"`
	OneTime    *string `json:"one_time"`
	Monthly    *string `json:"monthly"`
	// PerUnit is the price of one unit of the yearly usage, and Unit names it as the request does.
	PerUnit *string `json:"per_unit"`
	Unit    string  `json:"unit"`
	// StatedUsage is the amount of units that the seller states for this offer, such as the hours a repair takes. Only when the request
	// names no usage is the offer priced at it, and it says so (Ranked.UsageStated): what one seller states, another may not.
	StatedUsage *string `json:"stated_usage"`
	// PromoMonths and PromoMonthly are a lower monthly price of the first months.
	PromoMonths  int     `json:"promo_months"`
	PromoMonthly *string `json:"promo_monthly"`
	Bonuses      []Bonus `json:"bonuses"`

	// Everywhere says that the offer does not depend on the place; PostalPrefixes are the beginnings of the postal codes it is for.
	Everywhere     bool     `json:"everywhere"`
	PostalPrefixes []string `json:"postal_prefixes"`
	MinUsage       *string  `json:"min_yearly_usage"`
	MaxUsage       *string  `json:"max_yearly_usage"`
	// ValidFrom and ValidUntil are the first and the last day on which it can start; until when it can be ordered is not stated here.
	ValidFrom  string `json:"valid_from"`  // YYYY-MM-DD
	ValidUntil string `json:"valid_until"` // YYYY-MM-DD

	ContractMonths       *int `json:"contract_months"`
	PriceGuaranteeMonths *int `json:"price_guarantee_months"`
	NoticeDays           *int `json:"notice_days"`

	// Features are its properties as numbers with units (a speed, a size, an amount of data), compared with the person's requirements.
	Features []Feature `json:"features"`
	// AddressCheck says that the seller confirms that it can deliver only for an exact address, which is never sent: the offer is
	// compared, and told as not confirmed for the place.
	AddressCheck bool `json:"address_check"`
}

// Bonus is money back. Unless Conditional is stated as false, it counts as tied to a condition.
type Bonus struct {
	Amount      string `json:"amount"`
	Conditional *bool  `json:"conditional"`
	For         string `json:"for"`
}

// Evidence is where and when an offer was seen.
type Evidence struct {
	URL         string    `json:"url"`
	Title       string    `json:"title"`
	RetrievedAt time.Time `json:"retrieved_at"`
	PublishedAt string    `json:"published_at"` // YYYY-MM-DD, empty when not known
}
