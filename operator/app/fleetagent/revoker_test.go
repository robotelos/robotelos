// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/secretrevoke"
)

func TestLoadConfigRevokerDatabase(t *testing.T) {
	files := map[string]string{"/run/cred": "mfl_secret", "/run/revoker-url": "postgres://revoker:pw@db:5432/robotelos_data\n"}
	m := valid()
	if cfg, err := loadConfig(env(m), reader(files)); err != nil || cfg.revokerDatabaseURL != "" {
		t.Fatalf("without the variable: cfg.revokerDatabaseURL = %q, %v; want none (every revocation is then UNRESOLVED)", cfg.revokerDatabaseURL, err)
	}
	m["ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE"] = "/run/revoker-url"
	cfg, err := loadConfig(env(m), reader(files))
	if err != nil || cfg.revokerDatabaseURL != "postgres://revoker:pw@db:5432/robotelos_data" {
		t.Fatalf("cfg.revokerDatabaseURL = %q, %v", cfg.revokerDatabaseURL, err)
	}
	if cfg.dataDatabaseURL != "" || cfg.releaseDir == "" {
		t.Fatal("the revoker's URL must not change where releases go: it is independent of the release writer's")
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"unreadable":         {map[string]string{"/run/cred": "c"}, "read ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE"},
		"empty":              {map[string]string{"/run/cred": "c", "/run/revoker-url": " \n"}, "ROBOTELOS_FLEET_REVOKER_DATABASE_URL_FILE is empty"},
		"not a postgres URL": {map[string]string{"/run/cred": "c", "/run/revoker-url": "mysql://u:secretpw@h/db"}, "postgres:// URL"},
	} {
		_, err := loadConfig(env(m), reader(c.files))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "secretpw") {
			t.Errorf("%s: the error shows the URL's password: %v", name, err)
		}
	}
}

type recordingStoreRevoker struct{ got secretrevoke.Revocation }

func (r *recordingStoreRevoker) Revoke(_ context.Context, rv secretrevoke.Revocation) error {
	r.got = rv
	return nil
}

func TestTheRevokerAdapterPassesEveryField(t *testing.T) {
	rec := &recordingStoreRevoker{}
	var a fleet.SecretRevoker = revokerAdapter{rec}
	in := fleet.SecretRevocation{AccountID: "acc", Environment: "prod", SecretRef: "secret://models/m-1", VersionID: "ver"}
	if err := a.Revoke(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	want := secretrevoke.Revocation{AccountID: "acc", Environment: "prod", SecretRef: "secret://models/m-1", VersionID: "ver"}
	if rec.got != want {
		t.Fatalf("revoked %+v, want %+v", rec.got, want)
	}
}

func TestNoRevokerURLMeansNoRevoker(t *testing.T) {
	r, closePool, err := newRevoker(t.Context(), "")
	if err != nil || r != nil {
		t.Fatalf("newRevoker(\"\") = %v, %v; want no revoker and no error", r, err)
	}
	closePool()
}

func TestAnInvalidRevokerURLIsRefusedWithoutShowingIt(t *testing.T) {
	_, _, err := newRevoker(t.Context(), "postgres://u:secretpw@h:notaport/db")
	if err == nil || strings.Contains(err.Error(), "secretpw") {
		t.Fatalf("err = %v, want a refusal that does not show the URL", err)
	}
}
