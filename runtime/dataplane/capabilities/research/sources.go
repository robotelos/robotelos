// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"errors"
)

// Sources is one source over several: every one is asked, and their offers are compared together, so that one offer stated by two of
// them is ranked once or, where they disagree, not at all. When one of them cannot answer, none of the offers is told: a part of what was
// asked would be told as if it were all. A source that asks to be asked again is preferred as the reason, so that the step waits for it.
func Sources(sources ...OfferSource) OfferSource { return multi(sources) }

type multi []OfferSource

func (m multi) Offers(ctx context.Context, q OfferQuery) ([]Offer, error) {
	var out []Offer
	var first error
	for _, s := range m {
		offers, err := s.Offers(ctx, q)
		if _, limited := errors.AsType[*RateLimitedError](err); limited {
			return nil, err
		}
		if err != nil && first == nil {
			first = err
		}
		out = append(out, offers...)
	}
	if first != nil {
		return nil, first
	}
	return out, nil
}
