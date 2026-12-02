//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

const (
	voicePolish = "00000000-0000-0000-0000-00000000c901"
	voiceGerman = "00000000-0000-0000-0000-00000000c902"
)

func (a *api) seedVoices() {
	a.s.Env.Exec(`INSERT INTO voice_catalog (id, provider, provider_voice_id, display_name, languages) VALUES ($1, 'elevenlabs', 'voice-pl', 'Polish voice', ARRAY['pl'])`, voicePolish)
	a.s.Env.Exec(`INSERT INTO voice_catalog (id, provider, provider_voice_id, display_name, languages, is_curated) VALUES ($1, 'elevenlabs', 'voice-de', 'German voice', ARRAY['de'], true)`, voiceGerman)
}

// An administrator lists the whole catalog with the URL a sync calls, approves voices, and a member of an account then sees
// the approved ones for a language, and nothing of the others.
func TestTheVoiceCatalogOverTheAPIFromCurationToTheSelectableList(t *testing.T) {
	a := newAPI(t)
	a.seedVoices()
	acct, member := a.tn.Account.ID, a.tn.Developer.UserID

	all, err := a.voices.ListVoiceCatalog(as(platformAdmin), &controlplanev1.ListVoiceCatalogRequest{})
	if err != nil || len(all.GetVoices()) != 2 {
		t.Fatalf("ListVoiceCatalog = %+v, %v", all, err)
	}
	if !strings.HasSuffix(all.GetSyncEndpoint(), "/v1/voices") || !strings.HasPrefix(all.GetSyncEndpoint(), a.s.VoiceProvider.URL()) {
		t.Fatalf("sync endpoint = %q, want the URL of the provider with /v1/voices", all.GetSyncEndpoint())
	}

	selectable, err := a.voices.ListSelectableVoices(as(member), &controlplanev1.ListSelectableVoicesRequest{AccountId: acct, Language: "de-AT"})
	if err != nil || len(selectable.GetVoices()) != 1 || selectable.GetVoices()[0].GetId() != voiceGerman {
		t.Fatalf("selectable for de-AT = %+v, %v", selectable, err)
	}
	done, err := a.voices.SetVoiceCuration(as(platformAdmin), &controlplanev1.SetVoiceCurationRequest{VoiceIds: []string{voicePolish}, IsCurated: true})
	if err != nil || done.GetUpdated() != 1 {
		t.Fatalf("SetVoiceCuration = %+v, %v", done, err)
	}
	selectable, err = a.voices.ListSelectableVoices(as(member), &controlplanev1.ListSelectableVoicesRequest{AccountId: acct, Language: "pl"})
	if err != nil || len(selectable.GetVoices()) != 1 || selectable.GetVoices()[0].GetId() != voicePolish {
		t.Fatalf("selectable for pl after approval = %+v, %v", selectable, err)
	}
	if _, err := a.voices.ListSelectableVoices(as(member), &controlplanev1.ListSelectableVoicesRequest{AccountId: "00000000-0000-0000-0000-0000000000ff"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("selectable voices of an account the caller is not in: %v, want permission denied", err)
	}
}

// Everything of the catalog that is not the approved list belongs to the platform administrator.
func TestTheVoiceCatalogAdministrationIsRefusedToACallerWhoIsNotAnAdmin(t *testing.T) {
	a := newAPI(t)
	a.seedVoices()
	member := as(a.tn.Owner.UserID)
	if _, err := a.voices.ListVoiceCatalog(member, &controlplanev1.ListVoiceCatalogRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("list: %v, want permission denied", err)
	}
	if _, err := a.voices.SetVoiceCuration(member, &controlplanev1.SetVoiceCurationRequest{VoiceIds: []string{voicePolish}, IsCurated: true}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("curate: %v, want permission denied", err)
	}
	if _, err := a.voices.SyncVoiceCatalog(member, &controlplanev1.SyncVoiceCatalogRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("sync: %v, want permission denied", err)
	}
	if _, err := a.voices.ListVoiceCatalog(as(""), &controlplanev1.ListVoiceCatalogRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no caller: %v, want unauthenticated", err)
	}
	if n := a.s.Env.Count(`SELECT count(*) FROM voice_catalog WHERE is_curated`); n != 1 {
		t.Fatalf("a refused call changed the curation: %d approved voices, want the one seeded", n)
	}
}

// A sync reports what it did, and a refused listing is a failed precondition whose message names the URL and the code and
// carries nothing of the provider's body.
func TestASyncOverTheAPIReportsItsResultAndExplainsARefusal(t *testing.T) {
	a := newAPI(t)
	a.seedVoices()
	a.s.VoiceProvider.Respond(200, `{"voices":[{"voice_id":"voice-pl","name":"Renamed"},{"voice_id":"fresh","name":"Fresh"}]}`)
	got, err := a.voices.SyncVoiceCatalog(as(platformAdmin), &controlplanev1.SyncVoiceCatalogRequest{})
	if err != nil || got.GetProvider() != "elevenlabs" || got.GetSeen() != 2 || got.GetUpserted() != 2 || got.GetWithdrawn() != 1 || got.GetListingCoverage() != "complete" {
		t.Fatalf("SyncVoiceCatalog = %+v, %v", got, err)
	}

	a.s.VoiceProvider.Respond(401, `{"detail":{"status":"missing_permissions","message":"secret detail"}}`)
	_, err = a.voices.SyncVoiceCatalog(as(platformAdmin), &controlplanev1.SyncVoiceCatalogRequest{})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("a refused listing: %v, want failed precondition", err)
	}
	msg := status.Convert(err).Message()
	for _, want := range []string{a.s.VoiceProvider.URL(), "missing_permissions", "scopes"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "secret detail") {
		t.Error("the provider's body reached the message")
	}
}

// What a reader of the REST gateway sees: the paths of the pages, the body of the curation, a refusal as 403 and a failed
// sync as 400 with the sentence.
func TestTheVoiceCatalogRESTGatewayKeepsItsPaths(t *testing.T) {
	a := newAPI(t)
	a.seedVoices()
	acct, member := a.tn.Account.ID, a.tn.Developer.UserID

	if status, got := a.rest(t, "GET", "/api/v1/admin/voice-catalog", platformAdmin, nil); status != 200 || len(got["voices"].([]any)) != 2 || got["syncEndpoint"] == "" {
		t.Fatalf("GET catalog = %d %v", status, got)
	}
	if status, _ := a.rest(t, "GET", "/api/v1/admin/voice-catalog", member, nil); status != 403 {
		t.Fatalf("GET catalog as a member = %d, want 403", status)
	}
	if status, got := a.rest(t, "POST", "/api/v1/admin/voice-catalog:curate", platformAdmin, map[string]any{"voiceIds": []string{voicePolish}, "isCurated": true}); status != 200 || got["updated"] != float64(1) {
		t.Fatalf("POST :curate = %d %v", status, got)
	}
	if status, got := a.rest(t, "GET", "/api/v1/accounts/"+acct+"/voice-catalog/selectable?language=pl", member, nil); status != 200 || len(got["voices"].([]any)) != 1 {
		t.Fatalf("GET selectable = %d %v", status, got)
	}
	a.s.VoiceProvider.Respond(429, ``)
	if status, got := a.rest(t, "POST", "/api/v1/admin/voice-catalog:sync", platformAdmin, map[string]any{}); status != 400 || !strings.Contains(got["message"].(string), "rate-limited") {
		t.Fatalf("POST :sync with a limited provider = %d %v, want 400 with the sentence", status, got)
	}
}
