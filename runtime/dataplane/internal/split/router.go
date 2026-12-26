// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package split

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// Router chooses the release of a conversation and pins it in the data database. Connect both the
// reader and the pool as robotelos_app: every statement is bound to one account by row level
// security.
type Router struct {
	reader Admitter
	pins   Pins
	// react, when set, admits a react release that runs on that process model; nil refuses every react release.
	react *ReactProcess
	// Logger receives a candidate whose match cannot be read; nil discards it.
	Logger *slog.Logger
}

// Admitter reads the active pointer of an agent in an environment, with its candidate. A
// *releasestore.Reader is one; so is a cache in front of it.
type Admitter interface {
	AdmitSplit(ctx context.Context, accountID, agentID, environment string) (releasestore.Active, error)
}

// NewRouter returns a Router.
func NewRouter(reader Admitter, pool *pgxpool.Pool, opts ...RouterOption) (*Router, error) {
	if reader == nil || pool == nil {
		return nil, errors.New("a release reader and a data database pool are required")
	}
	return newRouter(&Router{reader: reader, pins: pgPins{pool: pool}}, opts)
}

// Pins stores the choice made for each conversation. A pin is written once and never changes, which is what
// makes the choice final. The PostgreSQL implementation is the one in use; the interface is the seam at which
// the router's own logic (the order of the steps, what a race returns) is tested without a database.
type Pins interface {
	// Get returns the pin of a conversation, if it has one.
	Get(ctx context.Context, account, agent uuid.UUID, environment, conversation string) (Choice, bool, error)
	// Put stores the choice unless another node stored one first, and returns the stored one.
	Put(ctx context.Context, account, agent uuid.UUID, environment, conversation string, c Choice, generation int64) (Choice, error)
}

// NewRouterWithPins returns a Router over any pin store.
func NewRouterWithPins(reader Admitter, pins Pins, opts ...RouterOption) (*Router, error) {
	if reader == nil || pins == nil {
		return nil, errors.New("a release reader and a pin store are required")
	}
	return newRouter(&Router{reader: reader, pins: pins}, opts)
}

// Route returns the release the conversation runs. A conversation already pinned gets its pinned
// release, whatever the pointer says now (it moved, was rolled back or was revoked). A new one is
// chosen by Select, pinned, and returned; when several nodes start the same conversation at once
// the first pin wins and all of them return it. A new conversation on an agent that is not
// active is releasestore.ErrNotActive.
func (r *Router) Route(ctx context.Context, accountID, agentID, environment string, c Conversation) (Choice, error) {
	if err := c.validate(); err != nil {
		return Choice{}, err
	}
	acct, err := uuid.Parse(accountID)
	if err != nil {
		return Choice{}, fmt.Errorf("account id: %w", err)
	}
	agent, err := uuid.Parse(agentID)
	if err != nil {
		return Choice{}, fmt.Errorf("agent id: %w", err)
	}
	if environment == "" {
		return Choice{}, errors.New("environment is required")
	}
	if pinned, ok, err := r.pins.Get(ctx, acct, agent, environment, c.ID); err != nil {
		return Choice{}, err
	} else if ok {
		if err := r.validateRunnable(pinned.Release.SchemaVersion, []byte(pinned.Release.Artifact)); err != nil {
			return Choice{}, fmt.Errorf("the pinned release cannot run: %w", err)
		}
		return pinned, nil
	}
	active, err := r.reader.AdmitSplit(ctx, accountID, agentID, environment)
	if err != nil {
		return Choice{}, fmt.Errorf("admit: %w", err)
	}
	if err := r.validateRunnable(active.Stable.SchemaVersion, []byte(active.Stable.Artifact)); err != nil {
		return Choice{}, fmt.Errorf("the stable release cannot run: %w", err)
	}
	if active.Candidate != nil && active.CandidateError == nil {
		if err := r.validateRunnable(active.Candidate.SchemaVersion, []byte(active.Candidate.Artifact)); err != nil {
			active.CandidateError = err
			active.Candidate = nil
		}
	}
	if active.RevisionError != nil && r.Logger != nil {
		// The error says which check failed; it carries no content of the document.
		r.Logger.WarnContext(ctx, "serving the release without an effective revision: its stored document does not hold",
			"account_id", accountID, "agent_id", agentID, "environment", environment, "error", active.RevisionError)
	}
	if active.CandidateError != nil && r.Logger != nil {
		r.Logger.WarnContext(ctx, "serving the stable release: the candidate does not verify",
			"account_id", accountID, "agent_id", agentID, "environment", environment, "error", active.CandidateError)
	}
	choice, err := Select(active, c)
	if err != nil && !errors.Is(err, ErrInvalidMatch) {
		return Choice{}, err
	}
	if err != nil && r.Logger != nil {
		r.Logger.WarnContext(ctx, "serving the stable release: the candidate's match cannot be read",
			"account_id", accountID, "agent_id", agentID, "environment", environment, "error", err)
	}
	return r.pins.Put(ctx, acct, agent, environment, c.ID, choice, active.Stable.Generation)
}

