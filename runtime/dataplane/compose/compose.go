// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package compose builds the running parts of the conversation path from their
// dependencies: the protocol agent that interprets turns and the engine that carries
// the runs. The production processes and the end-to-end scenarios call the same
// constructors, so a test cannot pass on a composition the product does not use.
//
// The constructors refuse a configuration that is incomplete instead of building a
// part that silently does nothing: an agent without a narrator would have to invent its
// words, and an engine without a store for results could not report them.
package compose

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/goalagent"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Models are the three model calls of the path, configured separately: the interpreter
// and the narrator should be small and fast, the planner may be larger.
type Models struct {
	Interpreter interaction.Model
	Narrator    narrator.Model
	Planner     engine.Model
	// Chooser picks which piece of work a wish is about when several are open; nil asks the person instead.
	Chooser interaction.ChooserModel
	// Contacts says which contact details a person asked for; nil gives none that others wrote (narrator.Shield).
	Contacts narrator.ContactModel
}

// AgentConfig assembles the protocol agent.
type AgentConfig struct {
	Conversations store.Store // to read the conversation's home account
	DB            *sql.DB     // connects as robotelos_app; used to submit runs
	AgentID       string
	Environment   string // the environment the agent serves; it is part of the owner of the work it submits (ADR 0065)
	// AdmissionsPerMinute is goalagent.Agent.AdmissionsPerMinute: how many new goals one owner may start within a minute.
	AdmissionsPerMinute int
	Models              Models
	Capabilities        []string // ids shown to the interpreter while no engine has published its own (engine.PublishOffer); they grant nothing
}

// Agent builds the protocol agent and the narrator it writes with. The same narrator
// belongs in the engine, so that every sentence of the path has one author.
func Agent(c AgentConfig) (*goalagent.Agent, *narrator.Narrator, error) {
	switch {
	case c.Conversations == nil:
		return nil, nil, errors.New("compose: the agent needs a conversation store")
	case c.DB == nil:
		return nil, nil, errors.New("compose: the agent needs the application database")
	case c.AgentID == "":
		return nil, nil, errors.New("compose: the agent needs an id")
	case c.Models.Interpreter == nil:
		return nil, nil, errors.New("compose: the agent needs an interpreter model")
	case c.Models.Narrator == nil:
		return nil, nil, errors.New("compose: the agent needs a narrator model")
	}
	nar := &narrator.Narrator{Model: c.Models.Narrator, Contacts: c.Models.Contacts}
	var chooser *interaction.Chooser
	if c.Models.Chooser != nil {
		chooser = &interaction.Chooser{Model: c.Models.Chooser}
	}
	return &goalagent.Agent{
		Conversations: c.Conversations, DB: c.DB, AgentID: c.AgentID, Environment: c.Environment, AdmissionsPerMinute: c.AdmissionsPerMinute,
		Interpreter: &interaction.Interpreter{Model: c.Models.Interpreter}, Narrator: nar, Capabilities: c.Capabilities, Chooser: chooser,
	}, nar, nil
}

// EngineConfig assembles an engine process.
type EngineConfig struct {
	// ApprovalTTL is how long an approval waits for the person; zero selects the engine's default.
	ApprovalTTL time.Duration
	// InputTTL is how long a question waits for its answer; zero selects the engine default.
	InputTTL time.Duration
	// MaxModelCalls is the budget of model calls of one run; zero selects engine.DefaultMaxModelCalls.
	MaxModelCalls int
	DB            *sql.DB // connects as robotelos_engine
	Owner         string  // identifies this process in the run row
	Lease, Poll   time.Duration
	// Workers is how many runs the engine works on side by side; zero selects 1.
	Workers int
	// AbandonPoll is how often a stop is looked for during a call; zero selects the engine default.
	AbandonPoll time.Duration
	// ReleaseTimeout and AnswerGrace are the engine's shutdown bounds (engine.Config); zero selects the engine defaults.
	ReleaseTimeout, AnswerGrace time.Duration
	// MaxCrashes and WatchJitter are the quarantine bound and the spread of watch readings (engine.Config); zero selects the defaults.
	MaxCrashes int
	// KeepThings is engine.Config.KeepThings: for simulated data only.
	KeepThings bool
	// Known is engine.Config.Known.
	Known taskplanner.Catalog
	// TrustReferences is engine.Config.TrustReferences.
	TrustReferences bool
	// Terms is engine.Config.Terms.
	Terms         *terms.Graph
	WatchJitter   time.Duration
	Conversations store.Store // where results are posted
	Models        Models
	// StepModel answers the model steps of ReAct runs; nil leaves react off. A ReAct run also needs Agents.
	StepModel engine.StepModel
	Catalog   taskplanner.Catalog
	Policy    taskplanner.Policy
	// Providers are the capabilities of the domain by id. The platform's own capabilities
	// (progress, the report to the conversation and the answer of a ReAct run) are added here and,
	// like the model step, cannot be provided by the domain.
	Providers map[string]engine.Provider
	// Presence and Bus carry live progress lines to clients that listen. Without both, no
	// progress is made: nobody could hear it.
	Presence        store.Presence
	Bus             store.EphemeralBus
	Origin          string // names this producer on the bus
	Progress        engine.ProgressPolicy
	ProgressTimeout time.Duration
	Hooks           engine.Hooks
	// AfterReport is called after each report of a run is in its conversation; see goalagent.Reporter.AfterPost.
	AfterReport func(ctx context.Context, account, conversation, eventID string, people []string) error
	// Agents admits a run to the release of its agent (see engine.Config.Agents); nil leaves the planner to act without one.
	Agents engine.AgentAdmitter
	// Releases and Environment are engine.Config.Releases and Environment: without a checker no ReAct tool call is sent.
	Releases    engine.ReleaseChecker
	Environment string
	// Now is the clock and Zone the time zone in which people are asked and answered about
	// times; the engine freezes both into every planning call.
	Now    func() time.Time
	Zone   string
	Logger *slog.Logger
	// Telemetry is where the engine records spans and metrics; the zero value selects the
	// process-wide providers.
	Telemetry obs.Providers
}

