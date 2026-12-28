// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The defaults of the control plane, all on loopback. 8090 and 8444 are the ports of the chart.
const (
	controlPlaneBinary    = "robotelos-control-plane"
	defaultOIDCClientID   = "robotelos-web"
	defaultWebAddr        = "127.0.0.1:8090"
	defaultFleetGRPCAddr  = "127.0.0.1:8443"
	defaultControlAPIAddr = "127.0.0.1:8444"
	controlPlaneRoles     = "accounts,reconciler,fleets"
	controlAPIAudience    = "robotelos-api"
)

// Login roles of the control plane, members of the groups the control migrations create.
const (
	webRole     = "robotelos_dev_web"     // the accounts role; member of robotelos_app (row level security applies)
	controlRole = "robotelos_dev_control" // the reconciler and the fleet administration; member of robotelos_control
	fleetRole   = "robotelos_dev_fleet"   // the fleet coordinator; member of robotelos_fleet
)

func (o Options) credentialKeyFile() string {
	return filepath.Join(o.StateDir, "credentials", "credential-key")
}
func (o Options) secretStoreDir() string { return filepath.Join(o.StateDir, "secret-store") }
func (o Options) credentialsDir() string { return filepath.Join(o.StateDir, "credentials") }

func off(addr string) bool { return strings.EqualFold(addr, "off") }

// controlPlane reports whether dev up runs the control plane: always with --issuer-url; never with --no-control-plane; otherwise unless the
// data database is external and no control database is given, as before the control plane joined dev up.
func (o Options) controlPlane() bool {
	if o.IssuerURL != "" {
		return true
	}
	if o.NoControlPlane {
		return false
	}
	return o.DatabaseURL == "" || o.ControlDatabaseURL != ""
}

// refuseControlWithoutIssuer refuses a control plane setting given without --issuer-url. It looks at the options before the defaults,
// so only what the person set counts. The message never holds a value.
func refuseControlWithoutIssuer(o Options) error {
	if o.NoControlPlane && o.IssuerURL != "" {
		return errors.New("--no-control-plane and --issuer-url exclude each other; nothing was started")
	}
	if o.IssuerURL != "" && o.KeycloakPort != 0 {
		return errors.New("--keycloak-port belongs to the built-in Keycloak, which does not start with --issuer-url; nothing was started")
	}
	if o.builtinKeycloak() {
		for _, s := range []struct {
			flag string
			set  bool
		}{{"--oidc-client-id", o.OIDCClientID != ""}, {"--oidc-client-secret-file", o.OIDCClientSecret != ""}} {
			if s.set {
				return fmt.Errorf("%s belongs to an identity provider given with --issuer-url; the built-in Keycloak makes its own client; nothing was started", s.flag)
			}
		}
	}
	if o.controlPlane() {
		return nil
	}
	for _, s := range []struct {
		flag string
		set  bool
	}{
		{"--oidc-client-id", o.OIDCClientID != ""},
		{"--oidc-client-secret-file", o.OIDCClientSecret != ""},
		{"--web", o.WebAddr != ""},
		{"--fleet-grpc", o.FleetGRPCAddr != ""},
		{"--control-api", o.ControlAPIAddr != ""},
		{"--platform-admin", len(o.PlatformAdmins) != 0},
		{"--control-database-url-file", o.ControlDatabaseURL != ""},
		{"--control-postgres-port", o.ControlPostgresPort != 0},
		{"--keycloak-port", o.KeycloakPort != 0},
	} {
		if s.set {
			return fmt.Errorf("%s belongs to the control plane, which does not start here (--no-control-plane, or an external data database "+
				"without --issuer-url and without --control-database-url-file); nothing was started", s.flag)
		}
	}
	return nil
}

