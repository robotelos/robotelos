// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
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
}

// KeepPartial keeps values for some, not all, of the fields an open question asks, and returns the fields it kept, sorted. A value
// that would not be taken when the question is answered is not kept and stays asked. The question must be the conversation's, open, in
// the version named and not lapsed, and the person one who may answer it. A kept field is no longer asked, so no later message
// overwrites it. Nothing is kept while an answer waits for the engine's decision. A message that is delivered twice reports what it
// kept the first time. Unless it fails, it also returns everything the question keeps afterwards (Kept), read from the row it holds,
// also when this message kept nothing.
func KeepPartial(ctx context.Context, db *sql.DB, r PartialAnswerRequest) ([]string, []KeptField, error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" || r.ObligationID == "" || r.By == "" {
		return nil, nil, errors.New("engine: an answer needs account, conversation, message, obligation and the person who answers")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("engine: begin the partial answer: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
		return nil, nil, fmt.Errorf("engine: set account: %w", err)
	}
	o := Obligation{ID: r.ObligationID, Kind: ObligationInformation}
	var payload, responders, status, runID string
	err = tx.QueryRowContext(ctx, `
		SELECT version, payload::text, array_to_string(responders, ','), expires_at, status, run_id
		  FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND conversation_id = $2 AND kind = 'INPUT' AND task_key <> '' FOR UPDATE`, r.ObligationID, r.ConversationID).
		Scan(&o.Version, &payload, &responders, &o.ExpiresAt, &status, &runID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNothingToAnswer
	}
	if err != nil {
		return nil, nil, fmt.Errorf("engine: lock the obligation %s: %w", r.ObligationID, pglock.Classify(err))
	}
	o.Resolved = status != waitOpen
	if responders != "" {
		o.Responders = strings.Split(responders, ",")
	}
	if err := o.readPayload(payload); err != nil {
		return nil, nil, err
	}
	var before []string
	for field, k := range o.kept {
		if k.Trigger == r.TriggerEventID {
			before = append(before, field)
		}
	}
	if len(before) > 0 {
		slices.Sort(before)
		return before, o.Kept(), nil // kept before
	}
	answer := ObligationAnswer{ObligationID: r.ObligationID, Version: r.Version, Responder: r.By, Values: r.Values}
	if err := o.admitsPart(answer, time.Now()); err != nil {
		return nil, nil, err
	}
	// After admitsPart, so that a question that was closed or lapsed is still refused as such. Read apart from the lock of the question:
	// the application role may not lock a run.
	if err := answerableRun(ctx, tx, runID); err != nil {
		return nil, nil, err
	}
	// An answer that waits for the engine is for this version of the question: a new version would make it stale.
	var pending bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM robotelos_engine_commands WHERE run_id = $1 AND kind = 'ANSWER' AND status = 'PENDING' AND subject = $2)`,
		runID, r.ObligationID).Scan(&pending); err != nil {
		return nil, nil, fmt.Errorf("engine: look for an answer to %s: %w", r.ObligationID, err)
	}
	if pending {
		return nil, o.Kept(), nil
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	at := now().UTC()
	var kept []string
	if o.kept == nil {
		o.kept = map[string]keptValue{}
	}
	for _, ask := range o.Asks {
		raw, given := r.Values[ask.Field]
		if !given || !o.wouldTake(ask, raw, at) {
			continue
		}
		// Whether the words showed the time is recorded now: the message that completes the question has other words.
		props, _ := o.Schema["properties"].(map[string]any)
		spec, _ := props[ask.Field].(map[string]any)
		format, _ := spec["format"].(string)
		o.kept[ask.Field] = keptValue{Value: raw, At: at, Trigger: r.TriggerEventID, Unshown: o.timeInDoubt(ask, format, raw, r.Words)}
		kept = append(kept, ask.Field)
	}
	if len(kept) == 0 {
		return nil, o.Kept(), nil
	}
	if err := writeKept(ctx, tx, o.ID, payload, o.kept); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("engine: commit the partial answer: %w", err)
	}
	slices.Sort(kept)
	return kept, o.Kept(), nil
}

// admitsPart is Accept for a part of an answer: the values are some of the asked fields, at least one and not all.
func (o Obligation) admitsPart(a ObligationAnswer, now time.Time) error {
	if err := o.admits(a, now); err != nil {
		return err
	}
	for field := range a.Values {
		if !slices.ContainsFunc(o.Asks, func(ask taskplanner.Ask) bool { return ask.Field == field }) {
			return fmt.Errorf("%w: %s was not asked", ErrAnswerIncomplete, field)
		}
	}
	if len(a.Values) == 0 || len(a.Values) >= len(o.Asks) {
		return fmt.Errorf("%w: %d values of %d asked are no part of an answer", ErrAnswerIncomplete, len(a.Values), len(o.Asks))
	}
	return nil
}

// wouldTake says whether the value of one asked field passes what it has to pass when the question is answered: the date is composed
// and the field is checked against the contract the question keeps. A question that keeps no contract keeps no value.
func (o Obligation) wouldTake(ask taskplanner.Ask, raw json.RawMessage, at time.Time) bool {
	if o.Schema == nil || ask.Capability != o.Asks[0].Capability {
		return false
	}
	def := taskplanner.CapabilityDef{ID: ask.Capability, InputSchema: o.Schema}
	one := o
	one.Asks = []taskplanner.Ask{ask}
	composed, _, err := composeDates(one, ObligationAnswer{Values: map[string]json.RawMessage{ask.Field: raw}}, def, at)
	if err != nil {
		return false
	}
	input, err := json.Marshal(map[string]json.RawMessage{ask.Field: typed(o.Schema, ask.Field, composed.Values[ask.Field])})
	if err != nil {
		return false
	}
	// Only the faults of this field count: the others of the input are not given here.
	return !slices.ContainsFunc(inputschema.Validate(o.Schema, input), func(is inputschema.Issue) bool {
		field, _, _ := strings.Cut(strings.TrimPrefix(is.Path, "/"), "/")
		return field == ask.Field
	})
}

// restoreKept drops the kept values that a refusal refused, in the decision that refuses an answer, so that the person is asked for them
// and can give them again. refused are the fields the refusal named (refusedFields). It returns the question as it is asked then.
//
//   - No named field belongs to the question: the refusal says nothing about any value, and every kept value is dropped.
//   - Named fields of the question, none of them kept: nothing is written and the version stays, so the next answer fits the question.
//   - Named fields that are kept: only those are dropped; the rest stays kept and is not asked, and the question has a new version.
//
// A question that is no longer open in that version is left as it is.
func restoreKept(ctx context.Context, tx *sql.Tx, o Obligation, refused []string) (Obligation, error) {
	drop := map[string]keptValue{}
	named := false
	for _, ask := range o.asked {
		if slices.Contains(refused, ask.Field) {
			named = true
			if k, ok := o.kept[ask.Field]; ok {
				drop[ask.Field] = k
			}
		}
	}
	if !named {
		drop = o.kept
	}
	if len(drop) == 0 {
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
	left := map[string]keptValue{}
	for field, k := range o.kept {
		if _, dropped := drop[field]; !dropped {
			left[field] = k
		}
	}
	if err := writeKept(ctx, tx, o.ID, payload, left); err != nil {
		return o, err
	}
	o.Asks = o.Asks[:0:0]
	for _, ask := range o.asked {
		if _, ok := left[ask.Field]; !ok {
			o.Asks = append(o.Asks, ask)
		}
	}
	o.kept = nil
	if len(left) > 0 {
		o.kept = left
	}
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

// writeKept writes what a question keeps, and raises its version. The rest of the payload, the asks too, stays. The caller holds the
// lock of the row.
func writeKept(ctx context.Context, tx *sql.Tx, id, payload string, kept map[string]keptValue) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		return fmt.Errorf("engine: the asks of %s cannot be read: %w", id, err)
	}
	delete(doc, "given")
	if len(kept) > 0 {
		var err error
		if doc["given"], err = json.Marshal(kept); err != nil {
			return fmt.Errorf("engine: encode the kept values of %s: %w", id, err)
		}
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("engine: encode the question %s: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET payload = $2, version = version + 1, updated_at = now() WHERE wait_id = $1`, id, string(body)); err != nil {
		return fmt.Errorf("engine: rewrite the question %s: %w", id, err)
	}
	return nil
}
