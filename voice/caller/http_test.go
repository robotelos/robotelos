// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice/caller"
	"github.com/robotelos/robotelos/voice/gateway"
)

func serve(t *testing.T, g *fakeGateway, p *fakePerson, token string) *httptest.Server {
	t.Helper()
	c := newCaller(g, p, &fakeTTS{})
	srv := httptest.NewServer(c.Handler(token))
	t.Cleanup(srv.Close)
	return srv
}

func post(t *testing.T, srv *httptest.Server, path, token string, body any) (*http.Response, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+path, bytes.NewReader(b))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestTheHTTPAPIMakesACallSpeaksIntoItAndHangsUp(t *testing.T) {
	g := &fakeGateway{}
	srv := serve(t, g, &fakePerson{}, "caller-secret")

	resp, out := post(t, srv, "/v1/calls", "caller-secret", map[string]string{"conversation_id": "conv_1", "robotelos_token": "t", "language": "de"})
	if resp.StatusCode != http.StatusCreated || out["id"] == "" || out["id"] == nil {
		t.Fatalf("start: %d %v", resp.StatusCode, out)
	}
	id := out["id"].(string)
	resp, out = post(t, srv, "/v1/calls/"+id+"/say", "caller-secret", map[string]any{"text": "Hallo", "listen_ms": 0})
	if resp.StatusCode != http.StatusOK || out["speech_ms"] != float64(1000) {
		t.Fatalf("say: %d %v", resp.StatusCode, out)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, srv.URL+"/v1/calls/"+id, http.NoBody)
	req.Header.Set("Authorization", "Bearer caller-secret")
	del, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = del.Body.Close()
	if del.StatusCode != http.StatusNoContent || len(g.stopped) != 1 {
		t.Errorf("hang-up: %d, stopped %v", del.StatusCode, g.stopped)
	}
	if resp, _ = post(t, srv, "/v1/calls/"+id+"/say", "caller-secret", map[string]string{"text": "again"}); resp.StatusCode != http.StatusNotFound {
		t.Errorf("speaking into a hung-up call: %d, want 404", resp.StatusCode)
	}
}

func TestTheHTTPAPIRefusesWhatItShould(t *testing.T) {
	srv := serve(t, &fakeGateway{}, &fakePerson{}, "caller-secret")
	for name, tc := range map[string]struct {
		path, token string
		body        any
		want        int
	}{
		"no token":           {"/v1/calls", "", map[string]string{"conversation_id": "c", "robotelos_token": "t"}, http.StatusUnauthorized},
		"wrong token":        {"/v1/calls", "nope", map[string]string{"conversation_id": "c", "robotelos_token": "t"}, http.StatusUnauthorized},
		"missing fields":     {"/v1/calls", "caller-secret", map[string]string{}, http.StatusBadRequest},
		"unknown field":      {"/v1/calls", "caller-secret", map[string]string{"conversation_id": "c", "robotelos_token": "t", "surprise": "x"}, http.StatusBadRequest},
		"unknown call":       {"/v1/calls/zzz/say", "caller-secret", map[string]string{"text": "x"}, http.StatusNotFound},
		"say without a text": {"/v1/calls/zzz/say", "caller-secret", map[string]string{}, http.StatusNotFound},
	} {
		resp, _ := post(t, srv, tc.path, tc.token, tc.body)
		if resp.StatusCode != tc.want {
			t.Errorf("%s: %d, want %d", name, resp.StatusCode, tc.want)
		}
	}
	// An empty text on a real call is a bad request.
	_, out := post(t, srv, "/v1/calls", "caller-secret", map[string]string{"conversation_id": "c", "robotelos_token": "t"})
	if resp, _ := post(t, srv, "/v1/calls/"+out["id"].(string)+"/say", "caller-secret", map[string]string{"text": " "}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("empty text: %d", resp.StatusCode)
	}
}

