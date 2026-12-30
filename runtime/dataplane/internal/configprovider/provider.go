// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"context"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// Router chooses and pins the release of a conversation. *split.Router is one.
type Router interface {
	Route(ctx context.Context, accountID, agentID, environment string, c split.Conversation) (split.Choice, error)
	// Follow is the release eligible now for a conversation whose pin follows (ADR 0063 decision 1).
	Follow(ctx context.Context, accountID, agentID, environment string, c split.Conversation) (split.Choice, error)
}

// Admission is what a conversation runs: the release it is pinned to, which variant that is, and the agent
// parsed from it.
type Admission struct {
	Choice split.Choice
	Config Config
	// React is what the react check made of the release: its tools in the form a run reads them. It is set only for a
	// react release admitted by a provider built with WithReact.
	React releaseadmit.React
}

// Provider is the AgentConfigurationProvider: it admits a conversation and hands the runtime the agent.
type Provider struct {
	router Router
	// pins remembers the choice of each conversation. A pin never changes, so a node that has seen it
	// need not read it again.
	pins    *lru[pinKey, split.Choice]
	configs *lru[string, Config]
	// react, when set, admits react releases that run on that process model; nil refuses them as not wired.
	react    *split.ReactProcess
	verdicts *lru[string, reactVerdict]
	// admitReact and parse are what a verdict is made with; a test spies on them.
	admitReact func([]byte, split.ReactProcess) (releaseadmit.Config, releaseadmit.React, error)
	parse      func(environment string, r releasestore.Release) (Config, error)
}

type pinKey struct{ account, agent, environment, conversation string }

// Sizes bound the two caches.
type Sizes struct {
	// Pins is how many conversations to remember (default 10000).
	Pins int
	// Configs is how many parsed releases to keep, by digest (default 1000).
	Configs int
}

// ErrPrincipalNotAllowed is the refusal of a call from a principal the release does not allow: a personal agent runs for
// its owner only.
var ErrPrincipalNotAllowed = errors.New("the principal may not run this agent")

// New returns a Provider over a router.
func New(router Router, sizes Sizes, opts ...Option) (*Provider, error) {
	if router == nil {
		return nil, errors.New("a router is required")
	}
	if sizes.Pins <= 0 {
		sizes.Pins = 10000
	}
	if sizes.Configs <= 0 {
		sizes.Configs = 1000
	}
	p := &Provider{
		router: router, pins: newLRU[pinKey, split.Choice](sizes.Pins), configs: newLRU[string, Config](sizes.Configs),
		verdicts: newLRU[string, reactVerdict](sizes.Configs), admitReact: split.AdmitReact, parse: ParseIn,
	}
	for _, o := range opts {
		o(p)
	}
	if p.react != nil {
		if err := p.react.Validate(); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// Admit returns the agent a conversation runs. The first call of a conversation chooses and pins its release;
// every later call, on this node or another, returns the same one, whatever the pointer says by then. A
// conversation of a personal agent follows the eligible release instead (ADR 0063): each call chooses again, and only the
// first one on a node reads its pin. It reads only the data database, and for an ordinary conversation only when the
// conversation or the release is new to this node.
func (p *Provider) Admit(ctx context.Context, accountID, agentID, environment string, c split.Conversation) (Admission, error) {
	k := pinKey{accountID, agentID, environment, c.ID}
	choice, ok := p.pins.get(k)
	switch {
	case !ok:
		var err error
		if choice, err = p.router.Route(ctx, accountID, agentID, environment, c); err != nil {
			err = fmt.Errorf("route the conversation: %w", err)
			if p.react != nil && errors.Is(err, split.ErrReactRefused) {
				// The router judged the release with the rules of a run: it can never run, however often it is asked.
				err = &refusedError{cause: err}
			}
			return Admission{}, err
		}
		p.pins.put(k, choice)
	case choice.Follows:
		// The pin follows the eligible release (ADR 0063), and that never changes: the rollout chooses again at every
		// admission, without reading the pin.
		var err error
		if choice, err = p.router.Follow(ctx, accountID, agentID, environment, c); err != nil {
			return Admission{}, fmt.Errorf("route the conversation: %w", err)
		}
	}
	// A release that allows one principal runs for that principal only, for a new conversation and for one already pinned.
	if choice.Release.AllowedPrincipal != "" && c.Attributes.Principal != choice.Release.AllowedPrincipal {
		return Admission{}, ErrPrincipalNotAllowed
	}
	strategy, err := validateRelease(environment, choice.Release)
	if err != nil {
		return Admission{}, err
	}
	if strategy == releaseadmit.StrategyReact && p.react != nil {
		v := p.verdictOf(environment, choice.Release)
		if v.err != nil {
			return Admission{}, v.err
		}
		return Admission{Choice: choice, Config: v.cfg, React: v.checked}, nil
	}
	if err := split.CheckRunnable(strategy, []byte(choice.Release.Artifact)); err != nil {
		return Admission{}, err
	}
	cfg, ok := p.configs.get(choice.Release.Digest)
	if !ok {
		if cfg, err = p.parse(environment, choice.Release); err != nil {
			return Admission{}, err
		}
		p.configs.put(choice.Release.Digest, cfg)
	}
	if cfg.Strategy != strategy {
		return Admission{}, fmt.Errorf("%w: %q is not wired for execution", ErrUnsupportedStrategy, cfg.Strategy)
	}
	return Admission{Choice: choice, Config: cfg}, nil
}

// CachedConfigs returns how many parsed releases the provider holds.
func (p *Provider) CachedConfigs() int { return p.configs.len() }
