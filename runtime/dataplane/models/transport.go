// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type schemaKey struct{}

// withSchema asks the transport to limit the answer of the chat request made with ctx to
// this JSON schema.
func withSchema(ctx context.Context, schema any) context.Context {
	return context.WithValue(ctx, schemaKey{}, schema)
}

// schemaTransport puts the schema of the call into Ollama's chat request as its "format",
// which Ollama then enforces while it decodes, so the model cannot leave the enums. Only the
// chat request of a call that asked for a schema is changed; the plugin's other requests
// (model list, capabilities) pass untouched.
type schemaTransport struct{ base http.RoundTripper }

// ErrProviderUnavailable marks a failure that says the model server is down or overloaded: it cannot be
// reached, or it answers 429 or a 5xx status. A circuit breaker counts these and no other failure.
var ErrProviderUnavailable = errors.New("models: the model server is unavailable")

// IsOutage reports whether err is a failure of the model server, not of the request or the caller.
func IsOutage(err error) bool { return errors.Is(err, ErrProviderUnavailable) }

func (t schemaTransport) send(r *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("models: send the request: %w", err)
		}
		return nil, fmt.Errorf("models: send the request: %w: %w", ErrProviderUnavailable, err)
	}
	if modelMissing(r, resp) {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("models: the model server answered 404 to the chat request: %w", ErrModelNotServed)
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("models: the model server answered %d: %w", resp.StatusCode, ErrProviderUnavailable)
	}
	return resp, nil
}

func (t schemaTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	schema := r.Context().Value(schemaKey{})
	if schema == nil || r.Method != http.MethodPost || r.URL.Path != "/api/chat" || r.Body == nil {
		return t.send(r)
	}
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("models: read the chat request: %w", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("models: decode the chat request: %w", err)
	}
	body["format"] = schema
	raw, err = json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("models: encode the chat request: %w", err)
	}
	r = r.Clone(r.Context())
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	r.Header.Set("Content-Length", strconv.Itoa(len(raw)))
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
	return t.send(r)
}

// modelMissing reports whether resp says the model of a chat request does not exist: both Ollama (unknown
// model) and Azure OpenAI (unknown deployment) answer 404 to the chat request itself. A 404 for any other
// request says nothing about the model.
func modelMissing(r *http.Request, resp *http.Response) bool {
	if resp.StatusCode != http.StatusNotFound || r.Method != http.MethodPost {
		return false
	}
	return r.URL.Path == "/api/chat" || strings.HasSuffix(r.URL.Path, "/chat/completions")
}
