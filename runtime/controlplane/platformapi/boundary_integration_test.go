//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The REST gateway is the edge every page speaks to. Whatever a client sends there (a value of the wrong type, a text
// that is far too long, a number out of range, a body that is not JSON) is answered with a status of the 4xx class and
// an error, never with a 5xx: a 5xx is a bug of ours, and a client cannot tell it from an outage.

// raw sends the bytes as they are and returns the status and the body.
func (a *api) raw(method, path, user string, body []byte) (int, string) {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer user:"+user)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.gateway.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// hostile are the values put in the place of a field of a valid spec.
func hostile(r *rand.Rand) any {
	pool := []any{
		nil, "", " ", strings.Repeat("a", 70), strings.Repeat("é", 5000), "\x00", "a\r\nb", "../../etc/passwd", "<script>alert(1)</script>",
		"'; DROP TABLE prompts; --", "00000000-0000-0000-0000-000000000000", "not-a-uuid", "‮", "secret://models/x",
		-1, 0, 1, 2147483647, 2147483648, 9007199254740993, 1e308, -1e308, 0.1,
		true, false,
		[]any{},
		[]any{nil},
		[]any{"a", "a"},
		[]any{1, "x", nil},
		map[string]any{},
		map[string]any{"a": map[string]any{"b": []any{nil}}},
		"$ref",
		map[string]any{"$ref": "#"},
		map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "#"}}},
	}
	return pool[r.IntN(len(pool))]
}

// mutate changes a few fields of a copy of the spec to hostile values.
func mutate(r *rand.Rand, spec map[string]any) map[string]any {
	out := make(map[string]any, len(spec))
	for k, v := range spec {
		out[k] = v
	}
	keys := make([]string, 0, len(spec))
	for k := range spec {
		keys = append(keys, k)
	}
	for range 1 + r.IntN(3) {
		if r.IntN(5) == 0 {
			out[fmt.Sprintf("unknown%d", r.IntN(3))] = hostile(r)
			continue
		}
		out[keys[r.IntN(len(keys))]] = hostile(r)
	}
	return out
}

func TestNoBodyAndNoQueryMakesTheRESTGatewayAnswerWithA5xx(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	account := "/api/v1/accounts/" + acct

	type resource struct {
		path string
		spec map[string]any
		// wrap puts the spec where the resource takes it on an update ({"spec": ..., "expectedVersion": 1}).
		wrap func(spec map[string]any) map[string]any
		// create puts the spec where the resource takes it on a create ({"spec": ...}, with a binding for a server).
		create func(spec map[string]any) map[string]any
		idOf   func(created map[string]any) string
	}
	inBody := func(spec map[string]any) map[string]any { return map[string]any{"spec": spec} }
	withBinding := func(spec map[string]any) map[string]any {
		return map[string]any{"spec": spec, "initialBinding": map[string]any{"environment": "dev", "url": a.s.McpMock.URL + "/mcp"}}
	}
	inSpec := func(spec map[string]any) map[string]any { return map[string]any{"spec": spec, "expectedVersion": 1} }
	resources := map[string]resource{
		"models": {
			path: account + "/models", wrap: inSpec, create: inBody,
			spec: map[string]any{"name": "gpt", "provider": "openai", "providerModelId": "gpt-4.1", "authStrategy": "api_key", "capabilities": []string{"vision"}},
			idOf: func(m map[string]any) string { return m["id"].(string) },
		},
		"prompts": {
			path: account + "/prompts", wrap: inSpec, create: inBody,
			spec: map[string]any{"name": "greeter", "promptType": "chat", "content": "Hello {{name}}", "outputMode": "object", "outputSchema": map[string]any{"type": "object"}},
			idOf: func(m map[string]any) string { return m["prompt"].(map[string]any)["id"].(string) },
		},
		"skills": {
			path: account + "/skills", wrap: inSpec, create: inBody,
			spec: map[string]any{"name": "refund-policy", "instructions": "Explain refunds", "modality": "text", "channels": []string{"web"}},
			idOf: func(m map[string]any) string { return m["id"].(string) },
		},
		"mcp-servers": {
			path: account + "/mcp-servers", wrap: inSpec, create: withBinding,
			spec: map[string]any{"name": "mock", "transport": "streamable_http"},
			idOf: func(m map[string]any) string { return m["id"].(string) },
		},
	}

	for name, res := range resources {
		t.Run(name, func(t *testing.T) {
			status, created := a.rest(t, "POST", res.path, owner, res.create(res.spec))
			if status != http.StatusOK {
				t.Fatalf("POST = %d %v", status, created)
			}
			id := res.idOf(created)
			r := rand.New(rand.NewPCG(7, uint64(len(name))))
			check := func(what, method, path string, body []byte) {
				t.Helper()
				if code, answer := a.raw(method, path, owner, body); code >= 500 {
					t.Fatalf("%s: %s %s answered %d: %.200s\nbody: %.300s", what, method, path, code, answer, body)
				}
			}
			for i := range 120 {
				body, _ := json.Marshal(res.create(mutate(r, res.spec)))
				check(fmt.Sprintf("create %d", i), "POST", res.path, body)
				update, _ := json.Marshal(res.wrap(mutate(r, res.spec)))
				check(fmt.Sprintf("update %d", i), "PUT", res.path+"/"+id, update)
			}
			// A body that is not the thing the gateway expects at all.
			for _, body := range []string{
				"", "null", "[]", "[1,2]", `"text"`, "42", "{", `{"spec":null}`, `{"spec":[]}`, `{"spec":"x","expectedVersion":"1"}`,
				`{"spec":{},"expectedVersion":-1}`, `{"spec":{},"expectedVersion":99999999999999999999}`, "\x00\x01\x02", strings.Repeat("[", 5000), `{"a":` + strings.Repeat("1", 5000) + "}",
			} {
				check("odd body", "POST", res.path, []byte(body))
				check("odd body", "PUT", res.path+"/"+id, []byte(body))
			}
			// Odd ids, odd lock numbers, odd paging.
			for _, odd := range []string{"", "0", "-1", "x", "00000000-0000-0000-0000-000000000000", strings.Repeat("a", 3000), "%00", "..", "a%2Fb", "%ff"} {
				check("odd id", "GET", res.path+"/"+odd, nil)
				check("odd id", "DELETE", res.path+"/"+odd+"?force=true", nil)
			}
			for _, q := range []string{
				"expectedVersion=abc", "expectedVersion=-1", "expectedVersion=99999999999", "expectedVersion=", "force=maybe", "force=true&expectedVersion=1",
				"page=-1", "page=99999999999", "pageSize=-5", "pageSize=100000", "query=" + strings.Repeat("%", 10), "scope=sideways",
			} {
				check("odd query", "GET", res.path+"?"+q, nil)
				check("odd query", "PUT", res.path+"/"+id+"?"+q, []byte("{}"))
				check("odd query", "DELETE", res.path+"/"+id+"?"+q, nil)
			}
		})
	}
}
