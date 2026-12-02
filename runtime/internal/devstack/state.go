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
	EnginePassword string `json:"engine_password,omitempty"`
	Token          string `json:"token"`
}

var hexRe = regexp.MustCompile(`^[0-9a-f]+$`)

// LoadOrCreateState returns the state in dir, creating it with new random secrets on first use.
func LoadOrCreateState(dir string) (State, error) {
	path := filepath.Join(dir, "state.json")
	raw, err := os.ReadFile(path)
	if err == nil {
		var st State
		if err := json.Unmarshal(raw, &st); err != nil {
			return State{}, fmt.Errorf("parse %s: %w", path, err)
		}
		if err := st.validate(); err != nil {
			return State{}, fmt.Errorf("%s: %w", path, err)
		}
		if st.EnginePassword == "" {
			b := make([]byte, 24)
			if _, err := rand.Read(b); err != nil {
				return State{}, fmt.Errorf("generate the engine password: %w", err)
			}
			st.EnginePassword = hex.EncodeToString(b)
			out, err := json.MarshalIndent(st, "", "  ")
			if err != nil {
				return State{}, fmt.Errorf("encode state: %w", err)
			}
			if err := writeSecret(path, out); err != nil {
				return State{}, err
			}
		}
		return st, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return State{}, fmt.Errorf("read %s: %w", path, err)
	}
	st, err := newState()
	if err != nil {
		return State{}, err
	}
	out, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return State{}, fmt.Errorf("encode state: %w", err)
	}
	if err := writeSecret(path, out); err != nil {
		return State{}, err
	}
	return st, nil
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
	for name, v := range map[string]string{
		"postgres_password": s.PostgresPassword,
		"app_password":      s.AppPassword,
		"worker_password":   s.WorkerPassword,
		"engine_password":   s.EnginePassword, // may be empty on an old state: it is made on load
	} {
		if v != "" && !hexRe.MatchString(v) {
			return fmt.Errorf("%s must be lowercase hexadecimal", name)
		}
	}
	return nil
}

func newState() (State, error) {
	var st State
	for _, f := range []struct {
		dst *string
		n   int
	}{{&st.PostgresPassword, 24}, {&st.AppPassword, 24}, {&st.WorkerPassword, 24}, {&st.EnginePassword, 24}, {&st.Token, 32}} {
		b := make([]byte, f.n)
		if _, err := rand.Read(b); err != nil {
			return State{}, fmt.Errorf("generate local stack secrets: %w", err)
		}
		*f.dst = hex.EncodeToString(b)
	}
	return st, nil
}

// writeSecret writes a file that only the owner can read. On Windows the file mode is
// not enforced, and the user profile protects the directory instead.
func writeSecret(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("set permissions on %s: %w", path, err)
	}
	return nil
}
