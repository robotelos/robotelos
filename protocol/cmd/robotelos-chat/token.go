// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// resolveToken picks the bearer token: ROBOTELOS_TOKEN, then the token that robotelos dev up writes for the local
// stack. There is no flag for it: a token on the command line shows up in the process list.
func resolveToken(getenv func(string) string, home string) (string, error) {
	if v := getenv("ROBOTELOS_TOKEN"); v != "" {
		return v, nil
	}
	if b, err := os.ReadFile(filepath.Join(home, ".robotelos", "dev", "token")); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
	}
	return "", errors.New("no token: set ROBOTELOS_TOKEN, or start the local stack with `robotelos dev up`, which writes ~/.robotelos/dev/token")
}
