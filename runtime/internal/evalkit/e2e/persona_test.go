// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// castChannel keeps how the persona was cast on the call.
type castChannel struct {
	*speechChannel
	casts []e2e.Cast
}

func (c *castChannel) Open(ctx context.Context, id string, who e2e.Cast) (e2e.UserSide, error) {
	c.casts = append(c.casts, who)
	return c.speechChannel.Open(ctx, id, who)
}

func casting(t *testing.T, tg e2e.Target) *castChannel {
	t.Helper()
	return &castChannel{speechChannel: &speechChannel{t: t, tg: tg, recognize: func(s string) string { return s }}}
}

func personaSpec(id string) evals.Spec {
	s := spec(id, "please book one quiet table near the window for our small family dinner")
	s.Persona = evals.Persona{Name: "inline", TTSVoice: "inline-voice", SpokenLanguage: "en"}
	return s
}

func TestTheResolvedPersonaIsResolvedOnceAndUsedEverywhere(t *testing.T) {
	tg := target(t)
	s := personaSpec("persona-voice")
	s.PersonaRef = "p.json"
	p := &controlplanev1.PersonaSpec{Name: "Hesitant", TtsVoice: "other-voice", Speech: &controlplanev1.PersonaSpeech{Fillers: []string{"um"}}}
	resolved, made := 0, []*controlplanev1.PersonaSpec{}
	ch := casting(t, tg)
	o := fast
	o.Channel = ch
	o.Persona = func(evals.Spec) (*controlplanev1.PersonaSpec, error) { resolved++; return p, nil }
	o.SimulatedUser = func(_ evals.Spec, got *controlplanev1.PersonaSpec) evals.SimulatedUser {
		made = append(made, got)
		return nil
	}
	run := runOneChecked(t, tg, s, o)
	if run.Error != "" || resolved != 1 || len(made) != 1 || made[0] != p {
		t.Fatalf("%q: resolved %d times, factory got %v", run.Error, resolved, made)
	}
	// The persona replaces the inline one as a whole: no spoken language is left over.
	if len(ch.casts) != 1 || ch.casts[0] != (e2e.Cast{Voice: "other-voice"}) {
		t.Errorf("cast %+v", ch.casts)
	}
	if said := userSaid(run); len(said) != 1 || !strings.Contains(said[0], " um ") {
		t.Errorf("said %q", said)
	}
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if run.Persona == nil || *run.Persona != (e2e.PersonaRef{Name: "Hesitant", Digest: hex.EncodeToString(sum[:])}) {
		t.Errorf("persona %+v", run.Persona)
	}
}

func TestWithoutAResolvedPersonaTheRunIsAsBefore(t *testing.T) {
	tg := target(t)
	s := personaSpec("persona-none")
	for name, resolver := range map[string]func(evals.Spec) (*controlplanev1.PersonaSpec, error){
		"no resolver": nil,
		"nil result":  func(evals.Spec) (*controlplanev1.PersonaSpec, error) { return nil, nil },
	} {
		ch := casting(t, tg)
		o := fast
		o.Channel, o.Persona = ch, resolver
		run := runOneChecked(t, tg, s, o)
		raw, err := json.Marshal(run)
		if err != nil {
			t.Fatal(err)
		}
		if run.Error != "" || run.Persona != nil || strings.Contains(string(raw), `"persona"`) {
			t.Errorf("%s: %s", name, raw)
		}
		if said := userSaid(run); len(said) != 1 || said[0] != s.Start.Say || len(ch.casts) != 1 || ch.casts[0] != (e2e.Cast{Voice: "inline-voice", Language: "en"}) {
			t.Errorf("%s: said %q, cast %+v", name, said, ch.casts)
		}
	}
}

