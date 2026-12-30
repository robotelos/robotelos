// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Bounds of a change of a fact: it is data from a trusted source, but it ends in a prompt and in a
// table, so it is short.
const (
	maxFactKey   = 80
	maxFactValue = 200
)

// FactChange is a trusted source of the application telling that a fact that a plan depends on is not
// what it was: the restaurant took the table back. It is never written from what a person or a model
// said. From may be empty (it was not known); To is what the fact is now.
type FactChange struct {
	AccountID      string
	ConversationID string
	EventID        string // the event that told it; it names the command, so a repeated delivery is one change
	Fact           string // the key of the fact, as the plan names what its steps produce
	From, To       string
}

// factPayload is how a change is kept in the command.
type factPayload struct {
	Fact string `json:"fact"`
	From string `json:"from,omitempty"`
	To   string `json:"to"`
}

// Words is what the planner is told changed, written by code from the data and never from anything
// said: the same change always reads the same.
func (p factPayload) Words() string {
	if p.From == "" {
		return fmt.Sprintf("The fact %q is now %q.", p.Fact, p.To)
	}
	return fmt.Sprintf("The fact %q was %q and is now %q.", p.Fact, p.From, p.To)
}

// RequestFactChange records the change. It does not change a run: the engine, which owns the
// progress, decides what the plan has to do about it, and refuses a fact that no step of the plan
// produces. The target is the same as that of a wish to change the plan. It connects as the
// application role, bound to the account by row level security.
func RequestFactChange(ctx context.Context, db *sql.DB, c FactChange) (ReplanReceipt, error) {
	switch {
	case c.AccountID == "" || c.ConversationID == "" || c.EventID == "":
		return ReplanReceipt{}, errors.New("engine: a change of a fact needs account, conversation and event")
	case strings.TrimSpace(c.Fact) == "" || utf8.RuneCountInString(c.Fact) > maxFactKey:
		return ReplanReceipt{}, errors.New("engine: a change of a fact names the fact, briefly")
	case c.To == "" || utf8.RuneCountInString(c.To) > maxFactValue || utf8.RuneCountInString(c.From) > maxFactValue:
		return ReplanReceipt{}, errors.New("engine: a change of a fact says what it is now, briefly")
	}
	payload, err := json.Marshal(factPayload{Fact: strings.TrimSpace(c.Fact), From: c.From, To: c.To})
	if err != nil {
		return ReplanReceipt{}, fmt.Errorf("engine: encode the change of a fact: %w", err)
	}
	sum := sha256.Sum256([]byte("fact\x1f" + c.AccountID + "\x1f" + c.ConversationID + "\x1f" + c.EventID))
	return recordChange(ctx, db, c.AccountID, c.ConversationID, "cmd_"+hex.EncodeToString(sum[:12]), "FACT_CHANGED", "", string(payload), nil, "", Owner{})
}
