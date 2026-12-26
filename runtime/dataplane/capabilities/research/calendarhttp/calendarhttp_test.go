// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package calendarhttp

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

func TestTheBusyTimesAreReadAndAnAppointmentIsEnteredOnceByTheContract(t *testing.T) {
	asked := research.BusyQuery{Owner: "p_1", From: "2027-01-12T00:00:00+01:00", To: "2027-01-13T00:00:00+01:00"}
	kept := map[string]string{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s without the key", r.URL)
		}
		switch r.URL.Path {
		case "/v1/calendar/busy":
			var got research.BusyQuery
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, asked) {
				t.Errorf("busy asked %+v (%v)", got, err)
			}
			_, _ = io.WriteString(w, `{"busy":[{"start":"2027-01-12T09:30:00+01:00","end":"2027-01-12T11:00:00+01:00","title":"never read"}]}`)
		case "/v1/calendar/appointments":
			var got research.AppointmentRequest
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || got.Owner != "p_1" || got.With != "Kaltwasser" || got.Start != "2027-01-12T10:00:00+01:00" || got.QuoteID != "quo_1" {
				t.Errorf("appointment asked %+v (%v)", got, err)
			}
			if kept[got.Key] == "" {
				kept[got.Key] = "apt-" + got.Key
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": kept[got.Key]})
		case "/v1/calendar/appointments/lookup":
			var got struct{ Owner, Key string }
			_ = json.NewDecoder(r.Body).Decode(&got)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": kept[got.Key], "found": kept[got.Key] != ""})
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}))
	defer s.Close()
	c, err := New(s.URL, "k", nil)
	if err != nil {
		t.Fatal(err)
	}
	busy, err := c.Busy(context.Background(), asked)
	if err != nil || !reflect.DeepEqual(busy, []research.BusyTime{{Start: "2027-01-12T09:30:00+01:00", End: "2027-01-12T11:00:00+01:00"}}) {
		t.Errorf("busy = %+v, %v", busy, err)
	}
	if _, found, err := c.Kept(context.Background(), "p_1", "k1"); found || err != nil {
		t.Errorf("before it was entered: %v, %v", found, err)
	}
	a := research.AppointmentRequest{Key: "k1", Owner: "p_1", QuoteID: "quo_1", With: "Kaltwasser", Start: "2027-01-12T10:00:00+01:00"}
	first, err1 := c.Keep(context.Background(), a)
	second, err2 := c.Keep(context.Background(), a)
	id, found, err3 := c.Kept(context.Background(), "p_1", "k1")
	if err1 != nil || err2 != nil || err3 != nil || first != "apt-k1" || second != first || !found || id != first {
		t.Errorf("entered %q %q, looked up %q %v (%v %v %v)", first, second, id, found, err1, err2, err3)
	}
	if _, err := New("http://calendar.example.com", "", nil); err == nil {
		t.Error("an address without TLS was accepted")
	}
}
