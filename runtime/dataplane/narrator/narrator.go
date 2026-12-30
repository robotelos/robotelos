// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package narrator writes the agent's messages. It is the only author of agent text:
// no reply is hard-coded. The model writes the words; code decides what the words may
// claim.
//
// The model receives a set of facts, each with an id, and returns the text plus the
// assertions the text relies on, each naming a fact. Code checks that every fact
// exists and is of the kind the assertion needs (a message that says work is done
// must name a goal.achieved fact), and rejects a message that fails, once with the
// reason fed back to the model. This does not prove that the sentence is true; it
// makes an unsupported claim impossible to post by accident and gives live
// evaluation (entailment, judges) a declared claim to test.
package narrator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// Fact kinds the narrator knows. More arrive with the slices that need them.
const (
	KindUserMessage     = "user.message"        // the user's latest words: data {"text"}
	KindUserAct         = "user.act"            // what the interpreter found: data {"kind", "question"?}
	KindWorkAccepted    = "work.accepted"       // work was started: data {"request"}
	KindGoalAchieved    = "goal.achieved"       // the goal is done: data {"objective", "outputs"}, and "overlaps", "overlaps_more", "spans_unreadable" when spans were found (engine/spans.go)
	KindProgressPlan    = "progress.plan_ready" // the plan is made: data {"objective", "steps", "total"}
	KindProgressStep    = "progress.step_done"  // a step is done: data {"step", "index", "total", "outputs"}
	KindPlanNeedsInput  = "plan.needs_input"    // a value is missing: data {"questions"}
	KindPlanUnsupported = "plan.unsupported"    // nothing available can do it: data {"reason"}
	KindWorkCancelled   = "work.cancelled"      // the person stopped the work: data {"objective", "effects", "uncertain"}
	KindWorkNone        = "work.none"           // there was nothing to stop: data {"reason"}
	KindPlanBlocked     = "plan.blocked"        // the person was asked as often as allowed: data {"ask"}
	KindWorkStopped     = "work.stopped"        // the run stopped by itself: data {"objective", "reason", "effects", "uncertain"}, "skipped" when steps were left out after a refusal, and DataCancelRefused
	// KindWorkRevised says that the plan of work that was started changed, because something outside
	// changed: data {"objective", "reason"}. The person is told that, and no more.
	KindWorkRevised = "work.revised"
	// KindWorkRequested says that the provider took a request and has not answered it (ADR 0061): data {"objective"}. Nothing is booked
	// yet, and the person hears the answer later.
	KindWorkRequested = "work.requested"
	// KindWorkPaused and KindWorkResumed say that the person asked the work to wait, and to go on: data {"objective"}.
	KindWorkPaused  = "work.paused"
	KindWorkResumed = "work.resumed"
	// KindWorkLimit says that the new request was not started because the person started as many goals as the rate allows within a
	// minute (reason RATE): they may ask again in a moment. Or that no verified person asked for it (reason NOT_SIGNED_IN, ADR 0065).
	KindWorkLimit = "work.limit"
	// KindWhichWork says that the wish could be about more than one piece of work and the person is asked which: data {"works": [the
	// objectives of the open work, in order]}.
	KindWhichWork = "work.which"
	// KindApprovalRequested asks for the person's yes before a step is sent:
	// data {"objective", "what", "details"}, and "reported_undone": true when the step does again what a source reported as undone. Then
	// "still_stands" is what else that goal did and what is not affected.
	// This fact, and the first fact of any other kind in a run that follows an undone effect, may carry what was made for the thing it is
	// about (engine/affected.go): "undone_thing", "made_for_it", "made_for_it_more" and "made_for_it_private".
	KindApprovalRequested = "approval.requested"
	// KindApprovalAskedAgain asks the whole approval question again, because the person's spoken yes did not follow a question they were
	// shown to have heard in full, so nothing was approved (robotelos/robotelos#522): data {"objective", "what", "details"}, as asked. It has
	// no fixed sentence (Fallback): the question is written by a model, or not asked again.
	KindApprovalAskedAgain = "approval.asked_again"
	// KindApprovalRepeated asks the whole approval question again because the person asked to hear it again (robotelos/robotelos#522):
	// data {"objective", "what", "details"}, as asked. Like KindApprovalAskedAgain it has no fixed sentence and is declared with
	// AssertAsksApprovalAgain.
	KindApprovalRepeated = "approval.repeated"
	// KindSpokenYesGaveUp says that the person's spoken yes approved nothing, after the question was asked again as often as allowed
	// (robotelos/robotelos#522). It carries no data: nothing of the approval and no words.
	KindSpokenYesGaveUp = "approval.spoken_yes_gave_up"
	// KindGuessSpokenGaveUp says that a guessed value the person's spoken answer gave was not taken, after the question that asks it was
	// asked again as often as allowed without being heard in full (robotelos/robotelos#522, part 3b): the person is asked to type it. It
	// carries no data and has no fixed sentence.
	KindGuessSpokenGaveUp = "guess.spoken_gave_up"
	// KindStandingCreated says that work that is kept was set up: each round does task, on a schedule, until an end (epic
	// robotelos/robotelos#592). data {"task", "until", "rounds"?, and "every" {"value", "unit"} or "at", "days", "zone"}. Nothing was done yet.
	KindStandingCreated = "standing.created"
	// KindGoalStatus is how the goals of the conversation stand, for a person who asked (robotelos/robotelos#855): data {"about": "ONE" or
	// "ALL", "goals": [{"goal", "state", and what the state has: "others", "reason", "done", "left", "uncertain", "asks", "handoff", "until", "next",
	// "zone", "told", and of one that repeats "when", "made", "rounds" and "round"}], "more"?, "unchanged"?: true when the person asked to
	// change the goal and it could not be changed}. It is read from the ledger; with no goals there is nothing to tell about.
	KindGoalStatus = "goal.status"
	// KindThingDue says that the time of something the person asked to be told about has come, such as a reminder (robotelos/robotelos#943):
	// data {"type", "values": what the person recognises it by, "at": its local time, "zone", "objective": what the person asked for then,
	// "late"?: true when the time had passed a while before it could be told}. Nothing was done; it only tells.
	KindThingDue = "thing.due"
)

