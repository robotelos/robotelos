// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package e2e drives scenario specs against a deployed system the way a client does: a network
// transport, a token, nothing in process. It is the one end-to-end suite of
// docs/architecture/test-pyramid.md. The specs are data (package evals); the target is
// configuration; the report can be saved as a baseline and a later run compared with it.
//
// From outside, a spec can be judged by what the client saw: the messages of the agent and
// when they came. What only the inside can show (a goal, an effect counted at a provider) is
// reported as not checked until the target offers the inspection capability; it never fails a
// run on a guess.
package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/evalkit/internal/judge"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

// ReportFormat identifies the layout of a report, so an old baseline is refused rather than misread.
// Reports of this layout written before slice S1a list the criteria of another profile under
// not_checked and have no INCOMPLETE verdict; compared with a new report they can show intended
// "incomplete" regressions.
const ReportFormat = "e2e-report/2"

// formatV1 is the first layout: runs had a pass flag and an error, no verdict. It is still read.
const formatV1 = "e2e-report/1"

// Target says where the system under test is. The token is a value here; the command reads it
// from an environment variable, and nothing writes it to a report.
type Target struct {
	Transport string // dial.WebSocket, dial.GRPC or dial.SSE; empty: discover
	URL       string
	Token     string
	// People are further tokens, each of another person of the same account. Work belongs to the person who asked for it, in every
	// conversation of theirs (ADR 0065), and each spec stands for one person who starts from nothing: so with People, run n of all the
	// runs speaks as People[n % len(People)], and a run sees no work an earlier or a parallel run left open. Without them every run
	// speaks with Token, and a run can see what the runs before it left open.
	People []string
	Agent  string // the agent to start a conversation with
	// InspectURL is the HTTP address of the target's inspection (GET /v1/inspect/conversations/{id}),
	// for example http://127.0.0.1:8787. With it, a criterion about the inside of the system (a goal,
	// a reminder, a run) is judged from the counts the target reports; without it such a criterion
	// is "not checked". The token of the target is used.
	InspectURL string
	// EffectURL reads provider-owned effects independently of the Robotelos engine
	// (GET /v1/effects). A spec that requires effects fails if this is absent.
	EffectURL string
}

func clientOf(s evals.Spec) *evals.ClientProfile {
	if s.Customer == nil {
		return nil
	}
	return s.Customer.Client
}

// Options of a run.
type Options struct {
	K       int    // runs per spec; at least 1
	Profile string // evals.ProfileScripted or evals.ProfileLive: which criteria apply
	// Environment is written into the report; reports of different environments are not compared.
	Environment string
	// Parallel is how many runs are under way at once; 0 or 1 runs them one after the other. A run is judged by its own conversation only,
	// so runs side by side do not count each other's effects. Over a voice channel the runs stay one after the other: the channel is shared.
	Parallel int
	// InFlight is how many runs can really be under way at once, set by the runner that schedules them (Run, a job directory); 0 or 1:
	// one. Above one, the judge does not judge a run with a new effect that cannot be attributed to its conversation.
	InFlight int
	Quiet    time.Duration // how long without a message from the agent counts as the end of a turn
	// FirstWait bounds the wait for the first answer to a message; default the spec's own limit.
	FirstWait time.Duration
	// EffectSettle is how long the provider's record must stay unchanged before it is judged; default 2 s.
	EffectSettle time.Duration
	// StateWait is how long a branch that waits for a state of the system is waited for before each turn; default 30 s. It is cut short so that
	// the run keeps a few seconds of its own time: the time of a run is also the life of its stream.
	StateWait time.Duration
	// Evidence is the level of the proof this run gives. Empty takes the level of the profile.
	Evidence evals.Evidence
	// Channel is how the user speaks; nil types the words into the conversation. ChannelName is
	// what the report calls it ("voice"); empty means text.
	Channel     Channel
	ChannelName string
	// RequireSpokenReply requires recognized input and received audio on a voice run.
	RequireSpokenReply bool
	// ChoiceWait is how long a tap waits for the choice to be shown; default 5 s.
	ChoiceWait time.Duration
	// Seeder makes the fixtures of a spec exist before its conversation and takes them away after it. A spec with fixtures cannot be run
	// without one.
	Seeder Seeder
	// AuthoringReader is a trusted test seam for independent, account-scoped
	// authoring read-back. It is not an application API client or auth binding.
	AuthoringReader AgentDraftReader
	// Persona resolves the persona that replaces the inline one of a spec. It is asked once per run, and what it returns is the
	// persona of the voice of the call, of the users and of the result. Nil, or a nil result: nothing is resolved, and a spec with a
	// persona_ref cannot be run.
	Persona func(evals.Spec) (*controlplanev1.PersonaSpec, error)
	// SimulatedUser makes the user of one run of a spec; resolved is what Persona gave, or nil. Nil, or a nil result: the scripted
	// user of the spec. An error of the user ends the run as a technical error, without grading. A spec with a
	// user block cannot run without it; its start is sent as the spec writes it, and the user is asked
	// for every later turn, under the stop rules (evals.StopRules).
	SimulatedUser func(spec evals.Spec, resolved *controlplanev1.PersonaSpec) evals.SimulatedUser
	// Deadline is the wall-clock time by which RunOne must be done, including the effect settle time
	// and the taking away of fixtures (AttemptBudget). It is compared with the wall clock before every
	// step, because a timer may stand still while a laptop sleeps: a runner that wakes up after the
	// deadline stops and touches the target no more. Zero: no wall-clock deadline.
	Deadline time.Time
	// OnConversation is called, synchronously, right after the conversation was started and before the
	// user says anything. An error ends the run as a technical error. The job directory writes the
	// conversation id here.
	OnConversation func(conversationID string) error
	// Judge asks a model about the specs with a judge criterion; nil: none, and such a criterion is NOT_JUDGED. Its answer is advisory.
	Judge *Judge
	// IgnoredListen is how long the agent is listened to after a line it is meant not to take (the other person's, or one not addressed
	// to it): a fixed bound of its own, cut short by the quiet time once the agent answers; silence is the expected outcome and no
	// error. Zero: DefaultIgnoredListen.
	IgnoredListen time.Duration
	// Pause waits out a pause of the spec; nil waits on the clock. It is a seam for tests, which give the time to a fake call instead.
	Pause func(ctx context.Context, d time.Duration) error
}

// DefaultIgnoredListen is the bound of Options.IgnoredListen.
const DefaultIgnoredListen = 20 * time.Second

func (o Options) ignoredListen() time.Duration {
	if o.IgnoredListen > 0 {
		return o.IgnoredListen
	}
	return DefaultIgnoredListen
}

// Seeder makes fixtures exist for one run. The function it returns takes them away again and is called once, whatever the run did; its
// error is a technical error of the run, because what stays behind poisons the next run.
type Seeder interface {
	Seed(ctx context.Context, fixtures []evals.Fixture) (cleanup func(context.Context) error, err error)
}

// AgentDraftReader reads drafts independently of the conversation and Robotelos
// ledger. Implementations are injected by test composition, never from a spec.
type AgentDraftReader interface {
	ListAgentDrafts(ctx context.Context, accountID string) ([]AgentDraft, error)
}

// AgentDraft is the bounded typed projection used by authoring acceptance tests.
type AgentDraft struct {
	AccountID      string
	ID             string
	Name           string
	Status         string
	ModelID        string
	ModelVersionID string
}

// Channel is how the simulated user reaches the system. Without one the runner types the user's
// words into the conversation. A voice channel speaks them into a call, so the system hears
// them through speech recognition and what it heard may differ from what the spec says.
type Channel interface {
	// Open prepares the channel for a conversation (for example it joins a call). The persona's
	// voice and language say how the user sounds.
	Open(ctx context.Context, conversationID string, who Cast) (UserSide, error)
}

// Cast is how a persona sounds on a call.
type Cast struct {
	Voice    string // a provider voice id; empty: the default
	Language string // the language the persona speaks, when it differs from the call's
	// Call is the call with a second person that the conversation is part of; nil: the person is alone with the assistant.
	Call *evals.SharedCall
}

// Hangupper is implemented by a UserSide that can end the call. Rejoiner is implemented by one that
// can call again; the side then speaks into the new call.
type Hangupper interface {
	Hangup(ctx context.Context) error
}

// Rejoiner is a UserSide that can call again.
type Rejoiner interface {
	Rejoin(ctx context.Context) error
}

// Dismisser is a UserSide that can send the assistant away from a call of two people. Dismiss returns when the assistant is out and
// the lines after it (SharedCall.After) have been said; the call itself ends with Close.
type Dismisser interface {
	Dismiss(ctx context.Context) error
}

// Timeliner is a UserSide that can say what was heard on its call, after the conversation.
type Timeliner interface {
	Timeline(ctx context.Context) (evals.Timeline, error)
}

// Marker is a UserSide that can wait until the agent is afterMS into its speech and say when that was, on the call's timeline.
type Marker interface {
	Mark(ctx context.Context, afterMS int) (atMS float64, err error)
}

// UserSide is the user's end of a Channel, for one run.
type UserSide interface {
	// Say delivers one utterance and returns when the user has finished saying it.
	Say(ctx context.Context, u evals.Utterance) (Said, error)
	Close() error
}

