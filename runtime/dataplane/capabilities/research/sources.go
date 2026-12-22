// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"errors"
)

// Sources is one source over several: every one is asked, and their offers are compared together, so that one offer stated by two of
// them is ranked once or, where they disagree, not at all. When one of them cannot answer, none of the offers is told: a part of what was
// asked would be told as if it were all. Every source is asked even then, so that each one that reads slowly starts at once; when any asks
// to be asked again, that is the answer, after the longest wait any of them asked for.
func Sources(sources ...OfferSource) OfferSource { return multi(sources) }

type multi []OfferSource

func (m multi) Offers(ctx context.Context, q OfferQuery) ([]Offer, error) {
	var out []Offer
	var first error
	var wait *RateLimitedError
	for _, s := range m {
		offers, err := s.Offers(ctx, q)
		if limited, ok := errors.AsType[*RateLimitedError](err); ok {
			if wait == nil || limited.RetryAfter > wait.RetryAfter {
				wait = limited
			}
			continue
		}
		if err != nil && first == nil {
			first = err
		}
		out = append(out, offers...)
	}
	switch {
	case wait != nil:
		return nil, wait
	case first != nil:
		return nil, first
	}
	return out, nil
}
