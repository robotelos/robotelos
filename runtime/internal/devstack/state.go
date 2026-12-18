// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package devstack runs a complete Robotelos instance on one machine for testing:
// PostgreSQL in Docker, the migrations, and the gateway in the same process. It
// is for development only. Its secrets are random, kept in a file with owner-only
// permissions, and never shared with anything outside the machine.
package devstack

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Development principal. It has no meaning outside the local stack.
const (
	devPrincipalID = "par_dev"
	devAccount     = "acct_dev"
	devDisplay     = "Developer"
)

// State holds the generated secrets of a local stack. It is created once and reused,
// so that restarting the stack keeps the same passwords and the same token.
type State struct {
	PostgresPassword string `json:"postgres_password"`
	AppPassword      string `json:"app_password"`
	WorkerPassword   string `json:"worker_password"`
	// EnginePassword is the password of the engine's login role. A state made before the engine was part of the stack has none and gets one.
	EnginePassword  string `json:"engine_password,omitempty"`
	Token           string `json:"token"`
	WebPassword     string `json:"web_password,omitempty"`
	ControlPassword string `json:"control_password,omitempty"`
	FleetPassword   string `json:"fleet_password,omitempty"`
	// ControlPostgresPassword is the owner password of the control plane's own PostgreSQL container.
	ControlPostgresPassword string `json:"control_postgres_password,omitempty"`
	// ControlContainer records that dev up uses a container for the control database, with its names. It is written before the
	// container is created, and dev down calls Docker for the control database only for what it names.
	ControlContainer ContainerRecord `json:"control_container,omitzero"`
	// KeycloakClientSecret and DevUserPassword are the web client's secret and the dev user's password in the built-in Keycloak.
	KeycloakClientSecret string `json:"keycloak_client_secret,omitempty"`
	DevUserPassword      string `json:"dev_user_password,omitempty"`
	// KeycloakUserID is the dev user's id in Keycloak (its subject); DevUserID its Robotelos user id. Both random, made once.
	KeycloakUserID string `json:"keycloak_user_id,omitempty"`
	DevUserID      string `json:"dev_user_id,omitempty"`
	// KeycloakContainer records the built-in Keycloak's container, written before it is created; dev down removes only it.
	KeycloakContainer string `json:"keycloak_container,omitempty"`
	// KeycloakPort is the host port the built-in Keycloak publishes, saved before its container is created; status prints it. A state
	// from before it was recorded has 0, and status then prints no URL.
	KeycloakPort int `json:"keycloak_port,omitempty"`
}

// ContainerRecord names a Docker container and its volume that the stack created.
type ContainerRecord struct {
	Container string `json:"container"`
	Volume    string `json:"volume"`
}

func (r ContainerRecord) zero() bool { return r == ContainerRecord{} }

var hexRe = regexp.MustCompile(`^[0-9a-f]+$`)