// Said is what a channel knows about one delivered utterance, for example how long the speech
// took. The names of the metrics are the channel's own.
type Said struct {
	Metrics map[string]float64
}

// HeardUtterance is what the user said and what the system took from it.
type HeardUtterance struct {
	Said     string             `json:"said"`
	Heard    string             `json:"heard"`
	Entities []string           `json:"entities,omitempty"` // what had to arrive right
	Missed   []string           `json:"missed,omitempty"`   // of them, what did not
	WER      float64            `json:"wer"`
	Metrics  map[string]float64 `json:"metrics,omitempty"`
	over     bool               // said over the agent; the facts keep it
	// Typed says it was typed over the agent, not spoken, at AtMS on the call's timeline: nothing was heard, and it counts in no
	// measure of the speech.
	Typed bool     `json:"typed,omitempty"`
	AtMS  *float64 `json:"at_ms,omitempty"`
}

// VoiceResult is what a run over a Channel found about the channel itself.
type VoiceResult struct {
	Utterances []HeardUtterance `json:"utterances"`
	MeanWER    float64          `json:"mean_wer"`

	pending []pendingUtterance // spoken in this turn, not yet matched with what was heard
}

type pendingUtterance struct {
	said     string
	entities []string
	metrics  map[string]float64
	over     bool
	atMS     *float64 // typed over the agent at this moment
}

