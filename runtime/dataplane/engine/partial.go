// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// An answer that gives some of the values a question asks, and not all of them, is kept on the open question, and only the rest is
// asked afterwards. No decision of the engine is made from it, so the application writes it at once, and the next message sees it. The
// kept values go into the step when the question is answered completely.
//
// The stored asks are never changed: what is still open is the asks without what is kept, computed when the question is read. The
// gateway and the engine are upgraded separately (ADR 0011), and an engine that does not know of kept values must see that a field is
// still asked, and refuse an answer without it, instead of sending the step with the planner's placeholder.

// keptValue is one value the person gave before the question was complete. At is when it was said, from which a day in words is
// counted. Unshown says that its time of day was not in the words of the message that gave it (timeInDoubt): the step then waits for
// the person's yes when the question is complete, whatever the last message says. It is absent, and so false, in a value kept before it
// was recorded: such a value is judged as it was then.
type keptValue struct {
	Value   json.RawMessage `json:"value"`
	At      time.Time       `json:"at"`
	Trigger string          `json:"trigger"`
	Unshown bool            `json:"unshown,omitempty"`
}

// KeptField is one value an open question keeps, as whoever shows the question is given it: the field, what it means, and the value in
// the form the capability's contract takes (a day as 2026-12-04, a time as 20:00), not as the model wrote it.
type KeptField struct {
	Field, Description, Value string
}

// Kept lists the values the question keeps, in the order the question asks them. Each value is composed from what was kept and the
// instant it was said, as take does when the question is answered, so a day said in words is the day that was meant. A value that cannot
// be composed is left out, never shown as it was written; a question that keeps no contract keeps nothing.
func (o Obligation) Kept() []KeptField {
	if o.Schema == nil || len(o.kept) == 0 {
		return nil
	}
	var out []KeptField
	for _, ask := range o.asked {
		k, ok := o.kept[ask.Field]
		if !ok {
			continue
		}
		one := o
		one.Asks = []taskplanner.Ask{ask}
		def := taskplanner.CapabilityDef{ID: ask.Capability, InputSchema: o.Schema}
		composed, _, err := composeDates(one, ObligationAnswer{Values: map[string]json.RawMessage{ask.Field: k.Value}}, def, k.At)
		if err != nil {
			continue
		}
		raw := typed(o.Schema, ask.Field, composed.Values[ask.Field])
		value := string(raw)
		var s string
		if json.Unmarshal(raw, &s) == nil {
			value = s
		} else if len(raw) == 0 || raw[0] == '{' || raw[0] == '[' {
			continue // not composed into a value of the contract: it is not shown as it was written
		}
		out = append(out, KeptField{Field: ask.Field, Description: ask.Description, Value: value})
	}
	return out
}

// PartialAnswerRequest is a part of an answer, as the application hands it over.
type PartialAnswerRequest struct {
	AccountID, ConversationID, TriggerEventID string
	ObligationID                              string
	Version                                   int
	By                                        string // the principal that answered
	Values                                    map[string]json.RawMessage
	// Words are the text of the message. A kept time they do not show is kept as one that needs the person's yes (keptValue.Unshown).
	// Empty judges no time.
	Words string
	// Now is the clock of the answer; nil selects time.Now.
	Now func() time.Time
	// Replace are corrections of values the question keeps, by field (replace.go). Each must name a kept field that Values does not give.
	Replace map[string]json.RawMessage
}

// PartialAnswerResult is what a part of an answer did to its question.
type PartialAnswerResult struct {
	Kept     []string     // the fields this message kept, sorted; delivered again, those it kept or corrected the first time
	Replaced []string     // the kept fields it corrected, sorted
	Refused  []FieldFault // why corrections were not taken: their kept values stay
	All      []KeptField  // everything the question keeps afterwards (Obligation.Kept)
	Version  int          // the version of the question afterwards, which an answer to the rest names
	Pending  bool         // an answer waits for the engine's decision: nothing was kept or corrected
}

