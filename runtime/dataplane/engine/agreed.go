// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// What was last agreed for a run is more than what was first asked: the person answered questions and changed their mind, and only the plan
// kept that. Work that follows the run (effects.go) is told it as later answers, so that it does not offer the first values again
// (robotelos/robotelos#1009).

// maxAgreedLines bounds what is carried over: the latest lines are kept.
const maxAgreedLines = 10

// agreedSince lists, one line each and in the order they were taken up, what the person said or set for the run after it was asked: the
// words of the changes that revised its plan, the words of their answers, and the values they set directly.
func agreedSince(ctx context.Context, tx *sql.Tx, runID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT kind, reason, payload::text FROM robotelos_engine_commands
		 WHERE run_id = $1 AND status = 'APPLIED' AND (kind IN ('ANSWER', 'CHANGE') OR kind = 'REPLAN' AND outcome = 'REVISED')
		 ORDER BY created_at, command_id`, runID)
	if err != nil {
		return nil, fmt.Errorf("engine: read what was agreed for %s: %w", runID, pglock.Classify(err))
	}
	defer func() { _ = rows.Close() }()
	var lines []string
	for rows.Next() {
		var kind, reason, payload string
		if err := rows.Scan(&kind, &reason, &payload); err != nil {
			return nil, fmt.Errorf("engine: read what was agreed for %s: %w", runID, err)
		}
		lines = append(lines, agreedLines(kind, reason, []byte(payload))...)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read what was agreed for %s: %w", runID, err)
	}
	return lines[max(0, len(lines)-maxAgreedLines):], nil
}

// agreedLines are the lines of one applied command: the person's words where there are any, otherwise each value they set, by its field.
func agreedLines(kind, reason string, payload []byte) []string {
	if kind == "REPLAN" {
		return []string{reason}
	}
	var body struct {
		Words           string
		Values, Changes map[string]json.RawMessage
	}
	if json.Unmarshal(payload, &body) != nil {
		return nil
	}
	if words := strings.TrimSpace(body.Words); words != "" {
		return []string{words}
	}
	set := maps.Clone(body.Values)
	if set == nil {
		set = map[string]json.RawMessage{}
	}
	maps.Copy(set, body.Changes)
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(set)) {
		_, field, ok := strings.Cut(name, ".")
		if !ok {
			field = name
		}
		var value string
		if json.Unmarshal(set[name], &value) != nil {
			value = string(set[name])
		}
		lines = append(lines, field+": "+value)
	}
	return lines
}
