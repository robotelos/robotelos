// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"testing"
	"time"
)

func TestAQuestionLivesAsLongAsItsAnswerIsOfUse(t *testing.T) {
	now := time.Date(2030, 6, 15, 2, 0, 0, 0, time.UTC)
	in := now.Add
	const usual = 30 * time.Minute
	for _, c := range []struct {
		name           string
		matters, round time.Time
		want           time.Duration
	}{
		{"nothing is known", time.Time{}, time.Time{}, usual},
		{"a table in the evening", in(17 * time.Hour), time.Time{}, 17 * time.Hour},
		{"a table next month", in(700 * time.Hour), time.Time{}, MaxQuestionLife},
		{"a taxi in ten minutes", in(10 * time.Minute), time.Time{}, 10 * time.Minute},
		{"a time that is past", in(-time.Hour), time.Time{}, usual},
		{"a daily round", time.Time{}, in(20 * time.Hour), 20 * time.Hour},
		{"a round every ten minutes", time.Time{}, in(10 * time.Minute), usual},
		{"a round with a matter before the next", in(3 * time.Hour), in(20 * time.Hour), 3 * time.Hour},
		{"a round with a matter after the next", in(30 * time.Hour), in(20 * time.Hour), 20 * time.Hour},
	} {
		if got := lifeUntil(now, c.matters, c.round, usual); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
