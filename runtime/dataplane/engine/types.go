// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package engine is the durable core of ADR 0002: it owns the progress of a run.
//
// A claim takes a fence epoch and a lease. Every decision (create an Operation,
// admit a plan, achieve a Goal, finish the run) commits only if the run's epoch,
// progress version and fact sequence are the ones the decision was computed from; a
// fact, such as an Operation's result, is recorded whatever the epoch and bumps the
// fact sequence, so a decision never commits on superseded facts. An Operation is
// committed in state AUTHORIZED before anything is sent, so the intent survives a
// crash; a new epoch never sends again an Operation that was already being
// dispatched: its outcome becomes UNKNOWN and is resolved by evidence from the
// provider.
//
// This is the small core the first scenario needs. Timers, waits, interactions,
// several concurrent Operations and a Harness stream come with the scenarios that
// need them.
package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/react"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Model is the language model behind planning. Its answer is untrusted.
type Model interface {
	Complete(ctx context.Context, req ModelRequest) (json.RawMessage, error)
}

// ModelRequest is what the engine asks of the model: the frozen input of the Operation, as
// recorded when it was created. A restart asks the same question.
type ModelRequest struct {
	Kind  string // "plan", "select", "rhythm" or "refer"
	Input json.RawMessage
	// Agent is the release of the agent the run acts for, when the engine has an AgentAdmitter and the run names an
	// agent: its instructions and model, as the conversation's pinned release has them. It is read when the call is
	// made, not frozen with Input: the conversation's pin decides, and a restart reads the same pin.
	Agent *Agent
}

// Agent is the agent a run acts for, read from the compiled release its conversation is pinned to.
type Agent struct {
	// Digest names the release, and Variant says whether it is the stable release or a candidate.
	Digest, Variant string
	Provider, Model string
	Parameters      map[string]any
	SecretRef       string
	Instructions    string
	Personality     string
	// Strategy is how the release runs, and React what a ReAct release pins; both are empty for a goal and a plan.
	Strategy string
	React    *react.Spec
	// EffectiveRevision is the revision of the release and its connections the conversation was pinned with (ADR
	// 0049); empty for a pin made without one. The engine hands it to react, which writes it into every MCP call.
	EffectiveRevision string
	// QuestionLimit is how long a question of this agent to the person stays open at most; zero selects MaxQuestionLife.
	QuestionLimit time.Duration
	// Capabilities are the capabilities of the product catalog that tools of this release carry out (ADR 0058); a goal run is
	// offered a tool-carried capability only if its release pins it here.
	Capabilities []Pin
}

// Origin is what the server knows about how a conversation started, as the conversation recorded it. None of it comes
// from the client: the channel is the transport, the caller class says whether the user came through a gateway, and the
// labels are the configured claims of the user's verified token. They only steer which release of the agent serves it.
type Origin struct {
	Channel     string
	CallerClass string
	Labels      map[string]string
	// Subject is the principal that sent the message which triggered the run. The admission of an agent that only
	// its owner may run checks it; empty when no principal sent it.
	Subject string
	// Via is the path by which that principal came in, as the server recorded it on the message (protocol.Event.Via). It is stored
	// beside the owner of the run (owner_via); empty when it was not recorded, which nothing may read as a direct sign-in.
	Via string
}

// AgentAdmitter admits a conversation to the release of an agent. origin says how the conversation arrived (see
// Origin); a rollout's match is evaluated over it when the conversation is first admitted. The first admission of a conversation chooses and
// pins its release and every later one returns the same, so a run and the runs after it in one conversation
// act for the same release however the rollout moves. It reads the data database only.
type AgentAdmitter interface {
	Admit(ctx context.Context, accountID, agentID, conversationID string, origin Origin) (Agent, error)
}

// ReleaseChecker says whether a release of an agent is active in an environment. The engine asks it right before
// it sends a ReAct tool call, uncached, so a release that was revoked after the call was decided sends nothing. An
// error is no answer: the engine tries three times within the step (about 8s in all, each try bounded), and when no
// try answers it settles the call as not sent (release_check_unavailable); nothing is sent.
type ReleaseChecker interface {
	ReleaseActive(ctx context.Context, accountID, agentID, environment, releaseDigest string) (bool, error)
}

// Call is one attempt to run a capability. IdempotencyKey is the same on every
// attempt of one Operation, so a provider that honours it cannot repeat the effect.
type Call struct {
	RunID string
	// ConversationID is the conversation the run belongs to. A provider that records what it did can say which conversation caused it.
	ConversationID string
	AccountID      string // the account the run works for; a capability acts for it
	OpKey          string
	Capability     string
	Input          json.RawMessage
	IdempotencyKey string
	Attempt        int
	// Subject is the principal the run acts for: the sender of the message that started it (Origin.Subject). A
	// provider that must act for that person at another service reads it here; it is empty when no principal sent it.
	Subject string
	// Carried is set for a capability that a pinned tool carries out (ToolCarried): the release of the run and its pin.
	Carried *Carried
}

