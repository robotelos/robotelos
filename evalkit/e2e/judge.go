// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/evalkit/internal/judge"
)

// Judge is the model that is asked about the specs with a judge criterion.
type Judge struct {
	Model   judge.Model
	Name    string
	Timeout time.Duration // of the judging of one run; 0: 2 minutes
}

const (
	defaultJudgeTimeout = 2 * time.Minute
	// judgeReadLimit bounds the read of the provider's record before the conversation, for a spec whose effects only the judge reads.
	judgeReadLimit = 5 * time.Second
)

// JudgeModel, JudgedEffect and JudgeResult name the judge's types for a runner that plays specs in process, such as the live lane of the
// scenarios (robotelos/robotelos#974).
type (
	JudgeModel   = judge.Model
	JudgedEffect = judge.Effect
	JudgeResult  = judge.Result
)

// JudgedOffer is what the agent of a judged conversation could use (Capabilities) and what of it it called and saw fail or refused (Tried).
type JudgedOffer struct{ Capabilities, Tried []string }

// Ask asks the judge one rubric about a finished conversation: request is what the person asked for, effects every action the providers
// recorded for it and offer what the agent could use and tried in vain. A nil judge or one without a model answers NOT_JUDGED. It never
// fails.
func (j *Judge) Ask(ctx context.Context, rubric, request string, tr evals.Transcript, effects []JudgedEffect, offer JudgedOffer) JudgeResult {
	if j == nil {
		return judge.Judge(ctx, nil, "", rubric, judge.Input{})
	}
	ctx, cancel := context.WithTimeout(ctx, j.timeout())
	defer cancel()
	return judge.Judge(ctx, j.Model, j.Name, rubric, judge.Input{Transcript: tr, Effects: effects, EffectsRead: true, Request: request, Capabilities: offer.Capabilities, Tried: offer.Tried})
}

func (j *Judge) timeout() time.Duration { return cmp.Or(max(j.Timeout, 0), defaultJudgeTimeout) }

// rubrics are the rubrics of the spec's judge criteria for the profile, each once.
func rubrics(s evals.Spec, profile string) []string {
	var out []string
	for _, c := range s.Success {
		if c.Kind == evals.CritJudge && c.AppliesTo(profile) && !slices.Contains(out, c.Value) {
			out = append(out, c.Value)
		}
	}
	return out
}

// asksJudge says whether a model will be asked about a run of the spec.
func (o Options) asksJudge(s evals.Spec) bool {
	return o.Judge != nil && o.Judge.Model != nil && len(rubrics(s, o.Profile)) > 0
}

// judging is what the judge of one run is given. A spec with expected effects shares the effects the grading read; for any other spec
// they are read for the judge alone, never into the grading record, and a read that cannot be made leaves the run not judged.
type judging struct {
	rubrics []string
	input   judge.Input
	// own says that the effects are read for the judge alone; before is the provider's record before the conversation.
	own    bool
	before map[string]bool
	// unattributed says that other runs were under way and a new effect of the input may be one of theirs.
	unattributed bool
}

func newJudging(s evals.Spec, o Options) *judging {
	r := rubrics(s, o.Profile)
	if len(r) == 0 {
		return nil
	}
	return &judging{rubrics: r, own: o.asksJudge(s) && len(s.ExpectedEffects) == 0}
}

// unattributedReason is why such a run is not judged.
const unattributedReason = "runs were under way in parallel and a new effect cannot be attributed to one conversation: the effect or the run names no conversation id"

// noteOwner notes an effect that counts for the conversation although the effect or the run names no conversation: only its not being
// there before the run speaks for it, which says nothing when other runs are under way.
func (j *judging) noteOwner(o Options, effectConversation, conversation string) {
	if o.InFlight > 1 && (effectConversation == "" || conversation == "") {
		j.unattributed = true
	}
}

// failed records why the effects are not known; the first reason stays.
func (j *judging) failed(reason string) {
	j.input.NotReadReason = cmp.Or(j.input.NotReadReason, reason)
}

