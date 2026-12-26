// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package drafthttp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
)

func TestADraftIsWrittenByTheContract(t *testing.T) {
	asked := research.DraftQuery{Purpose: "ask for a repair", To: "a repair service", Language: "de", Known: []string{"maker: Bosch"}, Said: []string{"after 16:00"}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got research.DraftQuery
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, asked) || r.URL.Path != "/v1/drafts/write" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s asked %+v (%v)", r.URL, got, err)
		}
		_, _ = io.WriteString(w, `{"draft":"Guten Tag, ab 16:00."}`)
	}))
	defer s.Close()
	c, err := New(s.URL, "k", nil)
	if err != nil {
		t.Fatal(err)
	}
	if draft, err := c.Write(context.Background(), asked); err != nil || draft != "Guten Tag, ab 16:00." {
		t.Fatalf("draft = %q, %v", draft, err)
	}
	if _, err := New("http://drafts.example.com", "", nil); err == nil {
		t.Error("an address without TLS was accepted")
	}
	s.Close()
	if _, err := c.Write(context.Background(), asked); err == nil {
		t.Error("a writer that is gone answered")
	}
}
