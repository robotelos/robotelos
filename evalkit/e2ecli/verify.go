// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// discoveryTimeout is how long the runner waits for the target's statement.
const discoveryTimeout = 5 * time.Second

// refusal is a verification outcome that is a usage error: the target must not be run against.
type refusal struct{ msg string }

func (r *refusal) Error() string { return r.msg }

// stated is what the target says about itself.
type stated struct {
	Environment string
	Effects     string // protocol.EffectsSandbox, protocol.EffectsReal, or "" when not stated
}

// real reports whether effects are to be taken for real: a target that does not say counts as real.
func (s stated) real() bool { return s.Effects != protocol.EffectsSandbox }

// discoveryBase is the HTTP base whose /.well-known/robotelos describes the target at url. A
// discoveryURL given by the caller replaces it. A gRPC host:port has no base of its own.
func discoveryBase(url, discoveryURL string) (string, bool) {
	if discoveryURL != "" {
		return strings.TrimRight(discoveryURL, "/"), true
	}
	lower := strings.ToLower(url)
	switch {
	case strings.HasPrefix(lower, "ws://"):
		return "http://" + strings.TrimSuffix(strings.TrimRight(url[len("ws://"):], "/"), "/v1/ws"), true
	case strings.HasPrefix(lower, "wss://"):
		return "https://" + strings.TrimSuffix(strings.TrimRight(url[len("wss://"):], "/"), "/v1/ws"), true
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return strings.TrimRight(url, "/"), true
	}
	return "", false
}

// verifyTarget asks the target what it is and checks that the run may go ahead. An error that is a
// *refusal is a usage error; any other is a target that could not be asked.
func verifyTarget(ctx context.Context, url, discoveryURL, expect string, k int, sweep bool) (stated, error) {
	base, ok := discoveryBase(url, discoveryURL)
	if !ok {
		return stated{}, &refusal{fmt.Sprintf("%q has no address to ask for its environment: give --discovery-url, the http address of the target's /.well-known/robotelos", url)}
	}
	if discoveryURL != "" && !validInspectURL(discoveryURL) {
		return stated{}, &refusal{fmt.Sprintf("--discovery-url must be an http or https address with a host, not %q", discoveryURL)}
	}
	d, err := robotelos.Discover(ctx, base, &http.Client{Timeout: discoveryTimeout})
	if err != nil {
		return stated{}, fmt.Errorf("ask the target for its environment: %w", err)
	}
	// Whoever is named by --discovery-url must not be able to speak for another server.
	if discoveryURL != "" && !robotelos.DescribesTarget(d, url) {
		return stated{}, &refusal{fmt.Sprintf("the document at %s does not describe the target %s: it lists none of its addresses", discoveryURL, url)}
	}
	if !protocol.ValidEnvironment(d.Environment) || d.Environment == "" {
		return stated{}, &refusal{"the target does not state its environment: it is treated as production, which is not run"}
	}
	if expect != "" && expect != d.Environment {
		return stated{}, &refusal{fmt.Sprintf("--environment %s was expected, but the target states environment %s", expect, d.Environment)}
	}
	if d.Environment == protocol.EnvironmentProd {
		return stated{}, &refusal{"the target states environment prod, and no spec is tagged prod-safe yet, so nothing may run against production"}
	}
	s := stated{Environment: d.Environment}
	if protocol.ValidEffectsMode(d.EffectsMode) {
		s.Effects = d.EffectsMode
	}
	if s.real() && (k > 1 || sweep) {
		return s, &refusal{fmt.Sprintf("the target's effects are real (%s): real effects allow one run per spec, so --k 1 and no --sweep", effectsText(s))}
	}
	return s, nil
}

func effectsText(s stated) string {
	if s.Effects == "" {
		return "not stated (treated as real)"
	}
	return s.Effects
}

func isRefusal(err error) bool {
	_, ok := errors.AsType[*refusal](err)
	return ok
}

// environmentHelp is the help of --environment: what the target is for robotelos-e2e, and what the
// caller expects it to state for a program that verifies the target.
func environmentHelp(verify bool) string {
	if verify {
		return "what you expect the target to state (local, dev, stg or prod); not given: take what the target states"
	}
	return "local, dev, stg or prod: what the target is"
}
