// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

func TestTheModelUserPlaysTheResolvedPersonaOrElseTheInlineOne(t *testing.T) {
	f := &fakeUserModel{}
	temperature, seed := 0.0, int64(1)
	factory, err := modelUsers(context.Background(), f.config("robotelos test run"),
		trials.UserModel{Model: "m", URL: userAddress, Temperature: &temperature, Seed: &seed}, "")
	if err != nil {
		t.Fatal(err)
	}
	s := evals.Spec{ID: "a", Persona: evals.Persona{Name: "P", Tone: "Direct"}, User: &evals.UserBlock{
		Mode: evals.UserModel, Facts: []evals.UserFact{{ID: "party", About: "how many", Value: "4"}},
	}}
	for _, p := range []*controlplanev1.PersonaSpec{{Name: "R", Tone: "Polite"}, nil} {
		if _, _, _, err := factory(1)(s, p).Next(context.Background(), evals.View{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.systems) != 2 || !strings.Contains(f.systems[0], "Tone: Polite") || strings.Contains(f.systems[0], "Tone: Direct") || !strings.Contains(f.systems[1], "Tone: Direct") {
		t.Fatalf("%q", f.systems)
	}
}
