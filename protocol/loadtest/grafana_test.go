// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

var testMark = RunMark{RunID: "20261126T100000Z-e84bd5ac-fanout", Suite: "fanout", Commit: "e84bd5ac", Target: "in-process"}

// An annotation carries what identifies the run, at the time given, and the token as a bearer.
func TestAnnotateWritesTheRunOnTheTimeAxis(t *testing.T) {
	var path, auth, method, contentType string
	var body struct {
		Time int64    `json:"time"`
		Tags []string `json:"tags"`
		Text string   `json:"text"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth, method, contentType = r.URL.Path, r.Header.Get("Authorization"), r.Method, r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(`{"message":"Annotation added","id":1}`))
	}))
	defer srv.Close()

	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	g := Grafana{URL: srv.URL + "/", Token: "glsa_secret"}
	if err := g.Annotate(context.Background(), "start", testMark, at); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/api/annotations" || contentType != "application/json" || auth != "Bearer glsa_secret" {
		t.Errorf("%s %s, content type %q, authorization %q", method, path, contentType, auth)
	}
	if body.Time != at.UnixMilli() {
		t.Errorf("time %d, want %d", body.Time, at.UnixMilli())
	}
	for _, tag := range []string{"robotelos-run", "phase:start", "run:" + testMark.RunID, "suite:fanout"} {
		if !slices.Contains(body.Tags, tag) {
			t.Errorf("tag %q is missing in %v", tag, body.Tags)
		}
	}
	for _, want := range []string{testMark.RunID, "fanout", "e84bd5ac", "in-process", "start"} {
		if !strings.Contains(body.Text, want) {
			t.Errorf("%q is missing in %q", want, body.Text)
		}
	}
}

// A local stack takes annotations without a login: no token means no header, not an empty one.
func TestAnnotateWithoutATokenSendsNoAuthorization(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { sent = r.Header.Values("Authorization") }))
	defer srv.Close()
	if err := (Grafana{URL: srv.URL}).Annotate(context.Background(), "end", testMark, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 0 {
		t.Errorf("%v", sent)
	}
}

// Neither a refusal that echoes the request nor a redirect may put the token anywhere else.
func TestAnnotateNeverRevealsTheToken(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the redirect was followed") }))
	defer elsewhere.Close()
	for name, handler := range map[string]http.HandlerFunc{
		"refused": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "bad "+r.Header.Get("Authorization"), http.StatusUnauthorized)
		},
		"redirected": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
		},
	} {
		srv := httptest.NewServer(handler)
		err := (Grafana{URL: srv.URL, Token: "glsa_secret"}).Annotate(context.Background(), "start", testMark, time.Now())
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "glsa_secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A password in the address would end up in errors and logs, so such an address is refused.
func TestAnnotateRefusesAnAddressThatCannotBeUsed(t *testing.T) {
	for _, u := range []string{"", "localhost:3330", "ftp://localhost", "http://admin:hunter2@127.0.0.1:1", "http://%zz:hunter2@x"} {
		err := (Grafana{URL: u}).Annotate(context.Background(), "start", testMark, time.Now())
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v", u, err)
		}
	}
}

func TestNewRunIDNamesTheStartInUTC(t *testing.T) {
	at := time.Date(2026, 11, 26, 11, 0, 0, 0, time.FixedZone("", 3600))
	if got := NewRunID(at, "e84bd5ac0123456789", "fanout"); got != "20261126T100000Z-e84bd5ac-fanout" {
		t.Error(got)
	}
	if got := NewRunID(at, "", "smoke"); got != "20261126T100000Z-unknown-smoke" {
		t.Error(got)
	}
}

// A binary built without version control has no commit: the annotation says so.
func TestAnnotateSaysThatTheCommitIsUnknown(t *testing.T) {
	var body struct{ Text string }
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}))
	defer srv.Close()
	m := testMark
	m.Commit = ""
	if err := (Grafana{URL: srv.URL}).Annotate(context.Background(), "start", m, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.Text, "commit unknown,") {
		t.Errorf("%q", body.Text)
	}
}

// A token goes over plain http to this machine only; anywhere else it needs https.
func TestAnnotateRefusesToSendATokenInTheClearToAnotherHost(t *testing.T) {
	for _, u := range []string{"http://grafana.example.invalid:3330", "http://10.0.0.7:3330", "http://127.0.0.1.example.invalid"} {
		err := (Grafana{URL: u, Token: "glsa_secret"}).Annotate(context.Background(), "start", testMark, time.Now())
		if err == nil || !strings.Contains(err.Error(), "https") || strings.Contains(err.Error(), "glsa_secret") {
			t.Errorf("%s: %v, want a refusal that asks for https and does not repeat the token", u, err)
		}
	}
	for _, u := range []string{"http://localhost:1", "http://127.0.0.1:1", "http://[::1]:1", "https://grafana.example.invalid"} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // nothing is dialled; only the refusal of the address is looked at
		err := (Grafana{URL: u, Token: "glsa_secret"}).Annotate(ctx, "start", testMark, time.Now())
		if err == nil || strings.Contains(err.Error(), "needs https") {
			t.Errorf("%s: %v, want the address to be accepted", u, err)
		}
	}
}
