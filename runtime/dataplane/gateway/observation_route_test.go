// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/observeingress"
)

type noKeys struct{}

func (noKeys) Grant(string, string) (observeingress.Grant, error) {
	return observeingress.Grant{}, nil
}

// The route serves the observation path itself and passes everything else on, so the ingress never shadows a route of the gateway.
func TestTheObservationRouteServesOnlyItsPath(t *testing.T) {
	passed := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { passed = true; w.WriteHeader(http.StatusTeapot) })
	h := observationRoute(nil, noKeys{}, nil)(next)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, observeingress.Path+"shop/acct_1", http.NoBody))
	if passed || rec.Code != http.StatusBadRequest {
		t.Errorf("an unsigned delivery: %d, passed on %v", rec.Code, passed)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/ws", http.NoBody))
	if !passed || rec.Code != http.StatusTeapot {
		t.Errorf("another path was not passed on: %d", rec.Code)
	}
}