// Built is an engine with what the caller needs to run and stop it cleanly.
type Built struct {
	*engine.Engine
	// Emitter writes progress lines; nil without Presence and Bus. Call Wait on it after
	// the engine stopped.
	Emitter *goalagent.ProgressEmitter
	// Capabilities lists the registered providers, sorted.
	Capabilities []string
	// Catalog is what the engine plans with.
	Catalog taskplanner.Catalog
}

// Wait returns once the progress lines in flight have ended.
func (b *Built) Wait() {
	if b.Emitter != nil {
		b.Emitter.Wait()
	}
}

// StopProgress refuses new progress lines and waits up to bound for those in flight, then cancels them and returns. It
// reports whether every line ended in time; without an emitter there is nothing to wait for.
func (b *Built) StopProgress(bound time.Duration) bool {
	if b.Emitter == nil {
		return true
	}
	return b.Emitter.Stop(bound)
}

// Engine builds an engine process with the platform capabilities registered.
func Engine(c EngineConfig) (*Built, error) {
	switch {
	case c.Conversations == nil:
		return nil, errors.New("compose: the engine needs a conversation store to post results to")
	case c.Models.Narrator == nil:
		return nil, errors.New("compose: the engine needs a narrator model to word progress and results")
	case c.Models.Planner == nil:
		return nil, errors.New("compose: the engine needs a planner model")
	}
	for _, reserved := range []string{engine.ReportCapability, engine.ProgressCapability, steps.CapModelStep, steps.CapSay} {
		if _, taken := c.Providers[reserved]; taken {
			return nil, fmt.Errorf("compose: %s belongs to the platform and cannot be provided by the domain", reserved)
		}
	}
	nar := &narrator.Narrator{Model: c.Models.Narrator, Contacts: c.Models.Contacts}
	providers := make(map[string]engine.Provider, len(c.Providers)+3)
	maps.Copy(providers, c.Providers)
	var emitter *goalagent.ProgressEmitter
	if c.Presence != nil && c.Bus != nil {
		emitter = &goalagent.ProgressEmitter{
			Narrator: nar, Timeout: c.ProgressTimeout, Log: c.Logger,
			Publisher: server.EphemeralPublisher{Presence: c.Presence, Bus: c.Bus, Origin: c.Origin},
		}
		providers[engine.ProgressCapability] = emitter
	}
	reporter := goalagent.Reporter{Conversations: c.Conversations, Narrator: nar, ComposeTimeout: engine.DefaultModelTimeout, AfterPost: c.AfterReport}
	if emitter != nil {
		reporter.Progress = emitter
	}
	providers[engine.ReportCapability] = reporter
	if c.StepModel != nil {
		providers[steps.CapSay] = goalagent.Sayer{Conversations: c.Conversations}
	}
	e, err := engine.New(engine.Config{
		DB: c.DB, Owner: c.Owner, Lease: c.Lease, Poll: c.Poll, AbandonPoll: c.AbandonPoll, ReleaseTimeout: c.ReleaseTimeout, AnswerGrace: c.AnswerGrace, MaxCrashes: c.MaxCrashes, WatchJitter: c.WatchJitter, Model: c.Models.Planner, Catalog: c.Catalog,
		Policy: c.Policy, Providers: providers, Hooks: c.Hooks, Joined: goalagent.Joined(c.Conversations), Alone: goalagent.Alone(c.Conversations), Agents: c.Agents, StepModel: c.StepModel, Progress: c.Progress, Logger: c.Logger, Now: c.Now, Zone: c.Zone, Telemetry: c.Telemetry, ApprovalTTL: c.ApprovalTTL, InputTTL: c.InputTTL,
		MaxModelCalls: c.MaxModelCalls, Workers: c.Workers, KeepThings: c.KeepThings, Known: c.Known, TrustReferences: c.TrustReferences, Terms: c.Terms,
		Releases: c.Releases, Environment: c.Environment,
		Goals: goalagent.GoalPublisher{DB: c.DB, Conversations: c.Conversations, Environment: c.Environment},
	})
	if err != nil {
		return nil, fmt.Errorf("compose: build the engine: %w", err)
	}
	ids := make([]string, 0, len(providers))
	for id := range providers {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return &Built{Engine: e, Emitter: emitter, Capabilities: ids, Catalog: c.Catalog}, nil
}