// Why a run stopped by itself: a closed set, so that what the person is told depends on a code
// and never on the text of an error.
const (
	StopRefused    = "REFUSED"   // a provider refused and nothing was done
	StopUncertain  = "UNCERTAIN" // it is not known whether something took effect
	StopNotAllowed = "NOT_ALLOWED"
	StopInternal   = "INTERNAL" // something went wrong on our side
	StopDeclined   = "DECLINED" // the person said no to a step that needed their yes
	// StopUndone: what the work had arranged was undone by the other side (a booking cancelled) before the goal was reached.
	StopUndone = "UNDONE"
	// StopUnanswered: the provider took a request and gave no answer in the time it had. It may still be confirmed.
	StopUnanswered = "UNANSWERED"
	// StopDisputed: a cancel was accepted, and the provider now says that the booking is confirmed. It may still stand.
	StopDisputed = "DISPUTED"
	// StopCancelledWait: what was waited for was cancelled at the person's wish.
	StopCancelledWait = "CANCELLED_WAIT"
	// StopTermsChanged: a cancel was to be sent again, and it now costs something else: data "terms". Nothing was sent.
	StopTermsChanged = "TERMS_CHANGED"
	// StopNothingToCancel: a cancel was to be sent again, and the booking was declined: there is nothing to cancel.
	StopNothingToCancel = "NOTHING_TO_CANCEL"
	StopExpired         = "EXPIRED" // the person did not answer in time
	// StopWatchEnded: a watch reached its end without the condition it waited for. Nobody was asked anything; time ran out.
	StopWatchEnded = "WATCH_ENDED"
	// StopUnobservable: a watch could not read its source, several times in a row, and stopped. It only read, so nothing was changed.
	StopUnobservable = "UNOBSERVABLE"
	// StopFrozen: what a watch read was the same in as many readings as it allowed, so the source is not alive. Nothing was changed.
	StopFrozen = "FROZEN"
	// StopQuarantined: the work stopped the system that carried it out several times in a row, so it was paused for someone to look at.
	StopQuarantined = "QUARANTINED"
	// StopCapabilityChanged: what a step could do was not what the plan was made for when it was to be sent. Nothing was sent.
	StopCapabilityChanged = "CAPABILITY_CHANGED"
	// StopApprovalWithdrawn: the permission given in advance no longer covers a step that was to be sent. Nothing was sent.
	StopApprovalWithdrawn = "APPROVAL_WITHDRAWN"
	// The reasons a standing goal tells the person that a slot was not made: the one before it was still working, the conversation
	// had as much open work as it may, or the budget was spent (and the goal is paused). Nothing was changed.
	StopStandingOverlap = "STANDING_OVERLAP"
	StopStandingFull    = "STANDING_FULL"
	StopStandingBudget  = "STANDING_BUDGET"
	// StopStandingLate: a round was found later than the schedule allows, so it was not made (robotelos/robotelos#824).
	// StopStandingFailed: the round before did not work, so the schedule is paused until someone looks at it.
	StopStandingLate   = "STANDING_LATE"
	StopStandingFailed = "STANDING_FAILED"
	// StopStandingLimit: an event would have started a round of something that events start, but as many rounds as the person allowed
	// within a day were started already, so this one was not (ADR 0052 decision 8). The next events after the limit go on.
	StopStandingLimit = "STANDING_LIMIT"
	// StopMissed: the time for a step had passed when the system could act again, and the step said not to act late. Nothing was done.
	StopMissed = "MISSED"
	// A step that names a booking by reference was refused before anything was sent: no booking of the conversation matches, or
	// several do (data "bookings": the facts of each, never an id).
	StopBookingUnknown   = "BOOKING_UNKNOWN"
	StopBookingAmbiguous = "BOOKING_AMBIGUOUS"
	// StopBookingChanged: the booking the person was asked about can no longer be cancelled as asked, so it was not cancelled.
	StopBookingChanged = "BOOKING_CHANGED"
	// StopHeldByOther: another request came in between and relies on the same thing, so the step was not done and nothing was changed
	// (design-cancel-with-approval.md, 3.7).
	StopHeldByOther = "HELD_BY_OTHER"
	// StopChanged: a fact the work rested on changed, and the rest could not be planned again without leaving out part of what the
	// person asked for.
	StopChanged = "CHANGED"
	// StopUnmet: the steps were carried out, but what the person asked for was not fully reached (robotelos/robotelos#293).
	StopUnmet = "UNMET"
	// StopNothingFound: the steps were carried out and a search found nothing that fits (robotelos/robotelos#1053). The fact has the
	// "outputs" of the steps, which say why.
	StopNothingFound = "NOTHING_FOUND"
	// StopBudgetSpent: the work used up what one task may use (its model calls) and was stopped before it was finished
	// (robotelos/robotelos#771). Only the system sets it.
	StopBudgetSpent = "BUDGET_SPENT"
)

// DataDoneBefore is the key of an approval.requested fact (and of the facts that ask it again) that says that the person already got
// exactly this earlier in the conversation, so that a yes does it a second time (robotelos/robotelos#56).
const DataDoneBefore = "done_before"

