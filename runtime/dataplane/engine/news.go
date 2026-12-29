// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A standing goal tells each entry of a list once (ADR 0056 decision 5). The owner of a capability declares which of its outputs are such
// lists and which members of an entry make it the same entry (taskplanner.News). A round of a standing goal leaves out of its report the
// entries the goal already told; an entry whose members changed is another entry and is told. What was told is kept by its hash in
// robotelos_standing_told, written in the transaction that completes the round after its report was posted: a round that crashes before
// is completed by the next engine from the same facts, and writes the same hashes; a report that is posted again posts the same entries.
// Rounds of one standing goal follow each other: a planned goal skips a slot while a round works (OverlapSkip), and that skip is told. A
// goal set up with OverlapQueue runs rounds side by side, which may then tell one entry twice: news is for goals whose rounds follow each
// other. An event that comes while a round works is such a skip: what it brought is told by the next round, as new.

// newsFact is a recorded fact that holds entries told once: its entries and the hash of each.
type newsFact struct {
	entries []any
	keys    []string // the hash of each entry; "" for an entry that is no object, which is always told
}

// newsOf reads the recorded facts that hold entries told once, by fact.
func (e *Engine) newsOf(plan *taskplanner.Plan, recorded map[string]json.RawMessage) map[string]newsFact {
	if plan == nil {
		return nil
	}
	out := map[string]newsFact{}
	for _, s := range plan.Steps {
		def, ok := e.cfg.Catalog.Lookup(s.Capability)
		if !ok || def.News == nil {
			continue
		}
		for fact, output := range s.Produces {
			raw, ok := recorded[fact]
			if _, seen := out[fact]; !ok || seen || !slices.Contains(def.News.Outputs, output) {
				continue
			}
			var entries []any
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber() // a large number is hashed as it was written
			if dec.Decode(&entries) != nil {
				continue // not a list: told as it is
			}
			n := newsFact{entries: entries, keys: make([]string, len(entries))}
			for i, entry := range entries {
				if obj, ok := entry.(map[string]any); ok {
					n.keys[i] = entryKey(def.ID, obj, def.News.Key)
				}
			}
			out[fact] = n
		}
	}
	return out
}

// entryKey is the hash of what makes an entry the same: the capability and the values of the members, in their declared order. Two outputs
// of one capability with entries of the same shape give an entry the same hash, so it is told in both or in none.
func entryKey(capability string, entry map[string]any, members []string) string {
	values := make([]any, len(members))
	for i, m := range members {
		values[i] = member(entry, m)
	}
	b, _ := json.Marshal(append([]any{capability}, values...)) // maps are written with sorted keys
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// roundOf is the standing goal whose round the run is, or "" when it is none.
func roundOf(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, runID string,
) (string, error) {
	var standing string
	err := q.QueryRowContext(ctx, `SELECT standing_id FROM robotelos_standing_slots WHERE run_id = $1 LIMIT 1`, runID).Scan(&standing)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("engine: is %s a round: %w", runID, err)
	}
	return standing, nil
}

// overlapMembers make an overlap the same overlap: both sides and the time they share. A clash is news like an entry: told once, and told
// when a side is new, such as an appointment the person added beside an item told before.
var overlapMembers = []string{"a.fact", "a.label", "a.start", "a.end", "b.fact", "b.label", "b.start", "b.end", "holder", "from", "until"}

// toldKeys are the hashes of what a round of a plan with news tells: its entries and its overlaps.
func toldKeys(news map[string]newsFact, found overlapReport) []string {
	var keys []string
	for _, n := range news {
		for _, k := range n.keys {
			if k != "" {
				keys = append(keys, k)
			}
		}
	}
	for _, o := range found.list {
		keys = append(keys, entryKey("overlap", o, overlapMembers))
	}
	return keys
}

