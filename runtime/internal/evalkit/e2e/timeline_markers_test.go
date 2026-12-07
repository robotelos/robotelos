// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
)

// The fixtures are copies of voice/caller/testdata (this package must not import voice): the shape before the caller added markers,
// and the shape after. The runner must read both.
func TestTheHTTPChannelReadsTheTimelineWithAndWithoutMarkers(t *testing.T) {
	for _, name := range []string{"timeline_v1.json", "timeline_markers.json"} {
		t.Run(name, func(t *testing.T) {
			body, err := os.ReadFile("testdata/timeline/" + name)
			if err != nil {
				t.Fatal(err)
			}
			fc := &fakeCaller{}
			mux := http.NewServeMux()
			mux.Handle("/", fc.handler())
			mux.HandleFunc("GET /v1/calls/{id}/timeline", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(body)
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			ch := &e2e.HTTPChannel{BaseURL: srv.URL}
			side, err := ch.Open(t.Context(), "conv_1", e2e.Cast{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = side.Close() })
			timed, ok := side.(e2e.Timeliner)
			if !ok {
				t.Fatal("the side reads no timeline")
			}
			tl, err := timed.Timeline(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !tl.Settled || len(tl.Agent) != 2 || tl.Agent[1].StartMS != 3000 || len(tl.Sounds) != 1 || !tl.Sounds[0].Over {
				t.Errorf("timeline = %+v", tl)
			}
		})
	}
}
