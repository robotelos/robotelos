// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleetlink"
)

// What the client does with an answer that is its own to interpret. The coordinator itself, with PostgreSQL, is in the
// end-to-end tests.
func TestTheGatewayClientGivesBackTheStatusOfTheCoordinatorAndTreatsAnythingElseAsUnavailable(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   codes.Code
	}{
		"the coordinator's own refusal":            {http.StatusForbidden, `{"code":7,"message":"another fleet"}`, codes.PermissionDenied},
		"an unauthenticated answer":                {http.StatusUnauthorized, `{"code":16,"message":"no"}`, codes.Unauthenticated},
		"a proxy's HTML error page":                {http.StatusBadGateway, `<html>bad gateway</html>`, codes.Unavailable},
		"a refusal that is not the coordinator's":  {http.StatusUnauthorized, `Unauthorized`, codes.Unauthenticated},
		"a server error without a status document": {http.StatusInternalServerError, ``, codes.Unavailable},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer secret" {
					t.Errorf("the credential was not sent: %q", r.Header.Get("Authorization"))
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c, err := fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: srv.URL, Credential: "secret"})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			if _, err := c.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{}); status.Code(err) != tc.want {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestTheGatewayClientReadsTheAnswerAsTheProtocolDefinesIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/fleet/revision:wait":
			_, _ = w.Write([]byte(`{"revision":"9007199254740993"}`)) // int64 is a string in JSON, and larger than a double holds
		case "/v1/fleet/watch":
			if r.URL.Query().Get("after") != "5" {
				t.Errorf("after = %q", r.URL.Query().Get("after"))
			}
			_, _ = w.Write([]byte(`{"result":{"revision":"6"}}` + "\n" + `{"result":{"revision":"6","bookmark":true}}` + "\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, err := fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: srv.URL, Credential: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.WaitRevision(context.Background(), &fleetv1.WaitRevisionRequest{After: 1}, nil...)
	if err != nil || r.GetRevision() != 9007199254740993 {
		t.Fatalf("WaitRevision = %v, %v: an int64 must survive JSON exactly", r, err)
	}
	w, err := c.Watch(context.Background(), &fleetv1.WatchRequest{After: 5})
	if err != nil {
		t.Fatal(err)
	}
	first, err := w.Recv()
	if err != nil || first.GetRevision() != 6 || first.GetBookmark() {
		t.Fatalf("first event = %v, %v", first, err)
	}
	second, err := w.Recv()
	if err != nil || !second.GetBookmark() {
		t.Fatalf("second event = %v, %v, want a bookmark", second, err)
	}
}
