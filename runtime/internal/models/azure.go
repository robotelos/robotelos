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
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/firebase/genkit/go/plugins/compat_oai"
	"github.com/firebase/genkit/go/plugins/compat_oai/openai"
	oaiopt "github.com/openai/openai-go/option"
)

type temperatureKey struct{}

// withTemperature asks the Azure transport to send this temperature with the chat request
// made with ctx. A zero value sends none: models that reason refuse the parameter, and a
// deployment's default is the only thing they accept.
func withTemperature(ctx context.Context, t float64) context.Context {
	return context.WithValue(ctx, temperatureKey{}, t)
}

// azurePlugin is Genkit's OpenAI-compatible plugin pointed at the v1 API of an Azure OpenAI
// resource. The plugin builds the request; azureTransport adds what Azure wants and the
// plugin cannot say: the key in the api-key header (a bearer header holds a token, not a key),
// the optional api-version, the schema of the answer and the temperature.
func azurePlugin(a AzureConfig, timeout time.Duration) *openai.OpenAI {
	return &openai.OpenAI{APIKey: a.APIKey, Opts: azureOptions(a, timeout)}
}

// azureReActProvider names the second plugin of the same resource, for the ReAct steps.
const azureReActProvider = "azure-react"

// azureReActPlugin is azurePlugin without the retries of the SDK: the engine counts and repeats the
// attempts of a model step, so nothing is repeated behind its back. The other roles keep the retries.
func azureReActPlugin(a AzureConfig, timeout time.Duration) *compat_oai.OpenAICompatible {
	return &compat_oai.OpenAICompatible{
		Provider: azureReActProvider, APIKey: a.APIKey,
		Opts: append(azureOptions(a, timeout), oaiopt.WithMaxRetries(0)),
	}
}

func azureOptions(a AzureConfig, timeout time.Duration) []oaiopt.RequestOption {
	return []oaiopt.RequestOption{
		oaiopt.WithBaseURL(a.Endpoint + "/openai/v1/"),
		oaiopt.WithHTTPClient(&http.Client{Timeout: timeout, Transport: azureTransport{base: http.DefaultTransport, key: a.APIKey, version: a.APIVersion}}),
	}
}

type azureTransport struct {
	base    http.RoundTripper
	key     string
	version string
}

func (t azureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Del("Authorization")
	r.Header.Set("api-key", t.key)
	if t.version != "" {
		q := r.URL.Query()
		q.Set("api-version", t.version)
		r.URL = withQuery(r.URL, q)
	}
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/chat/completions") && r.Body != nil {
		if err := t.shape(r); err != nil {
			return nil, err
		}
	}
	return outageTransport{t.base}.RoundTrip(r)
}

func withQuery(u *url.URL, q url.Values) *url.URL {
	c := *u
	c.RawQuery = q.Encode()
	return &c
}

// shape puts the schema of the call into the request as its response format and sets the
// temperature of the call.
func (t azureTransport) shape(r *http.Request) error {
	schema := r.Context().Value(schemaKey{})
	temp, _ := r.Context().Value(temperatureKey{}).(float64)
	if schema == nil && temp == 0 {
		return nil
	}
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		return fmt.Errorf("models: read the chat request: %w", err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("models: decode the chat request: %w", err)
	}
	if schema != nil {
		// Strict mode is the only one in which Azure holds the model to the schema: without
		// it a constant such as the format of an interpretation is left out. Strict mode
		// refuses the bounds some schemas use (lengths, counts); those are sent as they are,
		// and the checks of the callers hold the answer to them.
		js := map[string]any{"name": "answer", "schema": schema, "strict": false}
		if s, ok := strictSchema(schema); ok {
			js["schema"], js["strict"] = s, true
		}
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": js}
	}
	if temp > 0 {
		body["temperature"] = temp
	}
	raw, err = json.Marshal(body)
	if err != nil {
		return fmt.Errorf("models: encode the chat request: %w", err)
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	r.Header.Set("Content-Length", strconv.Itoa(len(raw)))
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
	return nil
}

// outageTransport marks a model server that cannot be reached, or that answers 429 or 5xx, so
// that a circuit breaker can count these failures and no other.
type outageTransport struct{ base http.RoundTripper }

func (t outageTransport) RoundTrip(r *http.Request) (*http.Response, error) {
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

// strictKeywords are the keywords of a JSON schema that strict structured output understands
// in the schemas this runtime sends.
var strictKeywords = map[string]bool{
	"type": true, "properties": true, "required": true, "additionalProperties": true,
	"items": true, "enum": true, "description": true,
}

// strictSchema rewrites a schema into the form that strict mode requires: every member of an
// object is required, nothing else is allowed, and a member that was optional may be null so
// that the model can leave it out. It reports false for a schema it cannot make strict (a
// keyword outside strictKeywords, such as a length or a count): the caller sends that one as it is.
// The decoders of the answers read null as the zero value.
func strictSchema(schema any) (any, bool) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, false
	}
	var s any
	if json.Unmarshal(raw, &s) != nil {
		return nil, false
	}
	if !strictNode(s) {
		return nil, false
	}
	return s, true
}

func strictNode(node any) bool {
	m, ok := node.(map[string]any)
	if !ok {
		return false
	}
	for k := range m {
		if !strictKeywords[k] {
			return false
		}
	}
	if items, ok := m["items"]; ok && !strictNode(items) {
		return false
	}
	props, isObject := m["properties"].(map[string]any)
	if !isObject {
		return m["type"] != "object" // a leaf, an enum or an array; an object without members is not for strict mode
	}
	required := map[string]bool{}
	if list, ok := m["required"].([]any); ok {
		for _, r := range list {
			if name, ok := r.(string); ok {
				required[name] = true
			}
		}
	}
	all := make([]any, 0, len(props))
	for _, name := range sortedKeys(props) {
		child, ok := props[name].(map[string]any)
		if !ok || !strictNode(child) {
			return false
		}
		if !required[name] {
			typ, isString := child["type"].(string)
			if !isString {
				return false // only a member of one type can be made nullable here
			}
			child["type"] = []any{typ, "null"}
			if enum, ok := child["enum"].([]any); ok {
				child["enum"] = append(enum, nil) // null must be one of the allowed values as well
			}
		}
		all = append(all, name)
	}
	m["required"] = all
	m["additionalProperties"] = false
	return true
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