// DataCancelRefused is the key of a work.stopped fact with the reason REFUSED that says a cancellation was refused by the provider with its
// evidence that the cancellation was not carried out (design-cancel-with-approval.md, 3.8): the run's own cancel, or an earlier one that
// holds a rebooking or a second cancel back. The earlier booking is therefore not released. It says nothing about the booking itself.
const DataCancelRefused = "cancel_refused"

// Why a plan changed by itself: a closed set.
const (
	ReviseFact = "FACT" // a fact that the plan rested on changed
)

// Assertion kinds, and the fact kinds each needs.
const (
	AssertReply           = "REPLY"
	AssertWorkAccepted    = "WORK_ACCEPTED"
	AssertGoalAchieved    = "GOAL_ACHIEVED"
	AssertProgress        = "PROGRESS"
	AssertNeedsInput      = "NEEDS_INPUT"
	AssertCannotDo        = "CANNOT_DO"
	AssertCancelled       = "CANCELLED"
	AssertNothingToCancel = "NOTHING_TO_CANCEL"
	AssertWorkStopped     = "WORK_STOPPED"
	// AssertWorkRequested: the message says that something was only requested.
	AssertWorkRequested = "WORK_REQUESTED"
	AssertAsksApproval  = "ASKS_APPROVAL"
	AssertWorkRevised   = "WORK_REVISED"
	AssertWorkPaused    = "WORK_PAUSED"
	AssertWorkResumed   = "WORK_RESUMED"
	AssertWorkLimit     = "WORK_LIMIT"
	AssertWhichWork     = "WHICH_WORK"
	// AssertAsksApprovalAgain: the message says that nothing was approved yet and asks the whole approval question again.
	AssertAsksApprovalAgain = "ASKS_APPROVAL_AGAIN"
	// AssertSpokenYesGaveUp: the message says plainly that nothing was approved.
	AssertSpokenYesGaveUp = "SPOKEN_YES_GAVE_UP"
	// AssertGuessSpokenGaveUp: the message says that nothing of it was taken by voice and asks the person to type it.
	AssertGuessSpokenGaveUp = "GUESS_SPOKEN_GAVE_UP"
	// AssertStandingCreated: the message says what was set up, when it falls due and until when.
	AssertStandingCreated = "STANDING_CREATED"
	// AssertGoalStatus: the message says how what the person asked about stands.
	AssertGoalStatus = "GOAL_STATUS"
	// AssertThingDue: the message tells the person what they asked to be told about now.
	AssertThingDue = "THING_DUE"
)

// GuardInternalID is what Guard reports for a text that shows an identifier of the platform.
const GuardInternalID = "INTERNAL_ID"

// internalID matches the shape of the identifiers the platform makes for itself (a prefix, an
// underscore and a long hexadecimal tail). A reference that is meant for the person, such as a
// reservation number, does not have this shape.
var internalID = regexp.MustCompile(`\b(run|goal|conv|evt|rem|par|trn|cmd|obl|srf|rcp|op|exe)_[0-9a-f]{8,}\b`)

// GuardFactID is what Guard reports for a text that names a fact id, the handle the narrator was
// given for a fact ("f1").
const GuardFactID = "FACT_ID"

// Guard checks a text for what must never reach a person and names what it found. It decides
// nothing: the narrator rejects the message, an evaluation counts it. The rule is the one the
// prompt states ("do not mention ids"), written as code so that it holds. With the facts the
// narrator was given, it also finds a fact id used as a word of its own.
// The address of a page that a fact gave is copied as it is, whatever its parts look like.
func Guard(text string, facts ...Fact) []string {
	text = withoutLinks(text, facts)
	var found []string
	if internalID.MatchString(text) {
		found = append(found, GuardInternalID)
	}
	for _, f := range facts {
		if f.ID != "" && hasWord(text, f.ID) {
			found = append(found, GuardFactID)
			break
		}
	}
	return found
}

var address = regexp.MustCompile(`https?://[^\s"\\]+`)

// withoutLinks is text without the addresses of pages that the facts hold.
func withoutLinks(text string, facts []Fact) string {
	if !strings.Contains(text, "://") {
		return text
	}
	var links []string
	for _, f := range facts {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if enc.Encode(f.Data) == nil {
			links = append(links, address.FindAllString(b.String(), -1)...)
		}
	}
	slices.SortFunc(links, func(a, b string) int { return len(b) - len(a) }) // one can begin like another
	for _, l := range links {
		text = strings.ReplaceAll(text, l, "")
	}
	return text
}

// hasWord says whether word stands in text as a word of its own: no letter, digit or
// underscore directly before or after it. The match is exact, so "F1" is not "f1".
func hasWord(text, word string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(word)
		before, after := rune(0), rune(0)
		if i > 0 {
			before, _ = utf8.DecodeLastRuneInString(text[:i])
		}
		if end < len(text) {
			after, _ = utf8.DecodeRuneInString(text[end:])
		}
		if !isWordRune(before) && !isWordRune(after) {
			return true
		}
		from = end
	}
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

