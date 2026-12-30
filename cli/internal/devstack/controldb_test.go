// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDocker replaces the one docker function for every call of the package, data side included. Each call is recorded. A call that
// names a real robotelos-dev-* container or volume fails the test: the tests use random names of their own.
type fakeDocker struct {
	t          *testing.T
	calls      [][]string
	containers map[string]string // name -> status
	volumes    map[string]bool
	ports      map[string]string   // name -> published "127.0.0.1:PORT"
	onRun      func(args []string) // called for "docker run"
	inputs     [][]byte            // the stdin of each docker call with input (docker cp -)
}

func installFakeDocker(t *testing.T) *fakeDocker {
	t.Helper()
	f := &fakeDocker{t: t, containers: map[string]string{}, volumes: map[string]bool{}, ports: map[string]string{}}
	prev, prevInput := docker, dockerInput
	docker = f.run
	dockerInput = func(ctx context.Context, stdin []byte, args ...string) (string, error) {
		f.inputs = append(f.inputs, slices.Clone(stdin))
		return f.run(ctx, args...)
	}
	t.Cleanup(func() { docker, dockerInput = prev, prevInput })
	return f
}

func (f *fakeDocker) run(_ context.Context, args ...string) (string, error) {
	f.calls = append(f.calls, slices.Clone(args))
	for _, a := range args {
		if strings.HasPrefix(a, "robotelos-dev-") {
			f.t.Errorf("a test called docker with a real name: %v", args)
			return "", errors.New("refused by the test")
		}
	}
	switch {
	case args[0] == "version":
		return "99.0", nil
	case args[0] == "inspect":
		name := args[len(args)-1]
		if s, ok := f.containers[name]; ok {
			return s, nil
		}
		return "", errors.New("docker inspect: Error: No such object: " + name)
	case args[0] == "volume" && args[1] == "inspect":
		name := args[len(args)-1]
		if f.volumes[name] {
			return name, nil
		}
		return "", errors.New("docker volume: Error: No such volume: " + name)
	case args[0] == "run":
		if f.onRun != nil {
			f.onRun(args)
		}
		name := args[slices.Index(args, "--name")+1]
		f.containers[name] = "running"
		f.volumes[strings.Split(args[slices.Index(args, "-v")+1], ":")[0]] = true
		p := args[slices.Index(args, "-p")+1]
		f.ports[name] = p[:strings.LastIndex(p, ":")]
		return "abc", nil
	case args[0] == "create":
		f.containers[args[slices.Index(args, "--name")+1]] = "created"
		return "abc", nil
	case args[0] == "port":
		return f.ports[args[1]], nil
	case args[0] == "start":
		f.containers[args[1]] = "running"
		return "", nil
	case args[0] == "rm":
		delete(f.containers, args[len(args)-1])
		return "", nil
	case args[0] == "volume" && args[1] == "rm":
		delete(f.volumes, args[len(args)-1])
		return "", nil
	}
	return "", nil
}

// touched reports whether any docker call named name.
func (f *fakeDocker) touched(name string) bool {
	for _, c := range f.calls {
		if slices.Contains(c, name) {
			return true
		}
	}
	return false
}

func writeState(t *testing.T, o Options, mutate func(*State)) {
	t.Helper()
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	mutate(&st)
	if err := saveState(o.StateDir, st); err != nil {
		t.Fatal(err)
	}
}

func readStateFile(t *testing.T, o Options) State {
	t.Helper()
	st, ok, err := readState(o.StateDir)
	if err != nil || !ok {
		t.Fatalf("state: %v %v", ok, err)
	}
	return st
}

