// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package photohttp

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

func TestAPhotoIsReadByTheContractAndAFactThatCannotBeReadIsLeftOut(t *testing.T) {
	asked := research.PhotoQuery{MediaType: "image/jpeg", Image: []byte{0xFF, 0xD8, 0xFF, 1, 2}, Facts: []string{"maker", "model"}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got research.PhotoQuery
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, asked) || r.URL.Path != "/v1/photos/read" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s asked %+v (%v)", r.URL, got, err)
		}
		_, _ = io.WriteString(w, `{"facts":[{"name":"maker","value":"Bosch","how":"label","text":"BOSCH"},"nonsense",{"name":"model","value":"SMV4","how":"seen"}]}`)
	}))
	defer s.Close()
	c, err := New(s.URL, "k", nil)
	if err != nil {
		t.Fatal(err)
	}
	facts, err := c.Read(context.Background(), asked)
	want := []research.PhotoFact{{Name: "maker", Value: "Bosch", How: "label", Text: "BOSCH"}, {Name: "model", Value: "SMV4", How: "seen"}}
	if err != nil || !reflect.DeepEqual(facts, want) {
		t.Fatalf("facts = %+v, %v", facts, err)
	}
	if _, err := New("http://photos.example.com", "", nil); err == nil {
		t.Error("an address without TLS was accepted")
	}
	s.Close()
	if _, err := c.Read(context.Background(), asked); err == nil {
		t.Error("a reader that is gone answered")
	}
}