var needs = map[string][]string{
	AssertReply:           {KindUserMessage, KindUserAct},
	AssertWorkAccepted:    {KindWorkAccepted},
	AssertGoalAchieved:    {KindGoalAchieved},
	AssertProgress:        {KindProgressPlan, KindProgressStep},
	AssertNeedsInput:      {KindPlanNeedsInput},
	AssertCannotDo:        {KindPlanUnsupported, KindPlanBlocked},
	AssertCancelled:       {KindWorkCancelled},
	AssertNothingToCancel: {KindWorkNone},
	AssertWorkStopped:     {KindWorkStopped},
	AssertAsksApproval:    {KindApprovalRequested},
	AssertWorkRevised:     {KindWorkRevised},
	AssertWorkRequested:   {KindWorkRequested},
	AssertWorkPaused:      {KindWorkPaused},
	AssertWorkResumed:     {KindWorkResumed},
	AssertWorkLimit:       {KindWorkLimit},
	AssertWhichWork:       {KindWhichWork},
	// A spoken yes that did not follow a question heard in full (robotelos/robotelos#522).
	AssertAsksApprovalAgain: {KindApprovalAskedAgain, KindApprovalRepeated},
	AssertSpokenYesGaveUp:   {KindSpokenYesGaveUp},
	// A spoken guess that was not taken after its question was asked again as often as allowed (robotelos/robotelos#522, part 3b).
	AssertGuessSpokenGaveUp: {KindGuessSpokenGaveUp},
	AssertStandingCreated:   {KindStandingCreated},
	AssertGoalStatus:        {KindGoalStatus},
	AssertThingDue:          {KindThingDue},
}

// mustAssert are the fact kinds whose message has to make one assertion and no other will do: a message that only replies to something
// would pass for the telling and tell nothing.
var mustAssert = map[string]string{KindThingDue: AssertThingDue}

