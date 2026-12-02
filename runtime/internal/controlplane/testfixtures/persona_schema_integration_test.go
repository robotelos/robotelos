//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package testfixtures_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/audit"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/testfixtures"
)

func personaAudit(t *testing.T, f *fixture, id string) []string {
	t.Helper()
	events, _, err := f.audit.List(f.env.Ctx(), f.owner, audit.Filter{ResourceType: "persona", ResourceID: id})
	if err != nil {
		t.Fatal(err)
	}
	return actions(events)
}

func TestPersonaSaveWithoutAChangeCreatesNoVersionAndNoAudit(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	spec := personaSpec("unchanged caller")
	spec.BehaviorModifiers = nil
	created, err := f.svc.CreatePersona(ctx, f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	// Empty scope and language keep the stored value, and an empty list equals no list.
	same := spec
	same.BehaviorModifiers = []string{}
	for name, opts := range map[string][]testfixtures.Option{
		"on the current version": {testfixtures.ExpectVersion(1)},
		// A retry names the version it was built on, which the first attempt may have left behind.
		"on a stale version": {testfixtures.ExpectVersion(7)},
		"forced":             {testfixtures.Force()},
	} {
		got, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, same, opts...)
		if err != nil || got.Version != 1 || !got.UpdatedAt.Equal(created.UpdatedAt) {
			t.Fatalf("%s: unchanged save = %+v, %v; want version 1 untouched", name, got, err)
		}
	}
	if got := personaAudit(t, f, created.ID); len(got) != 1 || got[0] != "persona.create" {
		t.Fatalf("audit after unchanged saves = %v, want only persona.create", got)
	}
	changed := same
	changed.Description = "now different"
	got, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, changed, testfixtures.ExpectVersion(1))
	if err != nil || got.Version != 2 {
		t.Fatalf("changed save = %+v, %v", got, err)
	}
	if got := personaAudit(t, f, created.ID); len(got) != 2 {
		t.Fatalf("audit after a changed save = %v, want two entries", got)
	}
	if _, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, spec, testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale change = %v, want conflict", err)
	}
}

func TestPersonaUpdateReplacesTheSpecButKeepsScopeAndLanguage(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	spec := personaSpec("German caller")
	spec.Language, spec.Scope, spec.Description = "German", "personal", "calls about bills"
	created, err := f.svc.CreatePersona(ctx, f.developer, spec)
	if err != nil {
		t.Fatalf("create a German persona: %v", err)
	}
	if created.Language != "German" {
		t.Fatalf("language = %q, want German", created.Language)
	}
	got, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, testfixtures.PersonaSpec{Name: "German caller"}, testfixtures.ExpectVersion(1))
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 || got.Language != "German" || got.Scope != "personal" || got.Tone != "" || got.KnowledgeLevel != "" || got.EmotionalState != "" || got.Description != "" || len(got.BehaviorModifiers) != 0 {
		t.Fatalf("empty fields must clear, scope and language stay: %+v", got)
	}
	unspecified, err := f.svc.CreatePersona(ctx, f.developer, testfixtures.PersonaSpec{Name: "unspecified caller"})
	if err != nil || unspecified.Language != "English" || unspecified.Tone != "" {
		t.Fatalf("create with only a name = %+v, %v", unspecified, err)
	}
	french := testfixtures.PersonaSpec{Name: "French caller", Language: "French"}
	if _, err := f.svc.CreatePersona(ctx, f.developer, french); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("French = %v, want invalid argument", err)
	}
}

func TestPersonaTraitsAndSpeechAreStoredCopiedAndCleared(t *testing.T) {
	f := newFixture(t)
	ctx := f.env.Ctx()
	spec := personaSpec("hesitant caller")
	spec.Traits = []string{"hard of hearing", "in a hurry"}
	spec.Speech = testfixtures.PersonaSpeech{Style: "hesitant-l2-de", Fillers: []string{"äh", "also"}, SelfCorrections: []string{"nein, warte"}, PauseMS: 400, Rate: 0.25}
	created, err := f.svc.CreatePersona(ctx, f.developer, spec)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := f.svc.GetPersona(ctx, f.developer, created.ID)
	if err != nil || !reflect.DeepEqual(stored.Traits, spec.Traits) || !reflect.DeepEqual(stored.Speech, spec.Speech) {
		t.Fatalf("stored traits and speech = %+v, %v", stored, err)
	}
	if got, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, spec, testfixtures.ExpectVersion(1)); err != nil || got.Version != 1 {
		t.Fatalf("unchanged traits and speech = %+v, %v", got, err)
	}
	var jsonb string
	if err := f.env.Admin.QueryRow(ctx, `SELECT speech::text FROM personas WHERE id=$1`, created.ID).Scan(&jsonb); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"style"`, `"fillers"`, `"self_corrections"`, `"pause_ms"`, `"rate"`} {
		if !strings.Contains(jsonb, key) {
			t.Fatalf("speech jsonb %s lacks the key %s", jsonb, key)
		}
	}
	duplicate, err := f.svc.DuplicatePersona(ctx, f.developer, created.ID)
	if err != nil || !reflect.DeepEqual(duplicate.Traits, spec.Traits) || !reflect.DeepEqual(duplicate.Speech, spec.Speech) {
		t.Fatalf("duplicate = %+v, %v", duplicate, err)
	}
	// A change inside the speech block is a change.
	spec.Speech.Rate = 0.5
	changed, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, spec, testfixtures.ExpectVersion(1))
	if err != nil || changed.Version != 2 || changed.Speech.Rate != 0.5 {
		t.Fatalf("changed speech = %+v, %v", changed, err)
	}
	spec.Traits, spec.Speech = nil, testfixtures.PersonaSpeech{Fillers: []string{}}
	cleared, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, spec, testfixtures.ExpectVersion(2))
	if err != nil || cleared.Version != 3 || len(cleared.Traits) != 0 || !reflect.DeepEqual(cleared.Speech, testfixtures.PersonaSpeech{}) {
		t.Fatalf("cleared = %+v, %v", cleared, err)
	}
	if err := f.env.Admin.QueryRow(ctx, `SELECT speech::text FROM personas WHERE id=$1`, created.ID).Scan(&jsonb); err != nil || jsonb != "{}" {
		t.Fatalf("unset speech is stored as %q, %v; want {}", jsonb, err)
	}
	// No speech and an empty speech are the same persona.
	spec.Speech = testfixtures.PersonaSpeech{SelfCorrections: []string{}}
	spec.Traits = []string{}
	if got, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, spec, testfixtures.ExpectVersion(3)); err != nil || got.Version != 3 {
		t.Fatalf("empty equals unset: %+v, %v", got, err)
	}
	invalid := spec
	invalid.Speech.Rate = 1.5
	if _, err := f.svc.UpdatePersona(ctx, f.developer, created.ID, invalid, testfixtures.ExpectVersion(1)); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("an invalid spec on a stale version = %v, want invalid argument before the version check", err)
	}
}
