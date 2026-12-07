// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// The window is judged on the full path: the provider's record is read before and after the run, and only new effects count.
func TestARunJudgesTheEffectWindowAgainstTheProvidersRecord(t *testing.T) {
	one := 1
	for name, tc := range map[string]struct {
		created int
		pass    bool
	}{"two new effects break max 1": {2, false}, "one new effect keeps max 1": {1, true}} {
		t.Run(name, func(t *testing.T) {
			var reads atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if reads.Add(1) == 1 { // the read before the run
					_, _ = w.Write([]byte(`[]`))
					return
				}
				var list []string
				for i := range tc.created {
					list = append(list, fmt.Sprintf(`{"capability":"restaurant.reserve","idempotency_key":"k%d","input":{}}`, i))
				}
				_, _ = w.Write([]byte("[" + strings.Join(list, ",") + "]"))
			}))
			defer srv.Close()
			tg := target(t)
			tg.EffectURL = srv.URL
			s := spec("window", "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
			s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Max: &one}}
			o := fast
			o.EffectSettle = 20 * time.Millisecond
			run := runChecked(t, tg, []evals.Spec{s}, o).Specs[0].Runs[0]
			if run.Pass != tc.pass {
				t.Fatalf("pass = %v, want %v: %+v", run.Pass, tc.pass, run)
			}
			if tc.pass {
				return
			}
			for _, f := range run.Findings {
				if f.Criterion.Kind == "provider_effect" && !f.Pass && strings.Contains(f.Detail, "stored 2 new restaurant.reserve effect(s), want at most 1") {
					return
				}
			}
			t.Errorf("no finding names the bound: %+v", run.Findings)
		})
	}
}

// Runs that can run at the same time do: with Parallel set, the runs of all specs are under way together (here the provider holds each run's first
// read until all four have arrived, which a runner that runs one after the other never reaches), and each run is judged by its own effects only.
func TestRunsAreDrivenInParallelWhenAskedAndStayInTheOrderOfTheSpecs(t *testing.T) {
	const runs = 4
	var arrived, peak atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n := arrived.Add(1); n <= runs {
			if n == runs {
				peak.Store(n)
				close(release)
			}
			select {
			case <-release:
			case <-time.After(3 * time.Second):
			}
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	tg := target(t)
	tg.EffectURL = srv.URL
	var specs []evals.Spec
	for i := range runs {
		s := spec(fmt.Sprintf("p%d", i), "hello", evals.Criterion{Kind: evals.CritMinAgentMessages, N: 1})
		zero := 0
		s.ExpectedEffects = []evals.EffectExpectation{{Capability: "restaurant.reserve", Max: &zero}}
		specs = append(specs, s)
	}
	o := fast
	o.EffectSettle = 20 * time.Millisecond
	o.Parallel = runs
	r := runChecked(t, tg, specs, o)
	if peak.Load() != runs {
		t.Fatalf("only %d of %d runs were under way together", peak.Load(), runs)
	}
	for i, s := range r.Specs {
		if s.ID != fmt.Sprintf("p%d", i) || len(s.Runs) != 1 || !s.Runs[0].Pass {
			t.Errorf("spec %d: %+v", i, s)
		}
	}
}
