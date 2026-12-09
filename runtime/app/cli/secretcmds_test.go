// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/grpc"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

const (
	testSecretID      = "22222222-2222-2222-2222-222222222222"
	testSecretVersion = "33333333-3333-3333-3333-333333333333"
)

// fakeSecrets records the requests and answers with fixed versions. It holds a grant token that must never be printed.
type fakeSecrets struct {
	controlplanev1.SecretsClient
	revoked []*controlplanev1.RevokeSecretVersionRequest
	got     []*controlplanev1.GetSecretRequest
}

func (f *fakeSecrets) RevokeSecretVersion(_ context.Context, r *controlplanev1.RevokeSecretVersionRequest, _ ...grpc.CallOption) (*controlplanev1.SecretVersion, error) {
	f.revoked = append(f.revoked, r)
	return &controlplanev1.SecretVersion{VersionId: r.GetVersionId(), Environment: "dev", State: controlplanev1.SecretVersionState_SECRET_VERSION_STATE_PENDING}, nil
}

func (f *fakeSecrets) GetSecret(_ context.Context, r *controlplanev1.GetSecretRequest, _ ...grpc.CallOption) (*controlplanev1.Secret, error) {
	f.got = append(f.got, r)
	return &controlplanev1.Secret{Id: r.GetId(), Versions: []*controlplanev1.SecretVersion{
		{VersionId: testSecretVersion, Environment: "dev", State: controlplanev1.SecretVersionState_SECRET_VERSION_STATE_REVOKED},
		{VersionId: "44444444-4444-4444-4444-444444444444", Environment: "prod", State: controlplanev1.SecretVersionState_SECRET_VERSION_STATE_GRANTED},
	}}, nil
}

func TestRevokeSecretCallsTheAPIAndPrintsTheState(t *testing.T) {
	f := &fakeSecrets{}
	out, err := runInvocation(t, platformClients{Secrets: f}, "revoke", "secret", testSecretID, testSecretVersion, "--account", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.revoked) != 1 || f.revoked[0].GetAccountId() != testAccount || f.revoked[0].GetId() != testSecretID || f.revoked[0].GetVersionId() != testSecretVersion {
		t.Fatalf("requests = %v", f.revoked)
	}
	if want := "secret/" + testSecretID + " version " + testSecretVersion + " (dev): PENDING\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

func TestRevokeSecretPrintsJSON(t *testing.T) {
	out, err := runInvocation(t, platformClients{Secrets: &fakeSecrets{}}, "revoke", "secret", testSecretID, testSecretVersion, "--account", testAccount, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %q", out)
	}
	if got["versionId"] != testSecretVersion || got["environment"] != "dev" || got["state"] != "SECRET_VERSION_STATE_PENDING" || len(got) != 3 {
		t.Errorf("JSON = %v", got)
	}
}

func TestRevokeSecretUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no version":     {"revoke", "secret", testSecretID},
		"too many words": {"revoke", "secret", testSecretID, testSecretVersion, "extra"},
		"bad output":     {"revoke", "secret", testSecretID, testSecretVersion, "-o", "yaml"},
		"a path as id":   {"revoke", "secret", "models/" + testSecretID, testSecretVersion},
	} {
		f := &fakeSecrets{}
		if _, err := runInvocation(t, platformClients{Secrets: f}, args...); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if len(f.revoked) != 0 {
			t.Errorf("%s: the API was called", name)
		}
	}
	// The rollout form still works and names both forms in its usage.
	if _, err := runInvocation(t, platformClients{}, "revoke", "nothing", "x"); err == nil || !strings.Contains(err.Error(), "revoke secret") {
		t.Errorf("an unknown kind: %v", err)
	}
}

func TestGetSecretPrintsTheStatePerEnvironment(t *testing.T) {
	f := &fakeSecrets{}
	out, err := runInvocation(t, platformClients{Secrets: f}, "get", "secret", testSecretID, "--account", testAccount)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.got) != 1 || f.got[0].GetId() != testSecretID || f.got[0].GetAccountId() != testAccount {
		t.Fatalf("requests = %v", f.got)
	}
	for _, want := range []string{"VERSION", "ENVIRONMENT", "STATE", testSecretVersion + "  dev", "REVOKED", "prod", "GRANTED"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	js, err := runInvocation(t, platformClients{Secrets: f}, "get", "secret", testSecretID, "--account", testAccount, "-o", "json")
	var decoded struct {
		ID       string           `json:"id"`
		Versions []map[string]any `json:"versions"`
	}
	if err == nil {
		err = json.Unmarshal([]byte(js), &decoded)
	}
	if err != nil || decoded.ID != testSecretID || len(decoded.Versions) != 2 || decoded.Versions[0]["state"] != "SECRET_VERSION_STATE_REVOKED" || len(decoded.Versions[0]) != 3 {
		t.Errorf("JSON = %s (%v)", js, err)
	}
	if _, err := runInvocation(t, platformClients{Secrets: f}, "get", "secret"); err == nil {
		t.Error("get secret without an id: accepted")
	}
}
