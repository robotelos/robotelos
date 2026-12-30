// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// QuotesRecord is the id of the capability that keeps what a service answered the person: who, what it costs and the time it offers (ADR
// 0057 decision 6). It is a handoff: the person sends the inquiry themselves and comes back with the answer, and only their own words
// fill it. Nothing is sent to anybody.
const QuotesRecord = "quotes.record"

// ThingQuote is the type of the thing a recorded quote is (ADR 0059).
const ThingQuote = "quote"

// The types of what a recorded quote gives later steps: which quote, who offered it and the time it offers, in the person's local time.
// Whatever records offers may produce them, so the names say nothing of a repair.
const (
	QuoteIDType       = "quote_id"
	OfferProviderType = "offer_provider"
	OfferedTimeType   = "offered_time"
)

// How long the person has to bring an answer back, and how often they are reminded.
const (
	quoteWithin    = 14 * 24 * time.Hour
	quoteRemind    = 3 * 24 * time.Hour
	quoteReminders = 2
)

func quotesRecord() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: QuotesRecord, Version: "1",
		Description: "Keeps what a service answered the person after they sent it a message themselves: who answered, the time it offers and " +
			"what it asks for it. Only the person's own words fill it. It sends nothing.",
		Kind: taskplanner.KindAction,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"provider", "offered_at", "price", "currency"},
				"properties": map[string]any{
					"provider":   map[string]any{"type": "string", "minLength": 2.0, "maxLength": 100.0, "description": "Who answered?"},
					"offered_at": map[string]any{"type": "string", "format": "local-date-time", "description": "The time the service offers for the work, as the answer states it."},
					"price":      map[string]any{"type": "number", "minimum": 0.0, "maximum": 1000000.0, "description": "What do they ask for it, in whole units of the currency?"},
					"currency":   map[string]any{"type": "string", "minLength": 3.0, "maxLength": 3.0, "description": "The currency of that price, as a three-letter code."},
				},
			},
			Handoff: &taskplanner.Handoff{WithinSeconds: int64(quoteWithin / time.Second), RemindSeconds: int64(quoteRemind / time.Second), MaxReminders: quoteReminders},
		},
		Result: taskplanner.Result{
			Outputs: []string{"status", "quote_id", "provider", "offered_at", "offered_local", "slot", "price", "currency"}, Internal: []string{"quote_id"},
			// A later step takes the quote, its provider and its time only from here (an appointment is kept at an offered time, ADR 0057
			// decision 8), and the time offered is compared with the other times of the goal, such as the person's busy times (decision 7).
			OutputTypes: map[string]taskplanner.PortType{"quote_id": {Type: QuoteIDType}, "provider": {Type: OfferProviderType}, "offered_local": {Type: OfferedTimeType}},
			Spans:       map[string]taskplanner.Span{"slot": {Start: "start", Label: "label"}},
			Outcome:     &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"recorded"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  taskplanner.AskUnattended, // what the person says a service answered them; it sends nothing
		},
		Effect: taskplanner.Effect{Makes: &taskplanner.Thing{Type: ThingQuote, ID: "quote_id", Starts: []string{"offered_at"}, Keeps: []string{"provider", "price", "currency"}}},
	}
}

// Quotes is the provider of quotes.record. It keeps nothing of its own: the recorded result in the ledger is the quote, and a repeat of a
// call gives the same result.
type Quotes struct{ loc *time.Location }

var (
	_ engine.Provider = (*Quotes)(nil)
	_ engine.Sourced  = (*Quotes)(nil)
)

// NewQuotes builds the provider. zone is the IANA zone in which the person's times are written.
func NewQuotes(zone string) (*Quotes, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("capabilities: the time zone %q: %w", zone, err)
	}
	return &Quotes{loc: loc}, nil
}

// currencyCode is a currency as ISO 4217 writes it: three letters.
var currencyCode = regexp.MustCompile(`^[A-Za-z]{3}$`)

// Source implements engine.Sourced: a quote is the person's own record.
func (q *Quotes) Source() string { return "robotelos" }

// Invoke implements engine.Provider.
func (q *Quotes) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	return q.record(c)
}

// Lookup implements engine.Provider: the quote is the result itself, so a call that was made has the result its input gives. An input the
// call refuses was never recorded: it reports nothing found, so the step runs again and fails on the refusal, instead of the lookup failing
// on every pass.
func (q *Quotes) Lookup(_ context.Context, c engine.Call) (json.RawMessage, bool, error) {
	out, err := q.record(c)
	if errors.Is(err, engine.ErrRefused) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

func (q *Quotes) record(c engine.Call) (json.RawMessage, error) {
	if c.Capability != QuotesRecord {
		return nil, fmt.Errorf("%w: capabilities: quotes cannot run %q", engine.ErrRefused, c.Capability)
	}
	var in struct {
		Provider  string       `json:"provider"`
		OfferedAt string       `json:"offered_at"`
		Price     *json.Number `json:"price"`
		Currency  string       `json:"currency"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return nil, fmt.Errorf("%w: capabilities: the input of a quote: %w", engine.ErrRefused, err)
	}
	provider := strings.TrimSpace(in.Provider)
	at, err := time.ParseInLocation("2006-01-02T15:04:05", in.OfferedAt, q.loc)
	if err != nil {
		at, err = time.ParseInLocation("2006-01-02T15:04", in.OfferedAt, q.loc)
	}
	switch {
	case provider == "":
		return nil, fmt.Errorf("%w: %w", engine.ErrRefused, errors.New("capabilities: a quote names who answered"))
	case err != nil:
		return nil, fmt.Errorf("%w: capabilities: the time a quote offers: %w", engine.ErrRefused, err)
	case in.Price == nil || !currencyCode.MatchString(strings.TrimSpace(in.Currency)):
		return nil, fmt.Errorf("%w: %w", engine.ErrRefused, errors.New("capabilities: a quote names its price and the currency of it"))
	}
	sum := sha256.Sum256([]byte(c.IdempotencyKey))
	out, err := json.Marshal(map[string]any{
		"status": "recorded", "quote_id": "quo_" + hex.EncodeToString(sum[:8]), "provider": provider, "offered_at": at.Format(time.RFC3339),
		"offered_local": at.Format("2006-01-02T15:04:05"), "slot": map[string]any{"start": at.Format(time.RFC3339), "label": provider},
		"price": *in.Price, "currency": strings.ToUpper(strings.TrimSpace(in.Currency)),
	})
	if err != nil {
		return nil, fmt.Errorf("capabilities: write the quote: %w", err)
	}
	return out, nil
}
