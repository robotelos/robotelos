// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voicecatalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ElevenLabs lists the public (premade) voices of ElevenLabs.
//
// It sends no credential, on purpose. Playback runs through a gateway that resolves a voice id in its own account, not
// ours, so listing a voice never proved it could be played; the public listing is the playable set. A key would only
// widen the list with voices that cannot be played, and add a way for the whole sync to fail: a key without the voices
// scope turns a working 200 into a 401. The listing is complete: this adapter writes exactly what it reads.
type ElevenLabs struct {
	endpoint string
	client   *http.Client
}

type elevenLabsVoice struct {
	ID                string         `json:"voice_id"`
	Name              string         `json:"name"`
	PreviewURL        string         `json:"preview_url"`
	Labels            map[string]any `json:"labels"`
	VerifiedLanguages []struct {
		Language string `json:"language"`
	} `json:"verified_languages"`
	FineTuning *struct {
		Language string `json:"language"`
	} `json:"fine_tuning"`
}

// NewElevenLabs builds the adapter for a base URL ("" is the public API). A trailing version segment is cut, so both
// spellings of the setting work and the request does not become /v1/v1/voices.
func NewElevenLabs(baseURL string, client *http.Client) (*ElevenLabs, error) {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.elevenlabs.io"
	}
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("voice provider base URL must be an http(s) origin")
	}
	parsed.Path, _ = strings.CutSuffix(parsed.Path, "/v1")
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &ElevenLabs{endpoint: strings.TrimRight(parsed.String(), "/") + "/v1/voices", client: client}, nil
}

// Name is the provider key.
func (*ElevenLabs) Name() string { return "elevenlabs" }

// Endpoint is exactly the URL ListVoices calls.
func (e *ElevenLabs) Endpoint() string { return e.endpoint }

// Coverage is complete.
func (*ElevenLabs) Coverage() string { return "complete" }

// ListVoices reads the listing. A voice with no id is left out; one with no name shows its id.
func (e *ElevenLabs) ListVoices(ctx context.Context) ([]ProviderVoice, error) {
	fail := func(kind FailureKind, status int, code string) error {
		return &ProviderError{Kind: kind, Endpoint: e.endpoint, Status: status, Code: code}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.endpoint, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build the voice listing request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fail(FailureUnreachable, 0, "")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		code := providerCode(body)
		return nil, fail(classify(resp.StatusCode, code), resp.StatusCode, code)
	}
	var listing struct {
		Voices []elevenLabsVoice `json:"voices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&listing); err != nil {
		return nil, fail(FailureProvider, resp.StatusCode, "invalid_response")
	}
	voices := make([]ProviderVoice, 0, len(listing.Voices))
	for _, v := range listing.Voices {
		id := strings.TrimSpace(v.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(v.Name)
		if name == "" {
			name = id
		}
		voices = append(voices, ProviderVoice{ID: id, Name: name, PreviewURL: strings.TrimSpace(v.PreviewURL), Languages: languagesOf(v), Labels: v.Labels})
	}
	return voices, nil
}

// classify maps a status and the provider's code to a failure kind. A 401 is two opposite things: invalid_api_key (this
// host has never heard of the key) and missing_permissions (it knows the key and refuses the call).
func classify(status int, code string) FailureKind {
	switch status {
	case http.StatusTooManyRequests:
		return FailureRateLimit
	case http.StatusUnauthorized, http.StatusForbidden:
		if code == "missing_permissions" {
			return FailurePermissions
		}
		return FailureAuth
	}
	return FailureProvider
}

// providerCode is the short code ElevenLabs puts in detail.status, or detail itself when that is a string. It is a
// machine code, safe to show; the rest of the body is never kept.
func providerCode(body []byte) string {
	var parsed struct {
		Detail json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(body, &parsed) != nil || len(parsed.Detail) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(parsed.Detail, &text) == nil {
		return truncate(text, 60)
	}
	var object struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(parsed.Detail, &object) == nil {
		return truncate(object.Status, 60)
	}
	return ""
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// languagesOf lists the languages a voice declares, lower case and without repeats. None is meaningful: a voice of a
// multilingual model is not bound to a language.
func languagesOf(v elevenLabsVoice) []string {
	seen := map[string]bool{}
	var out []string
	add := func(language string) {
		language = strings.ToLower(strings.TrimSpace(language))
		if language != "" && !seen[language] {
			seen[language] = true
			out = append(out, language)
		}
	}
	for _, entry := range v.VerifiedLanguages {
		add(entry.Language)
	}
	if v.FineTuning != nil {
		add(v.FineTuning.Language)
	}
	if language, ok := v.Labels["language"].(string); ok {
		add(language)
	}
	return out
}