func TestAGatewayThatRefusesIsABadGatewayAndNoTokenIsRequiredWhenNoneIsConfigured(t *testing.T) {
	srv := serve(t, &fakeGateway{failing: errString("no room")}, &fakePerson{}, "")
	resp, _ := post(t, srv, "/v1/calls", "", map[string]string{"conversation_id": "c", "robotelos_token": "t"})
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("status %d, want 502", resp.StatusCode)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// The gateway client speaks the gateway's control API (voice/gateway): POST /v1/sessions and
// DELETE /v1/sessions/{id}, with its bearer token.
func TestTheGatewayClientSpeaksTheGatewaysControlAPI(t *testing.T) {
	var gotAuth, gotBody, deleted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
			var b bytes.Buffer
			_, _ = b.ReadFrom(r.Body)
			gotBody = b.String()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"s9","room":"robotelos-s9","livekit_url":"ws://lk","user_token":"tok"}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/sessions/"):
			deleted = strings.TrimPrefix(r.URL.Path, "/v1/sessions/")
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	gw := &caller.HTTPGateway{BaseURL: srv.URL + "/", Token: "gw-secret"}
	s, err := gw.Start(t.Context(), gateway.StartRequest{ConversationID: "c1", RobotelosToken: "mt"})
	if err != nil || s.ID != "s9" || s.UserToken != "tok" || s.LiveKitURL != "ws://lk" {
		t.Fatalf("start: %+v, %v", s, err)
	}
	if err := gw.Stop(t.Context(), "s9"); err != nil || deleted != "s9" {
		t.Errorf("stop: %v, deleted %q", err, deleted)
	}
	if gotAuth != "Bearer gw-secret" || !strings.Contains(gotBody, `"conversation_id":"c1"`) {
		t.Errorf("auth %q body %q", gotAuth, gotBody)
	}
	if _, err := (&caller.HTTPGateway{BaseURL: srv.URL + "/nope"}).Start(t.Context(), gateway.StartRequest{}); err == nil {
		t.Error("an error status of the gateway was accepted")
	}
}

func contextWithCancel(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithCancel(t.Context())
}

func decodeJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}

const sampleToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJpc3MiOiJkZXZrZXkiLCJzdWIiOiJwZXJzb24ifQ.c2lnbmF0dXJlLXBhcnQ"

// An error of the room's client can carry the token the person joined with. The caller must not
// pass it on in its answers: they end up in reports and logs of the suite.
func TestNoTokenIsPassedOnInAnError(t *testing.T) {
	p := &fakePerson{joinErr: errString("unauthorized: invalid token: " + sampleToken + " (expired)")}
	srv := serve(t, &fakeGateway{}, p, "")
	resp, out := post(t, srv, "/v1/calls", "", map[string]string{"conversation_id": "c", "robotelos_token": "t"})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", resp.StatusCode)
	}
	msg, _ := out["error"].(string)
	if strings.Contains(msg, "eyJ") || strings.Contains(msg, "c2lnbmF0dXJl") {
		t.Errorf("the error carries a token: %q", msg)
	}
	if !strings.Contains(msg, "unauthorized") || !strings.Contains(msg, "expired") {
		t.Errorf("the rest of the message was lost: %q", msg)
	}
}

func TestRedactDropsTokensAndKeepsTheRest(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                       "plain",
		"bad " + sampleToken + "!":    "bad [token removed]!",
		"a eyJx.eyJy.z b eyJp.eyJq.r": "a [token removed] b [token removed]",
		"version 1.2.3 is fine":       "version 1.2.3 is fine",
	} {
		if got := caller.Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

// The caller reads the stages from the gateway's control API with the gateway's token.
func TestTheHTTPGatewayReadsTheStagesOfASession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gw-secret" || r.Method != http.MethodGet || r.URL.Path != "/v1/sessions/s1/timings" {
			http.Error(w, "unexpected", http.StatusTeapot)
			return
		}
		_, _ = w.Write([]byte(`{"stages":[{"turn":1,"turn_wait_ms":900,"agent_ms":300,"tts_first_audio_ms":700,"speak_ms":2000,"final_at_unix_ms":5}]}`))
	}))
	t.Cleanup(srv.Close)
	got, err := (&caller.HTTPGateway{BaseURL: srv.URL, Token: "gw-secret"}).Timings(t.Context(), "s1")
	if err != nil || len(got) != 1 || got[0].TurnWaitMS != 900 || got[0].AgentMS != 300 || got[0].FinalAtUnixMS != 5 {
		t.Errorf("stages %+v, err %v", got, err)
	}
	if _, err := (&caller.HTTPGateway{BaseURL: srv.URL, Token: "wrong"}).Timings(t.Context(), "s1"); err == nil {
		t.Error("a wrong token was accepted")
	}
}
