// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package roles

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var spec = Spec{Var: "ROBOTELOS_X_ROLES", Known: []string{"alpha", "beta"}, Default: "beta"}

func TestParse(t *testing.T) {
	for in, want := range map[string][]string{
		"":              {"beta"}, // the default when nothing is said
		"   ":           {"beta"},
		"alpha":         {"alpha"},
		"beta":          {"beta"},
		"alpha,beta":    {"alpha", "beta"},
		" Beta , ALPHA": {"beta", "alpha"},
	} {
		got, err := spec.Parse(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Parse(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
}

func TestParseRefusesWhatItDoesNotUnderstand(t *testing.T) {
	for _, in := range []string{"worker", "alpha,worker", "alpha,alpha", "alpha,,beta", ",", "alpha,"} {
		if _, err := spec.Parse(in); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_X_ROLES") {
			t.Errorf("Parse(%q): %v, want an error naming ROBOTELOS_X_ROLES", in, err)
		}
	}
	for _, in := range []string{"alpha,,beta", ",", "alpha,"} {
		if _, err := spec.Parse(in); err == nil || !strings.Contains(err.Error(), "empty entry") {
			t.Errorf("Parse(%q): %v, want the empty entry named", in, err)
		}
	}
	if _, err := spec.Parse("alpha,alpha"); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("a repeated role must be named: %v", err)
	}
	if _, err := spec.Parse("worker"); err == nil || !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "beta") {
		t.Errorf("the error must list the valid roles: %v", err)
	}
}

func blocking(name string, stopped *atomic.Bool) Role {
	return Role{Name: name, Run: func(ctx context.Context) error {
		<-ctx.Done()
		if stopped != nil {
			stopped.Store(true)
		}
		return nil
	}}
}

func within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatal("did not finish in time")
	}
}

func TestRunStopsEveryRoleWhenTheContextEnds(t *testing.T) {
	var a, b atomic.Bool
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- Run(ctx, []Role{blocking("alpha", &a), blocking("beta", &b)}) }()
	time.Sleep(20 * time.Millisecond) // both are up and waiting
	if a.Load() || b.Load() {
		t.Fatal("a role stopped before the context ended")
	}
	cancel()
	within(t, 5*time.Second, func() {
		if err := <-errc; err != nil {
			t.Errorf("a clean stop returned %v", err)
		}
	})
	if !a.Load() || !b.Load() {
		t.Fatalf("not every role was stopped and waited for: alpha %v beta %v", a.Load(), b.Load())
	}
}

func TestRunStopsTheOthersWhenOneFails(t *testing.T) {
	var other atomic.Bool
	boom := errors.New("boom")
	failing := Role{Name: "beta", Run: func(context.Context) error { return boom }}
	within(t, 5*time.Second, func() {
		err := Run(t.Context(), []Role{blocking("alpha", &other), failing})
		if !errors.Is(err, boom) || !strings.Contains(err.Error(), "beta") {
			t.Errorf("got %v, want the error of the beta role", err)
		}
	})
	if !other.Load() {
		t.Fatal("the other role was not stopped before Run returned")
	}
}

func TestRunTreatsAnEarlyReturnAsAFault(t *testing.T) {
	var other atomic.Bool
	quits := Role{Name: "alpha", Run: func(context.Context) error { return nil }}
	within(t, 5*time.Second, func() {
		err := Run(t.Context(), []Role{quits, blocking("beta", &other)})
		if err == nil || !strings.Contains(err.Error(), "alpha") || !strings.Contains(err.Error(), "exited") {
			t.Errorf("got %v, want an error saying the alpha role exited", err)
		}
	})
	if !other.Load() {
		t.Fatal("the other role was left running")
	}
}

func TestRunNeedsARole(t *testing.T) {
	if err := Run(t.Context(), nil); err == nil {
		t.Fatal("running nothing must be an error")
	}
}
