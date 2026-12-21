// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// bridgeAnswers is a client of an Asterisk that gives this answer to a question about the bridge humans.
func bridgeAnswers(t *testing.T, status int, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/ari/bridges/humans" {
			t.Errorf("asked %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	c, err := New(server.URL+"/ari", "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMembersAreEverybodyInTheBridge(t *testing.T) {
	for body, want := range map[string][]string{
		`{"id":"humans","channels":["1730000000.17","b","rbt-lab-1"]}`: {"1730000000.17", "b", "rbt-lab-1"},
		`{"id":"humans","channels":[]}`:                                {},
	} {
		got, err := bridgeAnswers(t, http.StatusOK, body).Members(t.Context(), "humans")
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q, %v, want %q", body, got, err, want)
		}
	}
}

// A short list could hide an assistant, so an answer that is not complete is an error.
func TestMembersAreCompleteOrAnError(t *testing.T) {
	// The other assistant is the last one, behind the limit of an answer.
	long := `{"channels":["` + strings.Repeat(`person","`, 9000) + `rbt-lab-1"]}`
	if len(long) <= 64<<10 {
		t.Fatal("the test did not prepare what it names")
	}
	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"longer than the limit": {http.StatusOK, long},
		"cut":                   {http.StatusOK, `{"channels":["a","b"`},
		"cut after the list":    {http.StatusOK, `{"channels":["a","b"]`},
		"empty":                 {http.StatusOK, ""},
		"without the list":      {http.StatusOK, `{"id":"humans"}`},
		"no list":               {http.StatusOK, `{"channels":null}`},
		"no such bridge":        {http.StatusNotFound, `{"message":"Bridge not found"}`},
		"a failure":             {http.StatusInternalServerError, `{"channels":[]}`},
	} {
		t.Run(name, func(t *testing.T) {
			c := bridgeAnswers(t, answer.status, answer.body)
			if got, err := c.Members(t.Context(), "humans"); err == nil || got != nil {
				t.Errorf("%d members, %v", len(got), err)
			}
			if in, err := c.Attached(t.Context(), "humans", "a"); err == nil || in {
				t.Errorf("attached %t, %v", in, err)
			}
		})
	}
	if _, err := bridgeAnswers(t, http.StatusOK, `{"channels":[]}`).Members(t.Context(), "../humans"); err == nil {
		t.Error("accepted an invalid bridge")
	}
}