// dropTold leaves out of the facts and overlaps what was told before, and counts the entries left out; one entry in two facts is counted
// once. A fact from which nothing is left out stays as it was recorded.
func dropTold(recorded map[string]json.RawMessage, news map[string]newsFact, found overlapReport, told map[string]bool) (map[string]json.RawMessage, overlapReport, int, error) {
	out := make(map[string]json.RawMessage, len(recorded))
	maps.Copy(out, recorded)
	before := map[string]bool{}
	for _, fact := range slices.Sorted(maps.Keys(news)) {
		n := news[fact]
		kept := []any{}
		for i, entry := range n.entries {
			if n.keys[i] != "" && told[n.keys[i]] {
				before[n.keys[i]] = true
				continue
			}
			kept = append(kept, entry)
		}
		if len(kept) == len(n.entries) {
			continue
		}
		b, err := json.Marshal(kept)
		if err != nil {
			return nil, found, 0, fmt.Errorf("engine: write what is new: %w", err)
		}
		out[fact] = b
	}
	list := []map[string]any{}
	for _, o := range found.list {
		if !told[entryKey("overlap", o, overlapMembers)] {
			list = append(list, o)
		}
	}
	found.list = list
	return out, found, len(before), nil
}

// withoutTold leaves out of the recorded facts and of the overlaps found in them what the standing goal already told, and counts the
// entries left out. Outside a round, and for a plan without news, everything stays as it is.
func (e *Engine) withoutTold(ctx context.Context, st *runState, recorded map[string]json.RawMessage, found overlapReport) (map[string]json.RawMessage, overlapReport, int, error) {
	news := e.newsOf(st.Plan, recorded)
	if len(news) == 0 {
		return recorded, found, 0, nil
	}
	standing, err := roundOf(ctx, e.cfg.DB, st.ID)
	if err != nil || standing == "" {
		return recorded, found, 0, err
	}
	told := map[string]bool{}
	rows, err := e.cfg.DB.QueryContext(ctx, `SELECT entry_key FROM robotelos_standing_told WHERE standing_id = $1 AND entry_key IN (SELECT jsonb_array_elements_text($2::jsonb))`,
		standing, jsonList(toldKeys(news, found)))
	if err != nil {
		return nil, found, 0, fmt.Errorf("engine: read what %s told: %w", standing, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, found, 0, fmt.Errorf("engine: scan what was told: %w", err)
		}
		told[k] = true
	}
	if err := rows.Err(); err != nil {
		return nil, found, 0, fmt.Errorf("engine: read what %s told: %w", standing, err)
	}
	return dropTold(recorded, news, found, told)
}

// hasNews says that a step of the plan declares news: only then does the end of a round keep what it told.
func (e *Engine) hasNews(plan *taskplanner.Plan) bool {
	if plan == nil {
		return false
	}
	for _, s := range plan.Steps {
		if def, ok := e.cfg.Catalog.Lookup(s.Capability); ok && def.News != nil {
			return true
		}
	}
	return false
}

// ReportFixed is the field of a report's result that says that the message was the fixed sentence and not a model's.
const ReportFixed = "fixed"

// fixedReport says whether the person was told in the fixed sentence, which leaves out what was found.
func fixedReport(report op) bool {
	var result map[string]any
	fixed := false
	if json.Unmarshal(report.Result, &result) == nil {
		fixed, _ = result[ReportFixed].(bool)
	}
	return fixed
}

// keepTold writes what the round told, in the transaction that completes it: the hashes of every entry of its news and of every overlap,
// from the facts it recorded, as the report was made from them. A hash that is there already stays as it was.
func (e *Engine) keepTold(ctx context.Context, tx *sql.Tx, st *runState, recorded map[string]json.RawMessage) error {
	visible := e.withoutInternal(st.Plan, recorded)
	news := e.newsOf(st.Plan, visible)
	if len(news) == 0 {
		return nil
	}
	standing, err := roundOf(ctx, tx, st.ID)
	if err != nil || standing == "" {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO robotelos_standing_told (account_id, standing_id, entry_key, run_id)
		SELECT $1, $2, k, $3 FROM jsonb_array_elements_text($4::jsonb) AS k ON CONFLICT (standing_id, entry_key) DO NOTHING`,
		st.Account, standing, st.ID, jsonList(toldKeys(news, e.overlaps(st.Plan, visible)))); err != nil {
		return fmt.Errorf("engine: keep what %s told: %w", standing, err)
	}
	return nil
}

func jsonList(keys []string) string {
	if keys == nil {
		keys = []string{}
	}
	b, _ := json.Marshal(keys)
	return string(b)
}
