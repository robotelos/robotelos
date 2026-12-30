// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

// fakeProbes answers every check as healthy unless a test overrides a field.
func fakeProbes() Probes {
	return Probes{
		DockerVersion: func(context.Context) (string, error) { return "27.0.1", nil },
		PortFree:      func(string) error { return nil },
		Writable:      func(string) error { return nil },
		Issuer:        func(context.Context, string) error { return nil },
		look: inspector{
			container: func(context.Context, string) (*containerInfo, error) { return nil, nil },
			volume:    func(context.Context, string) (*volumeInfo, error) { return nil, nil },
			holders:   func(context.Context, string) ([]string, error) { return nil, nil },
			port:      func(context.Context, string) (int, error) { return 0, nil },
		},
	}
}

func resultByName(t *testing.T, results []CheckResult, name string) CheckResult {
	t.Helper()
	for _, r := range results {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no check named %q in %+v", name, results)
	return CheckResult{}
}

func TestDoctorPassesWhenEverythingIsReady(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer}.withDefaults()
	results := Doctor(context.Background(), o, fakeProbes())
	for _, r := range results {
		if !r.OK {
			t.Fatalf("check %s failed on a healthy machine: %s", r.Name, r.Detail)
		}
	}
	// docker, docker resources, config file, state directory, postgres, gateway http and grpc, control postgres, web, fleet grpc, control api, identity provider
	if len(results) != 12 {
		t.Fatalf("expected a check per requirement, got %d: %+v", len(results), results)
	}
	for name, detail := range map[string]string{
		"control postgres port": "127.0.0.1:5434", "control plane web port": "127.0.0.1:8090", "fleet grpc port": "127.0.0.1:8443", "control api port": "127.0.0.1:8444", "identity provider": testIssuer,
	} {
		if r := resultByName(t, results, name); !strings.Contains(r.Detail, detail) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestDoctorSkipsTheControlAPIWhenOffAndChecksTheOtherPorts(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer, ControlAPIAddr: "off"}.withDefaults()
	var probed []string
	p := fakeProbes()
	p.PortFree = func(addr string) error { probed = append(probed, addr); return nil }
	for _, r := range Doctor(context.Background(), o, p) {
		if r.Name == "control api port" {
			t.Fatalf("the Control API is off, so there is nothing to check: %+v", r)
		}
	}
	for _, want := range []string{"127.0.0.1:8090", "127.0.0.1:8443"} {
		if !strings.Contains(strings.Join(probed, " "), want) {
			t.Errorf("port %s was not probed: %v", want, probed)
		}
	}
}

// Without an issuer doctor checks nothing of the control plane; with one, an issuer that does not answer and a busy port are reported in one pass.
func TestDoctorReportsTheIdentityProviderWithTheOtherFailures(t *testing.T) {
	dir := t.TempDir()
	busy := func(addr string) error {
		if strings.HasSuffix(addr, ":8090") || strings.HasSuffix(addr, ":8444") {
			return errors.New("address already in use")
		}
		return nil
	}
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), NoControlPlane: true}.withDefaults()
	p := fakeProbes()
	p.PortFree = busy
	asked := false
	p.Issuer = func(context.Context, string) error { asked = true; return nil }
	results := Doctor(context.Background(), o, p)
	// With --no-control-plane none of its checks runs, and nothing is probed.
	for _, r := range results {
		if strings.Contains(r.Name, "control") || r.Name == "fleet grpc port" || r.Name == "identity provider" {
			t.Errorf("a control plane check without an issuer: %+v", r)
		}
	}
	if asked {
		t.Fatal("there is no issuer to probe")
	}

	// The default path: the built-in Keycloak, which needs Docker and its port.
	o.NoControlPlane = false
	if r := resultByName(t, Doctor(context.Background(), o, p), "identity provider"); !r.OK || !strings.Contains(r.Detail, "built-in Keycloak on 127.0.0.1:8081") {
		t.Fatalf("the built-in Keycloak must be checked: %+v", r)
	}
	p.DockerVersion = func(context.Context) (string, error) { return "", errors.New("daemon not running") }
	if r := resultByName(t, Doctor(context.Background(), o, p), "identity provider"); r.OK || !strings.Contains(r.Detail, "--issuer-url") || !strings.Contains(r.Detail, "--no-control-plane") {
		t.Fatalf("without Docker the identity provider fails and names both ways out: %+v", r)
	}
	if asked {
		t.Fatal("the built-in Keycloak is not probed by doctor")
	}
	p = fakeProbes()
	p.PortFree = busy

	o.IssuerURL = testIssuer
	p.Issuer = func(_ context.Context, issuer string) error { return errors.New("cannot reach " + issuer) }
	results = Doctor(context.Background(), o, p)
	if r := resultByName(t, results, "identity provider"); r.OK || !strings.Contains(r.Detail, "cannot reach "+testIssuer) {
		t.Fatalf("an issuer that does not answer must fail: %+v", r)
	}
	if r := resultByName(t, results, "control plane web port"); r.OK {
		t.Errorf("the busy web port must still be reported: %+v", r)
	}
}

