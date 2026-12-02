// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// resolveToken picks the bearer token: the flag, then ROBOTELOS_TOKEN, then the token that
// robotelos dev up writes for the local stack.
func resolveToken(flagValue string, getenv func(string) string, home string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if v := getenv("ROBOTELOS_TOKEN"); v != "" {
		return v, nil
	}
	if b, err := os.ReadFile(filepath.Join(home, ".robotelos", "dev", "token")); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, nil
		}
	}
	return "", errors.New("no token: pass -token, set ROBOTELOS_TOKEN, or start the local stack with `robotelos dev up`, which writes ~/.robotelos/dev/token")
}