// KeepPartial is KeepPart for a caller that corrects nothing: the fields kept, and everything the question keeps afterwards.
func KeepPartial(ctx context.Context, db *sql.DB, r PartialAnswerRequest) ([]string, []KeptField, error) {
	res, err := KeepPart(ctx, db, r)
	if err != nil {
		return nil, nil, err
	}
	return res.Kept, res.All, nil
}

// KeepPart keeps values for some, not all, of the fields an open question asks, and corrects values it keeps (Replace). A value that
// would not be taken when the question is answered is not kept and stays asked; a correction that would not be taken replaces nothing,
// and the result says why. The question must be the conversation's, open, in the version named and not lapsed, and the person one who may
// answer it. A kept field is no longer asked: only a correction that names it changes it. Nothing is kept or corrected while an answer
// waits for the engine's decision. A message that is delivered twice reports what it kept the first time and changes nothing, also when
// its value was corrected since. Unless it fails, it also returns everything the question keeps afterwards (Kept), read from the row it
// holds, also when this message kept nothing.
func KeepPart(ctx context.Context, db *sql.DB, r PartialAnswerRequest) (PartialAnswerResult, error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" || r.ObligationID == "" || r.By == "" {
		return PartialAnswerResult{}, errors.New("engine: an answer needs account, conversation, message, obligation and the person who answers")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PartialAnswerResult{}, fmt.Errorf("engine: begin the partial answer: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
		return PartialAnswerResult{}, fmt.Errorf("engine: set account: %w", err)
	}
	o := Obligation{ID: r.ObligationID, Kind: ObligationInformation}
	var payload, responders, status, runID string
	err = tx.QueryRowContext(ctx, `
		SELECT version, payload::text, array_to_string(responders, ','), expires_at, status, run_id
		  FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND conversation_id = $2 AND kind = 'INPUT' AND task_key <> '' FOR UPDATE`, r.ObligationID, r.ConversationID).
		Scan(&o.Version, &payload, &responders, &o.ExpiresAt, &status, &runID)
	if errors.Is(err, sql.ErrNoRows) {
		return PartialAnswerResult{}, ErrNothingToAnswer
	}
	if err != nil {
		return PartialAnswerResult{}, fmt.Errorf("engine: lock the obligation %s: %w", r.ObligationID, pglock.Classify(err))
	}
	o.Resolved = status != waitOpen
	if responders != "" {
		o.Responders = strings.Split(responders, ",")
	}
	if err := o.readPayload(payload); err != nil {
		return PartialAnswerResult{}, err
	}
	// A message delivered again is found by its trigger before anything is replaced and before the version goes up: a kept day keeps the
	// instant of its first delivery. A kept half is no kept field: its field stays asked. A message whose values were corrected since is
	// found among the superseded ones: delivered again, it does not undo the correction.
	var before []string
	seen := slices.Contains(o.superseded, r.TriggerEventID)
	for field, k := range o.kept {
		if k.Trigger == r.TriggerEventID {
			before, seen = append(before, field), true
		}
	}
	for _, p := range o.parts {
		seen = seen || p.Trigger == r.TriggerEventID
	}
	if seen {
		slices.Sort(before)
		return PartialAnswerResult{Kept: before, All: o.Kept(), Version: o.Version}, nil // kept before
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	at := now().UTC()
	answer := ObligationAnswer{ObligationID: r.ObligationID, Version: r.Version, Responder: r.By, Values: r.Values}
	// A correction alone gives no part of what is asked: only the question is checked then.
	if len(r.Values) == 0 && len(r.Replace) > 0 {
		err = o.admits(answer, time.Now())
	} else {
		err = o.admitsPart(answer, time.Now(), o.LeavesHalf(r.Values, at))
	}
	if err == nil {
		err = o.admitsReplace(r.Replace, r.Values)
	}
	if err != nil {
		return PartialAnswerResult{}, err
	}
	// After admitsPart, so that a question that was closed or lapsed is still refused as such. Read apart from the lock of the question:
	// the application role may not lock a run.
	if err := answerableRun(ctx, tx, runID); err != nil {
		return PartialAnswerResult{}, err
	}
	// An answer that waits for the engine is for this version of the question: a new version would make it stale.
	var pending bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM robotelos_engine_commands WHERE run_id = $1 AND kind = 'ANSWER' AND status = 'PENDING' AND subject = $2)`,
		runID, r.ObligationID).Scan(&pending); err != nil {
		return PartialAnswerResult{}, fmt.Errorf("engine: look for an answer to %s: %w", r.ObligationID, err)
	}
	if pending {
		return PartialAnswerResult{All: o.Kept(), Version: o.Version, Pending: true}, nil
	}
	corrected, replaced, refused := o.replaceKept(r.Replace, r.Values, at, r.TriggerEventID, r.Words)
	o.kept = corrected.kept
	var kept []string
	halved := false
	if o.kept == nil {
		o.kept = map[string]keptValue{}
	}
	if o.parts == nil {
		o.parts = map[string]partValue{}
	}
	// The numbers of everything the message gives, new values and corrections.
	said := maps.Clone(r.Replace)
	if said == nil {
		said = map[string]json.RawMessage{}
	}
	maps.Copy(said, r.Values)
	for _, ask := range o.Asks {
		raw, given := r.Values[ask.Field]
		if !given {
			continue
		}
		// Whether the words showed the time is recorded now: the message that completes the question has other words.
		format := o.formatOf(ask.Field)
		unshown := o.timeInDoubt(ask, format, raw, said, r.Words, at)
		if o.wouldTake(ask, raw, at) {
			o.kept[ask.Field] = keptValue{Value: raw, At: at, Trigger: r.TriggerEventID, Unshown: unshown}
			delete(o.parts, ask.Field)
			kept = append(kept, ask.Field)
			continue
		}
		p, isHalf := o.half(ask, raw, at)
		if !isHalf {
			continue
		}
		if o.leavesOpen(ask, p) {
			// A half of the same kind replaces the kept one; the field stays asked.
			p.Trigger, p.Unshown = r.TriggerEventID, p.Time != "" && unshown
			o.parts[ask.Field] = p
			halved = true
			continue
		}
		// The half completes a kept half while another field is still open: the field is kept as the composed date, and the half dropped.
		if whole, ok := o.completedPart(ask, raw, at); ok {
			o.kept[ask.Field] = keptValue{Value: whole, At: at, Trigger: r.TriggerEventID, Unshown: unshown || o.parts[ask.Field].Unshown}
			delete(o.parts, ask.Field)
			kept = append(kept, ask.Field)
		}
	}
	if len(kept) == 0 && !halved && len(replaced) == 0 {
		return PartialAnswerResult{Refused: refused, All: o.Kept(), Version: o.Version}, nil
	}
	if len(corrected.superseded) > len(o.superseded) {
		if payload, err = withSuperseded(payload, corrected.superseded); err != nil {
			return PartialAnswerResult{}, err
		}
	}
	if err := writeKept(ctx, tx, o.ID, payload, o.kept, o.parts); err != nil {
		return PartialAnswerResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return PartialAnswerResult{}, fmt.Errorf("engine: commit the partial answer: %w", err)
	}
	slices.Sort(kept)
	return PartialAnswerResult{Kept: kept, Replaced: replaced, Refused: refused, All: o.Kept(), Version: o.Version + 1}, nil
}

// admitsPart is Accept for a part of an answer: the values are some of the asked fields, at least one and not all, or they leave a
// date-and-time field half given (half, Obligation.LeavesHalf).
func (o Obligation) admitsPart(a ObligationAnswer, now time.Time, half bool) error {
	if err := o.admits(a, now); err != nil {
		return err
	}
	for field := range a.Values {
		if !slices.ContainsFunc(o.Asks, func(ask taskplanner.Ask) bool { return ask.Field == field }) {
			return fmt.Errorf("%w: %s was not asked", ErrAnswerIncomplete, field)
		}
	}
	if len(a.Values) == 0 || (len(a.Values) >= len(o.Asks) && !half) {
		return fmt.Errorf("%w: %d values of %d asked are no part of an answer", ErrAnswerIncomplete, len(a.Values), len(o.Asks))
	}
	return nil
}

// wouldTake says whether the value of one asked field passes what it has to pass when the question is answered: the date is composed
// and the field is checked against the contract the question keeps. A question that keeps no contract keeps no value.
// The reasons are whyNotTaken's.
func (o Obligation) wouldTake(ask taskplanner.Ask, raw json.RawMessage, at time.Time) bool {
	return len(o.whyNotTaken(ask, raw, at)) == 0
}

// completedPart is the date a half composes with the kept half of its field, as the contract writes it, when the result passes the
// contract.
func (o Obligation) completedPart(ask taskplanner.Ask, raw json.RawMessage, at time.Time) (json.RawMessage, bool) {
	if o.Schema == nil || ask.Capability != o.Asks[0].Capability {
		return nil, false
	}
	one := o
	one.Asks = []taskplanner.Ask{ask}
	composed, _, err := composeDates(one, ObligationAnswer{Values: map[string]json.RawMessage{ask.Field: raw}}, taskplanner.CapabilityDef{ID: ask.Capability, InputSchema: o.Schema}, at)
	if err != nil {
		return nil, false
	}
	whole := composed.Values[ask.Field]
	return whole, o.wouldTake(ask, whole, at)
}

// restoreKept drops the kept values that a refusal refused, in the decision that refuses an answer, so that the person is asked for them
// and can give them again. refused are the fields the refusal named (refusedFields). It returns the question as it is asked then.
//
//   - No named field belongs to the question: the refusal says nothing about any value, and every kept value is dropped.
//   - Named fields of the question, none of them kept: nothing is written and the version stays, so the next answer fits the question.
//   - Named fields that are kept: only those are dropped; the rest stays kept and is not asked, and the question has a new version.
//
// The kept halves of a date-and-time field (parts) are dropped with the field, unless the refused answer gave only the other half
// (keptAfterRefusal). values are the values of the refused answer.
//
// A question that is no longer open in that version is left as it is.
func restoreKept(ctx context.Context, tx *sql.Tx, o Obligation, refused []string, values map[string]json.RawMessage) (Obligation, error) {
	left, leftParts, changed := keptAfterRefusal(o, refused, values)
	if !changed {
		return o, nil
	}
	var payload string
	err := tx.QueryRowContext(ctx, `
		SELECT payload::text FROM robotelos_engine_waits WHERE wait_id = $1 AND status = 'OPEN' AND version = $2 FOR UPDATE`, o.ID, o.Version).
		Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return o, nil
	}
	if err != nil {
		return o, fmt.Errorf("engine: lock the obligation %s: %w", o.ID, pglock.Classify(err))
	}
	if err := writeKept(ctx, tx, o.ID, payload, left, leftParts); err != nil {
		return o, err
	}
	o.Asks = o.Asks[:0:0]
	for _, ask := range o.asked {
		if _, ok := left[ask.Field]; !ok {
			o.Asks = append(o.Asks, ask)
		}
	}
	o.kept, o.parts = left, leftParts
	o.Version++
	return o, nil
}

// refusedFields are the fields that the faults of a refusal name, each once; a path below a field names that field.
func refusedFields(faults []FieldFault) []string {
	var out []string
	for _, f := range faults {
		field, _, _ := strings.Cut(strings.TrimPrefix(f.Path, "/"), "/")
		if field != "" && !slices.Contains(out, field) {
			out = append(out, field)
		}
	}
	return out
}

// writeKept writes what a question keeps, its kept values and its kept halves (rewritePayload), and raises its version. The rest of the
// payload, the asks too, stays. The caller holds the lock of the row.
func writeKept(ctx context.Context, tx *sql.Tx, id, payload string, kept map[string]keptValue, parts map[string]partValue) error {
	body, err := rewritePayload(id, payload, kept, parts)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET payload = $2, version = version + 1, updated_at = now() WHERE wait_id = $1`, id, body); err != nil {
		return fmt.Errorf("engine: rewrite the question %s: %w", id, err)
	}
	return nil
}
