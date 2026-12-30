// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagegate

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/usage"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTable(t *testing.T, maxAge time.Duration) (*Table, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	tb := New(maxAge)
	tb.now = c.now
	tb.born = c.t
	return tb, c
}

func admit(tb *Table, account, member string) error {
	return tb.Admit(context.Background(), &usage.Origin{AccountID: account, MemberID: member})
}

func reason(t *testing.T, err error) string {
	t.Helper()
	var le *usage.LimitError
	if !errors.As(err, &le) {
		t.Fatalf("err = %v, want a limit error", err)
	}
	return le.Reason
}

func TestBeforeTheFirstStateTheGateCannotDecideAndSaysSoWithoutRefusing(t *testing.T) {
	tb, _ := newTable(t, time.Minute)
	err := admit(tb, "a1", "u1")
	if err == nil || errors.Is(err, usage.ErrLimitReached) {
		t.Fatalf("err = %v, want a plain error that is not a refusal (the caller fails open)", err)
	}
	if !errors.Is(err, ErrNoState) {
		t.Fatalf("err = %v, want ErrNoState", err)
	}
}

func TestAnAccountOfNoLimitIsAdmittedAndABlockedOneIsRefusedWithItsReason(t *testing.T) {
	tb, _ := newTable(t, time.Minute)
	tb.Replace(Limits{Accounts: map[string]AccountLimit{
		"suspended": {Reason: usage.ReasonSuspended},
		"used-up":   {Reason: usage.ReasonAllowance},
	}})
	if err := admit(tb, "free", "u1"); err != nil {
		t.Fatalf("an account without a limit: %v", err)
	}
	if got := reason(t, admit(tb, "suspended", "u1")); got != usage.ReasonSuspended {
		t.Errorf("reason = %q", got)
	}
	if got := reason(t, admit(tb, "used-up", "")); got != usage.ReasonAllowance {
		t.Errorf("reason = %q (an account limit applies even to a call with no member)", got)
	}
}

func TestOnlyTheExhaustedMembersAreRefused(t *testing.T) {
	tb, _ := newTable(t, time.Minute)
	tb.Replace(Limits{Accounts: map[string]AccountLimit{"a1": {BlockedMembers: []string{"u-over"}}}})
	if got := reason(t, admit(tb, "a1", "u-over")); got != usage.ReasonMemberBudget {
		t.Errorf("reason = %q", got)
	}
	if err := admit(tb, "a1", "u-fine"); err != nil {
		t.Errorf("another member: %v", err)
	}
	if err := admit(tb, "a1", ""); err != nil {
		t.Errorf("a call with no member is not a member's call: %v", err)
	}
	if err := admit(tb, "a2", "u-over"); err != nil {
		t.Errorf("the same member id in another account: %v", err)
	}
}

func TestTheAccountReasonWinsOverTheMemberReason(t *testing.T) {
	tb, _ := newTable(t, time.Minute)
	tb.Replace(Limits{Accounts: map[string]AccountLimit{"a1": {Reason: usage.ReasonSuspended, BlockedMembers: []string{"u1"}}}})
	if got := reason(t, admit(tb, "a1", "u1")); got != usage.ReasonSuspended {
		t.Errorf("reason = %q, want the account's", got)
	}
}

func TestReplaceSwapsTheWholeStateSoALiftedLimitIsLifted(t *testing.T) {
	tb, _ := newTable(t, time.Minute)
	tb.Replace(Limits{Accounts: map[string]AccountLimit{"a1": {Reason: usage.ReasonSuspended}}})
	if admit(tb, "a1", "") == nil {
		t.Fatal("not refused")
	}
	tb.Replace(Limits{})
	if err := admit(tb, "a1", ""); err != nil {
		t.Fatalf("a lifted limit still refuses: %v", err)
	}
}

// The bound on overshoot: a state older than maxAge is not trusted either way, so a stale refusal does not stay forever and a
// stale admission does not hide a new limit. The call runs and the caller counts it.
func TestAStateOlderThanTheBoundIsNotTrusted(t *testing.T) {
	tb, c := newTable(t, 5*time.Minute)
	tb.Replace(Limits{Accounts: map[string]AccountLimit{"a1": {Reason: usage.ReasonSuspended}}})
	c.t = c.t.Add(4*time.Minute + 59*time.Second)
	if admit(tb, "a1", "") == nil {
		t.Fatal("just inside the bound the state still holds")
	}
	c.t = c.t.Add(2 * time.Second)
	err := admit(tb, "a1", "")
	if !errors.Is(err, ErrStale) || errors.Is(err, usage.ErrLimitReached) {
		t.Fatalf("err = %v, want ErrStale and no refusal", err)
	}
	tb.Replace(Limits{Accounts: map[string]AccountLimit{"a1": {Reason: usage.ReasonSuspended}}})
	if admit(tb, "a1", "") == nil || errors.Is(admit(tb, "a1", ""), ErrStale) {
		t.Fatal("a fresh state holds again")
	}
}

func TestAnEmptyOriginIsAdmitted(t *testing.T) {
	tb, _ := newTable(t, time.Minute)
	tb.Replace(Limits{Accounts: map[string]AccountLimit{"": {Reason: usage.ReasonSuspended}}})
	if err := tb.Admit(context.Background(), nil); err != nil {
		t.Fatalf("no origin: %v", err)
	}
	if err := admit(tb, "", ""); err != nil {
		t.Fatalf("an origin with no account names nobody: %v", err)
	}
}

func TestReplaceCopiesWhatItIsGivenSoACallerCannotChangeItLater(t *testing.T) {
	tb, _ := newTable(t, time.Minute)
	in := Limits{Accounts: map[string]AccountLimit{"a1": {BlockedMembers: []string{"u1"}}}}
	tb.Replace(in)
	in.Accounts["a1"].BlockedMembers[0] = "u2"
	delete(in.Accounts, "a1")
	if got := reason(t, admit(tb, "a1", "u1")); got != usage.ReasonMemberBudget {
		t.Errorf("reason = %q", got)
	}
}

func TestConcurrentReplaceAndAdmitAreSafe(t *testing.T) {
	tb, _ := newTable(t, time.Hour)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 200 {
				tb.Replace(Limits{Accounts: map[string]AccountLimit{"a1": {BlockedMembers: []string{"u1"}}}})
			}
		}()
		go func() {
			defer wg.Done()
			for range 200 {
				_ = admit(tb, "a1", "u1")
				_ = i
			}
		}()
	}
	wg.Wait()
}

func TestTheAgeOfTheStateIsReportedForAlerting(t *testing.T) {
	tb, c := newTable(t, time.Minute)
	c.t = c.t.Add(30 * time.Second)
	if age, ok := tb.Age(); ok || age != 30*time.Second {
		t.Fatalf("before any state: age = %v, %v; want the time since start and false", age, ok)
	}
	tb.Replace(Limits{})
	c.t = c.t.Add(90 * time.Second)
	if age, ok := tb.Age(); !ok || age != 90*time.Second {
		t.Fatalf("age = %v, %v", age, ok)
	}
}

func TestAControlPlaneClockAheadOfTheGateNeverGivesANegativeAge(t *testing.T) {
	tb, c := newTable(t, time.Minute)
	tb.ReplaceAt(Limits{}, c.t.Add(time.Hour))
	if age, ok := tb.Age(); !ok || age != 0 {
		t.Fatalf("age = %v, %v; want 0", age, ok)
	}
}
