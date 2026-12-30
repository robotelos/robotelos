// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"errors"

	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// Option changes how a Provider admits a release.
type Option func(*Provider)

// WithReact makes the provider admit a react release that passes the rules of a run and runs on the process model p
// (split.AdmitReact). It is off by default: a provider without it refuses every react release as not wired for
// execution. Only the engine reads the result; the gateway never sets the option, so it never serves a react release.
// Pass the same process to the split.Router the provider routes with, so that a release is judged in the same way when
// it is chosen and when it is admitted.
func WithReact(p split.ReactProcess) Option { return func(pr *Provider) { pr.react = &p } }

// refusedError is a refusal for good: the release (or the agent asked for) can never run, whatever is tried again. It
// matches engine.ErrRefused, so that the engine stops a ReAct run once instead of retrying it, and it keeps the
// identity of its cause. It holds no release id and no text of the artifact beyond what the cause says.
type refusedError struct{ cause error }

func (e *refusedError) Error() string   { return "the agent cannot run: " + e.cause.Error() }
func (e *refusedError) Unwrap() []error { return []error{engine.ErrRefused, e.cause} }

// errUnreadable is the cause of a react release that passed the react check and still cannot be parsed. It names no
// release.
var errUnreadable = errors.New("the release cannot be read")

// reactVerdict is the judgement of one react release: what a run reads from it, or the refusal for good. It is
// a pure function of the artifact the digest names, so it is cached by digest.
type reactVerdict struct {
	cfg     Config
	checked releaseadmit.React
	err     error // a *refusedError, or nil
}

// judgeReact reads and checks a react release whose digest and schema are verified: the rules of a run, the process
// rules and the parse. Every error it makes is permanent.
func (p *Provider) judgeReact(environment string, r releasestore.Release) reactVerdict {
	_, checked, err := p.admitReact([]byte(r.Artifact), *p.react)
	if err != nil {
		return reactVerdict{err: &refusedError{cause: err}}
	}
	cfg, err := p.parse(environment, r)
	if err != nil {
		// Parse names the release id in its errors; a refusal does not.
		return reactVerdict{err: &refusedError{cause: errUnreadable}}
	}
	return reactVerdict{cfg: cfg, checked: checked}
}

// verdictOf returns the cached verdict of a release, judging it first when it is new to this node. Two callers may
// judge the same release at once; both reach the same verdict, so the later put changes nothing.
func (p *Provider) verdictOf(environment string, r releasestore.Release) reactVerdict {
	if v, ok := p.verdicts.get(r.Digest); ok {
		return v
	}
	v := p.judgeReact(environment, r)
	p.verdicts.put(r.Digest, v)
	return v
}

// CachedVerdicts returns how many react verdicts the provider holds.
func (p *Provider) CachedVerdicts() int { return p.verdicts.len() }
