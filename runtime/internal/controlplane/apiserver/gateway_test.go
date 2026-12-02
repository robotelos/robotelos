// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTextThatIsNotUTF8InAPathParameterOrTheQueryIsARefusalOfTheCaller(t *testing.T) {
	reached := 0
	next := func(http.ResponseWriter, *http.Request, map[string]string) { reached++ }
	for name, tc := range map[string]struct {
		target string
		params map[string]string
		want   int
	}{
		"plain":                {"/x?query=ok", map[string]string{"id": "a"}, 200},
		"unicode":              {"/x?query=%C3%A9%E4%B8%96", map[string]string{"id": "é世"}, 200},
		"a bad path parameter": {"/x", map[string]string{"id": "\xff"}, 400},
		"a bad query value":    {"/x?query=%ff", nil, 400},
		"a bad query key":      {"/x?%ff=1", nil, 400},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			before := reached
			refuseInvalidText(next)(rec, httptest.NewRequestWithContext(context.Background(), "GET", tc.target, http.NoBody), tc.params)
			got := 200
			if reached == before {
				got = rec.Code
			}
			if got != tc.want {
				t.Fatalf("status = %d, want %d", got, tc.want)
			}
			if tc.want == 400 && (!strings.Contains(rec.Body.String(), `"code":3`) || rec.Header().Get("Content-Type") != "application/json") {
				t.Fatalf("the refusal is not a JSON error of the API: %q", rec.Body.String())
			}
		})
	}
	if len(GatewayOptions()) == 0 {
		t.Fatal("the gateway has no options")
	}
}
