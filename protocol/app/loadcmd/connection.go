// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/robotelos/robotelos/protocol/loadtest"
)

// targetsEnv names the variable that holds the path of the target file.
const targetsEnv = "ROBOTELOS_STRESS_TARGETS"

// connection is where a run goes and what it says about it: the flags over the target file.
type connection struct {
	name         string // the --target, empty without one
	url          string
	token        string // empty for a server the tool starts itself
	environment  string
	disposable   bool
	grafanaURL   string
	grafanaToken string
}

type connectionFlags struct {
	set                                           map[string]bool
	target, targets, environment, url, grafanaURL string
}

// resolveConnection merges the flags with the target file. What the file says about its server
// (token, disposable) and about its Grafana (token) does not carry over to another address
// given by a flag: a token must not reach a server it was not meant for.
func resolveConnection(f connectionFlags) (connection, error) {
	var entry loadtest.TargetEntry
	switch {
	case f.target != "":
		var err error
		if entry, err = readTarget(f.targets, f.target); err != nil {
			return connection{}, err
		}
	case f.set["targets"] || f.set["target"]:
		return connection{}, errors.New("--targets needs --target, the name of a target of the file")
	}
	c := connection{name: f.target, url: entry.URL, environment: entry.Environment, grafanaURL: entry.Grafana.URL}
	own, ownGrafana := f.target != "", f.target != ""
	if f.set["url"] && f.url != entry.URL {
		c.url, own = f.url, false
	}
	if f.set["grafana-url"] && f.grafanaURL != entry.Grafana.URL {
		c.grafanaURL, ownGrafana = f.grafanaURL, false
	}
	if f.set["environment"] {
		if !loadtest.ValidEnvironmentName(f.environment) {
			return connection{}, errors.New("--environment is not a name usable as one path segment")
		}
		c.environment = f.environment
	}
	if f.target != "" && c.url == "" {
		return connection{}, fmt.Errorf("target %q has no url", f.target)
	}
	c.disposable = own && entry.Disposable
	if c.disposable {
		if err := loadtest.CheckDisposable(c.environment); err != nil {
			return connection{}, err
		}
	}
	var err error
	if c.url != "" {
		env, file := "", ""
		if own {
			env, file = entry.TokenEnv, entry.TokenFile
		}
		if env == "" && file == "" {
			env = tokenEnv
		}
		if c.token, err = readToken(env, file); err != nil {
			return connection{}, err
		}
		if c.token == "" {
			return connection{}, fmt.Errorf("set %s to the bearer token of the server at --url", env)
		}
	}
	if c.grafanaURL != "" {
		if ownGrafana && (entry.Grafana.TokenEnv != "" || entry.Grafana.TokenFile != "") {
			c.grafanaToken, err = readToken(entry.Grafana.TokenEnv, entry.Grafana.TokenFile)
			if err == nil && c.grafanaToken == "" {
				err = errors.New("the grafana token of the target is empty")
			}
		} else {
			c.grafanaToken = os.Getenv(grafanaTokenEnv)
		}
	}
	return c, err
}

func readTarget(path, name string) (loadtest.TargetEntry, error) {
	if path == "" {
		path = os.Getenv(targetsEnv)
	}
	if path == "" {
		path = "~/.robotelos/stress-targets.yaml"
	}
	data, err := readHomeFile(path)
	if err != nil {
		return loadtest.TargetEntry{}, fmt.Errorf("target file: %w", err)
	}
	targets, err := loadtest.LoadTargets(data)
	if err != nil {
		return loadtest.TargetEntry{}, err
	}
	return targets.Target(name)
}

// readToken reads a token from the file when one is named, else from the variable.
func readToken(env, file string) (string, error) {
	if file == "" {
		return os.Getenv(env), nil
	}
	data, err := readHomeFile(file)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", fmt.Errorf("token file %s is empty", file)
	}
	return token, nil
}

// readHomeFile reads a file; a leading ~/ is the home directory.
func readHomeFile(path string) ([]byte, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("home directory: %w", err)
		}
		path = filepath.Join(home, rest)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	return data, nil
}

// secrets are the tokens that must not reach a file.
func (c connection) secrets() []string { return []string{c.token, c.grafanaToken} }

// checkSecrets refuses, before anything runs, a token a record could not be swept of.
func (c connection) checkSecrets() error {
	for _, s := range c.secrets() {
		if err := loadtest.CheckSecret(s); err != nil {
			return fmt.Errorf("a token cannot be kept out of the record: %w", err)
		}
	}
	return nil
}

// redact removes the tokens from what is written without the Writer.
func (c connection) redact(s string) string {
	for _, secret := range c.secrets() {
		if secret != "" {
			s = strings.ReplaceAll(s, secret, "[REDACTED]")
		}
	}
	return s
}