// A1: without --issuer-url dev up is the stack of main: no control plane, no second database, no control logins.
func TestUpWithoutAnIssuerRunsOnlyTheDataPlane(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	o.IssuerURL, o.OIDCClientSecret, o.WebAddr, o.FleetGRPCAddr, o.ControlAPIAddr, o.ControlDatabaseURL = "", "", "", "", "", ""
	r := startUp(t, o)
	dp := waitForLine(t, record, dataPlaneBinary)
	killStrays(t, dp)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	lines := recorded(t, record)
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "robotelos-migrate up ") || !strings.HasPrefix(lines[1], "robotelos-migrate roles ") ||
		!strings.HasPrefix(lines[2], "robotelos-data-plane ") {
		t.Fatalf("without an issuer: migrate up, roles, data plane only: %v", lines)
	}
	if n := strings.Count(lines[1], "--role "); n != 3 || strings.Contains(lines[1], "robotelos_dev_web") {
		t.Errorf("only the three data plane logins: %s", lines[1])
	}
	for _, p := range []string{filepath.Join(o.configDir(), "control-plane.env"), o.credentialKeyFile(), o.secretStoreDir()} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists without an issuer: %v", p, err)
		}
	}
	if strings.Contains(r.out.String(), "web (sign-in") || !strings.Contains(r.out.String(), "control plane         not started") {
		t.Errorf("the banner must say that the control plane does not start:\n%s", r.out.String())
	}
}

// A1: a control plane setting without --issuer-url is refused and names --issuer-url.
func TestControlPlaneSettingsWithoutAnIssuerAreRefused(t *testing.T) {
	for _, tc := range []struct {
		flag   string
		change func(*Options)
	}{
		{"--oidc-client-id", func(o *Options) { o.OIDCClientID = "x" }},
		{"--oidc-client-secret-file", func(o *Options) { o.OIDCClientSecret = testClientSecret }},
		{"--web", func(o *Options) { o.WebAddr = "127.0.0.1:18790" }},
		{"--fleet-grpc", func(o *Options) { o.FleetGRPCAddr = "127.0.0.1:18443" }},
		{"--control-api", func(o *Options) { o.ControlAPIAddr = "off" }},
		{"--platform-admin", func(o *Options) { o.PlatformAdmins = []string{"11111111-2222-3333-4444-555555555555"} }},
		{"--control-postgres-port", func(o *Options) { o.ControlPostgresPort = 5998 }},
		{"--keycloak-port", func(o *Options) { o.KeycloakPort = 18081 }},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := testOptions(t, dir)
			o.IssuerURL, o.OIDCClientSecret, o.WebAddr, o.FleetGRPCAddr, o.ControlAPIAddr, o.ControlDatabaseURL = "", "", "", "", "", ""
			tc.change(&o)
			err := upOnce(t, o)
			if err == nil || !strings.Contains(err.Error(), tc.flag) || !strings.Contains(err.Error(), "--issuer-url") {
				t.Fatalf("must be refused naming %s and --issuer-url: %v", tc.flag, err)
			}
			if strings.Contains(err.Error(), testClientSecret) || strings.Contains(err.Error(), controlOwnerPassword) {
				t.Errorf("the refusal repeats a secret: %v", err)
			}
			assertNothingStarted(t, o, record)
		})
	}
}

// A4: plain http is accepted only for a loopback issuer.
func TestAPlainHTTPIssuerMustBeOnLoopback(t *testing.T) {
	for issuer, ok := range map[string]bool{
		"http://127.0.0.1:18081/realms/x":  true,
		"http://localhost:18081/realms/x":  true,
		"http://[::1]:18081/realms/x":      true,
		"https://id.example/realms/x":      true,
		"http://id.example/realms/x":       false,
		"http://10.0.0.1:8080/realms/x":    false,
		"http://127.0.0.1.nip.io/realms/x": false,
	} {
		err := checkIssuerURL(issuer)
		if ok != (err == nil) {
			t.Errorf("%s: ok=%v, got %v", issuer, ok, err)
		}
		if err != nil && !strings.Contains(err.Error(), "https") {
			t.Errorf("%s: the refusal must ask for https: %v", issuer, err)
		}
	}
}

