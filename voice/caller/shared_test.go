// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/voice/caller"
	"github.com/robotelos/robotelos/voice/gateway"
)

// sharedGateway is a gateway whose line has a second person.
type sharedGateway struct {
	fakeGateway
	got       []caller.StartRequest
	dismissed []string
	failing   error
}

func (g *sharedGateway) StartShared(_ context.Context, r caller.StartRequest) (gateway.StartResponse, error) {
	g.got = append(g.got, r)
	return gateway.StartResponse{ID: "s-shared"}, nil
}

func (g *sharedGateway) Dismiss(_ context.Context, id string) error {
	g.dismissed = append(g.dismissed, id)
	return g.failing
}

func sharedServer(t *testing.T, g caller.Gateway) *httptest.Server {
	t.Helper()
	c := &caller.Caller{Gateway: g, TTS: &fakeTTS{}, NewPerson: func() caller.Person { return &fakePerson{} }}
	srv := httptest.NewServer(c.Handler(""))
	t.Cleanup(srv.Close)
	return srv
}

func sharedBody(change func(call map[string]any)) map[string]any {
	call := map[string]any{
		"other":  map[string]string{"name": "Bob", "voice": "am_michael"},
		"before": []map[string]string{{"by": "other", "text": "Hi Alice."}, {"by": "user", "text": "Hi Bob."}},
		"notice": "The assistant is joining this call.",
		"after":  []map[string]string{{"by": "user", "text": "See you."}},
	}
	if change != nil {
		change(call)
	}
	return map[string]any{"conversation_id": "c", "robotelos_token": "t", "voice": "af_bella", "call": call}
}

func TestACallOfTwoPeopleIsStartedAndTheAssistantDismissedOnce(t *testing.T) {
	g := &sharedGateway{}
	srv := sharedServer(t, g)
	resp, out := post(t, srv, "/v1/calls", "", sharedBody(nil))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("start: %d %v", resp.StatusCode, out)
	}
	if len(g.got) != 1 || len(g.started) != 0 {
		t.Fatalf("shared starts %d, plain starts %d; want 1 and 0", len(g.got), len(g.started))
	}
	r := g.got[0]
	if r.Voice != "af_bella" || r.Call == nil || r.Call.Other.Name != "Bob" || r.Call.Other.Voice != "am_michael" ||
		len(r.Call.Before) != 2 || r.Call.Before[0] != (caller.Line{By: "other", Text: "Hi Alice."}) || r.Call.Notice == "" || len(r.Call.After) != 1 {
		t.Errorf("the gateway got %+v", r)
	}
	path := "/v1/calls/" + out["id"].(string) + "/dismiss"
	if resp, out = post(t, srv, path, "", nil); resp.StatusCode != http.StatusNoContent {
		t.Errorf("dismiss: %d %v, want 204", resp.StatusCode, out)
	}
	if resp, _ = post(t, srv, path, "", nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("second dismissal: %d, want 409", resp.StatusCode)
	}
	if len(g.dismissed) != 1 || g.dismissed[0] != "s-shared" {
		t.Errorf("dismissed %v, want the session once", g.dismissed)
	}
	if resp, _ = post(t, srv, "/v1/calls/zzz/dismiss", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown call: %d, want 404", resp.StatusCode)
	}
}

func TestAFailedDismissalIsABadGateway(t *testing.T) {
	srv := sharedServer(t, &sharedGateway{failing: errString("still there")})
	_, out := post(t, srv, "/v1/calls", "", sharedBody(nil))
	if resp, _ := post(t, srv, "/v1/calls/"+out["id"].(string)+"/dismiss", "", nil); resp.StatusCode != http.StatusBadGateway {
		t.Errorf("failed dismissal: %d, want 502", resp.StatusCode)
	}
}

func TestACallWithoutASecondPersonCannotBeDismissed(t *testing.T) {
	g := &sharedGateway{}
	srv := sharedServer(t, g)
	_, out := post(t, srv, "/v1/calls", "", map[string]string{"conversation_id": "c", "robotelos_token": "t"})
	if resp, _ := post(t, srv, "/v1/calls/"+out["id"].(string)+"/dismiss", "", nil); resp.StatusCode != http.StatusConflict || len(g.dismissed) != 0 {
		t.Errorf("dismiss: %d, dismissed %v; want 409 and none", resp.StatusCode, g.dismissed)
	}
}

func TestAGatewayWithoutASecondPersonRefusesTheBlock(t *testing.T) {
	g := &fakeGateway{}
	resp, out := post(t, sharedServer(t, g), "/v1/calls", "", sharedBody(nil))
	if resp.StatusCode != http.StatusBadGateway || out["error"] == nil || len(g.started) != 0 {
		t.Errorf("start: %d %v, plain starts %d; want 502 with an error and none", resp.StatusCode, out, len(g.started))
	}
}

func TestABadBlockIsRefused(t *testing.T) {
	g := &sharedGateway{}
	srv := sharedServer(t, g)
	line := map[string]string{"by": "user", "text": "x"}
	for name, change := range map[string]func(map[string]any){
		"no name":       func(c map[string]any) { c["other"] = map[string]string{"name": " "} },
		"no notice":     func(c map[string]any) { c["notice"] = " " },
		"unknown by":    func(c map[string]any) { c["before"] = []map[string]string{{"by": "agent", "text": "x"}} },
		"blank text":    func(c map[string]any) { c["after"] = []map[string]string{{"by": "user", "text": " "}} },
		"long before":   func(c map[string]any) { c["before"] = repeat(line, 11) },
		"long after":    func(c map[string]any) { c["after"] = repeat(line, 5) },
		"unknown field": func(c map[string]any) { c["tts_voice"] = "x" },
	} {
		if resp, _ := post(t, srv, "/v1/calls", "", sharedBody(change)); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, resp.StatusCode)
		}
	}
	if len(g.got) != 0 {
		t.Errorf("the gateway was asked %d times", len(g.got))
	}
}

func repeat(line map[string]string, n int) []map[string]string {
	out := make([]map[string]string, n)
	for i := range out {
		out[i] = line
	}
	return out
}
