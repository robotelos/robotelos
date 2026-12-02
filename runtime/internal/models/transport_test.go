// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type recorder struct {
	got  string
	path string
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(req.Body)
	r.got, r.path = string(b), req.URL.Path
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
}

func post(t *testing.T, ctx context.Context, rt http.RoundTripper, path, body string) error {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://ollama"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("round trip: %w", err)
	}
	_ = resp.Body.Close()
	return nil
}

func TestTheSchemaReplacesTheFormatOfTheChatRequestOfThatCallOnly(t *testing.T) {
	rec := &recorder{}
	rt := schemaTransport{base: rec}
	ctx := withSchema(context.Background(), map[string]any{"type": "object"})

	if err := post(t, ctx, rt, "/api/chat", `{"model":"m","format":"json","stream":false}`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.got, `"format":{"type":"object"}`) || !strings.Contains(rec.got, `"model":"m"`) {
		t.Errorf("the schema must replace the format and keep the rest: %s", rec.got)
	}
	// Other paths and calls without a schema pass untouched.
	if err := post(t, ctx, rt, "/api/show", `{"model":"m"}`); err != nil || rec.got != `{"model":"m"}` {
		t.Errorf("another path was changed: %s %v", rec.got, err)
	}
	if err := post(t, context.Background(), rt, "/api/chat", `{"format":"json"}`); err != nil || rec.got != `{"format":"json"}` {
		t.Errorf("a call without a schema was changed: %s %v", rec.got, err)
	}
}

func TestABodyThatIsNotJSONFailsTheRequestInsteadOfSendingItUnconstrained(t *testing.T) {
	rt := schemaTransport{base: &recorder{}}
	ctx := withSchema(context.Background(), map[string]any{"type": "object"})
	if err := post(t, ctx, rt, "/api/chat", `not json`); err == nil {
		t.Error("a chat request the transport cannot read must not go out without its schema")
	}
}

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestAnUnreadableBodyFailsTheRequest(t *testing.T) {
	req, _ := http.NewRequestWithContext(withSchema(context.Background(), map[string]any{"type": "object"}), http.MethodPost, "http://ollama/api/chat", failingBody{})
	if resp, err := (schemaTransport{base: &recorder{}}).RoundTrip(req); err == nil {
		_ = resp.Body.Close()
		t.Error("an unreadable body must fail the request")
	}
}

type status int

func (s status) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: int(s), Status: http.StatusText(int(s)), Body: io.NopCloser(strings.NewReader("no")), Request: req}, nil
}

type failing struct{ err error }

func (f failing) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

// What counts as the provider being down, so that a circuit breaker can tell it from an answer it did
// not like: the server cannot be reached, or it says it is overloaded or broken.
func TestAnOutageOfTheProviderIsToldFromOtherFailures(t *testing.T) {
	for _, c := range []struct {
		name string
		rt   http.RoundTripper
		want bool
	}{
		{"connection refused", failing{errors.New("dial tcp: connection refused")}, true},
		{"server error", status(http.StatusInternalServerError), true},
		{"unavailable", status(http.StatusServiceUnavailable), true},
		{"too many requests", status(http.StatusTooManyRequests), true},
		{"the caller gave up", failing{context.Canceled}, false},
		{"a bad request is the caller's fault", status(http.StatusBadRequest), false},
		{"fine", status(http.StatusOK), false},
	} {
		err := post(t, context.Background(), schemaTransport{base: c.rt}, "/api/chat", `{}`)
		if got := IsOutage(err); got != c.want {
			t.Errorf("%s: IsOutage = %v, want %v (err %v)", c.name, got, c.want, err)
		}
	}
}
