// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fileSnap is the content and modification time of a file, to prove that a file was not rewritten.
type fileSnap struct {
	Content string
	ModTime time.Time
}

func snapshot(t *testing.T, paths ...string) map[string]fileSnap {
	t.Helper()
	out := map[string]fileSnap{}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		out[p] = fileSnap{Content: string(raw), ModTime: info.ModTime()}
	}
	return out
}

// envOf reads the environment a fake recorded and keeps the ROBOTELOS_ variables.
func envOf(t *testing.T, record, binary string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(record + "." + binary + ".env")
	if err != nil {
		t.Fatal(err)
	}
	return robotelosVars(string(raw))
}

func robotelosVars(body string) map[string]string {
	out := map[string]string{}
	for l := range strings.SplitSeq(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if ok && strings.HasPrefix(strings.ToUpper(k), "ROBOTELOS_") {
			out[k] = v
		}
	}
	return out
}

// assertNothingStarted proves that a refused dev up left no trace: no child ran, and no claim, state or config exists.
func assertNothingStarted(t *testing.T, o Options, record string) {
	t.Helper()
	if lines := recorded(t, record); len(lines) != 0 {
		t.Fatalf("nothing may start: %v", lines)
	}
	for _, p := range []string{o.pidFile(), filepath.Join(o.StateDir, "state.json"), o.configDir()} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after a refusal: %v", p, err)
		}
	}
}

func upOnce(t *testing.T, o Options) error {
	t.Helper()
	return Up(t.Context(), o, slog.New(slog.NewTextHandler(io.Discard, nil)), io.Discard)
}

func TestUpRefusesAnInvalidControlPlaneConfigurationBeforeAnythingStarts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Options)
		want   []string
	}{
		{"issuer is not a URL", func(o *Options) { o.IssuerURL = "keycloak.local/realms/x" }, []string{"--issuer-url"}},
		{"issuer has another scheme", func(o *Options) { o.IssuerURL = "ftp://127.0.0.1/realms/x" }, []string{"--issuer-url"}},
		{"no client secret", func(o *Options) { o.OIDCClientSecret = "" }, []string{"--oidc-client-secret-file", "ROBOTELOS_DEV_OIDC_CLIENT_SECRET"}},
		{"web is not loopback", func(o *Options) { o.WebAddr = "0.0.0.0:18790" }, []string{"--web"}},
		{"web is an IPv6 loopback the redirect rule refuses", func(o *Options) { o.WebAddr = "[::1]:18790" }, []string{"--web"}},
		{"fleet gRPC is not loopback", func(o *Options) { o.FleetGRPCAddr = ":18443" }, []string{"--fleet-grpc"}},
		{"control API is not loopback", func(o *Options) { o.ControlAPIAddr = "10.0.0.1:18444" }, []string{"--control-api"}},
		{"platform admin is not a UUID", func(o *Options) { o.PlatformAdmins = []string{"dev@robotelos.ai"} }, []string{"--platform-admin", "dev@robotelos.ai"}},
		{"web equals gateway HTTP", func(o *Options) { o.WebAddr = o.HTTPAddr }, []string{"127.0.0.1:18787", "--web", "--http"}},
		{"fleet equals control API", func(o *Options) { o.ControlAPIAddr = o.FleetGRPCAddr }, []string{"--fleet-grpc", "--control-api"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := testOptions(t, dir)
			tc.change(&o)
			err := upOnce(t, o)
			if err == nil {
				t.Fatal("the configuration must be refused")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal lacks %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), testClientSecret) {
				t.Errorf("the refusal shows the client secret: %v", err)
			}
			assertNothingStarted(t, o, record)
		})
	}
}

// An address that is off is not a listen address, so two of them are not a conflict.
func TestTwoAddressesThatAreOffAreNoConflict(t *testing.T) {
	o := testOptions(t, t.TempDir())
	o.GRPCAddr, o.ControlAPIAddr = "off", "off"
	if err := validateControlPlane(o.withDefaults()); err != nil {
		t.Fatalf("off is not an address: %v", err)
	}
}

