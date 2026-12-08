// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleetlink"
)

// The gateway client asks for revocations with the query parameter only when the request says the agent handles them;
// a request that does not say so sends no parameter, as a client of before the field did.
func TestTheGatewayClientSendsTheRevocationCapabilityAsAQueryParameter(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/fleet/snapshot" || r.Method != http.MethodGet {
			t.Errorf("request %s %s, want GET /v1/fleet/snapshot", r.Method, r.URL.Path)
		}
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"fleetId":"f1","secretRevocations":[{"accountId":"a1","environment":"dev","secretRef":"secret://models/m1","versionId":"sv_1"}]}`))
	}))
	defer srv.Close()
	c, err := fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: srv.URL, Credential: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()

	if _, err := c.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetSnapshot(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: true})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 3 || queries[0] != "" || queries[1] != "" || queries[2] != "supports_secret_revocations=true" {
		t.Fatalf("queries = %q, want no parameter twice and then supports_secret_revocations=true", queries)
	}
	rs := got.GetSecretRevocations()
	if len(rs) != 1 || rs[0].GetAccountId() != "a1" || rs[0].GetEnvironment() != "dev" || rs[0].GetSecretRef() != "secret://models/m1" || rs[0].GetVersionId() != "sv_1" {
		t.Fatalf("revocations = %v, want the one the coordinator sent", rs)
	}
}

// ReportSecrets is a request of its own on the HTTP endpoint, with the reports and the order of the epoch.
func TestTheGatewayClientPostsSecretReportsToTheirOwnPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/fleet/secrets" || r.Method != http.MethodPost {
			t.Errorf("request %s %s, want POST /v1/fleet/secrets", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Reports []struct {
				Environment string `json:"environment"`
				SecretRef   string `json:"secretRef"`
				VersionID   string `json:"versionId"`
				State       string `json:"state"`
			} `json:"reports"`
			Epoch string `json:"epoch"`
			Seq   string `json:"seq"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("body %s: %v", raw, err)
		}
		if len(body.Reports) != 1 || body.Reports[0].State != "SECRET_REVOCATION_STATE_APPLIED" || body.Reports[0].VersionID != "sv_1" || body.Epoch != "e1" || body.Seq != "4" {
			t.Errorf("body = %s", raw)
		}
		_, _ = w.Write([]byte(`{"ackedSeq":"4"}`))
	}))
	defer srv.Close()
	c, err := fleetlink.NewGatewayClient(fleetlink.ClientOptions{URL: srv.URL, Credential: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	r, err := c.ReportSecrets(context.Background(), &fleetv1.ReportSecretsRequest{
		Epoch: "e1", Seq: 4,
		Reports: []*fleetv1.SecretStatus{{Environment: "dev", SecretRef: "secret://models/m1", VersionId: "sv_1", State: fleetv1.SecretRevocationState_SECRET_REVOCATION_STATE_APPLIED}},
	})
	if err != nil || r.GetAckedSeq() != 4 {
		t.Fatalf("ReportSecrets = %v, %v, want acked 4", r, err)
	}
}

// Auto passes the request as it is, capability included, and reports secrets on the transport that works.
func TestAutoPassesTheCapabilityAndReportsSecretsOnTheWorkingTransport(t *testing.T) {
	g, w := &scripted{name: "grpc", err: down}, &scripted{name: "http"}
	a := newAuto(t, time.Hour, g, w)
	if _, err := a.GetSnapshot(context.Background(), &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: true}); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	capable := w.capable
	w.mu.Unlock()
	if !capable {
		t.Fatal("the capability did not reach the transport")
	}
	r, err := a.ReportSecrets(context.Background(), &fleetv1.ReportSecretsRequest{Epoch: "e", Seq: 7})
	if err != nil || r.GetAckedSeq() != 7 || a.Active() != "http" {
		t.Fatalf("ReportSecrets = %v, %v on %s, want acked 7 on http", r, err, a.Active())
	}
}
