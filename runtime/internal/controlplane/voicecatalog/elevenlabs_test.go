// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voicecatalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, status int, body string) *ElevenLabs {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("xi-api-key") != "" {
			t.Error("the public listing was asked for with a credential")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	p, err := NewElevenLabs(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTheEndpointIsTheURLTheListingCallsWithoutADoubledVersion(t *testing.T) {
	for in, want := range map[string]string{
		"": "https://api.elevenlabs.io/v1/voices",
		"https://api.eu.residency.elevenlabs.io/v1": "https://api.eu.residency.elevenlabs.io/v1/voices",
		"https://x.example.test/":                   "https://x.example.test/v1/voices",
	} {
		p, err := NewElevenLabs(in, nil)
		if err != nil || p.Endpoint() != want {
			t.Errorf("NewElevenLabs(%q) endpoint = %q, %v; want %q", in, p.Endpoint(), err, want)
		}
	}
	for _, bad := range []string{"ftp://x", "https://user:pw@x.example.test", "https://x.example.test?k=1", "not a url"} {
		if _, err := NewElevenLabs(bad, nil); err == nil {
			t.Errorf("NewElevenLabs(%q) accepted a base URL that is not an http(s) origin", bad)
		}
	}
}

func TestTheListingIsReadIntoVoicesWithTheirLanguages(t *testing.T) {
	p := serve(t, 200, `{"voices":[
		{"voice_id":" a ","name":" Anna ","preview_url":"https://p.example.test/a.mp3","labels":{"accent":"standard"},
		 "verified_languages":[{"language":"DE"},{"language":"de"}],"fine_tuning":{"language":"pl"}},
		{"voice_id":"b","labels":{"language":"hu"}},
		{"voice_id":"  "}]}`)
	voices, err := p.ListVoices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(voices) != 2 {
		t.Fatalf("voices = %+v, want the two with an id", voices)
	}
	a, b := voices[0], voices[1]
	if a.ID != "a" || a.Name != "Anna" || strings.Join(a.Languages, ",") != "de,pl" || a.PreviewURL == "" || a.Labels["accent"] != "standard" {
		t.Fatalf("first voice = %+v", a)
	}
	if b.Name != "b" || strings.Join(b.Languages, ",") != "hu" {
		t.Fatalf("a voice without a name shows its id, and a label language counts: %+v", b)
	}
	if p.Coverage() != "complete" || p.Name() != "elevenlabs" {
		t.Fatalf("coverage %q, name %q", p.Coverage(), p.Name())
	}
}

// 401 means two opposite things, and the remedy of each is at the other end of the system.
func TestAFailureIsClassifiedByStatusAndProviderCode(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		kind   FailureKind
		code   string
	}{
		{401, `{"detail":{"status":"invalid_api_key","message":"x"}}`, FailureAuth, "invalid_api_key"},
		{401, `{"detail":{"status":"missing_permissions"}}`, FailurePermissions, "missing_permissions"},
		{403, `{"detail":"forbidden"}`, FailureAuth, "forbidden"},
		{429, ``, FailureRateLimit, ""},
		{503, `not json`, FailureProvider, ""},
	} {
		_, err := serve(t, c.status, c.body).ListVoices(context.Background())
		var pe *ProviderError
		if !errors.As(err, &pe) || pe.Kind != c.kind || pe.Status != c.status || pe.Code != c.code {
			t.Errorf("status %d %q: error = %#v, want kind %s code %q", c.status, c.body, err, c.kind, c.code)
		}
	}
}

func TestAnUnreachableProviderIsNamedAsSuch(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	p, err := NewElevenLabs(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.ListVoices(context.Background())
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Kind != FailureUnreachable || pe.Status != 0 {
		t.Fatalf("error = %#v, want unreachable", err)
	}
}

// Every sentence names the endpoint; the two 401 kinds point to opposite remedies and quote the provider's code.
func TestEachFailureKindDescribesAnActableSentence(t *testing.T) {
	at := "https://api.example.test/v1/voices"
	for _, c := range []struct {
		err  ProviderError
		want []string
	}{
		{ProviderError{Kind: FailureAuth, Endpoint: at, Status: 401, Code: "invalid_api_key"}, []string{at, "invalid_api_key", "base URL", "region"}},
		{ProviderError{Kind: FailurePermissions, Endpoint: at, Status: 401, Code: "missing_permissions"}, []string{at, "missing_permissions", "scopes", "voice-read"}},
		{ProviderError{Kind: FailureRateLimit, Endpoint: at, Status: 429}, []string{at, "rate-limited", "Retry"}},
		{ProviderError{Kind: FailureUnreachable, Endpoint: at}, []string{at, "could not be reached"}},
		{ProviderError{Kind: FailureProvider, Endpoint: at, Status: 500}, []string{at, "500"}},
	} {
		got := c.err.Describe()
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", c.err.Kind, got, w)
			}
		}
	}
	if (&ProviderError{Kind: FailureAuth}).Describe() == (&ProviderError{Kind: FailurePermissions}).Describe() {
		t.Error("auth and permissions read the same")
	}
}
