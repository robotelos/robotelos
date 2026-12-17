// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// RecordFormat identifies the layout of a Record, the evidence.json of an attempt.
const RecordFormat = "robotelos.grading-record/1"

// Record is what a run keeps of the evidence that its grading read, so that a later regrade gives the
// verdict of the live run from the stored files alone. A run that reached the final verdict is Graded and
// carries its Input. A run that never was (unrunnable, a technical error, a deadline, a failed cleanup)
// carries the Outcome the live run wrote, and a regrade keeps it as it is.
//
// The record is not part of RunResult's JSON and holds no token.
type Record struct {
	Format  string        `json:"format"`
	Graded  bool          `json:"graded"`
	Outcome *Outcome      `json:"outcome,omitempty"`
	Input   *GradingInput `json:"input,omitempty"`
}

// Outcome is what the live run wrote for a run that was never graded.
type Outcome struct {
	Verdict       evals.Verdict     `json:"verdict"`
	Error         string            `json:"error"`
	Findings      []evals.Finding   `json:"findings"`
	Skipped       []evals.Criterion `json:"not_checked"`
	NotApplicable []evals.Criterion `json:"not_applicable"`
	Attribution   string            `json:"attribution"`
}

// GradingInput is everything the grading of a run reads besides the spec. The transcript is the one of
// trajectory.json and is attached by the caller. Every input that may be absent carries a marker
// (Inspected, Read), which is always written: a list or a map that is empty after the file was read
// again is "read, and empty" when its marker says so, never "not read".
type GradingInput struct {
	Transcript evals.Transcript `json:"-"`

	Profile            string `json:"profile"`
	Voice              bool   `json:"voice"` // a voice channel was used
	Unrunnable         string `json:"unrunnable"`
	RequireSpokenReply bool   `json:"require_spoken_reply"`
	// Utterances are what the spoken-reply check read of each utterance of a voice run.
	Utterances []UtteranceInput `json:"utterances"`
	State      StateInput       `json:"state"`
	Facts      FactsInput       `json:"facts"`
	Effects    EffectsInput     `json:"effects"`
	Drafts     []AccountDrafts  `json:"drafts"`
	// Fired are the branches that fired, for the reader; the grading recomputes them from the transcript.
	Fired []string `json:"fired_branches"`
	// Stop is why a conversation with a simulated user ended; empty for a spec without a user block.
	Stop evals.StopReason `json:"stop,omitempty"`
	// Taps are the findings of the steps that could not be done, in turn order, as the live run made them.
	Taps []evals.Finding `json:"taps"`
}

// UtteranceInput is one spoken utterance as the spoken-reply check reads it.
type UtteranceInput struct {
	Heard        string `json:"heard"`
	SpeechMS     Metric `json:"speech_ms"`
	FirstAudioMS Metric `json:"first_audio_ms"`
}

// Metric is a measured value with the presence of its key. The value is text, so that NaN and
// infinity are written and read again.
type Metric struct {
	Present bool   `json:"present"`
	Value   string `json:"value"`
}

// NewMetric is a metric that is present.
func NewMetric(v float64) Metric {
	return Metric{Present: true, Value: strconv.FormatFloat(v, 'g', -1, 64)}
}

func metricOf(m map[string]float64, key string) Metric {
	v, ok := m[key]
	if !ok {
		return Metric{}
	}
	return NewMetric(v)
}

func (m Metric) float() float64 {
	if !m.Present {
		return 0
	}
	v, err := strconv.ParseFloat(m.Value, 64)
	if err != nil {
		return 0
	}
	return v
}

// StateInput is the state of the inspection. Counts of an inspection that found nothing are empty and
// Inspected is true.
type StateInput struct {
	Inspected bool              `json:"inspected"`
	Counts    map[string]string `json:"counts"`
}

// FactsInput is what the conversation held at the end.
type FactsInput struct {
	Read  bool        `json:"read"`
	Facts evals.Facts `json:"facts"`
}

// EffectsInput is the provider's record after the run: the effects that belong to the run (any capability)
// and what is needed to tell them again.
type EffectsInput struct {
	Read         bool          `json:"read"`
	Owned        []EffectInput `json:"owned"`
	Before       []string      `json:"before_keys"` // capability, a zero byte and the idempotency key
	Conversation string        `json:"conversation_id"`
}

// EffectInput is one provider effect. Input is kept as the bytes the provider sent, whatever they are.
type EffectInput struct {
	Capability     string `json:"capability"`
	IdempotencyKey string `json:"idempotency_key"`
	ConversationID string `json:"conversation_id"`
	Input          []byte `json:"input"` // base64 in the file
}