// Provider runs capabilities. Lookup is the evidence used to resolve an UNKNOWN
// outcome: has an earlier attempt with this idempotency key taken effect, and with
// what result?
type Provider interface {
	Invoke(ctx context.Context, c Call) (json.RawMessage, error)
	Lookup(ctx context.Context, c Call) (result json.RawMessage, found bool, err error)
}

// Sourced is a Provider that names the system whose identifiers it returns (ADR 0059 decision 3): two providers may both number a
// booking R-1, so an identifier names a thing only together with its source. The name is stored with every thing: it is the same after a
// restart, holds no credential, and is not longer than maxThingText bytes. The things of a provider that does not name its source are
// told apart by capability.
type Sourced interface {
	Source() string
}

// OutcomeStatus is the provider's qualified conclusion about one admitted call.
// It is separate from transport success: a transport error can accompany proof
// that an effect was applied.
type OutcomeStatus string

const (
	OutcomeApplied    OutcomeStatus = "APPLIED"
	OutcomeNotApplied OutcomeStatus = "NOT_APPLIED"
	OutcomeUnknown    OutcomeStatus = "UNKNOWN"
)

// ProviderOutcome carries the result and its provider evidence. Result is the
// capability output consumed by the plan; EvidenceReference binds it to a
// provider receipt or read-back. Reason is required for NOT_APPLIED and may
// explain UNKNOWN.
type ProviderOutcome struct {
	Status            OutcomeStatus
	Result            json.RawMessage
	EvidenceReference string
	Reason            string
}

// OutcomeProvider is the typed provider boundary. The legacy Provider methods
// remain supported while adapters migrate; the engine trusts only a validated
// APPLIED outcome to publish facts.
type OutcomeProvider interface {
	InvokeOutcome(ctx context.Context, c Call) (ProviderOutcome, error)
	LookupOutcome(ctx context.Context, c Call) (outcome ProviderOutcome, found bool, err error)
}

// ErrRefused is what a provider returns, wrapped in its own error, to say that it refused the
// call and that nothing was done: a table that is not free, a payment that was declined before
// it was made. The Operation is then FAILED, and the next branch of a set of alternatives may
// start. It is a promise by the provider: only a refusal before any effect may carry it. A
// timeout, a broken connection or an answer that cannot be understood is not a refusal, because
// it does not say whether the effect happened; that outcome is UNKNOWN, and it never hands over
// to another branch.
var ErrRefused = errors.New("engine: the provider refused the call; nothing was done")

// Hooks let a test stop the engine at a chosen point, as a crash would. A hook that
// returns ErrCrash makes the engine return at once without releasing its lease.
// Production code leaves them nil.
type Hooks struct {
	AfterIntent   func(opKey string) error // the Operation is committed, nothing is sent yet
	AfterDispatch func(opKey string) error // the provider was called, the result is not recorded
	// NoWatch makes the engine behave as one that predates the watch step: it does not claim a run whose plan has one (RunOnce). It
	// is the seam for the test of a deploy in which old and new engines run side by side.
	NoWatch bool
	// PlanFormat makes the engine behave as one of a release that knows the plan formats up to this number; 0 is what the code knows.
	PlanFormat int
	// BeforeStandingCommit runs when the slots of a standing goal are decided and their runs made, before that is committed. A hook
	// that returns ErrCrash makes the engine die there, so that a test can show that nothing of the decision is kept and that the
	// next engine makes each slot exactly once.
	BeforeStandingCommit func(standing string) error
	// BeforeTellingCommit is the same seam for the decision about a telling (tellings.go).
	BeforeTellingCommit func(telling string) error
}

// ErrCrash is returned by a hook to simulate the process dying.
var ErrCrash = errors.New("engine: simulated crash")

// Errors of a commit.
var (
	errFenced = errors.New("engine: another process owns the run now")
	errStale  = errors.New("engine: the run changed since this decision was computed")
)

// ProgressPolicy says which milestones of a run are reported to a listening client.
// Progress is best effort and live (see goalagent.ProgressEmitter): it is never a fact.
type ProgressPolicy struct {
	Off bool
	// MinSteps is how many plan steps a run needs before it reports progress; zero selects 2.
	// A run of one step is over before a status line would be read.
	MinSteps int
	// Max is the most progress lines of one run; zero selects 3.
	Max int
}

