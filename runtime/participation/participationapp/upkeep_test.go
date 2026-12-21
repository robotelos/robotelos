// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// untilEnd is a part that runs until its context ends.
func untilEnd(ran *bool) func(context.Context) error {
	return func(ctx context.Context) error {
		*ran = true
		<-ctx.Done()
		return nil
	}
}

func TestTheUpkeepEndsWhenItsContextEndsAndEveryPartIsGone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a, b bool
		stopped := false
		u := &upkeep{
			parts: []part{{"sweep", untilEnd(&a)}, {"search", untilEnd(&b)}},
			watch: func() (func() error, error) { return func() error { stopped = true; return nil }, nil },
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- u.run(ctx) }()
		synctest.Wait()
		if !a || !b {
			t.Fatalf("started: sweep %v, search %v", a, b)
		}
		if stopped {
			t.Fatal("the gauges were unregistered while the parts run")
		}
		cancel()
		synctest.Wait()
		if err := <-done; err != nil || !stopped {
			t.Errorf("err = %v, gauges unregistered = %v", err, stopped)
		}
	})
}

func TestAPartThatEndsEarlyStopsTheOtherAndIsAnError(t *testing.T) {
	for name, early := range map[string]error{"without an error": nil, "with an error": errors.New("the database is gone")} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var other bool
				stopped := false
				u := &upkeep{
					parts: []part{{"sweep", func(context.Context) error { return early }}, {"search", untilEnd(&other)}},
					watch: func() (func() error, error) { return func() error { stopped = true; return nil }, nil },
				}
				err := u.run(t.Context())
				if err == nil || !stopped || !other {
					t.Fatalf("err = %v, gauges unregistered = %v, the other part ran = %v", err, stopped, other)
				}
				if early != nil && !errors.Is(err, early) {
					t.Errorf("err = %v does not wrap the cause", err)
				}
			})
		})
	}
}

func TestAFailureToWatchTheGaugesStartsNothing(t *testing.T) {
	var ran bool
	reason := errors.New("no meter")
	u := &upkeep{parts: []part{{"sweep", untilEnd(&ran)}}, watch: func() (func() error, error) { return nil, reason }}
	if err := u.run(t.Context()); !errors.Is(err, reason) || ran {
		t.Errorf("err = %v, a part ran = %v", err, ran)
	}
}

func TestTheErrorOfUnregisteringIsReported(t *testing.T) {
	reason := errors.New("unregister")
	u := &upkeep{
		parts: []part{{"sweep", func(ctx context.Context) error { <-ctx.Done(); return nil }}},
		watch: func() (func() error, error) { return func() error { return reason }, nil },
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := u.run(ctx); !errors.Is(err, reason) {
		t.Errorf("err = %v", err)
	}
}

func TestAnErrorAfterTheEndOfTheContextIsReported(t *testing.T) {
	reason := errors.New("close failed")
	u := &upkeep{parts: []part{{"sweep", func(ctx context.Context) error { <-ctx.Done(); return reason }}}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := u.run(ctx); !errors.Is(err, reason) {
		t.Errorf("err = %v", err)
	}
}