// errNoIssuer is the refusal of dev up, and the failure of dev doctor, without an identity provider.
var errNoIssuer = errors.New("the control plane needs an OIDC identity provider: pass its issuer with --issuer-url URL; nothing was started")

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// validateControlPlane checks the settings of the control plane before anything starts. It never names the client secret.
func validateControlPlane(o Options) error {
	if o.builtinKeycloak() {
		if o.KeycloakPort < 1 || o.KeycloakPort > 65535 {
			return fmt.Errorf("--keycloak-port %d is not a port; nothing was started", o.KeycloakPort)
		}
	} else if err := checkIssuerURL(o.IssuerURL); err != nil {
		return err
	} else if o.OIDCClientSecret == "" {
		return errors.New("the control plane needs the client secret of " + o.OIDCClientID +
			": put it in a file and pass --oidc-client-secret-file FILE, or set ROBOTELOS_DEV_OIDC_CLIENT_SECRET; nothing was started")
	}
	// The sign-in redirect of the accounts role accepts plain http only for these two hosts.
	if host, _, err := net.SplitHostPort(o.WebAddr); err != nil || (host != "127.0.0.1" && host != "localhost") {
		return fmt.Errorf("--web %q must be 127.0.0.1:PORT or localhost:PORT (the sign-in redirect allows plain http only there); nothing was started", o.WebAddr)
	}
	if !loopbackAddr(o.FleetGRPCAddr) {
		return fmt.Errorf("--fleet-grpc %q must be a loopback address (it serves without TLS); nothing was started", o.FleetGRPCAddr)
	}
	if !off(o.ControlAPIAddr) && !loopbackAddr(o.ControlAPIAddr) {
		return fmt.Errorf("--control-api %q must be a loopback address (it serves without TLS) or off; nothing was started", o.ControlAPIAddr)
	}
	for _, id := range o.PlatformAdmins {
		if !uuidRe.MatchString(id) {
			return fmt.Errorf("--platform-admin %q is not a Robotelos user id (a UUID); nothing was started", id)
		}
	}
	if err := checkDistinctAddrs(o); err != nil {
		return err
	}
	return checkControlServer(o)
}

func checkIssuerURL(issuer string) error {
	u, err := url.Parse(issuer)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("--issuer-url %q must be an absolute https URL with a host (plain http only on a loopback host); nothing was started", issuer)
	}
	// Sign-in tokens and the client secret travel to the issuer: plain http only where nothing leaves the machine.
	if u.Scheme == "http" && !loopbackHost(u.Hostname()) {
		return fmt.Errorf("--issuer-url %q must use https: plain http is accepted only for localhost, 127.0.0.1 and ::1; nothing was started", issuer)
	}
	return nil
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// serverKey names a PostgreSQL server as host:port, with every loopback name as one host.
func serverKey(host, port string) string {
	if loopbackHost(host) {
		host = "loopback"
	}
	return strings.ToLower(host) + ":" + port
}

// checkControlServer requires the control plane's own PostgreSQL server: never the data database's.
func checkControlServer(o Options) error {
	data := serverKey("127.0.0.1", strconv.Itoa(o.PostgresPort))
	if o.DatabaseURL != "" {
		if o.ControlDatabaseURL == "" {
			return errors.New("with an existing data database the control plane needs an existing PostgreSQL of its own too: give its owner URL with --control-database-url-file FILE or ROBOTELOS_DEV_CONTROL_DATABASE_URL; nothing was started")
		}
		addr, err := externalURL(o.DatabaseURL, dataURLSource)
		if err != nil {
			return err
		}
		h, p, _ := net.SplitHostPort(addr)
		data = serverKey(h, p)
	}
	control := serverKey("127.0.0.1", strconv.Itoa(o.ControlPostgresPort))
	if o.ControlDatabaseURL != "" {
		addr, err := externalURL(o.ControlDatabaseURL, controlURLSource)
		if err != nil {
			return fmt.Errorf("%w; nothing was started", err)
		}
		h, p, _ := net.SplitHostPort(addr)
		control = serverKey(h, p)
	}
	if data == control {
		return errors.New("the control plane needs its own PostgreSQL server, but the data and the control database are on the same host and port; " +
			"give --control-postgres-port another port or name another server with --control-database-url-file; nothing was started")
	}
	return nil
}

// randomUUID is a version 4 UUID.
func randomUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate an id: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], nil
}

