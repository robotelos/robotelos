// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The finder has no database here: a value that is refused never reaches it.
func TestTheFinderRefusesAQuestionThatNamesNoInstallationOrMediaServer(t *testing.T) {
	if f, err := NewFinder(nil); f != nil || !errors.Is(err, ErrInvalid) {
		t.Errorf("no database: %v, %v", f, err)
	}
	for name, c := range map[string]struct {
		provider, prefix string
		limit            int
	}{
		"no provider":         {"", "rbt-test-", 1},
		"a long provider":     {strings.Repeat("p", 65), "rbt-test-", 1},
		"no prefix":           {"asterisk", "", 1},
		"no calls":            {"asterisk", "rbt-test-", 0},
		"a negative limit":    {"asterisk", "rbt-test-", -1},
		"more than the limit": {"asterisk", "rbt-test-", MostStranded + 1},
	} {
		if keys, err := new(Finder).Stranded(t.Context(), c.provider, c.prefix, c.limit); keys != nil || !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, %v, want ErrInvalid", name, keys, err)
		}
	}
}

// The store has no database here, too.
func TestAPauseThatTheTablesWouldRefuseIsInvalid(t *testing.T) {
	s := &Store{timing: testTiming, now: time.Now}
	own := Ownership{Key: testKey, Owner: "me", Epoch: 1}
	noCall := own
	noCall.Key.Generation = 0
	for name, c := range map[string]struct {
		own         Ownership
		first, most time.Duration
	}{
		"no generation":              {noCall, time.Second, time.Second},
		"no first pause":             {own, 0, time.Second},
		"a negative first pause":     {own, -time.Second, time.Second},
		"less than the clock counts": {own, time.Microsecond - 1, time.Second},
		"the first is the longest":   {own, 2 * time.Second, time.Second},
		"more than an hour":          {own, time.Second, time.Hour + 1},
	} {
		for op, err := range map[string]error{
			"start a check": s.StartCheck(t.Context(), c.own, c.first, c.most),
			"postpone":      s.Postpone(t.Context(), c.own, c.first, c.most),
		} {
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("%s, %s: %v, want ErrInvalid", op, name, err)
			}
		}
	}
}

func TestTheLongestWaitCoversTheLeaseAndTheCommand(t *testing.T) {
	for want, timing := range map[time.Duration]Timing{
		11 * time.Second: {Lease: 6 * time.Second, Command: 5 * time.Second, Settle: 5 * time.Second},
		12 * time.Second: {Lease: 6 * time.Second, Command: 7 * time.Second, Settle: 5 * time.Second},
	} {
		if got := (&Store{timing: timing}).LongestWait(); got != want {
			t.Errorf("%+v: %v, want %v", timing, got, want)
		}
	}
}