func TestDoctorReportsEveryFailureAtOnce(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer}.withDefaults()
	p := fakeProbes()
	p.DockerVersion = func(context.Context) (string, error) { return "", errors.New("daemon not running") }
	p.PortFree = func(addr string) error {
		if strings.HasSuffix(addr, ":8787") {
			return errors.New("address already in use")
		}
		return nil
	}
	results := Doctor(context.Background(), o, p)

	if r := resultByName(t, results, "docker"); r.OK || !strings.Contains(r.Detail, "daemon not running") {
		t.Fatalf("docker: %+v", r)
	}
	if r := resultByName(t, results, "gateway http port"); r.OK || !strings.Contains(r.Detail, "already in use") {
		t.Fatalf("http port: %+v", r)
	}
	if r := resultByName(t, results, "gateway grpc port"); !r.OK {
		t.Fatalf("grpc port is free and must pass: %+v", r)
	}
}

func TestDoctorAcceptsPostgresPortPublishedByOurOwnContainer(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer}.withDefaults()
	p := fakeProbes()
	// The port is busy because our own container runs there: that is a restart, not a conflict.
	p.PortFree = func(addr string) error {
		if strings.HasSuffix(addr, ":5433") {
			return errors.New("address already in use")
		}
		return nil
	}
	writeState(t, o, func(st *State) { st.DataContainer = createdRecord(o.ContainerName, o.VolumeName) })
	labels := map[string]string{"dev.robotelos.installation": readStateFile(t, o).InstallationID}
	p.look.container = func(_ context.Context, name string) (*containerInfo, error) {
		if name != o.ContainerName {
			return nil, nil
		}
		c := containerInfo{ID: "cid", Status: "running", Labels: labels}
		mounts := `[{"Type":"volume","Name":"` + o.VolumeName + `","Destination":"/var/lib/postgresql/data"}]`
		if err := json.Unmarshal([]byte(mounts), &c.Mounts); err != nil {
			t.Error(err)
		}
		return &c, nil
	}
	p.look.port = func(context.Context, string) (int, error) { return 5433, nil }
	r := resultByName(t, Doctor(context.Background(), o, p), "postgres port")
	if !r.OK {
		t.Fatalf("our running container must not fail the port check: %+v", r)
	}
}

func TestDoctorRejectsPostgresPortUsedByAnotherProcess(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer}.withDefaults()
	p := fakeProbes()
	p.PortFree = func(addr string) error {
		if strings.HasSuffix(addr, ":5433") {
			return errors.New("address already in use")
		}
		return nil
	}
	r := resultByName(t, Doctor(context.Background(), o, p), "postgres port")
	if r.OK {
		t.Fatalf("a foreign process on the port must fail: %+v", r)
	}
}

func TestDoctorFailsOnAConfigFileThatDoesNotParse(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	if err := writeSecret(cfg, []byte("contexts: [this is: not yaml")); err != nil {
		t.Fatal(err)
	}
	o := Options{ConfigPath: cfg, StateDir: filepath.Join(dir, "dev")}.withDefaults()
	r := resultByName(t, Doctor(context.Background(), o, fakeProbes()), "config file")
	if r.OK {
		t.Fatalf("a broken config file must fail the check: %+v", r)
	}
}

func TestDoctorSkipsGRPCWhenDisabled(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), GRPCAddr: "off"}.withDefaults()
	for _, r := range Doctor(context.Background(), o, fakeProbes()) {
		if r.Name == "gateway grpc port" {
			t.Fatalf("gRPC is off, so there is nothing to check: %+v", r)
		}
	}
}

func TestDoctorReportsAnUnwritableStateDirectory(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer}.withDefaults()
	p := fakeProbes()
	p.Writable = func(string) error { return errors.New("permission denied") }
	r := resultByName(t, Doctor(context.Background(), o, p), "state directory")
	if r.OK {
		t.Fatalf("an unwritable state directory must fail: %+v", r)
	}
}

// The real probes must be usable on a machine without Docker: they report, they do not panic.
func TestRealPortProbeDetectsABusyPort(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("cannot open a loopback port here:", err)
	}
	defer func() { _ = ln.Close() }()
	if err := PortFree(ln.Addr().String()); err == nil {
		t.Fatal("a port that is listening must not be reported free")
	}
}

func TestPreflightNamesEveryFailedCheck(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer}.withDefaults()
	p := fakeProbes()
	p.DockerVersion = func(context.Context) (string, error) { return "", errors.New("daemon not running") }
	p.PortFree = func(_ string) error { return errors.New("in use") }
	err := preflight(context.Background(), o, p)
	if err == nil {
		t.Fatal("preflight must refuse to start when checks fail")
	}
	for _, want := range []string{"docker", "gateway http port", "postgres port"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the error must name %q: %v", want, err)
		}
	}
}

func TestPreflightPassesOnAHealthyMachine(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev"), IssuerURL: testIssuer}.withDefaults()
	if err := preflight(context.Background(), o, fakeProbes()); err != nil {
		t.Fatal(err)
	}
}
