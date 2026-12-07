// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func TestAUserSpecThatCannotBePlayedIsUnrunnableWithAHint(t *testing.T) {
	made := 0
	factory := func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser { made++; return nil }
	for name, c := range map[string]struct {
		mode    string
		factory func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser
		want    []string
	}{
		"model without a model": {evals.UserModel, nil, []string{"--user-model"}},
		"reactive":              {evals.UserReactive, nil, []string{"reactive user is not built", `"mode": "model"`}},
		"reactive with a model": {evals.UserReactive, factory, []string{"reactive user is not built", `"mode": "model"`}},
	} {
		t.Run(name, func(t *testing.T) {
			s := simulatedSpec("hint", 3, 10)
			s.User = &evals.UserBlock{Mode: c.mode}
			o := fast
			o.SimulatedUser = c.factory
			// The address answers nothing: an UNRUNNABLE verdict shows that it was not contacted.
			run := e2e.RunOne(t.Context(), e2e.Target{URL: "ws://127.0.0.1:1", Token: "t", Agent: "mock"}, s, o)
			if run.Verdict != evals.VerdictUnrunnable {
				t.Fatalf("%v %q", run.Verdict, run.Error)
			}
			for _, w := range c.want {
				if !strings.Contains(run.Error, w) {
					t.Errorf("%q does not say %q", run.Error, w)
				}
			}
		})
	}
	if made != 0 {
		t.Errorf("a user was made %d times for a run that cannot start", made)
	}
}

// A factory plays only the users it has: for nil the runner keeps its own scripted user, the one that is told the state of the system.
func TestAFactoryThatHasNoUserLeavesTheScript(t *testing.T) {
	ts, _ := growing(t, "goals", 1, 2)
	tg := target(t)
	tg.InspectURL = ts.URL
	o := fast
	o.SimulatedUser = func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser { return nil }
	run := runOneChecked(t, tg, stateBranchSpec(false), o)
	plain := runOneChecked(t, tg, stateBranchSpec(false), fast)
	if run.Verdict != plain.Verdict || run.Error != "" || strings.Join(userSaid(run), "|") != strings.Join(userSaid(plain), "|") {
		t.Fatalf("with factory %v %q %q, without %v %q", run.Verdict, run.Error, userSaid(run), plain.Verdict, userSaid(plain))
	}
}