// A2: with an external data database the control plane needs an external database of its own, on another server.
func TestTheControlPlaneNeedsItsOwnPostgreSQLServer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Options)
		want   []string
	}{
		{"external data, no control URL", func(o *Options) { o.ControlDatabaseURL = "" }, []string{"--control-database-url-file", "ROBOTELOS_DEV_CONTROL_DATABASE_URL"}},
		{"same host and port", func(o *Options) {
			o.ControlDatabaseURL = "postgres://postgres:" + controlOwnerPassword + "@127.0.0.1:5999/other?sslmode=disable"
		}, []string{"own PostgreSQL server"}},
		{"localhost is 127.0.0.1", func(o *Options) {
			o.ControlDatabaseURL = "postgres://postgres:" + controlOwnerPassword + "@localhost:5999/other"
		}, []string{"own PostgreSQL server"}},
		{"::1 is 127.0.0.1", func(o *Options) {
			o.ControlDatabaseURL = "postgres://postgres:" + controlOwnerPassword + "@[::1]:5999/other"
		}, []string{"own PostgreSQL server"}},
		{"containers on one port", func(o *Options) {
			o.DatabaseURL, o.ControlDatabaseURL, o.PostgresPort, o.ControlPostgresPort = "", "", 15433, 15433
		}, []string{"own PostgreSQL server"}},
		{"control URL without host", func(o *Options) { o.ControlDatabaseURL = "not a url" }, []string{"--control-database-url-file"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installFakeDocker(t)
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := testOptions(t, dir)
			tc.change(&o)
			err := upOnce(t, o)
			if err == nil {
				t.Fatal("must be refused")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("the refusal lacks %q: %v", w, err)
				}
			}
			if strings.Contains(err.Error(), controlOwnerPassword) || strings.Contains(err.Error(), ownerPassword) {
				t.Errorf("the refusal repeats a password: %v", err)
			}
			assertNothingStarted(t, o, record)
		})
	}
}

// A2: each child holds only URLs of its own server; the control server gets the control chain and only the three control logins.
func TestEachChildHoldsOnlyURLsOfItsOwnServer(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	waitStack(t, record)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	lines := recorded(t, record)
	if len(lines) != 6 || lines[0] != strings.TrimSpace(lines[0]) || !strings.HasPrefix(lines[0], "robotelos-migrate up ") ||
		!strings.HasPrefix(lines[2], "robotelos-migrate up control ") || !strings.HasPrefix(lines[3], "robotelos-migrate roles ") {
		t.Fatalf("order: migrate up, roles, migrate up control, roles, data plane, control plane: %v", lines)
	}
	if strings.Contains(lines[0], "control") || strings.Count(lines[1], "--role ") != 3 || strings.Contains(lines[1], "robotelos_dev_web") {
		t.Errorf("the data server is set up as on main: %v", lines[:2])
	}
	for _, want := range []string{"robotelos_dev_web=robotelos_app", "robotelos_dev_control=robotelos_control", "robotelos_dev_fleet=robotelos_fleet"} {
		if !strings.Contains(lines[3], want) {
			t.Errorf("the control roles lack %s: %s", want, lines[3])
		}
	}
	if strings.Count(lines[3], "--role ") != 3 {
		t.Errorf("only the three control logins on the control server: %s", lines[3])
	}
	urlsIn := func(env map[string]string) []string {
		var out []string
		for k, v := range env {
			if strings.HasSuffix(k, "_URL") && strings.HasPrefix(v, "postgres://") {
				out = append(out, v)
			}
		}
		return out
	}
	for _, u := range urlsIn(envOf(t, record, dataPlaneBinary)) {
		if !strings.Contains(u, "@127.0.0.1:5999/") {
			t.Errorf("the data plane holds a URL of another server: %s", u)
		}
	}
	cp := urlsIn(envOf(t, record, controlPlaneBinary))
	if len(cp) != 3 {
		t.Errorf("the control plane has three database URLs: %v", cp)
	}
	for _, u := range cp {
		if !strings.Contains(u, "@127.0.0.1:5998/robotelos_control") {
			t.Errorf("the control plane holds a URL of another server: %s", u)
		}
	}
	// The migration runs twice, each time with the owner of one server; the last run is the control one.
	if env := envOf(t, record, migrateBinary); !strings.Contains(env["ROBOTELOS_DATABASE_URL"], "@127.0.0.1:5998/") {
		t.Errorf("the last migration is the control server's: %v", env["ROBOTELOS_DATABASE_URL"] != "")
	}
}