// Required are the assertion kinds a message from these facts must make (Input.Require), in the order of the facts.
func Required(facts []Fact) []string {
	var out []string
	for _, f := range facts {
		if kind, ok := mustAssert[f.Kind]; ok && !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	return out
}

// assertOrder is every assertion kind of needs in one fixed order: the kinds offered to a model are
// listed in it, because the order of a map is not fixed and the list becomes part of a request.
var assertOrder = []string{
	AssertReply, AssertWorkAccepted, AssertGoalAchieved, AssertProgress, AssertNeedsInput, AssertCannotDo,
	AssertWorkStopped, AssertAsksApproval, AssertWorkRevised, AssertWorkPaused, AssertWorkResumed,
	AssertWorkLimit, AssertWhichWork, AssertCancelled, AssertNothingToCancel, AssertAsksApprovalAgain, AssertSpokenYesGaveUp,
	AssertGuessSpokenGaveUp, AssertStandingCreated, AssertGoalStatus, AssertWorkRequested, AssertThingDue,
}

// AllowedAsserts returns the assertion kinds that the facts can support, each once and in a fixed order
// whatever the order of the facts. A kind is allowed when at least one fact is of a kind it needs. No
// facts, or facts of no known kind, allow nothing. Decode still checks every assertion against its fact.
func AllowedAsserts(facts []Fact) []string {
	present := make(map[string]bool, len(facts))
	for _, f := range facts {
		present[f.Kind] = true
	}
	allowed := []string{}
	for _, kind := range assertOrder {
		for _, k := range needs[kind] {
			if present[k] {
				allowed = append(allowed, kind)
				break
			}
		}
	}
	return allowed
}

// StoppedFallback is the sentence for a run that stopped, for when the model cannot write the
// message: the person is told, in fixed words, no more than the reason says. It is English because
// nothing here knows the person's language; it is the last resort, not the way the message is
// normally written. ok is false for a fact that is not a stopped run.
func StoppedFallback(f Fact) (text string, ok bool) {
	if f.Kind != KindWorkStopped {
		return "", false
	}
	reason, _ := f.Data["reason"].(string)
	if reason == StopChanged {
		// A stop never leaves the person without a message (owner decision, issue 292): neutral words, no cause and no value, and nothing
		// about what was done, because what took effect on the old value may no longer hold.
		return "Something changed, and I could not plan the rest without leaving part of it out, so I stopped here.", true
	}
	effects, _ := f.Data["effects"].([]any)
	done := ""
	if len(effects) > 0 {
		done = " Something had already been done before it stopped, and I have not undone it."
	}
	switch reason {
	case StopRefused:
		if refused, _ := f.Data[DataCancelRefused].(bool); refused {
			// The provider refused the cancellation: it was not carried out. Nothing is said about the booking beyond that it is not
			// released, and not that nothing was done (design-cancel-with-approval.md, 3.8).
			return "The provider refused the cancellation, so it was not carried out and the earlier booking is not released." + done, true
		}
		if len(effects) == 0 {
			return "I could not do it: it was refused, and nothing was done.", true
		}
		return "I could not finish it: part of it was refused." + done, true
	case StopUncertain:
		return "I am not sure whether it went through, so I will not repeat it." + done, true
	case StopNotAllowed:
		return "I am not allowed to do that." + done, true
	case StopUnmet:
		// Not a refusal and not a fault of ours: what was done is said, and that it is not undone.
		return "I did what was planned, but it did not reach what you asked for, so I stopped here." + done, true
	case StopNothingFound:
		return "I looked, but I did not find what you asked for." + done, true
	case StopBudgetSpent:
		// Not a refusal and not a fault of the person: the work is not finished, and what was done is said.
		return "I stopped before it was finished, because this task used up the work it is allowed." + done, true
	case StopUnanswered:
		offer := ""
		if can, _ := f.Data["canCancel"].(bool); can {
			offer = " I can cancel it if you want."
		}
		return "I asked for it and got no answer in time, so it is not confirmed." + done + offer, true
	case StopDisputed:
		return "The cancel was accepted, but I am now told that the booking is confirmed, so it may still stand." + done, true
	case StopCancelledWait:
		return "It was cancelled as you asked, so I stopped waiting for it." + done, true
	case StopTermsChanged:
		return "Cancelling costs something else now than when you said yes, so I did not send it again." + cancelCost(map[string]any{"cancel": f.Data["terms"]}) + done, true
	case StopNothingToCancel:
		return "The booking was declined, so there is nothing to cancel." + done, true
	case StopUndone:
		return "The other side cancelled what I had arranged, so I stopped here." + done, true
	case StopDeclined:
		return "I did not do it, as you said no." + done, true
	case StopExpired:
		return "I did not do it, because I did not get an answer in time." + done, true
	case StopWatchEnded:
		return "I stopped watching: what you waited for did not happen before the end of the time I was given." + done, true
	case StopMissed:
		return "I did not do it: the time for it had passed while I could not act, and doing it late was not what you asked." + done, true
	case StopUnobservable:
		return "I stopped watching because I could not read it, and nothing was changed." + done, true
	case StopStandingOverlap:
		return "I skipped this round because the one before it was still running.", true
	case StopStandingFull:
		return "I skipped this round because you have too much work open at once.", true
	case StopStandingBudget:
		return "I paused this because the number of rounds you allowed is used up.", true
	case StopStandingLate:
		return "I skipped this round because it was too late for it by the time I could act.", true
	case StopStandingFailed:
		return "I paused this schedule because the last round did not work.", true
	case StopStandingLimit:
		return "I skipped this round because it already ran as often as you allowed for now.", true
	case StopApprovalWithdrawn:
		return "I did not do it: the permission you gave me no longer covers it, and nothing was sent." + done, true
	case StopCapabilityChanged:
		return "I did not do it: what it can do changed since I planned it, and nothing was sent." + done, true
	case StopFrozen:
		return "I stopped watching: what I read did not change for as long as I allowed, so the source looks dead, and nothing was changed." + done, true
	case StopQuarantined:
		return "I paused this because working on it kept failing on my side; someone needs to look at it before it goes on." + done, true
	case StopBookingUnknown:
		return "I did not do it: I found no booking that matches what you named." + done, true
	case StopBookingAmbiguous:
		return "I did not do it: more than one booking matches what you named." + done, true
	case StopBookingChanged:
		return "The booking you were asked about can no longer be cancelled as asked, so it was not cancelled." + done, true
	case StopHeldByOther:
		// Neutral words (design-cancel-with-approval.md, 3.7): what came in between is not named, and nothing is offered or asked again.
		if done != "" {
			return "Something came in between, so I did not do it." + done, true
		}
		return "Something came in between, so I did not do it and nothing was changed.", true
	}
	return "Something went wrong on my side and I had to stop." + done, true
}

// Fallback is the fixed sentence for the facts that a person must not be left without, for when no
// model can write the message: a run that stopped, a plan that changed, and the question for an approval. ok is false
// for every other fact.
func Fallback(f Fact) (text string, ok bool) {
	if text, ok := StoppedFallback(f); ok {
		return text, true
	}
	if f.Kind == KindWorkRequested {
		if early, _ := f.Data["early"].(bool); early {
			return "It could not be cancelled yet, as the booking is not confirmed. I will send the cancel again once it is.", true
		}
		if cancel, _ := f.Data["cancel"].(bool); cancel {
			return "I asked for it to be cancelled, but that is not accepted yet, so the booking may still stand.", true
		}
		return "I asked for it, but it is not confirmed yet.", true
	}
	if f.Kind == KindWorkRevised {
		return "Something changed, so I am planning the rest again.", true
	}
	if f.Kind == KindWorkPaused {
		return "Paused: I will not do anything more until you tell me to go on.", true
	}
	if f.Kind == KindWorkResumed {
		return "Going on with it again.", true
	}
	if f.Kind == KindWorkLimit {
		if f.Data["reason"] == "NOT_SIGNED_IN" { // asking again would not help
			return "I can only take that on for someone who is signed in. I can still answer questions.", true
		}
		return "You started a lot just now, so I did not start this one. Ask me again in a moment.", true
	}
	if f.Kind == KindThingDue {
		// No words of any language: the time and what the person wrote for it.
		return dueWords(f)
	}
	if f.Kind == KindStandingCreated {
		// What and when are the model's to say in the person's language; the fixed words say only that it was set up and the end.
		until, _ := f.Data["until"].(string)
		if until == "" {
			return "", false
		}
		return "Set up: I will do this on the schedule you asked for, until " + until + ".", true
	}
	if f.Kind == KindWhichWork {
		var works []string
		switch v := f.Data["works"].(type) {
		case []string:
			works = v
		case []any:
			for _, w := range v {
				if s, ok := w.(string); ok {
					works = append(works, s)
				}
			}
		}
		if len(works) > 0 {
			return "Which one do you mean? " + strings.Join(works, "; or "), true
		}
	}
	if f.Kind == KindWorkCancelled {
		// Only when nothing was done meanwhile: a report that leaves out an effect that took place is worse than a late one.
		// Nor when an effect whose outcome is not known is listed as uncertain: it may have happened.
		if listed(f.Data["effects"]) == 0 && listed(f.Data["uncertain"]) == 0 {
			return "I have stopped it, as you asked.", true
		}
	}
	if f.Kind != KindApprovalRequested {
		return "", false
	}
	what, _ := f.Data["what"].(string)
	if what == "" {
		what = "the next step"
	}
	if reported, _ := f.Data["reported_undone"].(bool); reported {
		what = "I was told that what you asked for earlier no longer stands. I have not checked that. The next step: " + what
	}
	what = madeForIt(f.Data) + what + stillStands(f.Data)
	if gone, ok := f.Data["no_longer_takes_place"].(map[string]any); ok {
		// The person did not ask for this step: something it went with is gone, so they are asked whether they still want it.
		starts, _ := gone["starts"].(string)
		name := strings.TrimSpace(fmt.Sprint(gone["type"]) + " " + starts)
		what = "This no longer takes place: " + name + ". Something else was arranged with it and still stands. Shall I cancel that too? " + madeForIt(f.Data)
	}
	if booking, _ := f.Data["booking"].(bool); booking {
		// A step about a booking states the booking's facts, or it does not ask: a yes must be to a booking the person was shown.
		facts, _ := f.Data["details"].(map[string]any)
		if len(facts) == 0 {
			return "", false
		}
		values := make([]string, 0, len(facts))
		for _, k := range slices.Sorted(maps.Keys(facts)) {
			if k == "cancel" { // what the cancel costs is said on its own
				continue
			}
			if more, ok := facts[k].(map[string]any); ok { // what is known of the thing (taskplanner.ListedThing.Values)
				for _, name := range slices.Sorted(maps.Keys(more)) {
					values = append(values, fmt.Sprint(more[name]))
				}
				continue
			}
			values = append(values, fmt.Sprint(facts[k]))
		}
		ask := "May I go ahead? "
		if f.Data["no_longer_takes_place"] != nil {
			ask = "" // the question is in what
		}
		return ask + what + " The booking: " + strings.Join(values, ", ") + "." + cancelCost(facts) + " Please answer yes or no.", true
	}
	return "May I go ahead? " + what + staysBeside(f.Data) + doneBefore(f.Data) + " Please answer yes or no.", true
}

// staysBeside says in fixed words what was made earlier and stays when the step makes a second thing beside it (#1010), so that a yes is
// never given without knowing that there will be two.
func staysBeside(data map[string]any) string {
	if said := namedSteps(data["stays"]); said != "" {
		return " What was made before stays and is not cancelled: " + said + "."
	}
	return ""
}

// doneBefore says in fixed words that a yes does once more what was done already, so that nobody books twice without knowing it.
func doneBefore(data map[string]any) string {
	if before, _ := data[DataDoneBefore].(bool); before {
		return " I already did exactly this for you earlier. A yes does it a second time."
	}
	return ""
}

// stillStands says in fixed words what else was done at that time and is not affected by what was undone, so that nobody takes a question
// about one booking for a question about all of them.
func stillStands(data map[string]any) string {
	if said := namedSteps(data["still_stands"]); said != "" {
		return " This still stands: " + said + "."
	}
	return ""
}

// namedSteps are the steps of a list, each by the values it was carried out with, or without them by what it does.
func namedSteps(list any) string {
	var entries []any
	switch l := list.(type) {
	case []any:
		entries = l
	case []map[string]any:
		for _, m := range l {
			entries = append(entries, m)
		}
	}
	said := make([]string, 0, len(entries))
	for _, x := range entries {
		m, _ := x.(map[string]any)
		details, _ := m["details"].(map[string]any)
		values := make([]string, 0, len(details))
		for _, k := range slices.Sorted(maps.Keys(details)) {
			values = append(values, fmt.Sprint(details[k]))
		}
		if len(values) == 0 { // without its values, what it was made by still tells it apart
			values = append(values, strings.TrimRight(fmt.Sprint(m["what"]), "."))
		}
		said = append(said, strings.Join(values, ", "))
	}
	return strings.Join(said, "; ")
}

// maxFallbackObjective bounds what a fixed sentence repeats of a goal's words.
const maxFallbackObjective = 200

// ReachedFallback is the fixed sentence for a goal that was reached, for when no model could write the message on any try. It is not part
// of Fallback: the model's message says what was found, so it is worth a few tries. The sentence says that the details are missing.
func ReachedFallback(f Fact) (text string, ok bool) {
	if f.Kind != KindGoalAchieved {
		return "", false
	}
	text = "This is done"
	if again, _ := f.Data["again"].(bool); again {
		text = "What you asked for earlier was undone, and I did it again"
	}
	objective, _ := f.Data["objective"].(string)
	if listed(f.Data["still_stands"]) > 0 { // the objective names more than was done again
		text, objective = "Part of what you asked for earlier was undone, and I did that part again. The rest still stands", ""
	}
	if objective = Clean(objective); objective != "" && utf8.RuneCountInString(objective) <= maxFallbackObjective && len(Guard(objective)) == 0 {
		text += ": " + strings.TrimRight(objective, ".")
	}
	text += "."
	if listed(f.Data["overlaps"]) > 0 {
		text += " Some of its times are at the same time as something else."
	}
	return text + " I could not write down the details; ask me if you need them.", true
}

// cancelCost says in fixed words what the cancel in the details of a question costs; a fee nobody stated is never called free.
func cancelCost(details map[string]any) string {
	terms, ok := details["cancel"].(map[string]any)
	if !ok {
		return ""
	}
	if terms["fee"] == "unknown" {
		return " What cancelling costs is not known."
	}
	cost := fmt.Sprintf(" Cancelling costs %v.", terms["fee"])
	if until, ok := terms["freeUntil"]; ok {
		cost = fmt.Sprintf(" Cancelling is free until %v, after that it costs %v.", until, terms["fee"])
	}
	return cost
}

// madeForIt says in fixed words what was made for the thing that a question is about, so that a yes is never given without it.
func madeForIt(data map[string]any) string {
	list, _ := data["made_for_it"].([]any)
	var things []string
	for _, x := range list {
		if m, ok := x.(map[string]any); ok {
			thing := fmt.Sprint(m["type"])
			if starts, ok := m["starts"].(string); ok {
				thing += " " + starts
			}
			things = append(things, thing)
		}
	}
	private, _ := data["made_for_it_private"].(float64)
	more, _ := data["made_for_it_more"].(bool)
	if private > 0 {
		things = append(things, fmt.Sprintf("%v that I do not name here", private))
	}
	if more {
		things = append(things, "more")
	}
	if len(things) == 0 {
		return ""
	}
	return "Made for it earlier, and not changed: " + strings.Join(things, ", ") + ". "
}

// listed is the length of a list in the data of a fact, as the engine writes it or as it travels as JSON; nothing is an empty list.
func listed(v any) int {
	switch l := v.(type) {
	case []any:
		return len(l)
	case []map[string]any:
		return len(l)
	}
	return 0
}

// Bounds on what a model can make the runtime post.
const (
	MaxTextRunes = 1000
	MaxAsserts   = 8
)

// Fact is one thing that is true now.
type Fact struct {
	ID   string         `json:"id"`
	Kind string         `json:"kind"`
	Data map[string]any `json:"data,omitempty"`
}

// HistoryItem is one earlier message, already bounded by the caller.
type HistoryItem struct {
	FromUser bool   `json:"fromUser"`
	Text     string `json:"text"`
}

// Input is what the caller wants said.
type Input struct {
	Facts   []Fact
	History []HistoryItem
	// Require lists assertion kinds the message must make: a message without one of them is rejected and written again with the
	// reason, and if it still lacks one, Compose fails. Each must be supported by the facts.
	Require []string
	// Confirm lists refs of guessed values the message should state and quote (Message.Confirms). A message that misses one is written
	// again with the refs it lacks; when every attempt misses one, the last such message is returned without an error, and the caller
	// judges by Message.QuotedRefs which guesses it states.
	Confirm []string
}

// Request is everything the model sees. Render turns it into text for a provider.
type Request struct {
	Prompt   prompts.Prompt
	History  []HistoryItem
	Facts    []Fact
	Feedback string // why the previous answer was rejected; empty on the first attempt
}

// Model is one structured generation. It has no tools.
type Model interface {
	Generate(ctx context.Context, req Request) (json.RawMessage, error)
}

// Assertion is a claim the text relies on.
type Assertion struct {
	Kind string `json:"kind"`
	Fact string `json:"fact"`
}

// Confirm is the model's report that its text states one guessed value it asks the person to confirm (issue #522): the ref the fact
// gave the value, and the passage of the text that states it. Decode keeps one only when the passage is in the text word for word. That
// proves the passage is in the message, not that it means the value.
type Confirm struct {
	Ref   string `json:"ref"`
	Quote string `json:"quote"`
}

// MaxConfirms bounds the confirms a message is read with; more are dropped.
const MaxConfirms = 16

// Message is a verified message, ready to post.
type Message struct {
	Text    string
	Asserts []Assertion
	// Confirms are the guessed values the text states, each with a non-blank passage found in Text. Which ref means which value is the
	// caller's to know.
	Confirms []Confirm
	// Prompt and Attempts are for the call record.
	Prompt   string
	Attempts int
}

// Errors. Neither is ever turned into text for the user.
var (
	ErrUnavailable = errors.New("narrator: the model is unavailable")
	ErrRejected    = errors.New("narrator: the model's message was rejected")
)

// Narrator writes messages.
type Narrator struct {
	Model Model
	// Contacts says which contact details the person asked for; nil: none, so none is taken from what others wrote (Shield).
	Contacts ContactModel
	Prompt   prompts.Prompt // zero: the narrator prompt of this build
	Attempts int            // default 2: one retry with feedback
	// MaxHistory bounds earlier messages sent; default 6.
	MaxHistory int
}

// Compose writes one message from the facts.
func (n *Narrator) Compose(ctx context.Context, in Input) (Message, error) {
	if len(in.Facts) == 0 {
		return Message{}, fmt.Errorf("%w: no facts", ErrRejected)
	}
	allowed := AllowedAsserts(in.Facts)
	if len(allowed) == 0 {
		return Message{}, fmt.Errorf("%w: the facts allow no kind of assertion", ErrRejected)
	}
	for _, kind := range in.Require {
		if !slices.Contains(allowed, kind) {
			return Message{}, fmt.Errorf("%w: the required assertion %s is not supported by the facts", ErrRejected, kind)
		}
	}
	prompt := n.Prompt
	if prompt.ID == "" {
		prompt = prompts.Narrator()
	}
	attempts := n.Attempts
	if attempts <= 0 {
		attempts = 3
	}
	maxHist := n.MaxHistory
	if maxHist <= 0 {
		maxHist = 6
	}
	hist := in.History
	if len(hist) > maxHist {
		hist = hist[len(hist)-maxHist:]
	}
	bounded := make([]HistoryItem, len(hist))
	for i, h := range hist {
		bounded[i] = HistoryItem{FromUser: h.FromUser, Text: truncate(h.Text, 500)}
	}
	req := Request{Prompt: prompt, History: bounded, Facts: Shield(ctx, n.Contacts, in.Facts)}

	var last error
	var best *Message // a message that makes every required assertion but does not quote every ref of in.Confirm
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return Message{}, err
		}
		raw, err := n.Model.Generate(ctx, req)
		if err != nil {
			last = fmt.Errorf("%w: %w", ErrUnavailable, err)
			if attempt >= 2 {
				break // an outage is not tried a third time: a third try is for an answer that was rejected
			}
			continue
		}
		msg, err := Decode(raw, in.Facts)
		if err == nil {
			err = missing(msg, in.Require)
		}
		if err != nil {
			last = err
			req.Feedback = err.Error()
			continue
		}
		msg.Prompt, msg.Attempts = prompt.Ref(), attempt
		if lacks := unquoted(msg, in.Confirm); len(lacks) > 0 {
			best = &msg
			req.Feedback = fmt.Sprintf("confirms lacks the refs %s: say each of those guessed values in the text, and add for each "+
				`{"ref": its ref, "quote": the exact passage of your text that says the value}`, strings.Join(lacks, ", "))
			continue
		}
		return msg, nil
	}
	if best != nil {
		return *best, nil
	}
	return Message{}, last
}