func TestAPersonaRefThatIsNotResolvedStopsTheRunBeforeAnyContact(t *testing.T) {
	s := personaSpec("persona-missing")
	s.PersonaRef = "p.json"
	for name, c := range map[string]struct {
		resolver func(evals.Spec) (*controlplanev1.PersonaSpec, error)
		verdict  evals.Verdict
		want     string
	}{
		"no resolver": {nil, evals.VerdictUnrunnable, `persona_ref "p.json"`},
		"nil result":  {func(evals.Spec) (*controlplanev1.PersonaSpec, error) { return nil, nil }, evals.VerdictUnrunnable, `persona_ref "p.json"`},
		"error": {
			func(evals.Spec) (*controlplanev1.PersonaSpec, error) { return nil, errors.New("broken file") },
			evals.VerdictTechnicalError, "broken file",
		},
	} {
		o := fast
		o.Persona = c.resolver
		// The address answers nothing: a contact would end in another error.
		run := runOneChecked(t, e2e.Target{URL: "ws://127.0.0.1:1", Token: "t", Agent: "mock"}, s, o)
		if run.Verdict != c.verdict || !strings.Contains(run.Error, c.want) || strings.Contains(run.Error, "connect") || run.Persona != nil {
			t.Errorf("%s: %v %q", name, run.Verdict, run.Error)
		}
	}
}

func TestReportsOfDifferentPersonasAreNotCompared(t *testing.T) {
	report := func(digest string) e2e.Report {
		run := e2e.RunResult{Verdict: evals.VerdictPass}
		if digest != "" {
			run.Persona = &e2e.PersonaRef{Name: "P", Digest: digest}
		}
		return e2e.Report{K: 1, Specs: []e2e.SpecResult{{ID: "a", Runs: []e2e.RunResult{run}}}}
	}
	for _, c := range []struct{ base, cur string }{{"d1", "d2"}, {"", "d1"}, {"d1", ""}} {
		got := e2e.Compare(report(c.base), report(c.cur), e2e.Tolerance{Failed: 9, Errors: 9})
		if len(got) != 1 || !strings.Contains(got[0], "persona") {
			t.Errorf("%q against %q: %q", c.base, c.cur, got)
		}
	}
	for _, d := range []string{"", "d1"} {
		if got := e2e.Compare(report(d), report(d), e2e.Tolerance{}); got != nil {
			t.Errorf("%q: %q", d, got)
		}
	}

	// A run refused before it starts records its persona too: with the same persona it is compared, with another one refused.
	tg := target(t)
	ran := func(name string, unrunnable bool) e2e.Report {
		s := personaSpec("refused")
		s.Success = []evals.Criterion{{Kind: evals.CritMinAgentMessages, N: 1}}
		if unrunnable {
			s.Fixtures = []evals.Fixture{{}} // the run has no Seeder
		}
		o := fast
		o.Persona = func(evals.Spec) (*controlplanev1.PersonaSpec, error) {
			return &controlplanev1.PersonaSpec{Name: name}, nil
		}
		run := e2e.RunOne(t.Context(), tg, s, o)
		if want := map[bool]evals.Verdict{false: evals.VerdictPass, true: evals.VerdictUnrunnable}[unrunnable]; run.Verdict != want || run.Persona == nil || run.Persona.Name != name {
			t.Errorf("unrunnable %v: verdict %s, persona %+v, %s", unrunnable, run.Verdict, run.Persona, run.Error)
		}
		return e2e.BuildReport(tg, o, []e2e.SpecResult{{ID: s.ID, Runs: []e2e.RunResult{run}}})
	}
	passed, refused := ran("P", false), ran("P", true)
	if got := e2e.Compare(refused, passed, e2e.Tolerance{}); got != nil {
		t.Errorf("unrunnable to pass: %q", got)
	}
	if got := e2e.Compare(passed, refused, e2e.Tolerance{}); len(got) == 0 || strings.Contains(strings.Join(got, "\n"), "persona") {
		t.Errorf("pass to unrunnable: %q", got)
	}
	for _, other := range []e2e.Report{ran("Q", false), ran("Q", true)} {
		if got := e2e.Compare(refused, other, e2e.Tolerance{Failed: 9, Errors: 9, Unrunnable: 9}); len(got) != 1 || !strings.Contains(got[0], "persona") {
			t.Errorf("another persona: %q", got)
		}
	}
}
