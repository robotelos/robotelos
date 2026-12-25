// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Statistics of repeated runs (voice-quality-test-plan.md, section 6). A spec is run n times and passes c times. pass@k is the chance
// that at least one of k runs passes and pass^k the chance that all of k do: what a customer who gets k tries sees, and what a customer
// who needs every one of them to work sees. Both are the unbiased estimators over the runs that were made; with k equal to n,
// pass^k is 1 only when every run passed. A share of passes over few runs is wide, and the Wilson interval says how wide.

// ErrCannotEstimate says that the counts cannot give the number asked for.
var ErrCannotEstimate = errors.New("evals: the counts cannot give that estimate")

func checkCounts(n, c, k int) error {
	if n <= 0 || c < 0 || c > n || k <= 0 || k > n {
		return fmt.Errorf("%w: n=%d, c=%d, k=%d", ErrCannotEstimate, n, c, k)
	}
	return nil
}

// ratioChoose is C(c, k) / C(n, k), as a product of fractions so that it cannot overflow.
func ratioChoose(n, c, k int) float64 {
	r := 1.0
	for i := range k {
		if c-i <= 0 {
			return 0
		}
		r *= float64(c-i) / float64(n-i)
	}
	return r
}

// PassHatK is the chance that k runs drawn from n runs with c passes all pass (pass^k).
func PassHatK(n, c, k int) (float64, error) {
	if err := checkCounts(n, c, k); err != nil {
		return 0, err
	}
	return ratioChoose(n, c, k), nil
}

// PassAtK is the chance that at least one of k runs drawn from n runs with c passes passes (pass@k).
func PassAtK(n, c, k int) (float64, error) {
	if err := checkCounts(n, c, k); err != nil {
		return 0, err
	}
	return 1 - ratioChoose(n, n-c, k), nil
}

// Wilson is the 95 % Wilson score interval of successes in n runs. With no runs nothing is known and the interval is [0, 1].
func Wilson(successes, n int) (low, high float64) {
	if n <= 0 {
		return 0, 1
	}
	const z = 1.959963984540054
	p := float64(successes) / float64(n)
	nf := float64(n)
	denom := 1 + z*z/nf
	centre := (p + z*z/(2*nf)) / denom
	margin := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf)) / denom
	low, high = max(0, centre-margin), min(1, centre+margin)
	if successes == 0 {
		low = 0
	}
	if successes == n {
		high = 1
	}
	return low, high
}

// Percentile is the nearest-rank percentile (0 < p <= 100) of the values; ok is false when there are none. The input is not changed.
func Percentile(values []int64, p float64) (int64, bool) {
	if len(values) == 0 || p <= 0 || p > 100 {
		return 0, false
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	return sorted[max(rank, 1)-1], true
}