// readBefore reads the provider's record before the conversation.
func (j *judging) readBefore(ctx context.Context, t Target, o Options) {
	if t.EffectURL == "" {
		j.failed("the target has no EffectURL")
		return
	}
	rctx, stop := context.WithTimeout(ctx, judgeReadLimit)
	defer stop()
	if !o.Deadline.IsZero() {
		var cancel context.CancelFunc
		rctx, cancel = context.WithDeadline(rctx, o.Deadline)
		defer cancel()
	}
	effects, err := fetchEffects(rctx, t.EffectURL)
	if err != nil {
		j.failed("read provider effects before the run: " + err.Error())
		return
	}
	j.before = effectKeys(effects)
}

// readAfter reads the settled record of the provider. It leaves reserve of the attempt's time for what still has to be done.
func (j *judging) readAfter(ctx context.Context, t Target, o Options, conversation string, reserve time.Duration) {
	if j.input.NotReadReason != "" {
		return
	}
	if err := o.pastDeadline(); err != nil {
		j.failed(err.Error())
		return
	}
	end := time.Now().Add(settleLimit)
	if !o.Deadline.IsZero() && o.Deadline.Add(-reserve).Before(end) {
		end = o.Deadline.Add(-reserve)
	}
	rctx, stop := context.WithDeadline(ctx, end)
	defer stop()
	after, err := settledEffects(rctx, t.EffectURL, o.effectSettle(), settleLimit)
	switch {
	case err != nil:
		j.failed("read provider effects after the run: " + err.Error())
		return
	case rctx.Err() != nil:
		j.failed("read provider effects after the run: the record did not settle in time: " + rctx.Err().Error())
		return
	}
	j.input.EffectsRead = true
	for _, e := range after {
		if ownedBy(e, conversation, j.before) {
			j.noteOwner(o, e.ConversationID, conversation)
			j.input.Effects = append(j.input.Effects, judge.Effect{Capability: e.Capability, Input: []byte(e.Input)})
		}
	}
}

// graded takes the effects the grading of the run read.
func (j *judging) graded(o Options, in EffectsInput) {
	j.input.EffectsRead = in.Read
	for _, e := range in.Owned {
		j.noteOwner(o, e.ConversationID, in.Conversation)
		j.input.Effects = append(j.input.Effects, judge.Effect{Capability: e.Capability, Input: e.Input})
	}
}

// ask asks the judge about each rubric, bounded by its timeout and the attempt's deadline. It never fails the run.
func (j *judging) ask(ctx context.Context, o Options) []judge.Result {
	out := make([]judge.Result, 0, len(j.rubrics))
	for _, rubric := range j.rubrics {
		out = append(out, j.one(ctx, o, rubric))
	}
	return out
}

func (j *judging) one(ctx context.Context, o Options, rubric string) judge.Result {
	if o.Judge == nil || o.Judge.Model == nil {
		return judge.Judge(ctx, nil, "", rubric, j.input)
	}
	notJudged := func(reason string) judge.Result {
		return judge.Result{Rubric: rubric, RubricVersion: judge.RubricVersion, Model: o.Judge.Name, Verdict: judge.NotJudged, Reason: reason}
	}
	if j.unattributed {
		return notJudged(unattributedReason)
	}
	end := time.Now().Add(o.Judge.timeout())
	if !o.Deadline.IsZero() && o.Deadline.Before(end) {
		end = o.Deadline
	}
	switch {
	case ctx.Err() != nil:
		return notJudged("the run was cancelled")
	case !time.Now().Before(end), o.pastDeadline() != nil:
		return notJudged("no time was left before the attempt's deadline")
	}
	jctx, stop := context.WithDeadline(ctx, end)
	defer stop()
	res := judge.Judge(jctx, o.Judge.Model, o.Judge.Name, rubric, j.input)
	if res.Verdict == judge.Unknown && ctx.Err() != nil {
		return notJudged("the run was cancelled") // the call ended because of the cancel: that is not an answer of the model
	}
	return res
}