// A3/A10: the control plane's stop budget fits in the supervisor's grace period, so dev down never has to kill it.
func TestTheControlPlaneStopBudgetFitsTheGracePeriod(t *testing.T) {
	env, err := controlPlaneEnv(Options{IssuerURL: testIssuer}.withDefaults(), testControlDatabaseURL, State{WebPassword: "a", ControlPassword: "b", FleetPassword: "c"}, []string{"11111111-2222-3333-4444-555555555555"})
	if err != nil {
		t.Fatal(err)
	}
	if env["ROBOTELOS_SHUTDOWN_READINESS_DELAY"] != "0" {
		t.Errorf("the readiness delay must be off: %q", env["ROBOTELOS_SHUTDOWN_READINESS_DELAY"])
	}
	if _, ok := env["ROBOTELOS_TERMINATION_GRACE_PERIOD_SECONDS"]; ok {
		t.Error("the termination grace period must not be set")
	}
	d := func(k string) time.Duration {
		v, err := time.ParseDuration(env[k])
		if err != nil || v < 100*time.Millisecond {
			t.Errorf("%s=%q must be a duration of at least 100ms", k, env[k])
		}
		return v
	}
	accounts := d("ROBOTELOS_SHUTDOWN_ACCOUNTS_HTTP_TIMEOUT") + d("ROBOTELOS_SHUTDOWN_NATIVE_GRPC_TIMEOUT") + d("ROBOTELOS_SHUTDOWN_CLOSE_TIMEOUT")
	fleets := d("ROBOTELOS_SHUTDOWN_FLEETS_GRPC_TIMEOUT") + d("ROBOTELOS_SHUTDOWN_FLEETS_HTTP_TIMEOUT") + d("ROBOTELOS_SHUTDOWN_CLOSE_TIMEOUT")
	longest := max(accounts, fleets) + d("ROBOTELOS_SHUTDOWN_TELEMETRY_TIMEOUT")
	if grace := (Options{}).withDefaults().Grace; longest >= grace {
		t.Fatalf("the stop budget %s does not fit the grace period %s", longest, grace)
	}
}

// A5: without --platform-admin a random id no user has is passed, a new one each start, and the banner says there is none.
func TestWithoutAPlatformAdminARandomIdIsPassed(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	o.PlatformAdmins = nil
	var ids []string
	for range 2 {
		_ = os.Remove(record)
		r := startUp(t, o)
		waitStack(t, record)
		ids = append(ids, envOf(t, record, controlPlaneBinary)["ROBOTELOS_PLATFORM_ADMINS"])
		r.cancel()
		if err := r.wait(t); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.out.String(), "platform admin") || !strings.Contains(r.out.String(), "none") || !strings.Contains(r.out.String(), "--platform-admin") {
			t.Errorf("the banner must say there is no administrator and how to name one:\n%s", r.out.String())
		}
	}
	for _, id := range ids {
		if !uuidRe.MatchString(id) {
			t.Errorf("not a UUID: %q", id)
		}
	}
	if ids[0] == ids[1] || ids[0] == "5a0e6c1b-0c2d-4f0a-9d11-0000000000a4" {
		t.Errorf("a new random id each start, never a public one: %v", ids)
	}
}

// A12: with an external data database Down calls no Docker at all, also with an earlier control record, and says that it remains.
func TestDownWithAnExternalDataDatabaseCallsNoDocker(t *testing.T) {
	for _, volumes := range []bool{false, true} {
		f := installFakeDocker(t)
		o := testOptions(t, t.TempDir())
		writeState(t, o, func(st *State) {
			st.ControlContainer = ContainerRecord{Container: o.ControlContainerName, Volume: o.ControlVolumeName}
		})
		o.IssuerURL = ""
		var out bytes.Buffer
		if err := Down(t.Context(), o, volumes, &out); err != nil {
			t.Fatal(err)
		}
		if len(f.calls) != 0 {
			t.Fatalf("volumes=%v: docker was called: %v", volumes, f.calls)
		}
		if !strings.Contains(out.String(), o.ControlContainerName) || !strings.Contains(out.String(), o.ControlVolumeName) || !strings.Contains(out.String(), "remain") {
			t.Errorf("down must say that the recorded container and volume remain:\n%s", out.String())
		}
		if readStateFile(t, o).ControlContainer.Container == "" {
			t.Error("the record must stay")
		}
	}
}

