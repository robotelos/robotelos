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

// channelsAnswer is a client of an Asterisk that gives this answer to a question about all channels.
func channelsAnswer(t *testing.T, status int, body string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/ari/channels" {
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

// A person's channel holds a phone number. It is neither kept nor returned.
const person = `{"id":"1730000000.17","name":"PJSIP/lab-1","caller":{"name":"Person Secret","number":"+4930123456"},"state":"Up"}`

func TestListReturnsOnlyTheNamesWithThePrefix(t *testing.T) {
	for body, want := range map[string][]string{
		`[` + person + `,{"id":"rbt-lab-1"},{"id":"rbt-lab2-1"},{"id":"xrbt-lab-1"},{"id":"rbt-lab-2","caller":{"number":"1"}}]`: {"rbt-lab-1", "rbt-lab-2"},
		`[` + person + `]`: {},
		`[]`:               {},
	} {
		got, err := channelsAnswer(t, http.StatusOK, body).List(t.Context(), "rbt-lab-")
		if err != nil || got == nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q, %v, want %q", body, got, err, want)
		}
		if strings.Contains(strings.Join(got, ","), "4930123456") {
			t.Errorf("a phone number came back: %q", got)
		}
	}
}

// A short list could hide a leftover and is no danger, but a list that is not complete is never passed on as complete.
func TestListIsCompleteOrAnError(t *testing.T) {
	// 64 KiB is the limit of the other answers; this one may be longer, up to 8 MiB.
	long := `[` + strings.Repeat(person+",", 1000) + `{"id":"rbt-lab-1"}]`
	if got, err := channelsAnswer(t, http.StatusOK, long).List(t.Context(), "rbt-lab-"); err != nil || !slices.Equal(got, []string{"rbt-lab-1"}) {
		t.Fatalf("a list longer than 64 KiB: %q, %v", got, err)
	}
	tooLong := `[` + strings.Repeat(person+",", 8<<20/len(person)+1) + `{"id":"rbt-lab-1"}]`
	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"longer than 8 MiB": {http.StatusOK, tooLong},
		"cut":               {http.StatusOK, `[{"id":"rbt-lab-1"},{"id":"rbt-la`},
		"cut after a name":  {http.StatusOK, `[{"id":"rbt-lab-1"}`},
		"empty":             {http.StatusOK, ""},
		"no list":           {http.StatusOK, `null`},
		"an object":         {http.StatusOK, `{"id":"rbt-lab-1"}`},
		"a channel without": {http.StatusOK, `[{"name":"PJSIP/lab-1"},{"id":"rbt-lab-1"}]`},
		"a failure":         {http.StatusInternalServerError, `[]`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := channelsAnswer(t, answer.status, answer.body).List(t.Context(), "rbt-lab-")
			if err == nil || got != nil {
				t.Errorf("%q, %v", got, err)
			}
			if err != nil && strings.Contains(err.Error(), "4930123456") {
				t.Errorf("the error names a phone number: %v", err)
			}
		})
	}
	for _, prefix := range []string{"", "rbt/../", strings.Repeat("r", 81)} {
		if _, err := channelsAnswer(t, http.StatusOK, `[]`).List(t.Context(), prefix); err == nil {
			t.Errorf("accepted the prefix %q", prefix)
		}
	}
}