// loopbackAddr reports whether addr is host:port on a loopback host.
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkDistinctAddrs refuses two listen addresses that are the same; an address that is off listens nowhere.
func checkDistinctAddrs(o Options) error {
	addrs := []struct{ flag, addr string }{
		{"--http", o.HTTPAddr}, {"--grpc", o.GRPCAddr}, {"--web", o.WebAddr}, {"--fleet-grpc", o.FleetGRPCAddr}, {"--control-api", o.ControlAPIAddr},
	}
	if o.builtinKeycloak() {
		addrs = append(addrs, struct{ flag, addr string }{"--keycloak-port", fmt.Sprintf("127.0.0.1:%d", o.KeycloakPort)})
	}
	for i, a := range addrs {
		if off(a.addr) || a.addr == "" {
			continue
		}
		for _, b := range addrs[i+1:] {
			if strings.EqualFold(a.addr, b.addr) {
				return fmt.Errorf("%s and %s are both %s; give each its own address; nothing was started", a.flag, b.flag, a.addr)
			}
		}
	}
	return nil
}

// issuerProbeTimeout bounds the reachability check of the identity provider.
const issuerProbeTimeout = 5 * time.Second

// maxDiscoveryBytes is the most of a discovery document that is read.
const maxDiscoveryBytes = 1 << 20

func errIssuerMismatch(given, got string) error {
	return fmt.Errorf("the identity provider at %s names itself %q in its discovery document; --issuer-url must be exactly that issuer", given, got)
}