// dockerNameRe is Docker's rule for container and volume names; it also keeps a name from being read as a flag.
var dockerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]+$`)

func statePath(dir string) string { return filepath.Join(dir, "state.json") }

// readState reads and validates the state in dir without creating or changing it. ok is false when there is none.
func readState(dir string) (st State, ok bool, err error) {
	path := statePath(dir)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, false, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := st.validate(); err != nil {
		return State{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return st, true, nil
}

// saveState writes the state owner-only.
func saveState(dir string, st State) error {
	out, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	return writeSecret(statePath(dir), out)
}

// LoadOrCreateState returns the state in dir, creating it with new random secrets on first use.
func LoadOrCreateState(dir string) (State, error) {
	st, ok, err := readState(dir)
	if err != nil {
		return State{}, err
	}
	if ok {
		added, err := st.addMissingPasswords()
		if err != nil {
			return State{}, err
		}
		if added {
			if err := saveState(dir, st); err != nil {
				return State{}, err
			}
		}
		return st, nil
	}
	st, err = newState()
	if err != nil {
		return State{}, err
	}
	if err := saveState(dir, st); err != nil {
		return State{}, err
	}
	return st, nil
}

// laterPasswords are the passwords of login roles that joined the stack after its first version. A state made before has none of them
// and gets them on load; every value it has stays.
func (s *State) laterPasswords() []struct {
	name string
	dst  *string
} {
	return []struct {
		name string
		dst  *string
	}{
		{"engine_password", &s.EnginePassword},
		{"web_password", &s.WebPassword},
		{"control_password", &s.ControlPassword},
		{"fleet_password", &s.FleetPassword},
		{"control_postgres_password", &s.ControlPostgresPassword},
		{"keycloak_client_secret", &s.KeycloakClientSecret},
		{"dev_user_password", &s.DevUserPassword},
	}
}

// addMissingPasswords generates every later password that is empty and reports whether it made one.
func (s *State) addMissingPasswords() (bool, error) {
	added := false
	for _, p := range s.laterPasswords() {
		if *p.dst != "" {
			continue
		}
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return false, fmt.Errorf("generate the %s: %w", strings.ReplaceAll(p.name, "_", " "), err)
		}
		*p.dst = hex.EncodeToString(b)
		added = true
	}
	for _, id := range []*string{&s.KeycloakUserID, &s.DevUserID} {
		if *id != "" {
			continue
		}
		v, err := randomUUID()
		if err != nil {
			return false, err
		}
		*id = v
		added = true
	}
	return added, nil
}

// validate checks that every secret is present. The passwords must be lowercase hex,
// because they are written into SQL and URLs without escaping.
func (s State) validate() error {
	for name, v := range map[string]string{
		"postgres_password": s.PostgresPassword,
		"app_password":      s.AppPassword,
		"worker_password":   s.WorkerPassword,
		"token":             s.Token,
	} {
		if v == "" {
			return fmt.Errorf("%s is missing; delete the directory to regenerate the local stack secrets", name)
		}
	}
	checks := map[string]string{
		"postgres_password": s.PostgresPassword,
		"app_password":      s.AppPassword,
		"worker_password":   s.WorkerPassword,
	}
	for _, p := range s.laterPasswords() {
		checks[p.name] = *p.dst // may be empty on an old state: it is made on load
	}
	for name, v := range checks {
		if v != "" && !hexRe.MatchString(v) {
			return fmt.Errorf("%s must be lowercase hexadecimal", name)
		}
	}
	if r := s.ControlContainer; !r.zero() && (!dockerNameRe.MatchString(r.Container) || !dockerNameRe.MatchString(r.Volume)) {
		return errors.New("control_container must name a Docker container and volume")
	}
	if s.KeycloakContainer != "" && !dockerNameRe.MatchString(s.KeycloakContainer) {
		return errors.New("keycloak_container must name a Docker container")
	}
	if s.KeycloakPort < 0 || s.KeycloakPort > 65535 {
		return errors.New("keycloak_port must be a port")
	}
	for name, v := range map[string]string{"keycloak_user_id": s.KeycloakUserID, "dev_user_id": s.DevUserID} {
		if v != "" && !uuidRe.MatchString(v) {
			return fmt.Errorf("%s must be a UUID", name)
		}
	}
	return nil
}

func newState() (State, error) {
	var st State
	for _, f := range []struct {
		dst *string
		n   int
	}{{&st.PostgresPassword, 24}, {&st.AppPassword, 24}, {&st.WorkerPassword, 24}, {&st.Token, 32}} {
		b := make([]byte, f.n)
		if _, err := rand.Read(b); err != nil {
			return State{}, fmt.Errorf("generate local stack secrets: %w", err)
		}
		*f.dst = hex.EncodeToString(b)
	}
	if _, err := st.addMissingPasswords(); err != nil {
		return State{}, err
	}
	return st, nil
}

// writeSecret writes a file that only the owner can read and write: mode 0600 on Unix, and on Windows an access list with one entry
// for the current user and no inheritance. The file is created or truncated and restricted before the secret is written into it.
func writeSecret(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := restrictFile(path); err != nil {
		_ = f.Close()
		return err
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("write %s: %w", path, werr)
	}
	return nil
}

// secureDir creates a directory that only the owner can use: 0700 on Unix, and on Windows an access list with one entry for the
// current user, inherited by everything created inside it.
func secureDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	return restrictDir(path)
}