func TestUpRefusesAnIssuerThatIsNotReachableOrNotTheGivenOne(t *testing.T) {
	for _, tc := range []struct {
		name  string
		probe error
		want  []string
	}{
		{"unreachable", errors.New("connection refused"), []string{testIssuer, "connection refused"}},
		{"another issuer", errIssuerMismatch(testIssuer, "http://127.0.0.1:1/realms/other"), []string{testIssuer, "http://127.0.0.1:1/realms/other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := testOptions(t, dir)
			var asked string
			o.probeIssuer = func(_ context.Context, issuer string) error { asked = issuer; return tc.probe }
			err := upOnce(t, o)
			if err == nil {
				t.Fatal("an issuer that does not answer must stop dev up")
			}
			if asked != testIssuer {
				t.Fatalf("the probe must ask the given issuer, asked %q", asked)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal lacks %q: %v", want, err)
				}
			}
			assertNothingStarted(t, o, record)
		})
	}
}

// The real probe reads the discovery document and compares its issuer with the given URL exactly.
func TestTheIssuerProbeReadsTheDiscoveryDocument(t *testing.T) {
	var issuer, body string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/realms/dev/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	issuer = srv.URL + "/realms/dev"
	doc := func(iss string) string { raw, _ := json.Marshal(map[string]string{"issuer": iss}); return string(raw) }

	body = doc(issuer)
	if err := fetchIssuer(t.Context(), issuer); err != nil {
		t.Fatalf("a matching document must pass: %v", err)
	}
	if err := fetchIssuer(t.Context(), issuer+"/"); err == nil || !strings.Contains(err.Error(), issuer+"/") || !strings.Contains(err.Error(), issuer) {
		t.Fatalf("an issuer that differs only by a slash differs: %v", err)
	}
	body = doc(srv.URL + "/realms/other")
	if err := fetchIssuer(t.Context(), issuer); err == nil || !strings.Contains(err.Error(), srv.URL+"/realms/other") || !strings.Contains(err.Error(), issuer) {
		t.Fatalf("a mismatch must name both issuers: %v", err)
	}
	body = "{not json"
	if err := fetchIssuer(t.Context(), issuer); err == nil || !strings.Contains(err.Error(), issuer) {
		t.Fatalf("invalid JSON must fail and name the issuer: %v", err)
	}
	body, status = doc(issuer), http.StatusInternalServerError
	if err := fetchIssuer(t.Context(), issuer); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("a status other than 200 must fail: %v", err)
	}
	status = http.StatusOK
	if err := fetchIssuer(t.Context(), srv.URL+"/realms/missing"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404 must fail: %v", err)
	}

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + ln.Addr().String() + "/realms/dev"
	_ = ln.Close()
	if err := fetchIssuer(t.Context(), closed); err == nil || !strings.Contains(err.Error(), closed) {
		t.Fatalf("a closed port must fail and name the issuer: %v", err)
	}
}

func TestTheIssuerProbeEndsWithItsContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	err := fetchIssuer(ctx, srv.URL+"/realms/dev")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled probe must return the cancellation: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("the probe did not end with its context: %v", d)
	}
}

func TestAControlPlaneOfAnotherVersionIsRefused(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	fakeBinary(t, dir, "robotelos-control-plane", fakeConfig{Version: versionLine("robotelos-control-plane", "9.9.9"), Record: record, Block: true})
	o := testOptions(t, dir)
	o.runVersion = nil
	err := upOnce(t, o)
	if err == nil || !strings.Contains(err.Error(), "robotelos-control-plane") || !strings.Contains(err.Error(), "9.9.9") || !strings.Contains(err.Error(), "1.2.3") {
		t.Fatalf("the refusal must name the control plane and both versions: %v", err)
	}
	if lines := recorded(t, record); len(lines) != 0 {
		t.Fatalf("nothing may start: %v", lines)
	}
}

