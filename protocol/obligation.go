// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// Types and commands added by slice 1 (approvals) and slice 1b (surfaces).
const (
	TypeObligation      = "robotelos.obligation"
	TypeSurface         = "robotelos.surface"
	CmdAnswerObligation = "robotelos.answer_obligation"

	CodeStaleTarget = "stale_target"
	CodeExpired     = "expired"
)

// Obligation statuses and answer kinds.
const (
	ObligationOpen     = "open"
	ObligationAnswered = "answered"

	AnswerApprove = "approve"
	AnswerReject  = "reject"
	AnswerSelect  = "select"

	// Kinds of obligation.
	ObligationKindApproval = "approval"
	ObligationKindChoice   = "choice"
)

// Option is one answer of a choice obligation.
type Option struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// ChoiceRequest is what an agent asks a person to pick from.
type ChoiceRequest struct {
	Options []Option `json:"options"`
}

// Validate checks a choice request: two to eight options with unique ids and labels.
func (c ChoiceRequest) Validate() error {
	if len(c.Options) < 2 || len(c.Options) > 8 {
		return fmt.Errorf("a choice needs 2 to 8 options, got %d", len(c.Options))
	}
	ids, labels := map[string]bool{}, map[string]bool{}
	for _, o := range c.Options {
		if o.ID == "" || o.Label == "" {
			return errors.New("every option needs an id and a label")
		}
		if ids[o.ID] || labels[o.Label] {
			return fmt.Errorf("option %q is not unique", o.ID)
		}
		ids[o.ID], labels[o.Label] = true, true
	}
	return nil
}

// ApprovalRequest is what an agent asks a human to approve before it acts.
// The server turns it into an obligation bound to a digest of exactly this.
type ApprovalRequest struct {
	CapabilityID    string          `json:"capability_id"`
	ContractVersion string          `json:"contract_version"`
	Summary         string          `json:"summary"`
	Arguments       json.RawMessage `json:"arguments"`
}

// OpenChoice is an open choice obligation as an agent sees it when it reads a message of
// a person who may be answering it.
type OpenChoice struct {
	ObligationID string
	Version      int
	Question     string
	Options      []Option
}

// AnswerEffect is an agent's finding that a message of the person answers an open
// choice. It is not a command of the person: the server executes it only if it checks out
// (the message's sender is a responder, the obligation is still open at this version and
// the option exists), and records who and what it came from.
type AnswerEffect struct {
	ObligationID string
	Version      int
	OptionID     string
	// Label is the option as the person saw it. Only the agent uses it, to word an
	// acknowledgement; the server never reads it.
	Label string
}

// AgentTurn is one step of an agent: parts to say, an approval to ask for, or
// an outcome to report. At most one of Approval and Outcome is set.
//
// Silent is a deliberate decision to say nothing (the message was not for the
// agent, or nothing needs answering): the turn completes and no event is written.
type AgentTurn struct {
	Parts    []Part
	Silent   bool
	Approval *ApprovalRequest
	// Choice asks the person to pick one of a few options; Parts hold the question as
	// the agent wrote it. The server derives the surface from the options only.
	Choice *ChoiceRequest
	// Answers binds the triggering message to an open choice (see AnswerEffect). A turn
	// with Answers writes no message of its own unless it has Parts.
	Answers *AnswerEffect
	// Reask asks an open choice again whose question the person did not hear (ADR 0038 M9):
	// Parts hold the new question as the agent wrote it. The server checks the request, and
	// writes the question and a new version of the same obligation with the same options, or
	// nothing. It is not combined with Approval, Choice, Answers, Outcome or Silent.
	Reask *ReaskRequest
	// AsksConfirmation are the keys of the guessed values the turn's words ask the person to confirm (MessageContent.AsksConfirmation).
	// Only a plain reply carries them into its message; the question of a choice or a re-ask, an acknowledgement and an outcome drop them.
	AsksConfirmation []string
	Outcome          string // "", "succeeded" or "failed"
}

// ReaskRequest names the choice to ask again and the version the agent saw (see UnheardChoice).
type ReaskRequest struct {
	ObligationID string
	Version      int
}

// Why a choice is listed as unheard (UnheardChoice.Reason).
const (
	UnheardNotHeard   = "not_heard"   // no heard marker of the person shows the question was heard before the message
	UnheardNoQuestion = "no_question" // the choice names no question message, so no marker can show it was heard
)

