// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serviceconfig

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestServiceFileAndEnvironment(t *testing.T) {
	var input string
	env := map[string]string{"ROBOTELOS_APP_CONFIG_FILE": "settings.yaml", "ROBOTELOS_APP_PORT": "9000"}
	getenv := func(key string) string { return env[key] }
	readFile := func(path string) ([]byte, error) {
		if path != "settings.yaml" {
			return nil, os.ErrNotExist
		}
		return []byte(input), nil
	}
	parse := func(value func(string) string) (string, error) {
		if value("ROBOTELOS_APP_PORT") == "invalid" {
			return "", errors.New("invalid port")
		}
		return value("ROBOTELOS_APP_PORT") + "/" + value("ROBOTELOS_APP_ENABLED"), nil
	}

	input = "ROBOTELOS_APP_PORT: 8000\nROBOTELOS_APP_ENABLED: true\n"
	got, err := Load("ROBOTELOS_APP_", getenv, readFile, parse)
	if err != nil || got != "9000/true" {
		t.Fatalf("Load() = %q, %v, want 9000/true", got, err)
	}
	delete(env, "ROBOTELOS_APP_PORT")
	got, err = Load("ROBOTELOS_APP_", getenv, readFile, parse)
	if err != nil || got != "8000/true" {
		t.Fatalf("Load() = %q, %v, want 8000/true", got, err)
	}

	for _, tc := range []struct{ yaml, want string }{
		{"ROBOTELOS_APP_Z: z\nROBOTELOS_APP_A: a\n", "ROBOTELOS_APP_A, ROBOTELOS_APP_Z"},
		{"ROBOTELOS_APP_PORT: invalid\nROBOTELOS_APP_Z: z\n", "invalid port"},
		{"ROBOTELOS_OTHER_PORT: 8080\n", "not a setting for this service"},
		{"ROBOTELOS_APP_PORT: [8080]\n", "needs a string, number, or boolean scalar"},
		{"ROBOTELOS_APP_PORT: 8000\n---\nROBOTELOS_APP_ENABLED: true\n", "expected a single YAML document"},
	} {
		input = tc.yaml
		if _, err := Load("ROBOTELOS_APP_", getenv, readFile, parse); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("Load(%q) = %v, want %q", tc.yaml, err, tc.want)
		}
	}
	env["ROBOTELOS_APP_CONFIG_FILE"] = "absent.yaml"
	if _, err := Load("ROBOTELOS_APP_", getenv, readFile, parse); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load() = %v, want missing file", err)
	}
}
