// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
)

func TestOutputFlagAcceptsTextAndJSONOnly(t *testing.T) {
	for _, v := range []string{"", "text", "json"} {
		if err := validateOutput(v); err != nil {
			t.Fatalf("%q must be accepted: %v", v, err)
		}
	}
	if err := validateOutput("yaml"); err == nil {
		t.Fatal("unknown formats must be refused")
	}
}

func TestContextListJSON(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	f := cliconfig.File{}
	if err := f.SetContext("local", cliconfig.Cluster{Server: "http://127.0.0.1:8787"}, cliconfig.User{TokenEnv: "T"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.SetContext("prod", cliconfig.Cluster{Server: "https://robotelos.example.com"}, cliconfig.User{TokenEnv: "T"}, "acme"); err != nil {
		t.Fatal(err)
	}
	_ = f.UseContext("prod")
	if err := cliconfig.Save(cfg, f); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(t.Context(), []string{"context", "list", "-o", "json"}, &out, &out, func(k string) string {
		if k == "ROBOTELOS_CONFIG" {
			return cfg
		}
		return ""
	}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Current  string `json:"current"`
		Contexts []struct {
			Name    string `json:"name"`
			Server  string `json:"server"`
			Project string `json:"project"`
			Current bool   `json:"current"`
		} `json:"contexts"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if got.Current != "prod" || len(got.Contexts) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, c := range got.Contexts {
		if c.Name == "prod" && (!c.Current || c.Project != "acme" || c.Server != "https://robotelos.example.com") {
			t.Fatalf("prod entry: %+v", c)
		}
	}
}

func TestMigrateStatusJSON(t *testing.T) {
	ms := []migrate.Migration{
		{Version: "20261113120000", Name: "20261113120000_a.sql", Checksum: "aa"},
		{Version: "20261113120100", Name: "20261113120100_b.sql", Checksum: "bb"},
	}
	report := migrate.Compare(ms, map[string]string{"20261113120000": "aa", "20990101000000": "zz"})
	var out bytes.Buffer
	if err := writeMigrateStatusJSON(&out, report); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Entries []struct {
			Version string `json:"version"`
			File    string `json:"file"`
			State   string `json:"state"`
		} `json:"entries"`
		Orphans []string `json:"orphans"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if len(got.Entries) != 2 || got.Entries[0].State != "applied" || got.Entries[1].State != "pending" {
		t.Fatalf("entries: %+v", got.Entries)
	}
	if len(got.Orphans) != 1 || got.Orphans[0] != "20990101000000" {
		t.Fatalf("orphans: %v", got.Orphans)
	}
}

func TestDevStatusJSON(t *testing.T) {
	var out bytes.Buffer
	if err := writeDevStatusJSON(&out, "running", "127.0.0.1:8787", "127.0.0.1:8788", 5433); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"container": "running"`) && !strings.Contains(out.String(), `"container":"running"`) {
		t.Fatalf("container state missing: %s", out.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if got["postgres_port"].(float64) != 5433 {
		t.Fatalf("%v", got)
	}
}
