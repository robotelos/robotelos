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
	"github.com/robotelos/robotelos/runtime/internal/devstack"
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

func TestDevStatusJSON(t *testing.T) {
	var out bytes.Buffer
	o := devstack.Options{
		HTTPAddr: "127.0.0.1:8787", GRPCAddr: "127.0.0.1:8788", PostgresPort: 5433,
		WebAddr: "127.0.0.1:8090", FleetGRPCAddr: "127.0.0.1:8443", ControlAPIAddr: "off",
	}
	if err := writeDevStatusJSON(&out, "running", o); err != nil {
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
	for k, want := range map[string]string{
		"http": "127.0.0.1:8787", "grpc": "127.0.0.1:8788", "web": "127.0.0.1:8090", "fleet_grpc": "127.0.0.1:8443", "control_api": "off",
	} {
		if got[k] != want {
			t.Errorf("%s = %v, want %s", k, got[k], want)
		}
	}
}