func (r *Router) validateRunnable(schemaVersion int, artifact []byte) error {
	strategy, err := fleet.ReleaseStrategy(schemaVersion, artifact)
	if err != nil {
		return err
	}
	if strategy == releaseadmit.StrategyReact && r.react != nil {
		_, _, err := AdmitReact(artifact, *r.react)
		return err
	}
	return CheckRunnable(strategy, artifact)
}

// The refusals of a react release at run time. Every one of them matches ErrReactRefused and
// fleet.ErrUnsupportedStrategy (so the agent reports "cannot run"), and none of them quotes the release: a
// secretRef or a model address is never part of the text.
var (
	// ErrReactRefused matches every run-time refusal of a react release.
	ErrReactRefused = errors.New("the react release cannot run")
	// ErrReactSkills means the release carries skills, which no run can fetch yet.
	ErrReactSkills = errors.New("the release holds skills, which a run cannot fetch yet")
	// ErrReactSecretRef means the model names a secretRef, a credential no run can resolve yet.
	ErrReactSecretRef = errors.New("the model names a secretRef, which a run cannot resolve yet")
	// ErrReactForwardUserToken means an MCP server of the release forwards the person's token.
	ErrReactForwardUserToken = errors.New("a tool's MCP server forwards the user's token, which a run cannot do yet")
	// ErrReactModelAddress means the release brings its own model server address.
	ErrReactModelAddress = errors.New("the model names its own server address, which a run does not use")
)

// refusal wraps cause so that it matches ErrReactRefused and fleet.ErrUnsupportedStrategy as well as cause.
func refusal(cause error) error {
	return fmt.Errorf("%w: %w: %w", fleet.ErrUnsupportedStrategy, ErrReactRefused, cause)
}

// CheckRunnable says whether the data plane runs a release of the given strategy whose digest and schema the
// caller has checked: nil for goal_task, and for every other strategy an error that matches
// fleet.ErrUnsupportedStrategy. A react release is first read with the rules of its run (releaseadmit.Read and
// CheckReact, not the publish-only rules) and refused for good when it carries skills, a model secretRef, a server
// that forwards the user's token or a model server address, when a field cannot be read, or when CheckReact refuses
// it; those errors also match ErrReactRefused. A clean react release is still refused as not wired for execution
// here: CheckRunnable is the closed gate, and only a Router or a Provider built with the react option (AdmitReact)
// admits one (#470). The check reads the whole artifact, so a caller on a
// hot path must not repeat it for a release it has accepted.
func CheckRunnable(strategy string, artifact []byte) error {
	if strategy == releaseadmit.StrategyReact {
		if err := checkReact(artifact); err != nil {
			return err
		}
	}
	if strategy != "goal_task" {
		return fmt.Errorf("%w: %q is not wired for execution", fleet.ErrUnsupportedStrategy, strategy)
	}
	return nil
}

func checkReact(artifact []byte) error {
	_, _, err := readReact(artifact)
	return err
}

// readReact reads a react artifact with the rules of its run and returns what it read and what releaseadmit.CheckReact
// made of it. Every error it returns is a refusal.
func readReact(artifact []byte) (releaseadmit.Config, releaseadmit.React, error) {
	cfg, err := releaseadmit.Read(artifact, releaseadmit.StrategyReact)
	if err != nil {
		return releaseadmit.Config{}, releaseadmit.React{}, refusal(err)
	}
	switch {
	case len(cfg.Skills) > 0:
		return releaseadmit.Config{}, releaseadmit.React{}, refusal(ErrReactSkills)
	case cfg.Model.SecretRef != "":
		return releaseadmit.Config{}, releaseadmit.React{}, refusal(ErrReactSecretRef)
	case cfg.Model.BaseURL != "":
		return releaseadmit.Config{}, releaseadmit.React{}, refusal(ErrReactModelAddress)
	}
	for _, t := range cfg.Tools {
		if t.Server != nil && t.Server.ForwardUserToken {
			return releaseadmit.Config{}, releaseadmit.React{}, refusal(ErrReactForwardUserToken)
		}
	}
	checked, err := releaseadmit.CheckReact(cfg)
	if err != nil {
		return releaseadmit.Config{}, releaseadmit.React{}, refusal(err)
	}
	return cfg, checked, nil
}