// fetchIssuer reads <issuer>/.well-known/openid-configuration and requires status 200 and the same issuer, as the control plane's
// discovery will when it starts.
func fetchIssuer(ctx context.Context, issuer string) error {
	ctx, cancel := context.WithTimeout(ctx, issuerProbeTimeout)
	defer cancel()
	discovery := strings.TrimSuffix(issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discovery, http.NoBody)
	if err != nil {
		return fmt.Errorf("the identity provider %s: build the request: %w", issuer, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("the identity provider %s is not reachable: %w", issuer, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the identity provider %s answered %s for %s", issuer, resp.Status, discovery)
	}
	var doc struct {
		Issuer string `json:"issuer"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxDiscoveryBytes)).Decode(&doc); err != nil {
		return fmt.Errorf("the identity provider %s: read the discovery document: %w", issuer, err)
	}
	if doc.Issuer != issuer {
		return errIssuerMismatch(issuer, doc.Issuer)
	}
	return nil
}

// checkIssuer is the reachability check that dev up and dev doctor share.
func checkIssuer(ctx context.Context, issuer string, probe func(context.Context, string) error) error {
	if issuer == "" {
		return errNoIssuer
	}
	if err := checkIssuerURL(issuer); err != nil {
		return err
	}
	if err := probe(ctx, issuer); err != nil {
		return fmt.Errorf("check the identity provider %s: %w; nothing was started", issuer, err)
	}
	return nil
}

// ensureCredentialKey creates the sealing key of the secret store once: 32 random bytes, base64. An existing key is never rewritten,
// or every secret sealed under it would be lost.
func ensureCredentialKey(o Options) error {
	path := o.credentialKeyFile()
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check the credential key %s: %w", path, err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("generate the credential key: %w", err)
	}
	return writeSecret(path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"))
}

// controlPlaneEnv is the whole configuration of the control plane. It holds the login URLs of its three roles and never the owner's
// URL, and nothing of the gateway.
func controlPlaneEnv(o Options, owner string, st State, admins []string) (map[string]string, error) {
	urls := map[string]string{}
	for _, l := range []loginRole{{webRole, "", st.WebPassword}, {controlRole, "", st.ControlPassword}, {fleetRole, "", st.FleetPassword}} {
		u, err := loginURL(owner, l.login, l.password)
		if err != nil {
			return nil, err
		}
		urls[l.login] = u
	}
	env := map[string]string{
		"ROBOTELOS_CONTROLPLANE_ROLES":      controlPlaneRoles,
		"ROBOTELOS_ENVIRONMENT":             "development", // the file secret store starts only in development or test
		"ROBOTELOS_WEB_HTTP_ADDR":           o.WebAddr,
		"ROBOTELOS_WEB_DATABASE_URL":        urls[webRole],
		"ROBOTELOS_WEB_OIDC_ISSUER":         o.IssuerURL,
		"ROBOTELOS_WEB_OIDC_CLIENT_ID":      o.OIDCClientID,
		"ROBOTELOS_WEB_OIDC_CLIENT_SECRET":  o.OIDCClientSecret,
		"ROBOTELOS_WEB_OIDC_REDIRECT_URL":   "http://" + o.WebAddr + "/auth/callback",
		"ROBOTELOS_WEB_COOKIE_SECURE":       "false", // plain http on loopback
		"ROBOTELOS_WEB_CREDENTIAL_KEY_FILE": o.credentialKeyFile(),
		"ROBOTELOS_WEB_SECRET_STORE_DIR":    o.secretStoreDir(),
		"ROBOTELOS_CONTROL_DATABASE_URL":    urls[controlRole],
		"ROBOTELOS_PLATFORM_ADMINS":         strings.Join(admins, ","),
		"ROBOTELOS_FLEET_DATABASE_URL":      urls[fleetRole],
		"ROBOTELOS_FLEET_GRPC_ADDR":         o.FleetGRPCAddr,
	}
	maps.Copy(env, controlPlaneShutdown)
	if !off(o.ControlAPIAddr) {
		env["ROBOTELOS_API_GRPC_ADDR"] = o.ControlAPIAddr
		env["ROBOTELOS_API_OIDC_AUDIENCE"] = controlAPIAudience
	}
	return env, nil
}

// prepareControlPlane makes the owner-only directories and the credential key, writes the config file and returns the spec.
func prepareControlPlane(o Options, path, owner string, st State, admins []string) (Spec, string, error) {
	for _, d := range []string{o.configDir(), o.credentialsDir(), o.secretStoreDir()} {
		if err := secureDir(d); err != nil {
			return Spec{}, "", err
		}
	}
	if err := ensureCredentialKey(o); err != nil {
		return Spec{}, "", err
	}
	env, err := controlPlaneEnv(o, owner, st, admins)
	if err != nil {
		return Spec{}, "", err
	}
	confPath := filepath.Join(o.configDir(), "control-plane.env")
	if err := writeSecret(confPath, envFileBody(env)); err != nil {
		return Spec{}, "", err
	}
	return Spec{Name: "control-plane", Path: path, Env: env, LogPath: filepath.Join(o.logDir(), "control-plane.log")}, confPath, nil
}

// controlPlaneShutdown bounds the stop of the control plane so that it fits the supervisor's grace period (10s): its own default budget
// (runtime/controlplane/internal/server/shutdown_config.go) is longer. The roles stop in parallel: accounts 0+2+2+1s, fleets 2+1+1s,
// then 1s of telemetry, 6s in all. Every bound is at least the server's minimum of 100ms. The termination grace period is left unset:
// its fixed margin would make the start refuse these bounds.
var controlPlaneShutdown = map[string]string{
	"ROBOTELOS_SHUTDOWN_READINESS_DELAY":       "0",
	"ROBOTELOS_SHUTDOWN_ACCOUNTS_HTTP_TIMEOUT": "2s",
	"ROBOTELOS_SHUTDOWN_NATIVE_GRPC_TIMEOUT":   "2s",
	"ROBOTELOS_SHUTDOWN_CLOSE_TIMEOUT":         "1s",
	"ROBOTELOS_SHUTDOWN_FLEETS_GRPC_TIMEOUT":   "2s",
	"ROBOTELOS_SHUTDOWN_FLEETS_HTTP_TIMEOUT":   "1s",
	"ROBOTELOS_SHUTDOWN_TELEMETRY_TIMEOUT":     "1s",
}

// CheckControlFlags refuses a control plane setting given without --issuer-url. dev doctor calls it with the options as given, before
// any default is filled in; dev up does the same inside Up.
func CheckControlFlags(o Options) error { return refuseControlWithoutIssuer(o) }
