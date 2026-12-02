//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voicecatalog_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/voicecatalog"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

const adminID = "00000000-0000-0000-0000-00000000ad01"

func TestAdminCurationAndSelectableRead(t *testing.T) {
	s := stack.New(t)
	svc, err := voicecatalog.New(s.Env.App, s.Env.Control, func(id string) bool { return id == adminID }, "")
	if err != nil {
		t.Fatal(err)
	}
	voiceID := "00000000-0000-0000-0000-00000000c001"
	s.Env.Exec(`INSERT INTO voice_catalog (id, provider, provider_voice_id, display_name, languages, labels)
		VALUES ($1, 'elevenlabs', 'voice-pl', 'Polish voice', ARRAY['pl'], '{"accent":"standard"}')`, voiceID)
	otherID := "00000000-0000-0000-0000-00000000c002"
	s.Env.Exec(`INSERT INTO voice_catalog (id, provider, provider_voice_id, display_name, languages, is_curated)
		VALUES ($1, 'elevenlabs', 'voice-de', 'German voice', ARRAY['de'], true)`, otherID)

	tenant := s.Env.NewAccount()
	other := voicecatalog.Admin{UserID: tenant.Owner.ID}
	if _, _, err := svc.ListAll(s.Env.Ctx(), other); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("non-admin catalog read = %v, want forbidden", err)
	}
	if _, err := svc.SetCurated(s.Env.Ctx(), other, []string{voiceID}, true); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("non-admin curation = %v, want forbidden", err)
	}

	actor := core.Actor{UserID: tenant.Owner.ID, AccountID: tenant.ID}
	selected, err := svc.ListSelectable(s.Env.Ctx(), actor, "de-AT")
	if err != nil || len(selected) != 1 || selected[0].ID != otherID {
		t.Fatalf("German selectable voices = %+v, %v", selected, err)
	}
	updated, err := svc.SetCurated(s.Env.Ctx(), voicecatalog.Admin{UserID: adminID}, []string{voiceID}, true)
	if err != nil || updated != 1 {
		t.Fatalf("curate voice = %d, %v", updated, err)
	}
	selected, err = svc.ListSelectable(s.Env.Ctx(), actor, "pl")
	if err != nil || len(selected) != 1 || selected[0].ID != voiceID || selected[0].Labels["accent"] != "standard" {
		t.Fatalf("Polish selectable voices = %+v, %v", selected, err)
	}
	if n := s.Env.Count(`SELECT count(*) FROM audit_events WHERE action = 'voice_catalog.curate' AND actor_user_id = $1`, adminID); n != 1 {
		t.Fatalf("curation audit count = %d, want one", n)
	}
	if n := s.Env.Count(`SELECT count(*) FROM voice_catalog WHERE id = $1`, voiceID); n != 1 {
		t.Fatalf("curation deleted a voice, row count = %d", n)
	}
	if _, err := svc.ListSelectable(s.Env.Ctx(), core.Actor{UserID: tenant.Owner.ID, AccountID: "00000000-0000-0000-0000-0000000000ff"}, "pl"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("selectable read outside the caller's account = %v, want forbidden", err)
	}
}

