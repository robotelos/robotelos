// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/fleetlink"
)

// An agent on the HTTP endpoint asks for revocations with the query parameter, receives the set, and the snapshot
// verifies: the Control the agent uses sends the capability on every transport.
func TestALinkOverHTTPAsksForRevocationsAndVerifiesTheSnapshot(t *testing.T) {
	want := fleet.Snapshot{FleetID: "f1", Revision: 4, Items: []fleet.Item{}, Pools: []fleet.Pool{}, SecretRevocations: []fleet.SecretRevocation{
		{AccountID: "a1", Environment: "dev", SecretRef: "secret://models/m1", VersionID: "sv_1"},
	}}
	want.Digest = want.ComputeDigest()
	body, err := protojson.Marshal(&fleetv1.Snapshot{
		FleetId: want.FleetID, Revision: want.Revision, Digest: want.Digest,
		SecretRevocations: []*fleetv1.SecretRevocation{{AccountId: "a1", Environment: "dev", SecretRef: "secret://models/m1", VersionId: "sv_1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		if r.URL.Query().Get("supports_secret_revocations") != "true" {
			stripped := want.WithoutSecretRevocations()
			b, _ := protojson.Marshal(&fleetv1.Snapshot{FleetId: stripped.FleetID, Revision: stripped.Revision, Digest: stripped.Digest})
			_, _ = w.Write(b)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	l, err := fleetlink.Dial(fleetlink.Options{Transport: fleetlink.TransportHTTP, URL: srv.URL, Credential: "c"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	got, err := l.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) == 0 || queries[len(queries)-1] != "supports_effective_revisions=true&supports_secret_revocations=true" {
		t.Fatalf("queries = %q, want the snapshot request to carry both capabilities", queries)
	}
	if len(got.SecretRevocations) != 1 || got.SecretRevocations[0].VersionID != "sv_1" {
		t.Fatalf("revocations = %+v, want the one the coordinator sent", got.SecretRevocations)
	}
	if err := got.Verify(); err != nil {
		t.Fatalf("the snapshot does not verify: %v", err)
	}
}