// Config assembles an Engine.
type Config struct {
	DB    *sql.DB // connects as robotelos_engine
	Owner string  // identifies this process in the run row
	Lease time.Duration
	Poll  time.Duration
	// Workers is how many runs the engine works on side by side; zero selects 1 (workers.go).
	Workers int
	// ModelTimeout bounds one model call of a run; zero selects DefaultModelTimeout. A call that
	// outlives it has failed: its outcome is unknown, and it is asked again up to the usual limit.
	ModelTimeout time.Duration
	// MaxModelCalls is the budget of model calls of one run; zero selects DefaultMaxModelCalls. A run that has made this many makes
	// no further one and ends with the reason BUDGET_SPENT, never ACHIEVED (robotelos/robotelos#771).
	MaxModelCalls int
	// AbandonPoll is how often a person's stop is looked for while a call is in flight; zero selects 500 ms.
	AbandonPoll time.Duration
	// ReleaseTimeout bounds giving a claim back, also after ctx ended; zero selects DefaultReleaseTimeout.
	ReleaseTimeout time.Duration
	// AnswerGrace is how long an answer that arrived may still take to be recorded after ctx ended; zero selects
	// DefaultAnswerGrace.
	AnswerGrace time.Duration
	// MaxCrashes is how many engines in a row may die while they work on one run before the run is quarantined; zero selects
	// DefaultMaxCrashes (quarantine.go).
	MaxCrashes int
	// WatchJitter is the most by which the next reading of a watch is put off, so that watches that began together do not read
	// together for ever (spread.go). Zero puts nothing off.
	WatchJitter time.Duration
	Model       Model
	Catalog     taskplanner.Catalog // what a plan may call
	Policy      taskplanner.Policy
	Providers   map[string]Provider // by capability id
	Hooks       Hooks
	// Joined says whether a person has joined a conversation. A round of a standing goal is made only while the person who set it up is
	// in the conversation it reports to (standingleft.go). Without it that is not looked at.
	Joined func(ctx context.Context, account, conversation, subject string) (bool, error)
	// Alone says whether a person is the only one who has joined a conversation. What they made in other conversations is named only to them
	// alone (affected.go). Without it nobody is.
	Alone func(ctx context.Context, account, conversation, subject string) (bool, error)
	// Agents, when set, admits a run that names an agent to that agent's release before the model is asked, and
	// hands the release to the model. A run whose agent cannot be admitted fails without calling the model.
	Agents AgentAdmitter
	// StepModel answers the model steps of a ReAct run; without it such a run stops and sends nothing.
	StepModel StepModel
	// Releases says, right before a ReAct tool call would be sent, whether the release the call was decided under
	// is still active in Environment. Without it no tool call is sent: each is settled release_inactive. A checker that
	// fails on every try settles the call release_check_unavailable.
	Releases    ReleaseChecker
	Environment string
	// Progress selects the progress lines. Without a provider for ProgressCapability none are made.
	Progress ProgressPolicy
	// MaxAsks is how often a person is asked for values about one request before the run is
	// blocked; zero selects taskplanner.DefaultMaxAsks. InputTTL is how long a question waits
	// for its answer; zero selects DefaultInputTTL.
	MaxAsks  int
	InputTTL time.Duration
	// ApprovalTTL is how long an approval waits for the person's yes or no; zero selects DefaultApprovalTTL.
	ApprovalTTL time.Duration
	// BackgroundWait is the fairness bound of the claim (robotelos/robotelos#772): a due background run is claimed after every due
	// interactive run, until it has been due this long; from then on it is claimed by its due time like any other. Zero selects
	// DefaultBackgroundWait.
	BackgroundWait time.Duration
	// Telemetry is where the engine records spans and metrics; the zero value selects the
	// process-wide providers, which do nothing without an SDK.
	Telemetry obs.Providers
	// Now is the clock; zero selects time.Now. Zone is the IANA time zone in which people
	// are asked and answered about times; zero selects UTC.
	Now    func() time.Time
	Zone   string
	Logger *slog.Logger
	// TellingWindow is how late a telling may be found and still be told as in time (tellings.go); zero selects DefaultTellingWindow.
	TellingWindow time.Duration
	// KeepThings keeps what a capability made as a thing with an identity (things.go, ADR 0059). It is off by default: how long a thing is
	// kept and how it is erased is not decided, so only an engine that works on simulated data may set it (decision 11).
	KeepThings bool
	// Known are the capabilities that may have ended things before, offered now or not: what was cancelled stays cancelled when the
	// operator takes the cancellation out of service. Nil is the Catalog.
	Known taskplanner.Catalog
	// TrustReferences stores the thing that the model picks for a new one without asking the person (refer.go). It is off by default: a wrong
	// reference is worse than a question, so it waits until the model has met the bar of the measurement (robotelos/robotelos#981).
	TrustReferences bool
	// Terms say what the types of the things mean, in the question what a new thing is for (refer.go, ADR 0062). Nil is the default: the prompt
	// says it itself, until a measurement shows that the terms do it at least as well.
	Terms *terms.Graph
	// Goals, when set, is called from the engine's clock to tell owners' clients how their goals stand (ADR 0064).
	Goals GoalPublisher
}
