// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usage

import (
	"errors"
	"fmt"
	"math/big"
)

// Multiplier says how many credits a token of a model costs: Num/Den credits per token. Provider and Model may be "*" for any.
// The usage role loads them from the table usage_multipliers; DefaultCatalog is the fallback of a worker without a table.
type Multiplier struct {
	Provider, Model string
	Num, Den        int64
}

// Catalog resolves the multiplier of a call. An exact provider and model beats a model wildcard, which beats the provider
// wildcard, which beats the default.
type Catalog struct {
	rules []Multiplier
}

// NewCatalog validates the rules. A rule needs a positive denominator and a non-negative numerator.
func NewCatalog(rules []Multiplier) (*Catalog, error) {
	for _, r := range rules {
		if r.Den <= 0 || r.Num < 0 || r.Provider == "" || r.Model == "" {
			return nil, fmt.Errorf("usage: invalid multiplier %+v", r)
		}
	}
	return &Catalog{rules: append([]Multiplier(nil), rules...)}, nil
}

// DefaultCatalog is one credit per thousand tokens for every model, until the platform sets others.
func DefaultCatalog() *Catalog {
	c, _ := NewCatalog([]Multiplier{{Provider: "*", Model: "*", Num: 1, Den: 1000}})
	return c
}

// Resolve returns the multiplier for the call, and false when no rule covers it (the call is then held, not guessed).
func (c *Catalog) Resolve(provider, model string) (Multiplier, bool) {
	best, bestScore := Multiplier{}, -1
	for _, r := range c.rules {
		score := 0
		switch {
		case r.Provider == provider && r.Model == model:
			score = 3
		case r.Provider == provider && r.Model == "*":
			score = 2
		case r.Provider == "*" && r.Model == model:
			score = 1
		case r.Provider == "*" && r.Model == "*":
			score = 0
		default:
			continue
		}
		if score > bestScore {
			best, bestScore = r, score
		}
	}
	return best, bestScore >= 0
}

// Credits is the cost of one call: (input + output + reasoning tokens) x numerator / denominator, rounded half up once for the call. Cached tokens
// are a part of the input and do not add; reasoning tokens do not overlap the output and do (as the model library defines them). The arithmetic is
// integer, so a figure is the same on every machine. A call that failed or was unmetered costs nothing.
func (c *Catalog) Credits(provider, model, status string, input, output, reasoning int64) (int64, error) {
	if status != "ok" {
		return 0, nil
	}
	m, ok := c.Resolve(provider, model)
	if !ok {
		return 0, fmt.Errorf("usage: no credit multiplier for %s/%s", provider, model)
	}
	if input < 0 || output < 0 || reasoning < 0 {
		return 0, errors.New("usage: negative token count")
	}
	// The sum is taken in big.Int: three counts near MaxInt64 would wrap in int64 and rate a huge call as a small or negative one.
	sum := new(big.Int).Add(big.NewInt(input), big.NewInt(output))
	sum.Add(sum, big.NewInt(reasoning))
	n := new(big.Int).Mul(sum, big.NewInt(m.Num))
	den := big.NewInt(m.Den)
	// half up: (2n + den) / (2 den)
	n.Mul(n, big.NewInt(2)).Add(n, den)
	n.Div(n, new(big.Int).Mul(den, big.NewInt(2)))
	if !n.IsInt64() {
		return 0, errors.New("usage: credit overflow")
	}
	return n.Int64(), nil
}