func TestAMissingControlPlaneIsNamedWithTheServerArchive(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "record.txt")
	fakeBinary(t, dir, "robotelos-migrate", fakeConfig{Version: versionLine("robotelos-migrate", "1.2.3"), Record: record})
	fakeBinary(t, dir, "robotelos-data-plane", fakeConfig{Version: versionLine("robotelos-data-plane", "1.2.3"), Record: record, Block: true})
	o := testOptions(t, dir)
	o.runVersion = nil
	err := upOnce(t, o)
	if err == nil || !strings.Contains(err.Error(), "robotelos-control-plane") || !strings.Contains(err.Error(), "robotelos-server_1.2.3_") {
		t.Fatalf("a missing control plane must be named with the archive: %v", err)
	}
	if lines := recorded(t, record); len(lines) != 0 {
		t.Fatalf("nothing may start: %v", lines)
	}
}

// The control plane's environment is exactly its configuration, in the process and in its config file.
func TestTheControlPlaneGetsExactlyItsConfiguration(t *testing.T) {
	for _, api := range []string{"127.0.0.1:18444", "off"} {
		t.Run("control api "+api, func(t *testing.T) {
			dir := t.TempDir()
			record := fakeServer(t, dir)
			o := testOptions(t, dir)
			o.ControlAPIAddr = api
			o.PlatformAdmins = []string{"5a0e6c1b-0c2d-4f0a-9d11-0000000000a4", "11111111-2222-3333-4444-555555555555"}
			r := startUp(t, o)
			waitStack(t, record)

			st, err := LoadOrCreateState(o.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				"ROBOTELOS_CONTROLPLANE_ROLES":      "accounts,reconciler,fleets",
				"ROBOTELOS_ENVIRONMENT":             "development",
				"ROBOTELOS_WEB_HTTP_ADDR":           "127.0.0.1:18790",
				"ROBOTELOS_WEB_DATABASE_URL":        "postgres://robotelos_dev_web:" + st.WebPassword + "@127.0.0.1:5998/robotelos_control?sslmode=disable",
				"ROBOTELOS_WEB_OIDC_ISSUER":         testIssuer,
				"ROBOTELOS_WEB_OIDC_CLIENT_ID":      "robotelos-web",
				"ROBOTELOS_WEB_OIDC_CLIENT_SECRET":  testClientSecret,
				"ROBOTELOS_WEB_OIDC_REDIRECT_URL":   "http://127.0.0.1:18790/auth/callback",
				"ROBOTELOS_WEB_COOKIE_SECURE":       "false",
				"ROBOTELOS_WEB_CREDENTIAL_KEY_FILE": filepath.Join(o.StateDir, "credentials", "credential-key"),
				"ROBOTELOS_WEB_SECRET_STORE_DIR":    filepath.Join(o.StateDir, "secret-store"),
				"ROBOTELOS_CONTROL_DATABASE_URL":    "postgres://robotelos_dev_control:" + st.ControlPassword + "@127.0.0.1:5998/robotelos_control?sslmode=disable",
				"ROBOTELOS_PLATFORM_ADMINS":         "5a0e6c1b-0c2d-4f0a-9d11-0000000000a4,11111111-2222-3333-4444-555555555555",
				"ROBOTELOS_FLEET_DATABASE_URL":      "postgres://robotelos_dev_fleet:" + st.FleetPassword + "@127.0.0.1:5998/robotelos_control?sslmode=disable",
				"ROBOTELOS_FLEET_GRPC_ADDR":         "127.0.0.1:18443",
			}
			maps.Copy(want, controlPlaneShutdown)
			if api != "off" {
				want["ROBOTELOS_API_GRPC_ADDR"] = api
				want["ROBOTELOS_API_OIDC_AUDIENCE"] = "robotelos-api"
			}
			if got := envOf(t, record, controlPlaneBinary); !reflect.DeepEqual(got, want) {
				t.Errorf("environment of the control plane:\n got %v\nwant %v", got, want)
			}
			conf, err := os.ReadFile(filepath.Join(o.StateDir, "config", "control-plane.env"))
			if err != nil {
				t.Fatal(err)
			}
			if got := robotelosVars(string(conf)); !reflect.DeepEqual(got, want) {
				t.Errorf("config/control-plane.env:\n got %v\nwant %v", got, want)
			}
			if !bytes.Equal(conf, envFileBody(want)) {
				t.Errorf("the config file must be the sorted KEY=VALUE lines:\n%s", conf)
			}
			r.cancel()
			if err := r.wait(t); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Each process gets only what it needs: the control plane no owner and no gateway secret, the data plane no control plane secret,
// the migration no client secret, and no ROBOTELOS_ variable of the CLI's own environment reaches a child.
func TestEachChildGetsOnlyItsOwnSecrets(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	t.Setenv("ROBOTELOS_WEB_PUBLIC_URL", "https://leaked.example")
	t.Setenv("ROBOTELOS_WEB_OIDC_CLIENT_SECRET", "secret-of-the-shell")
	t.Setenv("ROBOTELOS_DATABASE_URL", "postgres://postgres:"+ownerPassword+"@elsewhere/robotelos")
	r := startUp(t, o)
	waitStack(t, record)
	st, err := LoadOrCreateState(o.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	read := func(p string) string {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	controlEnv, controlConf := read(record+".robotelos-control-plane.env"), read(filepath.Join(o.StateDir, "config", "control-plane.env"))
	for name, body := range map[string]string{"environment": controlEnv, "config file": controlConf} {
		for _, bad := range []string{
			ownerPassword, controlOwnerPassword, st.PostgresPassword, "postgres://postgres", "@127.0.0.1:5999", st.AppPassword, st.WorkerPassword, st.EnginePassword,
			"robotelos_dev_app", "robotelos_dev_worker", "robotelos_dev_engine", "GATEWAY", o.tokensFile(), st.Token,
			"https://leaked.example", "secret-of-the-shell", "ROBOTELOS_DATABASE_URL=",
		} {
			if strings.Contains(body, bad) {
				t.Errorf("the control plane's %s holds %q", name, bad)
			}
		}
	}
	dataEnv, dataConf := read(record+".robotelos-data-plane.env"), read(filepath.Join(o.StateDir, "config", "data-plane.env"))
	for name, body := range map[string]string{"environment": dataEnv, "config file": dataConf} {
		for _, bad := range []string{
			testClientSecret, "secret-of-the-shell", st.WebPassword, st.ControlPassword, st.FleetPassword, controlOwnerPassword, "@127.0.0.1:5998",
			"robotelos_dev_web", "robotelos_dev_control", "robotelos_dev_fleet", "ROBOTELOS_WEB_", "https://leaked.example",
		} {
			if strings.Contains(body, bad) {
				t.Errorf("the data plane's %s holds %q", name, bad)
			}
		}
	}
	migrateEnv := read(record + ".robotelos-migrate.env")
	for _, bad := range []string{testClientSecret, "secret-of-the-shell", "ROBOTELOS_WEB_"} {
		if strings.Contains(migrateEnv, bad) {
			t.Errorf("robotelos-migrate's environment holds %q", bad)
		}
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
}

// The client secret is never on a command line, never printed and never logged.
func TestTheClientSecretIsNeverOnACommandLineOrInTheOutput(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	waitStack(t, record)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	for _, l := range recorded(t, record) {
		if strings.Contains(l, testClientSecret) {
			t.Errorf("a command line holds the client secret: %s", l)
		}
	}
	if !strings.Contains(r.out.String(), "control plane") || strings.Contains(r.out.String(), testClientSecret) {
		t.Errorf("the banner must name the control plane and never the secret:\n%s", r.out.String())
	}
	if r.log.String() == "" || strings.Contains(r.log.String(), testClientSecret) {
		t.Errorf("the log must not hold the client secret:\n%s", r.log.String())
	}
	logs, err := os.ReadDir(o.logDir())
	if err != nil || len(logs) == 0 {
		t.Fatalf("logs: %v", err)
	}
	for _, e := range logs {
		raw, err := os.ReadFile(filepath.Join(o.logDir(), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(testClientSecret)) {
			t.Errorf("logs/%s holds the client secret", e.Name())
		}
	}
}

func TestTheBannerNamesTheControlPlaneAddressesAndTheIssuer(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	waitStack(t, record)
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"http://127.0.0.1:18790", "127.0.0.1:18443", "127.0.0.1:18444", testIssuer,
		filepath.Join(o.StateDir, "config", "control-plane.env"), filepath.Join(o.StateDir, "logs", "control-plane.log"),
	} {
		if !strings.Contains(r.out.String(), want) {
			t.Errorf("the banner lacks %q:\n%s", want, r.out.String())
		}
	}
}

// The credential key is made once and kept: a second start, a stop and dev down leave it as it was, and so the secret store.
func TestTheCredentialKeyIsMadeOnceAndKept(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	keyPath := filepath.Join(o.StateDir, "credentials", "credential-key")
	storeDir := filepath.Join(o.StateDir, "secret-store")

	r := startUp(t, o)
	waitStack(t, record)
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw))); err != nil || len(key) != 32 {
		t.Fatalf("the key must be base64 of 32 bytes: %d bytes, %v", len(key), err)
	}
	if info, err := os.Stat(storeDir); err != nil || !info.IsDir() {
		t.Fatalf("the secret store directory must exist: %v", err)
	}
	if err := os.WriteFile(filepath.Join(storeDir, "kept"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, keyPath)
	time.Sleep(20 * time.Millisecond) // a rewrite would get a later modification time

	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	r = startUp(t, o)
	waitStack(t, record)
	if err := Down(t.Context(), o, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, keyPath); !reflect.DeepEqual(before, after) {
		t.Fatalf("the credential key was rewritten:\nbefore %v\nafter  %v", before, after)
	}
	if _, err := os.Stat(filepath.Join(storeDir, "kept")); err != nil {
		t.Fatalf("the secret store must survive dev up and dev down --volumes: %v", err)
	}
}

func TestAnOldStateGetsTheControlPlanePasswordsAndKeepsItsValues(t *testing.T) {
	dir := t.TempDir()
	old := `{"postgres_password":"aa01","app_password":"bb02","worker_password":"cc03","engine_password":"dd04","token":"ee05"}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := LoadOrCreateState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first.PostgresPassword != "aa01" || first.AppPassword != "bb02" || first.WorkerPassword != "cc03" || first.EnginePassword != "dd04" || first.Token != "ee05" {
		t.Fatalf("the old values must stay: %+v", first)
	}
	for name, v := range map[string]string{"web": first.WebPassword, "control": first.ControlPassword, "fleet": first.FleetPassword} {
		if len(v) < 32 || !hexRe.MatchString(v) {
			t.Errorf("the %s password must be made, as lowercase hex: %q", name, v)
		}
	}
	if first.WebPassword == first.ControlPassword || first.ControlPassword == first.FleetPassword {
		t.Fatal("each login needs a password of its own")
	}
	second, err := LoadOrCreateState(dir)
	if err != nil || second != first {
		t.Fatalf("a second load must return the same values: %+v %v", second, err)
	}
	bad := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", Token: "dd", FleetPassword: "NOT HEX"}
	if err := bad.validate(); err == nil || !strings.Contains(err.Error(), "fleet_password") {
		t.Fatalf("a password that is not hex must be refused: %v", err)
	}
}

// A control plane that exits by itself fails dev up with its name and log, and the data plane does not outlive it.
func TestAControlPlaneThatExitsStopsTheDataPlane(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	fakeBinary(t, dir, "robotelos-control-plane", fakeConfig{Version: versionLine("robotelos-control-plane", "1.2.3"), Record: record, Exit: 2, FailAfterMs: 300})
	o := testOptions(t, dir)
	r := startUp(t, o)
	dp := waitForLine(t, record, dataPlaneBinary)
	killStrays(t, dp)
	err := r.wait(t)
	if err == nil || !strings.Contains(err.Error(), "robotelos-control-plane") || !strings.Contains(err.Error(), filepath.Join("logs", "control-plane.log")) {
		t.Fatalf("up must fail and name the control plane and its log: %v", err)
	}
	if alive(dp) {
		t.Fatal("the data plane outlived the failed control plane")
	}
	if _, statErr := os.Stat(o.pidFile()); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the pid file must be gone: %v", statErr)
	}
}

// A second child that cannot be started at all must not leave the first one running.
func TestASecondChildThatCannotStartStopsTheFirst(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir).withDefaults()
	sup := newSupervisor(o, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := sup.claim(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	specs := []Spec{
		{Name: "data-plane", Path: filepath.Join(dir, exeName(dataPlaneBinary)), LogPath: filepath.Join(o.logDir(), "data-plane.log")},
		{Name: "control-plane", Path: filepath.Join(dir, "missing", exeName(controlPlaneBinary)), LogPath: filepath.Join(o.logDir(), "control-plane.log")},
	}
	err := sup.run(t.Context(), specs)
	if err == nil || !strings.Contains(err.Error(), "start control-plane") {
		t.Fatalf("run must fail on the second child: %v", err)
	}
	for _, l := range recorded(t, record) {
		pid, perr := strconv.Atoi(l[strings.LastIndex(l, " ")+1:])
		if perr == nil && alive(pid) {
			_ = forceKill(pid)
			t.Fatalf("%s is still running after the failed start", l)
		}
	}
	if _, statErr := os.Stat(o.pidFile()); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the pid file must be gone: %v", statErr)
	}
}

// dev down from another terminal stops both children gracefully, the control plane first.
func TestDownStopsBothChildrenGracefullyControlPlaneFirst(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	dp, cp := waitStack(t, record)
	waitPidFile(t, o, dp, cp)
	done := make(chan error, 1)
	go func() { done <- StopProcesses(context.WithoutCancel(t.Context()), o, io.Discard) }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := r.wait(t); err != nil {
		t.Fatalf("a stop through dev down is a clean stop: %v", err)
	}
	waitGone(t, dp)
	waitGone(t, cp)
	stamp := func(name string) int64 {
		raw, err := os.ReadFile(record + "." + name + ".graceful")
		if err != nil {
			t.Fatalf("%s must have stopped by itself, not been killed: %v", name, err)
		}
		n, err := strconv.ParseInt(string(raw), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if dpAt, cpAt := stamp(dataPlaneBinary), stamp(controlPlaneBinary); cpAt > dpAt {
		t.Fatalf("the control plane must stop before the data plane: control %d, data %d", cpAt, dpAt)
	}
	if err := StopProcesses(t.Context(), o, io.Discard); err != nil {
		t.Fatalf("a second down must succeed: %v", err)
	}
	if _, err := os.Stat(o.pidFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pid file must be gone: %v", err)
	}
}

func TestStatusListsBothProcessesAndTheControlPlaneAddresses(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	o := testOptions(t, dir)
	r := startUp(t, o)
	dp, cp := waitStack(t, record)
	waitPidFile(t, o, dp, cp)
	var out bytes.Buffer
	if err := Status(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"process data-plane (pid " + strconv.Itoa(dp) + "): running",
		"process control-plane (pid " + strconv.Itoa(cp) + "): running",
		"control plane web http://127.0.0.1:18790, fleet gRPC 127.0.0.1:18443, Control API 127.0.0.1:18444",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, out.String())
		}
	}
	r.cancel()
	if err := r.wait(t); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := Status(t.Context(), o, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "processes: not running") {
		t.Fatalf("after the stop status says not running:\n%s", out.String())
	}
}

// Status, Down and Doctor work for a caller that sets none of the control plane fields.
func TestTheControlPlaneDefaultsAreLoopback(t *testing.T) {
	o := Options{}.withDefaults()
	if o.WebAddr != "127.0.0.1:8090" || o.FleetGRPCAddr != "127.0.0.1:8443" || o.ControlAPIAddr != "127.0.0.1:8444" ||
		o.OIDCClientID != "robotelos-web" || o.PlatformAdmins != nil {
		t.Fatalf("defaults: %+v", o)
	}
}
