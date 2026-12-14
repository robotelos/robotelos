// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleetlink"
)

// The gateway client asks for effective revisions with the query parameter only when the request says the agent
// verifies them, and the revisions it receives reach the decoded snapshot.
func TestTheGatewayClientSendsTheRevisionCapabilityAsAQueryParameter(t *testing.T) {
	var mu sync.Mutex
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query())
		mu.Unlock()
		_, _ = w.Write([]byte(`{"fleetId":"f1","items":[{"accountId":"a1","effectiveRevision":"sha256:aa","candidate":{"digest":"d","effectiveRevision":"sha256:bb"}}]}`))
	}))
	defer srv.Close()
	c, err := fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: srv.URL, Credential: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()

	if _, err := c.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: true}); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: true, SupportsEffectiveRevisions: true})
	if err != nil {
		t.Fatal(err)
	}
	// An agent may verify revisions without handling revocations: the parameter then travels alone.
	if _, err := c.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{SupportsEffectiveRevisions: true}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 3 || queries[2].Encode() != "supports_effective_revisions=true" {
		t.Fatalf("queries = %v, want the revision capability alone on the third request", queries)
	}
	if queries[0].Has("supports_effective_revisions") || queries[1].Get("supports_effective_revisions") != "true" ||
		queries[1].Get("supports_secret_revocations") != "true" {
		t.Fatalf("queries = %v, want the revision capability only on the second request, next to the revocation one", queries)
	}
	it := got.GetItems()[0]
	if it.GetEffectiveRevision() != "sha256:aa" || it.GetCandidate().GetEffectiveRevision() != "sha256:bb" {
		t.Fatalf("item = %v, want both revisions decoded", it)
	}
}