// UnheardChoice is an open choice the agent raised whose question the person who just spoke
// has not heard, as the agent sees it when it reads a spoken message. The agent may ask it
// again with AgentTurn.Reask while ReasksLeft is above 0.
type UnheardChoice struct {
	ObligationID string
	Version      int
	Prompt       string
	Options      []Option
	Reason       string // UnheardNotHeard or UnheardNoQuestion
	ReasksLeft   int
}

// ApprovalDigest binds an approval to exactly what will run (proposal
// section 10): a hash of the capability, its contract version and the
// effective arguments. The environment is not part of v1 slice 1.
func ApprovalDigest(r ApprovalRequest) (string, error) {
	var args any
	if len(r.Arguments) > 0 {
		if err := json.Unmarshal(r.Arguments, &args); err != nil {
			return "", fmt.Errorf("arguments: %w", err)
		}
	}
	b, err := json.Marshal(map[string]any{
		"capability": map[string]any{"id": r.CapabilityID, "contract_version": r.ContractVersion},
		"arguments":  args,
	})
	if err != nil {
		return "", fmt.Errorf("marshal approval: %w", err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// ObligationTarget names the operation an approval is about.
type ObligationTarget struct {
	OperationRef    string `json:"operation_ref"`
	EffectiveDigest string `json:"effective_digest"`
	Summary         string `json:"summary"`
}

// Answer is a decision on an obligation.
type Answer struct {
	Kind     string `json:"kind"`
	OptionID string `json:"option_id,omitempty"` // for kind select
	Source   string `json:"source,omitempty"`    // command, ui, voice or text
	ViaEvent string `json:"via_event,omitempty"` // the message a voice or text answer came from
}

// ObligationContent is the content of a robotelos.obligation state event.
type ObligationContent struct {
	Kind       string            `json:"kind"` // approval or choice
	Options    []Option          `json:"options,omitempty"`
	Version    int               `json:"version"`
	Status     string            `json:"status"`
	RaisedBy   string            `json:"raised_by"`
	Responders []string          `json:"responders"`
	Prompt     []Part            `json:"prompt"`
	Target     *ObligationTarget `json:"target,omitempty"`
	ExpiresAt  string            `json:"expires_at,omitempty"`
	Answer     *Answer           `json:"answer,omitempty"`
	// QuestionEventID is the message in which the agent asked a choice. A choice has it, an approval does not.
	QuestionEventID string `json:"question_event_id,omitempty"`
}

// AnswerObligationTarget is the target of robotelos.answer_obligation.
type AnswerObligationTarget struct {
	ObligationID    string `json:"obligation_id"`
	ExpectedVersion int    `json:"expected_version"`
}

// AnswerObligationContent is the content of robotelos.answer_obligation.
type AnswerObligationContent struct {
	Answer        Answer `json:"answer"`
	RequestDigest string `json:"request_digest,omitempty"`
}

// SurfaceContent is the content of a robotelos.surface state event: the current
// materialized A2UI messages of one surface, a plain-text fallback, and the
// obligation it presents. Clients that cannot render the format show Fallback.
type SurfaceContent struct {
	Format       string            `json:"format"` // a2ui/1.0
	CatalogID    string            `json:"catalog_id"`
	Revision     int               `json:"revision"`
	Messages     []json.RawMessage `json:"messages"`
	Fallback     []Part            `json:"fallback"`
	ObligationID string            `json:"obligation_id,omitempty"`
	// AnchorEventID is the event the surface belongs to (what caused it), so a
	// client can show the surface next to that message.
	AnchorEventID string `json:"anchor_event_id,omitempty"`
	// Actions are the ids that the surface's buttons may send with CmdSurfaceAction (ADR 0054). Empty for the surface of an obligation,
	// whose buttons answer it.
	Actions []string `json:"actions,omitempty"`
}

// Obligation returns the current state of an obligation in the view.
func (v View) Obligation(id string) (ObligationContent, bool) {
	e, ok := v.State[StateKey{Type: TypeObligation, Key: id}]
	if !ok {
		return ObligationContent{}, false
	}
	var oc ObligationContent
	if json.Unmarshal(e.Content, &oc) != nil {
		return ObligationContent{}, false
	}
	return oc, true
}
