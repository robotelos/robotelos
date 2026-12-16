// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A message that asks the person to confirm a guessed value is marked with one key per guess (protocol.MessageContent.AsksConfirmation,
// issue #522, part 3a), so that the voice gateway reports what the person heard of it and a yes can later be judged against it. The key
// names the question, the field and the guess; it shows nothing of the value.

// ConfirmationKey is the key of the guess assumed for field in the question (the input wait) waitID. The guess is canonicalised first
// (decoded and encoded again), because the planner's bytes and the payload read back from the database spell the same value differently:
// json.Marshal compacts and escapes HTML characters, and PostgreSQL's jsonb changes whitespace, key order and the form of a number. It is
// empty when there is no question, no guess (absent or null), or the guess is no JSON: nothing is flagged then.
func ConfirmationKey(waitID, field string, assumed json.RawMessage) string {
	if waitID == "" || len(bytes.TrimSpace(assumed)) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(assumed, &v) != nil || v == nil {
		return ""
	}
	canonical, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	h := sha256.New()
	// Each part is length-prefixed, so that no boundary between the parts can move.
	for _, part := range [][]byte{[]byte(waitID), []byte(field), canonical} {
		var n [8]byte
		for i, l := 0, uint64(len(part)); i < 8; i++ {
			n[7-i] = byte(l >> (8 * i))
		}
		h.Write(n[:])
		h.Write(part)
	}
	return "cfm_" + hex.EncodeToString(h.Sum(nil)[:16])
}

// guessRefs maps the short ref of each guess a report asks to confirm to its key (ConfirmationKey). The ref is written into the guess's
// entry of the plan.needs_input fact, for the model to name with the passage that states the value (narrator.Confirm); the key never
// goes to the model. The refs are g1, g2, ... in the order the entries are marked.
type guessRefs map[string]string

// mark gives each entry whose ask asks to confirm a guess a ref, and records its key; wait names the question of an ask. An ask whose
// field a fault names is asked as INVALID (reaskEntries) and asks to confirm nothing. Entries that are not one per ask are left alone.
func (g guessRefs) mark(entries []map[string]any, asks []taskplanner.Ask, wait func(taskplanner.Ask) string, faults []FieldFault) {
	if len(entries) != len(asks) {
		return
	}
	for i, a := range asks {
		if a.Reason != taskplanner.AskConfirm || faulted(a.Field, faults) {
			continue
		}
		if k := ConfirmationKey(wait(a), a.Field, a.Assumed); k != "" {
			ref := "g" + strconv.Itoa(len(g)+1)
			entries[i]["ref"], g[ref] = ref, k
		}
	}
}

// faulted says whether one of faults is about field.
func faulted(field string, faults []FieldFault) bool {
	for _, f := range faults {
		if name, _, _ := strings.Cut(strings.TrimPrefix(f.Path, "/"), "/"); name == field {
			return true
		}
	}
	return false
}

// reportInputAsking is planlessReportInput with the refs of the guesses the report asks to confirm, and their keys, beside the facts
// ("confirm_refs"). The narrator is given only the facts; the reporter flags the message with the key of a ref only when the message
// asks for the values and quotes the guess (goalagent.Reporter). Without refs the input is the same as planlessReportInput's.
func reportInputAsking(st *runState, key string, fact map[string]any, refs guessRefs) (json.RawMessage, error) {
	in, err := planlessReportInput(st, key, fact)
	if err != nil || len(refs) == 0 {
		return in, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(in, &m); err != nil {
		return nil, fmt.Errorf("engine: read the report to add its guesses: %w", err)
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the guesses of the report: %w", err)
	}
	m["confirm_refs"] = raw
	out, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the report with its guesses: %w", err)
	}
	return out, nil
}