// RunResult is one run of one spec.
type RunResult struct {
	Verdict  evals.Verdict   `json:"verdict"`
	Pass     bool            `json:"pass"`            // Verdict is PASS; kept for readers of the first layout
	Error    string          `json:"error,omitempty"` // the run could not be made: not a verdict on the system
	Findings []evals.Finding `json:"findings,omitempty"`
	// Skipped are the criteria that could not be judged (NOT_JUDGED: only the inside shows them and there was no inspection). Reports written before the split also list the criteria of another profile here.
	Skipped []evals.Criterion `json:"not_checked,omitempty"`
	// NotApplicable are the criteria of another profile: they were not meant for this run and do not make it incomplete.
	NotApplicable []evals.Criterion `json:"not_applicable,omitempty"`
	Transcript    evals.Transcript  `json:"transcript,omitempty"`
	Voice         *VoiceResult      `json:"voice,omitempty"` // set when the run went over a Channel
	// Attribution says who a failure of a voice run is put down to: the recognizer (an entity of the
	// customer's speech did not arrive), the agent (everything that mattered arrived) or neither
	// can be told (evals.Attribution*). Empty for a run that passed or went over text.
	Attribution string `json:"attribution,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	// ReplyMS is, for each turn of words that was answered, the time in milliseconds from the sending of the message to the first message of
	// the agent, as the client saw it.
	ReplyMS []int64 `json:"reply_ms,omitempty"`
	// Persona is the resolved persona the run was played with; nil when none was resolved.
	Persona *PersonaRef `json:"persona,omitempty"`
	// Judge is what the model judge says of the spec's judge criteria. It is advisory: no verdict or metric reads it.
	Judge []judge.Result `json:"judge,omitempty"`
	// Effects are the provider effects this run owns (the ones its effect criteria counted), set only when the spec expects effects. In
	// applied_at order when every entry has an applied_at; otherwise in the provider's order, which is not the order of creation.
	// Report-only: no verdict or baseline reads it.
	Effects []ReportedEffect `json:"effects,omitempty"`
	// CallNotRun says that the spec has a call block and the run went over text: nobody called, and only the conversation was run.
	CallNotRun bool `json:"call_not_run,omitempty"`
	// Record is the evidence the grading of this run read (see Record). It is not part of the result.
	Record *Record `json:"-"`
	// Complete says that the run's verdict-affecting work ended before any cancel: what a cancel cut after that is judge work only. It is
	// not part of the result as written.
	Complete bool `json:"-"`
}

// PersonaRef names a persona and what it said when the run was made.
type PersonaRef struct {
	Name   string `json:"name"`
	Digest string `json:"digest"` // sha256 of the deterministic protobuf encoding, in hex
	// Version is the version of the stored persona of an account persona, set only from the job record (trials.Job.withVersion) so that a report shows it.
	// It is not part of the persona: PersonaRefOf leaves it 0, and no comparison (the digests of a spec, diff) looks at it. An old report has none.
	Version int32 `json:"version,omitempty"`
}

// PersonaRefOf is the name and digest a run and a job record of p.
func PersonaRefOf(p *controlplanev1.PersonaSpec) (*PersonaRef, error) {
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("encode the persona: %w", err)
	}
	sum := sha256.Sum256(raw)
	return &PersonaRef{Name: p.GetName(), Digest: hex.EncodeToString(sum[:])}, nil
}

// personaDigests are the personas the runs of a spec were played with, each once; "" is a run without a resolved one.
func personaDigests(s SpecResult) []string {
	var out []string
	for _, r := range s.Runs {
		digest := ""
		if r.Persona != nil {
			digest = r.Persona.Digest
		}
		out = append(out, digest)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// SpecResult is every run of one spec.
type SpecResult struct {
	ID string `json:"id"`
	// Persona is the persona of a matrix these runs are of; empty without a matrix. A matrix has one result per spec and persona.
	Persona string      `json:"persona,omitempty"`
	Runs    []RunResult `json:"runs"`
}

// Metrics summarize a report.
type Metrics struct {
	Specs         int `json:"specs"`
	Runs          int `json:"runs"`
	Passed        int `json:"passed"`
	Failed        int `json:"failed"`
	Errors        int `json:"errors"`            // technical errors: runs that could not be made (also the UNKNOWN ones)
	Unknown       int `json:"unknown,omitempty"` // runs with an attempt that has an intent and no result: they force the error exit code
	Unrunnable    int `json:"unrunnable"`        // runs in which nothing could be judged
	NotChecked    int `json:"not_checked"`       // criteria that were not judged (a reader of an old report sees the not applicable ones here too)
	Incomplete    int `json:"incomplete"`        // runs in which a required criterion could not be judged
	NotApplicable int `json:"not_applicable"`    // criteria of another profile
	PassK         int `json:"pass_k"`            // specs whose every run passed
	// Failed voice runs by who they are put down to.
	FailedRecognizer   int `json:"failed_recognizer,omitempty"`
	FailedAgent        int `json:"failed_agent,omitempty"`
	FailedUnattributed int `json:"failed_unattributed,omitempty"`
	// Over a voice channel: the mean word error rate of the speech and how many utterances it is over.
	MeanWER    float64 `json:"mean_wer,omitempty"`
	Utterances int     `json:"utterances,omitempty"`
	// The time to the first answer over every answered turn of every run, in milliseconds.
	Replies    int   `json:"replies,omitempty"`
	ReplyP50MS int64 `json:"reply_p50_ms,omitempty"`
	ReplyP95MS int64 `json:"reply_p95_ms,omitempty"`
	ReplyP99MS int64 `json:"reply_p99_ms,omitempty"`
	// Stages are the milliseconds each stage of a call took, over every utterance that reported it (see StageNames).
	Stages map[string]StageStat `json:"stages,omitempty"`
}

// StageStat is the percentiles of one stage, in milliseconds, over N utterances.
type StageStat struct {
	N     int   `json:"n"`
	P50MS int64 `json:"p50_ms"`
	P95MS int64 `json:"p95_ms"`
	P99MS int64 `json:"p99_ms"`
}

// StageNames are the metrics of a spoken utterance that name a stage of the call, in the order the call goes through them: the recognition of
// the person's speech, the quiet that ends the turn, the agent, the making of the first audio, the speaking, and the whole from the end of
// the speech to the first audio heard. Other metrics (the length of the speech) are not stages.
var StageNames = []string{"recognition_ms", "turn_wait_ms", "agent_ms", "tts_first_audio_ms", "speak_ms", "first_audio_ms"}

// stageNoiseMS is how little a stage may move before no share counts: a hundred milliseconds is inside the noise of one measurement.
const stageNoiseMS = 100

// Failing reports whether a run that shows these metrics must fail a gate: anything but a
// pass in any run. A run that proved nothing, or could not be made, is not green.
func Failing(m Metrics) bool {
	return m.Failed > 0 || m.Errors > 0 || m.Unrunnable > 0 || m.Incomplete > 0
}

// Report is what a run found.
type Report struct {
	Format  string `json:"format"`
	Target  string `json:"target"`
	Agent   string `json:"agent"`
	Profile string `json:"profile,omitempty"`
	// Environment is what the target was: local, dev, stg or prod (the setup the numbers were measured on: a laptop on a CPU is not a cloud stage).
	Environment string `json:"environment,omitempty"`
	// Channel is how the user spoke: empty or "text", or "voice".
	Channel string `json:"channel,omitempty"`
	// Evidence says how strong the proof is (see evals.Evidence); empty when it was not stated.
	Evidence evals.Evidence `json:"evidence,omitempty"`
	K        int            `json:"k"`
	Specs    []SpecResult   `json:"specs"`
	Metrics  Metrics        `json:"metrics"`
	// Cancelled says that a cancel left verdict-affecting work undone: a run was not made or was cut short. Such a report is not complete,
	// and it is not compared with. Reports written before this field was stored carry none.
	Cancelled bool `json:"cancelled,omitempty"`
	// Personas are the rows of a persona matrix; nil without one.
	Personas []PersonaSummary `json:"persona_summary,omitempty"`
}

// QuietFor is the silence that ends a turn: the given one, or without one 4 s for a scripted agent and 15 s for a live model, which needs
// seconds to plan before it asks.
func QuietFor(profile string, given time.Duration) time.Duration {
	switch {
	case given > 0:
		return given
	case profile == evals.ProfileLive:
		return 15 * time.Second
	}
	return 4 * time.Second
}

// Run drives every spec K times against the target and judges what the client saw. A run that
// cannot be made (the target is unreachable, the token is refused, the agent is unknown) is an
// error of that run, and the other specs are still run.
func Run(ctx context.Context, t Target, specs []evals.Spec, o Options) Report {
	o.K = max(o.K, 1)
	o.Quiet = QuietFor(o.Profile, o.Quiet)
	results, cut := runAll(ctx, t, specs, o)
	r := BuildReport(t, o, results)
	r.Cancelled = cut
	return r
}

// BuildReport is the report of runs made with o against t: Run's own, and the one the job
// directory assembles from the attempts it stored.
func BuildReport(t Target, o Options, results []SpecResult) Report {
	o.K = max(o.K, 1)
	r := Report{Format: ReportFormat, Target: t.URL, Agent: t.Agent, Profile: o.Profile, Environment: o.Environment, K: o.K, Evidence: o.Evidence}
	if o.Channel != nil {
		r.Channel = o.ChannelName
		if r.Channel == "" {
			r.Channel = "voice"
		}
	}
	if r.Evidence == "" {
		r.Evidence = evals.EvidenceFor(o.Profile)
	}
	r.Specs = results
	r.Metrics = measure(r.Specs)
	r.Personas = summarizePersonas(r.Specs)
	return r
}

// The limits of the work after the conversation: how long the provider's record is waited for to settle and how long the taking away of
// fixtures may last. AttemptBudget counts both.
const (
	settleLimit  = 30 * time.Second
	cleanupLimit = 30 * time.Second
	budgetMargin = 5 * time.Second
	// For a spec with a user block the runner stops by its own clock at max_seconds. The run's context
	// lives userGrace longer, so that a turn crossing the limit is not cut, and the reads after the
	// conversation get userReadLimit of their own. AttemptBudget counts both.
	userGrace     = 5 * time.Second
	userReadLimit = 10 * time.Second
	// dismissLimit is how long the assistant of a shared call may take to leave, with the lines that are said after it.
	dismissLimit  = 120 * time.Second
	wallClockStep = "the attempt's wall-clock deadline %s has passed (the runner was suspended or too slow): it stops and touches the target no more"
)

// AttemptBudget is the longest one run of the spec can take: the spec's own limit, the wait for the provider's record to settle (only a spec
// with expected effects), the taking away of fixtures (only a spec with fixtures) and a margin; a spec with a user block also gets the grace
// of its last turn and the time of the reads after it, and a spec with a call block the dismissal and the same reads. A spec whose judge criterion a model is asked about also gets the judge's timeout and,
// without expected effects, the reads of the effects for the judge. A job directory stores the end of it as the attempt's deadline.
func AttemptBudget(s evals.Spec, o Options) time.Duration {
	d := time.Duration(s.Stop.MaxSeconds)*time.Second + budgetMargin
	if s.User != nil {
		d += userGrace + userReadLimit
	}
	if s.Call != nil {
		d += dismissLimit + userReadLimit
	}
	if len(s.ExpectedEffects) > 0 {
		d += settleLimit
	}
	if len(s.Fixtures) > 0 {
		d += cleanupLimit
	}
	if o.asksJudge(s) {
		d += o.Judge.timeout()
		if len(s.ExpectedEffects) == 0 {
			d += judgeReadLimit + settleLimit
		}
	}
	return d
}

// RunOne is one run of one spec: what Run does K times. It is the entry of the job directory, which
// stores each run as an attempt of its own.
func RunOne(ctx context.Context, t Target, s evals.Spec, o Options) RunResult {
	o.K = max(o.K, 1)
	o.Quiet = QuietFor(o.Profile, o.Quiet)
	return runOnce(ctx, t, s, o)
}

// pastDeadline is an error when the wall clock is beyond the attempt's deadline. A deadline read from a file has no monotonic clock reading,
// so the comparison is one of wall-clock times.
func (o Options) pastDeadline() error {
	if !o.Deadline.IsZero() && time.Now().After(o.Deadline) {
		return fmt.Errorf(wallClockStep, o.Deadline.Format(time.RFC3339))
	}
	return nil
}

func measure(specs []SpecResult) Metrics {
	var m Metrics
	var werSum float64
	for _, s := range specs {
		m.Specs++
		all := len(s.Runs) > 0
		for _, run := range s.Runs {
			m.Runs++
			m.NotChecked += len(run.Skipped)
			m.NotApplicable += len(run.NotApplicable)
			if run.Voice != nil {
				for _, u := range run.Voice.Utterances {
					if u.Typed {
						continue
					}
					werSum += u.WER
					m.Utterances++
				}
			}
			switch run.Verdict {
			case evals.VerdictPass:
				m.Passed++
			case evals.VerdictFail:
				m.Failed++
				all = false
				switch run.Attribution {
				case evals.AttributionRecognizer:
					m.FailedRecognizer++
				case evals.AttributionAgent:
					m.FailedAgent++
				case evals.AttributionUnknown:
					m.FailedUnattributed++
				}
			case evals.VerdictUnrunnable:
				m.Unrunnable++
				all = false
			case evals.VerdictIncomplete:
				m.Incomplete++
				all = false
			case evals.VerdictUnknown:
				m.Unknown++
				m.Errors++
				all = false
			default: // a technical error, or a verdict this reader does not know: neither is a pass
				m.Errors++
				all = false
			}
		}
		if all {
			m.PassK++
		}
	}
	if m.Utterances > 0 {
		m.MeanWER = werSum / float64(m.Utterances)
	}
	var replies []int64
	for _, s := range specs {
		for _, run := range s.Runs {
			replies = append(replies, run.ReplyMS...)
		}
	}
	byStage := map[string][]int64{}
	for _, s := range specs {
		for _, run := range s.Runs {
			if run.Voice == nil {
				continue
			}
			for _, u := range run.Voice.Utterances {
				for _, name := range StageNames {
					if v, ok := u.Metrics[name]; ok {
						byStage[name] = append(byStage[name], int64(v))
					}
				}
			}
		}
	}
	for name, values := range byStage {
		if m.Stages == nil {
			m.Stages = map[string]StageStat{}
		}
		p50, _ := evals.Percentile(values, 50)
		p95, _ := evals.Percentile(values, 95)
		p99, _ := evals.Percentile(values, 99)
		m.Stages[name] = StageStat{N: len(values), P50MS: p50, P95MS: p95, P99MS: p99}
	}
	if p50, ok := evals.Percentile(replies, 50); ok {
		m.Replies = len(replies)
		m.ReplyP50MS = p50
		m.ReplyP95MS, _ = evals.Percentile(replies, 95)
		m.ReplyP99MS, _ = evals.Percentile(replies, 99)
	}
	return m
}

// preflight says, before any contact with the target, the provider read-back, the seeder or the channel, why the scenario cannot run on
// this setup; empty means it can. A configured reader, seeder or provider that then fails is a technical error, not decided here. Whether
// a given channel's side can hang up is known only once it is open: stepper.do reports errNeedsCall then, and the run ends UNRUNNABLE.
// A hangup or rejoin in a branch that would never fire still makes a text run unrunnable, on purpose: the spec asks for a call.
func preflight(t Target, s evals.Spec, o Options) string {
	switch {
	case s.User != nil && s.User.Mode == evals.UserReactive:
		return `the spec asks for a reactive user, but the reactive user is not built: use "mode": "model" with --user-model, or write the turns as branches`
	case s.User != nil && o.SimulatedUser == nil:
		return "the spec has a user block, but the run has no simulated user: give --user-model to robotelos test run"
	case s.User != nil && t.InspectURL == "":
		return "the spec has a user block, whose user is asked only when nothing is at work, and only the target can say that: give --inspect-url (the target has no InspectURL)"
	case len(s.ExpectedEffects) > 0 && t.EffectURL == "":
		return "the spec requires provider effect read-back, but the target has no EffectURL"
	case len(s.ExpectedAgentDrafts) > 0 && o.AuthoringReader == nil:
		return "the spec requires independent agent draft read-back, but the run has no AuthoringReader"
	case len(s.Fixtures) > 0 && o.Seeder == nil:
		return "the spec needs fixtures, but the run has no Seeder"
	case t.InspectURL == "" && waitsForState(s):
		return "the spec has a branch that waits for a state of the system, but the target has no InspectURL"
	}
	if o.Channel == nil && s.HasIgnoredLines() {
		return "the scenario has a line of the other person or one not addressed to the agent, which only a call of two people can tell apart: run it with --channel voice"
	}
	if o.Channel == nil {
		steps := []evals.Utterance{s.Start}
		for _, b := range s.Branches {
			steps = append(steps, b.Then)
		}
		for _, u := range steps {
			if act, _ := u.Action(); act == evals.ActHangup || act == evals.ActRejoin {
				return fmt.Sprintf("the scenario has a %q step, which needs a call, but the run has no channel voice: run it with --channel voice", act)
			}
		}
	}
	return ""
}

// endWork is called where the run's verdict-affecting work ends, before the deferred cleanup: a cancel after it does not cut the run.
func (r *RunResult) endWork(parent context.Context) { r.Complete = parent.Err() == nil }

func runOnce(parent context.Context, t Target, s evals.Spec, o Options) (res RunResult) {
	started := time.Now()
	// The judge is asked last of all: this is the first defer, so it runs after the cleanup of the fixtures, when the verdict and the
	// duration are fixed. Only a run that was graded and ended without an error is judged.
	var judged *judging
	// judgeReads is the time of the effect reads that only the judge needs; the run's duration leaves it out.
	var judgeReads time.Duration
	defer func() {
		if judged != nil && res.Record != nil && res.Record.Graded {
			res.Judge = judged.ask(parent, o)
		}
	}()
	defer func() {
		res.DurationMS = (time.Since(started) - judgeReads).Milliseconds()
		switch {
		case res.Record == nil: // never graded: the record keeps what the live run wrote
			res.Record = &Record{Format: RecordFormat, Outcome: outcomeOf(res)}
		case res.Error != "": // graded, then a failed cleanup made the run a technical error: the live verdict stands
			res.Record.Graded, res.Record.Outcome = false, outcomeOf(res)
		}
	}()
	fail := func(format string, a ...any) RunResult {
		res.Error = fmt.Sprintf(format, a...)
		res.Verdict = evals.VerdictTechnicalError
		res.endWork(parent)
		return res
	}
	var persona *controlplanev1.PersonaSpec // the resolved one; before the preflight, so that a refused run records it too
	if o.Persona != nil {
		p, err := o.Persona(s)
		if err != nil {
			return fail("resolve the persona: %v", err)
		}
		persona = p
	}
	cast := Cast{Voice: s.Persona.TTSVoice, Language: s.Persona.SpokenLanguage}
	if persona != nil {
		ref, err := PersonaRefOf(persona)
		if err != nil {
			return fail("%v", err)
		}
		res.Persona = ref
		cast = Cast{Voice: persona.GetTtsVoice(), Language: persona.GetSpokenLanguage()}
	}
	cast.Call = s.Call
	res.CallNotRun = s.Call != nil && o.Channel == nil
	if reason := preflight(t, s, o); reason != "" {
		res.Error, res.Verdict = reason, evals.VerdictUnrunnable
		res.endWork(parent)
		return res
	}
	if s.PersonaRef != "" && persona == nil {
		res.Error = fmt.Sprintf("the spec has persona_ref %q, but the run resolved no persona for it", s.PersonaRef)
		res.Verdict = evals.VerdictUnrunnable
		res.endWork(parent)
		return res
	}
	limit := time.Duration(s.Stop.MaxSeconds) * time.Second
	if s.User != nil {
		limit += userGrace
	}
	// The effects that only the judge reads are read before the run's own clock starts: a slow provider takes nothing from the conversation.
	// clock is when it started; without such a read it is started.
	judged = newJudging(s, o)
	clock := started
	if judged != nil && judged.own {
		if err := o.pastDeadline(); err != nil {
			return fail("%v", err)
		}
		before := time.Now()
		judged.readBefore(parent, t, o)
		judgeReads = time.Since(before)
		clock = clock.Add(judgeReads)
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	// Everything the run does ends by the attempt's wall-clock deadline: the work, the settle time and the cleanup.
	bounded := func(ctx context.Context) (context.Context, context.CancelFunc) {
		if o.Deadline.IsZero() {
			return context.WithCancel(ctx)
		}
		return context.WithDeadline(ctx, o.Deadline)
	}
	if err := o.pastDeadline(); err != nil {
		return fail("%v", err)
	}
	var beforeEffects map[string]bool
	if len(s.ExpectedEffects) > 0 {
		effects, err := fetchEffects(ctx, t.EffectURL)
		if err != nil {
			return fail("read provider effects before the run: %v", err)
		}
		beforeEffects = effectKeys(effects)
	}
	var beforeDrafts map[string][]AgentDraft
	if len(s.ExpectedAgentDrafts) > 0 {
		beforeDrafts = make(map[string][]AgentDraft, len(s.ExpectedAgentDrafts))
		for _, expected := range s.ExpectedAgentDrafts {
			if _, read := beforeDrafts[expected.AccountID]; read {
				continue
			}
			drafts, err := o.AuthoringReader.ListAgentDrafts(ctx, expected.AccountID)
			if err != nil {
				return fail("read agent drafts for account %q before the run: %v", expected.AccountID, err)
			}
			beforeDrafts[expected.AccountID] = drafts
		}
	}

	if len(s.Fixtures) > 0 {
		if err := o.pastDeadline(); err != nil {
			return fail("%v", err)
		}
		cleanup, err := o.Seeder.Seed(ctx, s.Fixtures)
		if err != nil {
			return fail("seed the fixtures: %v", err)
		}
		defer func() {
			// A runner that woke up after its deadline must not touch fixtures a newer attempt may own.
			if err := o.pastDeadline(); err != nil {
				res.Error, res.Verdict, res.Pass = fmt.Sprintf("take the fixtures away: %v", err), evals.VerdictTechnicalError, false
				return
			}
			cctx, stop := context.WithTimeout(context.WithoutCancel(parent), cleanupLimit)
			defer stop()
			cctx, stopBound := bounded(cctx)
			defer stopBound()
			if err := cleanup(cctx); err != nil {
				res.Error, res.Verdict, res.Pass = fmt.Sprintf("take the fixtures away: %v", err), evals.VerdictTechnicalError, false
			}
		}()
	}

	mo := robotelos.Options{
		Transport: t.Transport, URL: t.URL, Token: t.Token, ClientName: "robotelos-e2e",
		Reconnect: robotelos.Reconnect{Disabled: true},
	}
	rendersWidgets := true
	if cp := clientOf(s); cp != nil {
		mo.Kind = cp.Kind
		if cp.RendersWidgets != nil {
			rendersWidgets = *cp.RendersWidgets
			caps := protocol.ClientCapabilities{UI: &protocol.UICapabilities{}}
			if rendersWidgets {
				caps.UI.Surfaces = []protocol.SurfaceCapability{protocol.A2UI10}
			}
			mo.Capabilities = &caps
		}
	}
	if err := o.pastDeadline(); err != nil {
		return fail("%v", err)
	}
	cl, err := robotelos.Connect(ctx, mo)
	if err != nil {
		return fail("connect: %v", err)
	}
	defer func() { _ = cl.Close() }()
	conv, err := cl.Start(ctx, t.Agent, s.UseCase)
	if err != nil {
		return fail("start a conversation with %q: %v", t.Agent, err)
	}
	if o.OnConversation != nil {
		if err := o.OnConversation(conv.ID()); err != nil {
			return fail("record the conversation %s: %v", conv.ID(), err)
		}
	}

	// One reader owns the conversation stream, so no message is lost to a timeout. What the
	// system took from the user's speech comes back as the user's own message.
	agent := make(chan string, 64)
	heard := make(chan string, 64)
	// mine counts every message of the user the conversation sent back; heard may drop one, the count does not.
	var mine atomic.Int64
	go func() {
		defer close(agent)
		for {
			m, err := conv.Next(ctx)
			if err != nil {
				return
			}
			if !m.Mine {
				agent <- m.Text
				continue
			}
			mine.Add(1)
			select {
			case heard <- m.Text:
			default:
			}
		}
	}()

	var side UserSide
	var voice *VoiceResult
	var dismisser Dismisser // set for a spec with a call block
	if o.Channel != nil {
		var err error
		side, err = o.Channel.Open(ctx, conv.ID(), cast)
		if err != nil {
			return fail("open the channel: %v", err)
		}
		defer func() { _ = side.Close() }()
		if s.Call != nil {
			var ok bool
			if dismisser, ok = side.(Dismisser); !ok {
				return fail("the spec has a call block, but the channel has no call with a second person from which the assistant can be sent away")
			}
		}
		voice = &VoiceResult{}
	}
	choiceWait := o.ChoiceWait
	if choiceWait <= 0 {
		choiceWait = 5 * time.Second
	}

	var tr evals.Transcript
	add := func(role, text, intent, branch string) {
		tr = append(tr, evals.Entry{Seq: len(tr) + 1, Role: role, Text: text, At: time.Now(), Intent: intent, Branch: branch})
	}
	// What the user sees raised: the scripted user waits for these events (branch "agent_raised").
	var onScreen shown
	noted := map[string]bool{}
	var open []evals.ObligationFact // what was open at the last look, for the user to see
	noteRaised := func() {
		onScreen.look(conv.Projection())
		open = nil
		for _, ob := range conv.Approvals() {
			open = append(open, obligationFact(ob))
			if noted[ob.ID] {
				continue
			}
			noted[ob.ID] = true
			kind := "approval"
			if ob.Kind == "choice" {
				kind = "choice"
			}
			tr = append(tr, evals.Entry{Seq: len(tr) + 1, Role: "event", Text: kind + " raised: " + ob.ID, At: time.Now(), Raised: kind})
		}
	}
	var taps []evals.Finding // what the user could not do: findings about the system under test
	firedBranches := map[string]bool{}
	doer := &stepper{ctx: ctx, conv: conv, side: side, choiceWait: choiceWait, cannotRender: !rendersWidgets, looked: func() { onScreen.look(conv.Projection()) }, pause: o.Pause}
	// The scripted user is kept for what only it can say: which state of the system it waits for.
	scripted := evals.NewScriptedUser(s)
	scripted.Speaks(persona)
	user := evals.Simulated(scripted)
	if o.SimulatedUser != nil {
		if u := o.SimulatedUser(s, persona); u != nil {
			user = u
		}
	}
	// A spec with a user block runs under the stop rules; a script keeps its turns and its context. The time limit is found by the runner's own
	// clock only: an error or a timeout of the user or of a step stays a technical error, also after max_seconds.
	var rules *evals.StopRules
	var stop evals.StopReason
	timeUp := clock.Add(time.Duration(s.Stop.MaxSeconds) * time.Second)
	if s.User != nil {
		rules = evals.NewStopRules(s.Stop)
	}
	var goal *goalCheck
	var watch goalWatch
	if rules != nil {
		goal = newGoalCheck(s, t, o.Profile, conv.ID(), beforeEffects)
	}
	var unrunnable string
turns:
	// With rules the user is asked once more after the last turn allowed: it may be done.
	for turn := 0; rules != nil || turn < s.Stop.MaxTurns; turn++ {
		if rules != nil && turn > 0 && rules.Expired(time.Since(clock)) {
			stop = evals.StopMaxSeconds
			break
		}
		if err := o.pastDeadline(); err != nil {
			res.Transcript = tr
			return fail("%v", err)
		}
		if turn > 0 && scripted.AwaitsState() {
			if err := awaitState(ctx, t.InspectURL, t.Token, conv.ID(), scripted, o.stateWait()); err != nil {
				res.Transcript = tr
				return fail("%v", err)
			}
		}
		next := user
		if rules != nil && turn == 0 {
			next = evals.Simulated(scripted) // the start is the spec's
		}
		utt, branch, done, err := next.Next(ctx, evals.View{Transcript: tr, Open: open, Surfaces: onScreen.list()})
		if errors.Is(err, evals.ErrUserBudget) {
			stop = evals.StopUserBudget // not a failure of the harness: what happened is graded
			break
		}
		if err != nil {
			res.Transcript = tr
			return fail("user: %v", err)
		}
		if done {
			if rules != nil {
				stop = rules.Done()
			}
			break
		}
		if rules != nil {
			if stop = rules.Step(utt, time.Since(clock)); stop != "" {
				break
			}
		}
		act, _ := utt.Action()
		utt.NoListen = utt.Over == nil && talksOver(s)
		out, err := doer.do(utt)
		switch {
		case errors.Is(err, errNeedsCall):
			unrunnable = fmt.Sprintf("the scenario has a %q step, which needs a call: run it with --channel voice", act)
			break turns
		case err != nil:
			res.Transcript = tr
			return fail("%s: %v", act, err)
		}
		add("user", out.text, utt.Intent, branch)
		if branch != "" {
			firedBranches[branch] = true
		}
		taps = append(taps, out.findings...)
		// A line the agent is meant not to take is not compared with what was heard: it is out of the word error rate, the entities
		// and the attribution, and what came back of it is drained below so that it is not matched with the next line.
		ignored := utt.Ignored()
		if voice != nil && out.heardFor != "" && !ignored {
			voice.pending = append(voice.pending, pendingUtterance{said: out.heardFor, entities: out.entities, metrics: out.said.Metrics, over: utt.Over != nil})
		}
		if voice != nil && out.atMS != nil {
			voice.pending = append(voice.pending, pendingUtterance{said: out.text, over: true, atMS: out.atMS})
		}
		wait := o.FirstWait
		if wait <= 0 {
			wait = time.Duration(s.Stop.MaxSeconds) * time.Second
		}
		quiet := o.Quiet
		if s.Stop.QuietMS > 0 {
			quiet = time.Duration(s.Stop.QuietMS) * time.Millisecond // the spec knows its own timing
		}
		if utt.Intent == evals.IntentSilent || act == evals.ActTap || act == evals.ActPause || act == evals.ActHangup || act == evals.ActRejoin || act == evals.ActNoise {
			wait = quiet
		}
		if ignored {
			wait = o.ignoredListen() // a bound of its own: an answer is not expected
		}
		sentAt, replied := time.Now(), false
		waitCtx, stopWait := ctx, context.CancelFunc(func() {})
		if rules != nil { // neither the first wait nor the quiet after it outlasts the time of the run
			waitCtx, stopWait = context.WithDeadline(ctx, timeUp)
		}
		var reply []string
		heardAt := sentAt
		take := func(text string) {
			heardAt = time.Now()
			if !replied && !ignored && (act == evals.ActSay || act == evals.ActType) {
				replied = true
				res.ReplyMS = append(res.ReplyMS, time.Since(sentAt).Milliseconds())
			}
			reply = append(reply, text)
			add("agent", text, "", "")
		}
		collect(waitCtx, agent, wait, quiet, take)
		stopWait()
		// A user with a block is asked only at rest: silence alone does not say that the agent is done.
		var rest *atRest
		if rules != nil {
			rest = &atRest{drain: func() bool { return drain(agent, take) }, quiet: quiet, since: heardAt}
			if err := awaitState(ctx, t.InspectURL, t.Token, conv.ID(), rest, time.Until(timeUp)); err != nil {
				res.Transcript = tr
				return fail("%v", err)
			}
			if rest.missing {
				unrunnable = "the inspection of the target reports no " + workingKey + ", so the user cannot be asked at the right moment: run a target whose inspection reports it"
				break
			}
		}
		if voice != nil {
			// The system's version of what was said comes before its answer; none means it heard nothing.
			for _, p := range voice.pending {
				var got string
				select {
				case got = <-heard:
				default:
				}
				if p.atMS != nil {
					// What came back is the typed message itself; it is taken so that the next speech is matched with its own.
					voice.Utterances = append(voice.Utterances, HeardUtterance{Said: p.said, over: p.over, Typed: true, AtMS: p.atMS})
					continue
				}
				voice.Utterances = append(voice.Utterances, HeardUtterance{
					Said: p.said, Heard: got, Entities: p.entities, Missed: evals.EntitiesMissed(p.entities, got),
					WER: evals.WordErrorRate(p.said, got), Metrics: p.metrics, over: p.over,
				})
			}
			voice.pending = nil
			if ignored {
				drainHeard(heard)
			}
		}
		noteRaised()
		if rules != nil {
			if stop = rules.Reply(reply); stop != "" {
				break
			}
			if !rest.rested {
				stop = evals.StopMaxSeconds // work was still under way when the time of the run ended
				break
			}
			if goal != nil {
				gctx, stopGoal := context.WithDeadline(ctx, timeUp)
				ends, err := watch.after(reply, func() (bool, error) { return goal.holds(gctx) })
				stopGoal()
				if err != nil {
					if errors.Is(err, context.DeadlineExceeded) && gctx.Err() == context.DeadlineExceeded && !time.Now().Before(timeUp) {
						stop = evals.StopMaxSeconds // the read ran past the time of the run: the run is incomplete, not broken
						break
					}
					res.Transcript = tr
					return fail("%v", err)
				}
				if ends {
					stop = evals.StopGoalReached
					break
				}
			}
		}
		if len(out.findings) > 0 {
			break // a tap that could not be done: the scenario cannot go on
		}
	}
	res.Transcript = tr
	if unrunnable != "" {
		res.Error = unrunnable
		res.Verdict = evals.VerdictUnrunnable
		res.endWork(parent)
		return res
	}
	// What the grading reads is collected here, and Grade judges it: the live run and a regrade of the stored record
	// go through the same function.
	in := GradingInput{
		Transcript: tr, Profile: o.Profile, Voice: voice != nil, RequireSpokenReply: o.RequireSpokenReply,
		Taps: taps, Fired: slices.Sorted(maps.Keys(firedBranches)), Stop: stop,
	}
	if voice != nil {
		spokenCount := 0
		for _, u := range voice.Utterances {
			if u.Typed {
				continue
			}
			spokenCount++
			voice.MeanWER += u.WER
			in.Utterances = append(in.Utterances, UtteranceInput{Heard: u.Heard, SpeechMS: metricOf(u.Metrics, "speech_ms"), FirstAudioMS: metricOf(u.Metrics, "first_audio_ms")})
		}
		if spokenCount > 0 {
			voice.MeanWER /= float64(spokenCount)
		}
		res.Voice = voice
	}
	facts := factsOf(conv.Projection(), &onScreen)
	userMessages := int(mine.Load())
	facts.UserMessages = &userMessages
	if voice != nil {
		for _, u := range voice.Utterances {
			fact := evals.SpokenFact{Said: u.Said, Heard: u.Heard, Entities: u.Entities, Over: u.over, Typed: u.Typed}
			if q, ok := u.Metrics["quiet_after_onset_ms"]; ok {
				fact.QuietAfterOnsetMS = &q
			}
			facts.Spoken = append(facts.Spoken, fact)
		}
	}
	if timed, ok := side.(Timeliner); ok && voice != nil && needsTimeline(s, o.Profile) {
		// The settling of the call is no part of the time of the run.
		tctx, stop := bounded(parent)
		defer stop()
		tl, err := timed.Timeline(tctx)
		if err != nil {
			return fail("read the timeline of the call: %v", err)
		}
		facts.Timeline = &tl
		// facts.Spoken has one entry for each utterance, in the same order.
		for i, u := range voice.Utterances {
			if u.AtMS == nil {
				continue
			}
			if q, ok := tl.QuietAfter(*u.AtMS); ok {
				facts.Spoken[i].QuietAfterOnsetMS = &q
			}
		}
	}
	in.Facts = FactsInput{Read: true, Facts: facts}

	if err := o.pastDeadline(); err != nil {
		return fail("%v", err)
	}
	if dismisser != nil {
		// After the timeline, which is about the assistant on the call. The assistant leaves also when the run was cancelled.
		dctx, stopDismiss := context.WithTimeout(context.WithoutCancel(parent), dismissLimit)
		defer stopDismiss()
		dctx, stopBound := bounded(dctx)
		defer stopBound()
		if err := dismisser.Dismiss(dctx); err != nil {
			return fail("send the assistant away from the call: %v", err)
		}
		if err := o.pastDeadline(); err != nil {
			return fail("%v", err)
		}
	}
	// The reads after the conversation: with a user block or after a dismissal they do not live on what is left of the run.
	readCtx := ctx
	if rules != nil || dismisser != nil {
		var stopReads context.CancelFunc
		readCtx, stopReads = context.WithTimeout(context.WithoutCancel(parent), userReadLimit)
		defer stopReads()
		var stopBound context.CancelFunc
		readCtx, stopBound = bounded(readCtx)
		defer stopBound()
	}
	if t.InspectURL != "" && hasStateCriteria(s, o.Profile) {
		stateCtx := parent
		if rules != nil {
			stateCtx = readCtx
		}
		counts, err := fetchState(stateCtx, t.InspectURL, t.Token, conv.ID())
		if err != nil {
			return fail("%v", err)
		}
		in.State = StateInput{Inspected: counts != nil, Counts: counts}
	}
	// A read that fails below ends the run as a technical error; what was judged until then stays in the result, as it always did.
	graded := gradeConversation(s, in)
	partial := func() {
		res.Findings, res.Skipped, res.NotApplicable = graded.Findings, graded.Skipped, graded.NotApplicable
	}
	partial()
	if len(s.ExpectedEffects) > 0 {
		sctx, stop := bounded(parent)
		defer stop()
		after, err := settledEffects(sctx, t.EffectURL, o.effectSettle(), settleLimit)
		if err != nil {
			return fail("read provider effects after the run: %v", err)
		}
		in.Effects = EffectsInput{Read: true, Owned: []EffectInput{}, Before: beforeKeys(beforeEffects), Conversation: conv.ID()}
		var owned []providerEffect // the same effects as in.Effects.Owned, with the provider's applied_at for the report's list
		for _, effect := range after {
			if ownedBy(effect, conv.ID(), beforeEffects) {
				in.Effects.Owned = append(in.Effects.Owned, EffectInput{Capability: effect.Capability, IdempotencyKey: effect.IdempotencyKey, ConversationID: effect.ConversationID, Input: []byte(effect.Input)})
				owned = append(owned, effect)
			}
		}
		res.Effects = reportedEffects(owned)
		eff, _ := gradeEffects(s, in)
		graded.Findings = append(graded.Findings, eff...)
		partial()
	}
	for _, expected := range s.ExpectedAgentDrafts {
		if !slices.ContainsFunc(in.Drafts, func(a AccountDrafts) bool { return a.AccountID == expected.AccountID }) {
			after, err := o.AuthoringReader.ListAgentDrafts(readCtx, expected.AccountID)
			if err != nil {
				return fail("read agent drafts for account %q after the run: %v", expected.AccountID, err)
			}
			in.Drafts = append(in.Drafts, AccountDrafts{AccountID: expected.AccountID, Read: true, Before: beforeDrafts[expected.AccountID], After: after})
		}
		dr, _ := gradeDraft(expected, in)
		graded.Findings = append(graded.Findings, dr...)
		partial()
	}
	// Everything a cancel could still cut from here on is the judge's: the cleanup of the fixtures does not end with the parent.
	res.endWork(parent)
	if judged != nil {
		switch {
		case judged.own:
			var reserve time.Duration
			if len(s.Fixtures) > 0 {
				reserve = cleanupLimit
			}
			before := time.Now()
			judged.readAfter(parent, t, o, conv.ID(), reserve)
			judgeReads += time.Since(before)
		case len(s.ExpectedEffects) > 0:
			judged.graded(o, in.Effects)
		}
		judged.input.Transcript = tr
	}
	final := Grade(s, in)
	res.Findings, res.Skipped, res.NotApplicable = final.Findings, final.Skipped, final.NotApplicable
	res.Verdict, res.Attribution, res.Error = final.Verdict, final.Attribution, final.Error
	res.Pass = res.Verdict.Passed()
	res.Record = &Record{Format: RecordFormat, Graded: true, Input: &in}
	return res
}

func checkAgentDrafts(expected evals.AgentDraftExpectation, after, before []AgentDraft) []evals.Finding {
	seen := make(map[string]bool, len(before))
	for _, draft := range before {
		if draft.AccountID == expected.AccountID && draft.ID != "" {
			seen[draft.ID] = true
		}
	}
	var matching []AgentDraft
	observed := make(map[string]bool, len(after))
	finding := evals.Finding{Criterion: evals.Criterion{Kind: "agent_draft_read_back", Key: expected.AccountID, Value: expected.Name, N: expected.Count}}
	for _, draft := range after {
		if draft.AccountID != expected.AccountID || seen[draft.ID] || draft.Name != expected.Name {
			continue
		}
		if draft.ID == "" {
			finding.Detail = "independent read-back returned a new matching draft without an identity"
			return []evals.Finding{finding}
		}
		if observed[draft.ID] {
			finding.Detail = fmt.Sprintf("independent read-back returned draft identity %q more than once", draft.ID)
			return []evals.Finding{finding}
		}
		observed[draft.ID] = true
		matching = append(matching, draft)
	}
	if len(matching) != expected.Count {
		finding.Detail = fmt.Sprintf("independent account-scoped read-back found %d new matching draft(s), want %d", len(matching), expected.Count)
		return []evals.Finding{finding}
	}
	for _, draft := range matching {
		if expected.Status != "" && draft.Status != expected.Status {
			finding.Detail = fmt.Sprintf("new draft %q status is %q, want %q", draft.ID, draft.Status, expected.Status)
			return []evals.Finding{finding}
		}
		if expected.ModelID != "" && draft.ModelID != expected.ModelID {
			finding.Detail = fmt.Sprintf("new draft %q model id is %q, want %q", draft.ID, draft.ModelID, expected.ModelID)
			return []evals.Finding{finding}
		}
		if expected.ModelVersionID != "" && draft.ModelVersionID != expected.ModelVersionID {
			finding.Detail = fmt.Sprintf("new draft %q model version id is %q, want %q", draft.ID, draft.ModelVersionID, expected.ModelVersionID)
			return []evals.Finding{finding}
		}
	}
	finding.Pass = true
	return []evals.Finding{finding}
}

type providerEffect struct {
	Capability     string          `json:"capability"`
	IdempotencyKey string          `json:"idempotency_key"`
	Input          json.RawMessage `json:"input"`
	// ConversationID is the conversation that caused the effect, when the provider says so.
	ConversationID string `json:"conversation_id,omitempty"`
	// AppliedAt is the provider's time of the first write, as sent; kept raw so that a value the report cannot read does not fail the
	// read-back. Only the report's effect list reads it.
	AppliedAt json.RawMessage `json:"applied_at,omitempty"`
}

// ReportedEffect is one effect the run owns, as the report lists it. It is report-only: no verdict, finding or baseline reads it. It
// carries no result, trace or idempotency key.
type ReportedEffect struct {
	Capability string          `json:"capability"`
	Input      json.RawMessage `json:"input"`
	// AppliedAt is the provider's applied_at in RFC 3339; empty when the provider sent none or one that could not be read.
	AppliedAt string `json:"applied_at,omitempty"`
}

// reportedEffects lists the owned effects for the report. The provider lists its record by capability and key, so its order is not the
// order of creation: when every effect has a readable applied_at the list is ordered by it, and otherwise it keeps the provider's order
// and claims none.
func reportedEffects(owned []providerEffect) []ReportedEffect {
	if len(owned) == 0 {
		return nil
	}
	out := make([]ReportedEffect, len(owned))
	at := make([]time.Time, len(owned))
	ordered := true
	for i, effect := range owned {
		out[i] = ReportedEffect{Capability: effect.Capability, Input: effect.Input}
		var text string
		if len(effect.AppliedAt) > 0 && json.Unmarshal(effect.AppliedAt, &text) == nil {
			if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
				at[i] = parsed
				out[i].AppliedAt = parsed.Format(time.RFC3339Nano)
			}
		}
		if out[i].AppliedAt == "" {
			ordered = false
		}
	}
	if !ordered {
		return out
	}
	index := make([]int, len(out))
	for i := range index {
		index[i] = i
	}
	slices.SortStableFunc(index, func(a, b int) int { return at[a].Compare(at[b]) })
	sorted := make([]ReportedEffect, len(out))
	for i, j := range index {
		sorted[i] = out[j]
	}
	return sorted
}

func fetchEffects(ctx context.Context, endpoint string) ([]providerEffect, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/v1/effects", http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build the request: %w", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send the request: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("provider read-back returned HTTP %d", response.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 8<<20))
	var effects []providerEffect
	if err := decoder.Decode(&effects); err != nil {
		return nil, fmt.Errorf("decode provider read-back: %w", err)
	}
	if effects == nil {
		return nil, errors.New("provider read-back returned null instead of an effect list")
	}
	return effects, nil
}

func effectKeys(effects []providerEffect) map[string]bool {
	keys := make(map[string]bool, len(effects))
	for _, effect := range effects {
		keys[effect.Capability+"\x00"+effect.IdempotencyKey] = true
	}
	return keys
}

// checkEffects judges the effects of one run. An effect that says which conversation caused it counts for that conversation only, so that
// runs next to each other, on one provider, do not count each other's effects. An effect that says nothing counts when it was not there
// before the run.
func checkEffects(expected []evals.EffectExpectation, effects []providerEffect, before map[string]bool, conversation string) []evals.Finding {
	var findings []evals.Finding
	for _, want := range expected {
		var created []providerEffect
		for _, effect := range effects {
			if effect.Capability == want.Capability && ownedBy(effect, conversation, before) {
				created = append(created, effect)
			}
		}
		n := want.Count
		if want.Min != nil || want.Max != nil {
			n = 0
			if want.Min != nil {
				n = *want.Min
			}
		}
		finding := evals.Finding{Criterion: evals.Criterion{Kind: "provider_effect", Value: want.Capability, N: n}}
		if detail := effectBoundBroken(want, len(created)); detail != "" {
			finding.Detail = fmt.Sprintf("provider stored %d new %s effect(s), %s", len(created), want.Capability, detail)
		} else {
			finding.Pass = true
			for i, effect := range created {
				var input map[string]json.RawMessage
				if err := json.Unmarshal(effect.Input, &input); err != nil {
					finding.Pass = false
					finding.Detail = fmt.Sprintf("provider effect %d has invalid input: %v", i+1, err)
					break
				}
				for field, expectedValue := range want.Input {
					if !jsonValueEqual(input[field], expectedValue) {
						finding.Pass = false
						finding.Detail = fmt.Sprintf("provider effect %d input %s = %s, want %s", i+1, field, input[field], expectedValue)
						break
					}
				}
				if !finding.Pass {
					break
				}
			}
		}
		findings = append(findings, finding)
	}
	return findings
}

// effectBoundBroken names the bound that created new effects break, or "" when they keep it.
func effectBoundBroken(want evals.EffectExpectation, created int) string {
	if want.Min == nil && want.Max == nil {
		if created != want.Count {
			return fmt.Sprintf("want %d", want.Count)
		}
		return ""
	}
	lower := 0
	if want.Min != nil {
		lower = *want.Min
	}
	switch {
	case want.Max != nil && lower > 0 && (created < lower || created > *want.Max):
		return fmt.Sprintf("want between %d and %d", lower, *want.Max)
	case created < lower:
		return fmt.Sprintf("want at least %d", lower)
	case want.Max != nil && created > *want.Max:
		return fmt.Sprintf("want at most %d", *want.Max)
	}
	return ""
}

func jsonValueEqual(left, right json.RawMessage) bool {
	var a, b any
	if json.Unmarshal(left, &a) != nil || json.Unmarshal(right, &b) != nil {
		return false
	}
	return reflect.DeepEqual(a, b)
}

// collect takes the agent's messages of one turn: it waits up to first for the first one, then
// for as long as messages keep coming within quiet of each other.
func collect(ctx context.Context, in <-chan string, first, quiet time.Duration, take func(string)) {
	wait := first
	for {
		select {
		case m, ok := <-in:
			if !ok {
				return
			}
			take(m)
			wait = quiet
		case <-time.After(wait):
			return
		case <-ctx.Done():
			return
		}
	}
}

// drainHeard takes what is waiting of the system's versions of what was said, without waiting.
func drainHeard(heard <-chan string) {
	for {
		select {
		case <-heard:
		default:
			return
		}
	}
}

// LoadSpecs reads every spec file of a directory, sorted by id.
func LoadSpecs(dir string) ([]evals.Spec, error) {
	files, err := specsIn(dir)
	if err != nil {
		return nil, err
	}
	return readSpecs("", files, nil)
}

// LoadSpecsWithPersonas is LoadSpecs and, by spec id, the persona file of every spec with a persona_ref.
func LoadSpecsWithPersonas(dir string) ([]evals.Spec, map[string]string, error) {
	files, err := specsIn(dir)
	if err != nil {
		return nil, nil, err
	}
	return readWithPersonas("", files)
}

// LoadSpecFiles reads the named spec files, given relative to root, sorted by id. It is how a tier of
// the scenario catalog becomes a list of specs.
func LoadSpecFiles(root string, files []string) ([]evals.Spec, error) {
	return readSpecs(root, files, nil)
}

// LoadSpecFilesWithPersonas is LoadSpecFiles and, by spec id, the persona file of every spec with a persona_ref.
func LoadSpecFilesWithPersonas(root string, files []string) ([]evals.Spec, map[string]string, error) {
	return readWithPersonas(root, files)
}

// personasDir is the folder beside a spec file that holds its personas. What is in it is no spec.
const personasDir = "personas"

// PersonaPath is the absolute path of the file that ref, the persona_ref of the spec file, names. A ref is a slash-separated path into
// the personas folder beside the spec file, without "..".
func PersonaPath(specFile, ref string) (string, error) {
	if !strings.HasPrefix(ref, personasDir+"/") || strings.Contains(ref, `\`) || path.Clean(ref) != ref || !filepath.IsLocal(filepath.FromSlash(ref)) {
		return "", fmt.Errorf("persona_ref %q must be a relative path that starts with %s/ and has no \"..\"", ref, personasDir)
	}
	abs, err := filepath.Abs(filepath.Join(filepath.Dir(specFile), filepath.FromSlash(ref)))
	if err != nil {
		return "", fmt.Errorf("persona_ref %q: %w", ref, err)
	}
	return abs, nil
}

// specsIn lists the spec files of dir. A dir with a pattern in it does not reach into a personas folder.
func specsIn(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("e2e: list specs: %w", err)
	}
	files = slices.DeleteFunc(files, func(f string) bool {
		parent := filepath.Dir(f)
		return filepath.Base(parent) == personasDir && parent != filepath.Clean(dir)
	})
	if len(files) == 0 {
		return nil, fmt.Errorf("e2e: no specs in %s", dir)
	}
	return files, nil
}

func readWithPersonas(root string, files []string) ([]evals.Spec, map[string]string, error) {
	paths := map[string]string{}
	seen := map[string]bool{}
	specs, err := readSpecs(root, files, func(file string, s evals.Spec) error {
		// The personas are told apart by the spec id.
		if seen[s.ID] && (s.PersonaRef != "" || paths[s.ID] != "") {
			return fmt.Errorf("two specs have the id %q and one has a persona_ref", s.ID)
		}
		seen[s.ID] = true
		if s.PersonaRef == "" {
			return nil
		}
		p, err := PersonaPath(file, s.PersonaRef)
		paths[s.ID] = p
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return specs, paths, nil
}

// readSpecs decodes the files below root, sorted by id; each, when not nil, sees every spec with its file.
func readSpecs(root string, files []string, each func(file string, s evals.Spec) error) ([]evals.Spec, error) {
	var out []evals.Spec
	for _, f := range files {
		file := filepath.Join(root, filepath.FromSlash(f))
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("e2e: read spec %s: %w", f, err)
		}
		s, err := evals.Decode(raw)
		if err == nil && each != nil {
			err = each(file, s)
		}
		if err != nil {
			return nil, fmt.Errorf("e2e: %s: %w", f, err)
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// EncodeReport writes a report for a file, indented so that a baseline diffs in review.
func EncodeReport(r Report) ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("e2e: encode the report: %w", err)
	}
	return append(b, '\n'), nil
}

// DecodeReport reads a report and refuses a layout it does not know.
func DecodeReport(raw []byte) (Report, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var r Report
	if err := dec.Decode(&r); err != nil {
		return Report{}, fmt.Errorf("e2e: decode the report: %w", err)
	}
	if r.Format != ReportFormat && r.Format != formatV1 {
		return Report{}, fmt.Errorf("e2e: report layout %q is not %q", r.Format, ReportFormat)
	}
	// A run of the first layout has no verdict: it is what its flags say. (Such a run could not
	// show "nothing was judged"; if it passed with nothing judged, that is all we can know.)
	for i := range r.Specs {
		for j := range r.Specs[i].Runs {
			run := &r.Specs[i].Runs[j]
			switch {
			case run.Verdict != "":
			case run.Error != "":
				run.Verdict = evals.VerdictTechnicalError
			case run.Pass:
				run.Verdict = evals.VerdictPass
			default:
				run.Verdict = evals.VerdictFail
			}
		}
	}
	return r, nil
}

// Tolerance says how many more failing, unrunnable or erroring runs than the baseline are
// allowed in all.
type Tolerance struct {
	Failed     int
	Errors     int
	Unrunnable int
	// Incomplete is how many more runs in which a required criterion could not be judged are allowed.
	Incomplete int
	// ReplyP95Pct is how many percent the P95 of the time to the first answer may be above the baseline's; 0 does not gate on time.
	ReplyP95Pct float64
	// StageP95Pct is how many percent the P95 of a stage of the call may be above the baseline's (and by more than the noise of a measurement);
	// 0 does not gate on stages.
	StageP95Pct float64
}

// blame says, for a spec that fails in a voice run, who the failures are put down to.
func blame(s SpecResult) string {
	counts := map[string]int{}
	for _, r := range s.Runs {
		if r.Verdict == evals.VerdictFail && r.Attribution != "" {
			counts[r.Attribution]++
		}
	}
	var parts []string
	if n := counts[evals.AttributionRecognizer]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d put down to the recognizer", n))
	}
	if n := counts[evals.AttributionAgent]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d put down to the agent", n))
	}
	if n := counts[evals.AttributionUnknown]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d that cannot be attributed", n))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

// Compare lists how the current report is worse than the baseline; empty means no regression.
// Reports of different specs or run counts are not comparable and are named first.
func Compare(base, cur Report, tol Tolerance) []string {
	ids := func(r Report) []string {
		out := make([]string, len(r.Specs))
		for i, s := range r.Specs {
			out[i] = s.label()
		}
		return out
	}
	if !slices.Equal(ids(base), ids(cur)) || base.K != cur.K {
		return []string{fmt.Sprintf("the reports measure different specs or run counts (%d specs, k=%d against %d specs, k=%d)",
			len(base.Specs), base.K, len(cur.Specs), cur.K)}
	}
	if base.Environment != "" && cur.Environment != "" && base.Environment != cur.Environment {
		return []string{fmt.Sprintf("the reports measure different environments (%s against %s) and are not comparable", base.Environment, cur.Environment)}
	}
	if !evals.Comparable(base.Evidence, cur.Evidence) {
		return []string{fmt.Sprintf("the reports have different evidence levels (%s against %s) and prove different things", base.Evidence, cur.Evidence)}
	}
	for i, s := range cur.Specs {
		if !slices.Equal(personaDigests(base.Specs[i]), personaDigests(s)) {
			return []string{fmt.Sprintf("spec %s was played with another persona than in the baseline, so the reports are not comparable", s.label())}
		}
	}
	bad := func(s SpecResult) (failed, errs, unrunnable, incomplete int) {
		for _, r := range s.Runs {
			switch r.Verdict {
			case evals.VerdictFail:
				failed++
			case evals.VerdictTechnicalError:
				errs++
			case evals.VerdictUnrunnable:
				unrunnable++
			case evals.VerdictIncomplete:
				incomplete++
			}
		}
		return
	}
	var out []string
	var extraFailed, extraErrors, extraUnrunnable, extraIncomplete int
	for i, s := range cur.Specs {
		bf, be, bu, bi := bad(base.Specs[i])
		cf, ce, cu, ci := bad(s)
		if cu > bu {
			extraUnrunnable += cu - bu
			out = append(out, fmt.Sprintf("spec %s is unrunnable in %d runs (nothing could be judged), the baseline %d", s.label(), cu, bu))
		}
		if ci > bi {
			extraIncomplete += ci - bi
			out = append(out, fmt.Sprintf("spec %s is incomplete in %d runs (a required criterion could not be judged), the baseline %d", s.label(), ci, bi))
		}
		if cf > bf {
			extraFailed += cf - bf
			out = append(out, fmt.Sprintf("spec %s fails in %d runs, the baseline %d%s", s.label(), cf, bf, blame(s)))
		}
		if ce > be {
			extraErrors += ce - be
			out = append(out, fmt.Sprintf("spec %s could not be run in %d runs, the baseline %d", s.label(), ce, be))
		}
	}
	if tol.StageP95Pct > 0 {
		for _, name := range StageNames {
			b, c := base.Metrics.Stages[name], cur.Metrics.Stages[name]
			if b.N == 0 || c.N == 0 {
				continue
			}
			if float64(c.P95MS) > float64(b.P95MS)*(1+tol.StageP95Pct/100) && c.P95MS-b.P95MS > stageNoiseMS {
				out = append(out, fmt.Sprintf("the P95 of the stage %s is %d ms, the baseline %d ms (more than %.0f %% above)", name, c.P95MS, b.P95MS, tol.StageP95Pct))
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if tol.ReplyP95Pct > 0 && base.Metrics.Replies > 0 && cur.Metrics.Replies > 0 {
		limit := float64(base.Metrics.ReplyP95MS) * (1 + tol.ReplyP95Pct/100)
		if float64(cur.Metrics.ReplyP95MS) > limit {
			out = append(out, fmt.Sprintf("the P95 of the time to the first answer is %d ms, the baseline %d ms (more than %.0f %% above)", cur.Metrics.ReplyP95MS, base.Metrics.ReplyP95MS, tol.ReplyP95Pct))
			return out
		}
	}
	if extraFailed <= tol.Failed && extraErrors <= tol.Errors && extraUnrunnable <= tol.Unrunnable && extraIncomplete <= tol.Incomplete {
		return nil
	}
	return out
}

// ErrNoTarget is returned when a command is asked to run without saying where.
var ErrNoTarget = errors.New("e2e: no target")

// waitsForState says whether a branch of the spec waits for a state of the system, which only the inspection can show.
func waitsForState(s evals.Spec) bool {
	for _, b := range s.Branches {
		if b.When.State != nil {
			return true
		}
	}
	return false
}

// hasStateCriteria says whether the spec has a criterion about the inside of the system that applies
// to the profile: only then is the inspection asked.
func needsTimeline(s evals.Spec, profile string) bool {
	typedOver := slices.ContainsFunc(s.Branches, func(b evals.Branch) bool { return b.Then.Over != nil && b.Then.Type != "" })
	return slices.ContainsFunc(s.Success, func(c evals.Criterion) bool {
		return c.AppliesTo(profile) && (c.NeedsTimeline() || (typedOver && c.Kind == evals.CritAgentQuietWithinMS))
	})
}

func hasStateCriteria(s evals.Spec, profile string) bool {
	for _, c := range s.Success {
		if c.Kind == evals.CritStateEquals && c.AppliesTo(profile) {
			return true
		}
	}
	return false
}

// settledEffects reads the provider's record until it has not changed between two reads settle apart, or limit has passed, and returns the
// last read. The agent goes quiet while the engine may still be working, so one read at that moment can precede a booking that lands a
// moment later (found by the acceptance review of the effect read-back).
func settledEffects(ctx context.Context, endpoint string, settle, limit time.Duration) ([]providerEffect, error) {
	deadline := time.Now().Add(limit)
	last, err := fetchEffects(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return last, nil
		case <-time.After(settle):
		}
		next, err := fetchEffects(ctx, endpoint)
		if err != nil {
			return nil, err
		}
		stable := maps.Equal(effectKeys(next), effectKeys(last))
		last = next
		if stable {
			return last, nil
		}
	}
	return last, nil
}

func (o Options) stateWait() time.Duration {
	if o.StateWait > 0 {
		return o.StateWait
	}
	return 30 * time.Second
}

func (o Options) effectSettle() time.Duration {
	if o.EffectSettle > 0 {
		return o.EffectSettle
	}
	return 2 * time.Second
}

// ownedBy says whether an effect counts for the conversation: it is the conversation's own, or it names no one and was not there before the run.
func ownedBy(effect providerEffect, conversation string, before map[string]bool) bool {
	if effect.ConversationID != "" && conversation != "" {
		return effect.ConversationID == conversation
	}
	return !before[effect.Capability+"\x00"+effect.IdempotencyKey]
}

// runAll runs every spec K times. With o.Parallel above one, the runs are under way together, at most that many at a time; the results stay in the
// order of the specs and of the runs.
// runAll also says whether a cancel left a run unmade or cut one short.
func runAll(ctx context.Context, t Target, specs []evals.Spec, o Options) ([]SpecResult, bool) {
	var cut atomic.Bool
	results := make([]SpecResult, len(specs))
	slots := make([][]RunResult, len(specs))
	for i, s := range specs {
		results[i] = SpecResult{ID: s.ID}
		slots[i] = make([]RunResult, o.K)
	}
	parallel := max(o.Parallel, 1)
	if o.Channel != nil {
		parallel = 1
	}
	o.InFlight = min(parallel, len(specs)*o.K)
	done := make([][]bool, len(specs))
	for i := range done {
		done[i] = make([]bool, o.K)
	}
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, s := range specs {
		for k := range o.K {
			if ctx.Err() != nil {
				cut.Store(true)
				break
			}
			sem <- struct{}{}
			wg.Add(1)
			rt := t
			if len(t.People) > 0 {
				rt.Token = t.People[(i*o.K+k)%len(t.People)]
			}
			go func() {
				defer func() { <-sem; wg.Done() }()
				slots[i][k] = runOnce(ctx, rt, s, o)
				done[i][k] = true
				if !slots[i][k].Complete && ctx.Err() != nil {
					cut.Store(true)
				}
			}()
		}
	}
	wg.Wait()
	for i := range specs {
		for k := range o.K {
			if done[i][k] {
				results[i].Runs = append(results[i].Runs, slots[i][k])
			}
		}
	}
	return results, cut.Load()
}