// A12: without a record Down makes no control Docker call; it reads the state without creating it.
func TestDownWithoutARecordMakesNoControlDockerCall(t *testing.T) {
	f := installFakeDocker(t)
	o := testOptions(t, t.TempDir())
	o.DatabaseURL, o.IssuerURL = "", ""
	f.containers[o.ContainerName] = "running"
	if err := Down(t.Context(), o, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if f.touched(o.ControlContainerName) || f.touched(o.ControlVolumeName) {
		t.Fatalf("a control call without a record: %v", f.calls)
	}
	if !f.touched(o.ContainerName) || !f.touched(o.VolumeName) {
		t.Fatalf("the data container and volume are removed as on main: %v", f.calls)
	}
	if _, err := os.Stat(filepath.Join(o.StateDir, "state.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("down must not create the state: %v", err)
	}
}

// A12: Down without an issuer removes exactly the recorded names; --volumes also the volume, and then clears the record.
func TestDownRemovesExactlyTheRecordedControlContainer(t *testing.T) {
	f := installFakeDocker(t)
	o := testOptions(t, t.TempDir())
	o.DatabaseURL = ""
	recorded := ContainerRecord{Container: "r297-test-recorded-" + randomSuffix(t), Volume: "r297-test-recorded-vol-" + randomSuffix(t)}
	writeState(t, o, func(st *State) { st.ControlContainer = recorded })
	f.containers[recorded.Container] = "running"
	f.volumes[recorded.Volume] = true
	o.IssuerURL = "" // a second terminal knows no issuer

	if err := Down(t.Context(), o, false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.containers[recorded.Container]; ok || !f.volumes[recorded.Volume] {
		t.Fatalf("down removes the container and keeps the volume: %v", f.calls)
	}
	if f.touched(o.ControlContainerName) || f.touched(o.ControlVolumeName) {
		t.Fatalf("only the recorded names may be used: %v", f.calls)
	}
	if readStateFile(t, o).ControlContainer != recorded {
		t.Fatal("down without --volumes keeps the record")
	}
	if err := Down(t.Context(), o, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if f.volumes[recorded.Volume] {
		t.Fatalf("down --volumes removes the recorded volume: %v", f.calls)
	}
	if !readStateFile(t, o).ControlContainer.zero() {
		t.Fatal("down --volumes clears the record")
	}
}

// A12 and notes 2 and 5: up refuses a control container or volume it did not record, before it writes a record.
func TestUpRefusesAForeignControlContainerOrVolume(t *testing.T) {
	for _, kind := range []string{"container", "volume"} {
		t.Run(kind, func(t *testing.T) {
			f := installFakeDocker(t)
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := containerOptions(t, dir)
			if kind == "container" {
				f.containers[o.ControlContainerName] = "exited"
			} else {
				f.volumes[o.ControlVolumeName] = true
			}
			err := upOnce(t, o)
			name := map[string]string{"container": o.ControlContainerName, "volume": o.ControlVolumeName}[kind]
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("up must refuse and name %s: %v", name, err)
			}
			if st, ok, _ := readState(o.StateDir); ok && !st.ControlContainer.zero() {
				t.Fatalf("no record may be written for a foreign %s: %+v", kind, st.ControlContainer)
			}
			for _, c := range f.calls {
				if c[0] == "run" && slices.Contains(c, o.ControlContainerName) {
					t.Fatalf("the foreign container must not be touched: %v", c)
				}
			}
			for _, l := range recorded(t, record) {
				if !strings.HasPrefix(l, "robotelos-migrate ") {
					t.Fatalf("no server may start: %v", l)
				}
			}
		})
	}
}

// containerOptions use both database containers (random names, free high ports) and the fake children.
func containerOptions(t *testing.T, dir string) Options {
	t.Helper()
	o := testOptions(t, dir)
	o.DatabaseURL, o.ControlDatabaseURL = "", ""
	o.PostgresPort, o.ControlPostgresPort = freePort(t), freePort(t)
	return o
}

// A12: up records the control container in the state before it creates it, and runs it with its own env file.
func TestUpRecordsTheControlContainerBeforeCreatingIt(t *testing.T) {
	f := installFakeDocker(t)
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := containerOptions(t, dir)
	var recordedAtRun ContainerRecord
	f.onRun = func(args []string) {
		if slices.Contains(args, o.ControlContainerName) {
			recordedAtRun = readStateFile(t, o).ControlContainer
		}
	}
	r := startUp(t, o)
	waitStack(t, record)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	want := ContainerRecord{Container: o.ControlContainerName, Volume: o.ControlVolumeName}
	if recordedAtRun != want {
		t.Fatalf("the record must exist before docker run: %+v", recordedAtRun)
	}
	if env := envOf(t, record, controlPlaneBinary); !strings.Contains(env["ROBOTELOS_CONTROL_DATABASE_URL"], "@127.0.0.1:"+itoa(o.ControlPostgresPort)+"/robotelos_control") {
		t.Errorf("the control plane uses its container: %v", env["ROBOTELOS_CONTROL_DATABASE_URL"] != "")
	}
	// A second up with the same names finds its own record and starts again.
	_ = os.Remove(record)
	r = startUp(t, o)
	waitStack(t, record)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

// The builders of the second container: its own name, port, volume and env file, with the control owner password only.
func TestTheControlContainerBuilders(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	o.ControlPostgresPort = 15434
	args := dockerRunArgs(o.controlContainer())
	want := []string{
		"run", "-d", "--name", o.ControlContainerName, "--env-file", filepath.Join(o.StateDir, "control-postgres.env"),
		"-p", "127.0.0.1:15434:5432", "-v", o.ControlVolumeName + ":/var/lib/postgresql/data", "postgres:16-alpine",
	}
	if !slices.Equal(args, want) {
		t.Fatalf("args:\n got %v\nwant %v", args, want)
	}
	if data := dockerRunArgs(o.dataContainer()); slices.Contains(data, o.ControlContainerName) || !slices.Contains(data, o.ContainerName) {
		t.Fatalf("data args: %v", data)
	}
	st := State{PostgresPassword: "datapw", ControlPostgresPassword: "controlpw"}
	if err := writeEnvFile(o.controlContainer(), st); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(o.StateDir, "control-postgres.env"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "POSTGRES_PASSWORD=controlpw\nPOSTGRES_DB=robotelos_control\n" {
		t.Fatalf("control env file: %q", raw)
	}
	if got := (Options{}).withDefaults(); got.ControlContainerName != "robotelos-dev-control-postgres" || got.ControlVolumeName != "robotelos-dev-control-pgdata" || got.ControlPostgresPort != 5434 {
		t.Fatalf("defaults: %+v", got)
	}
}

func TestAStateRecordWithAnUnsafeNameIsRefused(t *testing.T) {
	dir := t.TempDir()
	raw, _ := json.Marshal(map[string]any{
		"postgres_password": "aa", "app_password": "bb", "worker_password": "cc", "token": "dd",
		"control_container": map[string]string{"container": "--rm", "volume": "v"},
	})
	if err := os.WriteFile(filepath.Join(dir, "state.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readState(dir); err == nil || !strings.Contains(err.Error(), "control_container") {
		t.Fatalf("a name that is not a Docker name must be refused: %v", err)
	}
}

// handedOut holds the ports freePort already returned: the system may offer a port again once its listener is closed.
var handedOut sync.Map

// freePort returns a free port that no earlier call in this test process returned, so that the two databases of a
// stack never share one.
func freePort(t *testing.T) int {
	t.Helper()
	for range 100 {
		ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		if _, taken := handedOut.LoadOrStore(port, true); !taken {
			return port
		}
	}
	t.Fatal("no free port that was not handed out before")
	return 0
}

func itoa(n int) string { return strconv.Itoa(n) }