// unquoted are the refs of want the message does not quote.
func unquoted(msg Message, want []string) []string {
	var out []string
	quoted := msg.QuotedRefs()
	for _, ref := range want {
		if !slices.Contains(quoted, ref) {
			out = append(out, ref)
		}
	}
	return out
}

// missing rejects a message that does not make every required assertion: what the person must be told is not left to the model.
func missing(msg Message, require []string) error {
	for _, kind := range require {
		if !slices.ContainsFunc(msg.Asserts, func(a Assertion) bool { return a.Kind == kind }) {
			return fmt.Errorf("%w: the message must say what the assertion %s stands for, and declare it", ErrRejected, kind)
		}
	}
	return nil
}

// Decode parses a model answer strictly and verifies it against the facts.
func Decode(raw []byte, facts []Fact) (Message, error) {
	var out struct {
		Text     string      `json:"text"`
		Asserts  []Assertion `json:"asserts"`
		Confirms []Confirm   `json:"confirms"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return Message{}, fmt.Errorf("%w: not the expected JSON: %w", ErrRejected, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Message{}, fmt.Errorf("%w: data after the message", ErrRejected)
	}
	text := Clean(out.Text)
	if text == "" {
		return Message{}, fmt.Errorf("%w: the text is empty", ErrRejected)
	}
	if g := Guard(text, facts...); len(g) > 0 {
		return Message{}, fmt.Errorf("%w: the text mentions an internal identifier or a fact id, which a person must never read", ErrRejected)
	}
	if n := len([]rune(withoutLinks(text, facts))); n > MaxTextRunes {
		return Message{}, fmt.Errorf("%w: the text has %d characters, the limit is %d", ErrRejected, n, MaxTextRunes)
	}
	if len(out.Asserts) == 0 || len(out.Asserts) > MaxAsserts {
		return Message{}, fmt.Errorf("%w: a message needs between 1 and %d asserts", ErrRejected, MaxAsserts)
	}
	byID := map[string]Fact{}
	for _, f := range facts {
		byID[f.ID] = f
	}
	for _, a := range out.Asserts {
		want, known := needs[a.Kind]
		if !known {
			return Message{}, fmt.Errorf("%w: unknown assert kind %q", ErrRejected, a.Kind)
		}
		f, ok := byID[a.Fact]
		if !ok {
			return Message{}, fmt.Errorf("%w: assert %s names fact %q, which does not exist", ErrRejected, a.Kind, a.Fact)
		}
		okKind := false
		for _, k := range want {
			okKind = okKind || f.Kind == k
		}
		if !okKind {
			return Message{}, fmt.Errorf("%w: assert %s needs a fact of kind %s, but %s is %s", ErrRejected, a.Kind, strings.Join(want, " or "), f.ID, f.Kind)
		}
	}
	return Message{Text: text, Asserts: out.Asserts, Confirms: quoted(text, out.Confirms)}, nil
}

// quoted keeps the confirms with a ref and a non-blank passage that is in text word for word. A confirm that fails is dropped, never the
// message: what the text asks is told all the same, and only its flag is lost.
func quoted(text string, confirms []Confirm) []Confirm {
	var out []Confirm
	for _, c := range confirms {
		if len(out) == MaxConfirms {
			break
		}
		if c.Ref != "" && strings.TrimSpace(c.Quote) != "" && strings.Contains(text, c.Quote) {
			out = append(out, c)
		}
	}
	return out
}

// QuotedRefs are the refs of the confirms, each once, in the order the model gave them.
func (m Message) QuotedRefs() []string {
	var out []string
	for _, c := range m.Confirms {
		if !slices.Contains(out, c.Ref) {
			out = append(out, c.Ref)
		}
	}
	return out
}

// Clean removes control characters and collapses whitespace: the model's words are
// presentation text, never markup for another system.
func Clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Render builds the user part of the model request in the tagged form the prompt
// describes. Everything that comes from outside is escaped, so a user's text cannot
// close a tag and pose as instructions.
func Render(req Request) string {
	var b strings.Builder
	if len(req.History) > 0 {
		b.WriteString("<conversation>\n")
		for _, h := range req.History {
			role := "agent"
			if h.FromUser {
				role = "user"
			}
			fmt.Fprintf(&b, "<message role=%q>%s</message>\n", role, Escape(h.Text))
		}
		b.WriteString("</conversation>\n")
	}
	b.WriteString("<facts>\n")
	for _, f := range req.Facts {
		data, _ := json.Marshal(f.Data)
		fmt.Fprintf(&b, "<fact id=%q kind=%q>%s</fact>\n", f.ID, f.Kind, Escape(string(data)))
	}
	b.WriteString("</facts>\n")
	for _, f := range req.Facts {
		if f.Kind == KindUserMessage {
			if t, ok := f.Data["text"].(string); ok {
				fmt.Fprintf(&b, "<input>%s</input>\n", Escape(t))
			}
		}
	}
	if req.Feedback != "" {
		fmt.Fprintf(&b, "<feedback>%s</feedback>\n", Escape(req.Feedback))
	}
	return b.String()
}

// Escape makes text safe to place between tags.
func Escape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func truncate(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit])
}

// dueWords is a thing.due fact without a sentence: its time and the values the person recognises the thing by, in the order of their
// names. A fact without values has none, for a bare time tells nobody anything.
func dueWords(f Fact) (string, bool) {
	var parts []string
	if values, ok := f.Data["values"].(map[string]any); ok {
		for _, k := range slices.Sorted(maps.Keys(values)) {
			switch v := values[k].(type) {
			case string:
				parts = append(parts, v)
			case json.RawMessage:
				var text string
				if json.Unmarshal(v, &text) == nil {
					parts = append(parts, text)
				}
			}
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	text := strings.Join(parts, "; ")
	if at, _ := f.Data["at"].(string); at != "" {
		text = at + ": " + text
	}
	return text, true
}