// AccountDrafts is the drafts of one account before and after the run, as the reader returned them.
type AccountDrafts struct {
	AccountID string       `json:"account_id"`
	Read      bool         `json:"read"`
	Before    []AgentDraft `json:"before"`
	After     []AgentDraft `json:"after"`
}

// Grading is what grading decides.
type Grading struct {
	Verdict       evals.Verdict
	Error         string // why an unrunnable run could not run, or why a stop rule made it a technical error
	Findings      []evals.Finding
	Skipped       []evals.Criterion
	NotApplicable []evals.Criterion
	Attribution   string
}

// Grade is the one function that judges a run, for the live run and for a regrade. It reads the spec and
// the input and nothing else: not the clock (a deadline is a live concern), not the network. Findings are
// in the order of the live run: the success criteria, the taps, the required branches, the spoken reply,
// the effects in the order of the spec, the drafts in the order of the spec. What the input did not
// read is not judged: it is listed as not checked, with a synthetic criterion for effects and drafts.
func Grade(spec evals.Spec, in GradingInput) Grading {
	if in.Unrunnable != "" {
		return Grading{Verdict: evals.VerdictUnrunnable, Error: in.Unrunnable}
	}
	g := gradeConversation(spec, in)
	eff, effSkipped := gradeEffects(spec, in)
	dr, drSkipped := gradeDrafts(spec, in)
	g.Findings = append(append(g.Findings, eff...), dr...)
	g.Skipped = append(append(g.Skipped, effSkipped...), drSkipped...)
	return g.finish(in)
}

// finish gives the verdict and the attribution.
func (g Grading) finish(in GradingInput) Grading {
	g.Verdict = in.Stop.Compose(evals.ComposeRun(false, g.Findings, g.Skipped))
	if g.Verdict == evals.VerdictTechnicalError {
		g.Error = fmt.Sprintf("the conversation stopped: %s: the user did the same step twice in a row", in.Stop)
	}
	if g.Verdict == evals.VerdictFail && in.Voice && in.Facts.Read {
		g.Attribution = evals.Attribute(in.Facts.Facts.Spoken)
	}
	return g
}

func needsFacts(kind string) bool {
	switch kind {
	case evals.CritSurfaceShown, evals.CritObligationAnswered, evals.CritObligationOpen, evals.CritAnswersRecorded, evals.CritEntitiesHeard, evals.CritNoWidgetShown, evals.CritAgentQuietWithinMS,
		evals.CritAgentPausedAndResumed, evals.CritAgentSpokeAtLeastMS, evals.CritAgentNotPaused, evals.CritUserMessages:
		return true
	}
	return false
}

// uncounted says whether the criterion counts the user's messages and they were not counted: it is not judged then, never passed.
func uncounted(c evals.Criterion, facts *evals.Facts) bool {
	return c.Kind == evals.CritUserMessages && (facts == nil || facts.UserMessages == nil)
}

// gradeConversation judges what the client and the inside of the conversation showed: the success
// criteria, the taps, the required branches and the spoken reply.
func gradeConversation(spec evals.Spec, in GradingInput) Grading {
	var g Grading
	var state map[string]string
	if in.State.Inspected {
		state = in.State.Counts
		if state == nil {
			state = map[string]string{}
		}
	}
	var facts *evals.Facts
	if in.Facts.Read {
		f := in.Facts.Facts
		facts = &f
	}
	var applicable []evals.Criterion
	for _, c := range spec.Success {
		switch {
		case c.Kind == evals.CritJudge:
			// advisory: asked of a model after the grading, and neither a finding nor an unjudged criterion
		case !c.AppliesTo(in.Profile), c.NeedsCall() && !in.Voice:
			g.NotApplicable = append(g.NotApplicable, c) // not meant for this profile
		case c.Kind == evals.CritStateEquals && state == nil, needsFacts(c.Kind) && facts == nil, uncounted(c, facts):
			g.Skipped = append(g.Skipped, c) // only the inside can show it, and it was not read
		default:
			applicable = append(applicable, c)
		}
	}
	judged := spec
	judged.Success = applicable
	g.Findings = append(evals.Evaluate(judged, evals.Result{Spec: spec, Transcript: in.Transcript, State: state, Facts: facts}), in.Taps...)
	g.Findings = append(g.Findings, in.Stop.Findings()...)
	fired := map[string]bool{}
	for _, e := range in.Transcript {
		if e.Branch != "" {
			fired[e.Branch] = true
		}
	}
	for _, b := range spec.Branches {
		if b.Required && !fired[b.ID] {
			g.Findings = append(g.Findings, evals.Finding{
				Criterion: evals.Criterion{Kind: "required_branch", Value: b.ID},
				Detail:    fmt.Sprintf("required branch %q was not executed", b.ID),
			})
		}
	}
	if in.Voice && in.RequireSpokenReply {
		spokenReply := false
		for _, u := range in.Utterances {
			spokenReply = spokenReply || (u.SpeechMS.float() > 0 && u.Heard != "" && u.FirstAudioMS.Present)
		}
		g.Findings = append(g.Findings, evals.Finding{
			Criterion: evals.Criterion{Kind: "spoken_reply"},
			Pass:      spokenReply, Detail: "the caller must send audio, receive a recognized transcript and hear an agent reply",
		})
	}
	return g
}