func TestSyncPreservesCurationAndDoesNotWithdrawOnFailure(t *testing.T) {
	s := stack.New(t)
	voiceID := "00000000-0000-0000-0000-00000000c101"
	missingID := "00000000-0000-0000-0000-00000000c102"
	s.Env.Exec(`INSERT INTO voice_catalog (id, provider, provider_voice_id, display_name, is_curated)
		VALUES ($1, 'elevenlabs', 'existing', 'Old name', true), ($2, 'elevenlabs', 'missing', 'Missing voice', true)`, voiceID, missingID)

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"voices":[{"voice_id":"existing","name":"Updated name","verified_languages":[{"language":"de"}],"labels":{"accent":"standard"}},{"voice_id":"new","name":"New voice"}]}`))
	}))
	defer provider.Close()
	svc, err := voicecatalog.New(s.Env.App, s.Env.Control, func(id string) bool { return id == adminID }, provider.URL)
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.SyncElevenLabs(s.Env.Ctx(), voicecatalog.Admin{UserID: adminID})
	if err != nil || result.Seen != 2 || result.Upserted != 2 || result.Withdrawn != 1 {
		t.Fatalf("sync result = %+v, %v", result, err)
	}
	if !platformtest.Value[bool](s.Env, `SELECT is_curated FROM voice_catalog WHERE id = $1`, voiceID) {
		t.Fatal("sync changed the human curation decision")
	}
	if platformtest.Value[bool](s.Env, `SELECT is_available FROM voice_catalog WHERE id = $1`, missingID) {
		t.Fatal("complete listing did not mark a missing voice unavailable")
	}

	failed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
	}))
	defer failed.Close()
	failedSvc, err := voicecatalog.New(s.Env.App, s.Env.Control, func(id string) bool { return id == adminID }, failed.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failedSvc.SyncElevenLabs(s.Env.Ctx(), voicecatalog.Admin{UserID: adminID}); err == nil {
		t.Fatal("provider failure returned success")
	}
	if !platformtest.Value[bool](s.Env, `SELECT is_available FROM voice_catalog WHERE id = $1`, voiceID) {
		t.Fatal("failed listing withdrew an existing voice")
	}
}

// A failed listing is returned as a sentence an administrator can act on: the URL that was called and the provider's
// own code, never its body, and the audit trail names the class of the failure.
func TestAFailedSyncExplainsTheFailureAndLeavesTheCatalogAlone(t *testing.T) {
	s := stack.New(t)
	voiceID := "00000000-0000-0000-0000-00000000c201"
	s.Env.Exec(`INSERT INTO voice_catalog (id, provider, provider_voice_id, display_name, is_curated)
		VALUES ($1, 'elevenlabs', 'existing', 'Old name', true)`, voiceID)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":{"status":"missing_permissions","message":"secret detail"}}`))
	}))
	defer provider.Close()
	svc, err := voicecatalog.New(s.Env.App, s.Env.Control, func(id string) bool { return id == adminID }, provider.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.SyncElevenLabs(s.Env.Ctx(), voicecatalog.Admin{UserID: adminID})
	if !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a refused listing = %v, want a failed precondition", err)
	}
	for _, want := range []string{svc.Endpoint(), "missing_permissions", "scopes"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message %q lacks %q", err.Error(), want)
		}
	}
	if strings.Contains(err.Error(), "secret detail") {
		t.Error("the provider's response body reached the message")
	}
	if got := platformtest.Value[string](s.Env, `SELECT detail->>'reason' FROM audit_events WHERE action = 'voice_catalog.sync_failed' AND actor_user_id = $1`, adminID); got != "permissions" {
		t.Fatalf("audited reason = %q, want permissions", got)
	}
	if !platformtest.Value[bool](s.Env, `SELECT is_available FROM voice_catalog WHERE id = $1`, voiceID) {
		t.Fatal("a failed listing changed the catalog")
	}
}

// partialProvider lists one voice and says its listing does not cover the rows of the provider.
type partialProvider struct{}

func (partialProvider) Name() string     { return "elevenlabs" }
func (partialProvider) Endpoint() string { return "https://partial.example.test/v1/voices" }
func (partialProvider) Coverage() string { return "partial" }
func (partialProvider) ListVoices(context.Context) ([]voicecatalog.ProviderVoice, error) {
	return []voicecatalog.ProviderVoice{{ID: "listed", Name: "Listed"}}, nil
}

// Withdrawal is inferred from absence, so a partial listing never withdraws the rows it does not name.
func TestAPartialListingNeverWithdrawsAVoice(t *testing.T) {
	s := stack.New(t)
	missingID := "00000000-0000-0000-0000-00000000c301"
	s.Env.Exec(`INSERT INTO voice_catalog (id, provider, provider_voice_id, display_name, is_curated)
		VALUES ($1, 'elevenlabs', 'not-listed', 'Not listed', true)`, missingID)
	svc, err := voicecatalog.New(s.Env.App, s.Env.Control, func(id string) bool { return id == adminID }, "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.SyncProvider(s.Env.Ctx(), voicecatalog.Admin{UserID: adminID}, partialProvider{})
	if err != nil || result.Upserted != 1 || result.Withdrawn != 0 || result.Coverage != "partial" {
		t.Fatalf("partial sync = %+v, %v", result, err)
	}
	if !platformtest.Value[bool](s.Env, `SELECT is_available FROM voice_catalog WHERE id = $1`, missingID) {
		t.Fatal("a partial listing withdrew a voice it did not name")
	}
}
