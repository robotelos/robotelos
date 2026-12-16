// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

// The target file of the load tool (docs/architecture/stress-test-plan.md, 7.5): where a server
// is and which variable or file holds its token. It holds no secret. Discovery, the guard, the
// policy, principals and caps are not part of it yet (ST10).

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// GrafanaTarget is the Grafana that belongs to a target.
type GrafanaTarget struct {
	URL       string `yaml:"url"`
	TokenEnv  string `yaml:"token-env"`
	TokenFile string `yaml:"token-file"`
}

// TargetEntry is one target of the file. Disposable marks a throwaway server, on which a run may
// leave its data.
type TargetEntry struct {
	Environment string        `yaml:"environment"`
	URL         string        `yaml:"url"`
	TokenEnv    string        `yaml:"token-env"`
	TokenFile   string        `yaml:"token-file"`
	Disposable  bool          `yaml:"disposable"`
	Grafana     GrafanaTarget `yaml:"grafana"`
}

// Targets are the targets of a file by name.
type Targets struct {
	entries map[string]TargetEntry
}

// Target returns the target of that name.
func (t Targets) Target(name string) (TargetEntry, error) {
	e, ok := t.entries[name]
	if !ok {
		return TargetEntry{}, fmt.Errorf("unknown target %q", name)
	}
	return e, nil
}

var (
	quotedValue     = regexp.MustCompile("`[^`]*`")
	variableName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	environmentName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,62}[A-Za-z0-9_-])?$`)
	// reservedDeviceName is a name Windows reserves for a device, in any case, with or without
	// an extension: CON, PRN, AUX, NUL, COM0 to COM9 and LPT0 to LPT9. It is refused for every
	// name that becomes a path segment: an environment, a suite, a case and an agent.
	reservedDeviceName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\..*)?$`)
)

// LoadTargets reads a target file. Unknown keys are refused, so that a token written into the
// file is not silently accepted. No error repeats a value of the file.
func LoadTargets(data []byte) (Targets, error) {
	var doc struct {
		Targets map[string]TargetEntry `yaml:"targets"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		// The decoder quotes the value it could not read.
		return Targets{}, errors.New("read targets: " + quotedValue.ReplaceAllString(err.Error(), "a value"))
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return Targets{}, errors.New("read targets: more than one document")
	}
	for name, e := range doc.Targets {
		if err := e.check(); err != nil {
			return Targets{}, fmt.Errorf("target %q: %w", name, err)
		}
	}
	return Targets{entries: doc.Targets}, nil
}

func (e TargetEntry) check() error {
	if e.Environment != "" && !ValidEnvironmentName(e.Environment) {
		return errors.New("environment is not a name usable as one path segment")
	}
	for _, address := range []string{e.URL, e.Grafana.URL} {
		if address == "" {
			continue
		}
		if !strings.Contains(address, "://") {
			address = "//" + address // the host:port of gRPC
		}
		u, err := url.Parse(address)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("a url must be an address without a user, a query or a fragment")
		}
	}
	for _, source := range [][2]string{{e.TokenEnv, e.TokenFile}, {e.Grafana.TokenEnv, e.Grafana.TokenFile}} {
		if source[0] != "" && source[1] != "" {
			return errors.New("give token-env or token-file, not both")
		}
		if source[0] != "" && !variableName.MatchString(source[0]) {
			return errors.New("token-env must be the name of a variable")
		}
	}
	if e.Disposable {
		return CheckDisposable(e.Environment)
	}
	return nil
}

// CheckDisposable refuses to call a server of a shared environment disposable.
func CheckDisposable(environment string) error {
	if slices.Contains([]string{"dev", "stg", "prod"}, strings.ToLower(environment)) {
		return fmt.Errorf("a target of environment %q cannot be disposable", environment)
	}
	return nil
}

// ValidEnvironmentName reports whether name can name an environment: it becomes one directory
// (stress/baselines/<env>/), on every operating system.
func ValidEnvironmentName(name string) bool {
	return environmentName.MatchString(name) && !reservedDeviceName.MatchString(name)
}

// CheckTokenTransport refuses to send a token in plain text to another host. transport is pipe,
// ws, sse or grpc; the gRPC connection of DialGRPC is always plaintext. The address is not
// quoted in the error: it may hold a password.
func CheckTokenTransport(transport, address string) error {
	refused := errors.New("a token goes in plain text to a loopback address only: use https or wss (gRPC is plaintext, so it must be loopback)")
	switch transport {
	case "pipe":
		return nil
	case "grpc":
		if host, _, err := net.SplitHostPort(address); err == nil && isLoopback(host) {
			return nil
		}
		return refused
	}
	u, err := url.Parse(address)
	switch {
	case err != nil || u.Host == "":
		return refused
	case u.Scheme == "https" || u.Scheme == "wss":
		return nil
	case (u.Scheme == "http" || u.Scheme == "ws") && isLoopback(u.Hostname()):
		return nil
	}
	return refused
}