func effectsOf(in []EffectInput) []providerEffect {
	out := make([]providerEffect, len(in))
	for i, e := range in {
		out[i] = providerEffect{Capability: e.Capability, IdempotencyKey: e.IdempotencyKey, ConversationID: e.ConversationID, Input: json.RawMessage(e.Input)}
	}
	return out
}

func gradeEffects(spec evals.Spec, in GradingInput) ([]evals.Finding, []evals.Criterion) {
	if len(spec.ExpectedEffects) == 0 {
		return nil, nil
	}
	if !in.Effects.Read {
		var skipped []evals.Criterion
		for _, want := range spec.ExpectedEffects {
			skipped = append(skipped, evals.Criterion{Kind: "provider_effect", Value: want.Capability, N: effectCount(want)})
		}
		return nil, skipped
	}
	before := make(map[string]bool, len(in.Effects.Before))
	for _, k := range in.Effects.Before {
		before[k] = true
	}
	return checkEffects(spec.ExpectedEffects, effectsOf(in.Effects.Owned), before, in.Effects.Conversation), nil
}

func gradeDrafts(spec evals.Spec, in GradingInput) ([]evals.Finding, []evals.Criterion) {
	var findings []evals.Finding
	var skipped []evals.Criterion
	for _, expected := range spec.ExpectedAgentDrafts {
		f, s := gradeDraft(expected, in)
		findings, skipped = append(findings, f...), append(skipped, s...)
	}
	return findings, skipped
}

// gradeDraft judges one expectation; an account that was not read is not judged.
func gradeDraft(expected evals.AgentDraftExpectation, in GradingInput) ([]evals.Finding, []evals.Criterion) {
	i := slices.IndexFunc(in.Drafts, func(a AccountDrafts) bool { return a.AccountID == expected.AccountID })
	if i < 0 || !in.Drafts[i].Read {
		return nil, []evals.Criterion{{Kind: "agent_draft_read_back", Key: expected.AccountID, Value: expected.Name, N: expected.Count}}
	}
	return checkAgentDrafts(expected, in.Drafts[i].After, in.Drafts[i].Before), nil
}

func effectCount(want evals.EffectExpectation) int {
	if want.Min != nil || want.Max != nil {
		if want.Min != nil {
			return *want.Min
		}
		return 0
	}
	return want.Count
}

// outcomeOf is what the live run wrote.
func outcomeOf(r RunResult) *Outcome {
	return &Outcome{Verdict: r.Verdict, Error: r.Error, Findings: r.Findings, Skipped: r.Skipped, NotApplicable: r.NotApplicable, Attribution: r.Attribution}
}

// beforeKeys lists the keys of the provider's record before the run, in order.
func beforeKeys(before map[string]bool) []string {
	return slices.Sorted(maps.Keys(before))
}

// drivingFormat is the version of DrivingDigest.
const drivingFormat = "d1:"

// DrivingDigest is the digest of what drives a conversation: the spec without what only grading reads
// (the success criteria, the expected effects and drafts, the required flag of every branch) and without
// its version and its parent. A change of a criterion leaves it as it was, so the stored conversations
// of the spec can be graded again; a change of what the user says changes it.
// A spec with end on_goal keeps its goal in it: the expected effects and the required state checks.
func DrivingDigest(spec evals.Spec) string {
	s := spec
	s.Success, s.ExpectedEffects, s.ExpectedAgentDrafts = nil, nil, nil
	if spec.End == evals.EndOnGoal { // the goal decides when the run ends, so what it reads drives the conversation
		s.Success, s.ExpectedEffects = spec.GoalCriteria(), spec.ExpectedEffects
	}
	s.Version, s.DerivedFrom = 0, ""
	if spec.Branches != nil {
		s.Branches = slices.Clone(spec.Branches)
		for i := range s.Branches {
			s.Branches[i].Required = false
		}
	}
	raw, _ := json.Marshal(s) // a spec is plain data
	sum := sha256.Sum256(raw)
	return drivingFormat + hex.EncodeToString(sum[:])
}
