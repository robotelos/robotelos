// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
)

// ApprovalRule says when a step waits for the person's yes. It is a declaration of the capability's owner and is read by code only.
type ApprovalRule string

// The rules a capability can declare.
const (
	// AskAlways: every step waits for a yes, whoever started the run. It is for what commits the person or changes something outside of
	// their own notes: a booking, an order, a message, a cancellation.
	AskAlways ApprovalRule = "ALWAYS"
	// AskUnattended: the request of the person is the yes, so a run that they started asks nothing; a run that nobody started waits for
	// one (ADR 0052 decision 6). It is for a change of what the person keeps here, which binds nobody else, sends nothing and is not final.
	AskUnattended ApprovalRule = "UNATTENDED"
	// AskNever: no run asks. It is for an effect that only tells the person something later, such as a reminder.
	AskNever ApprovalRule = "NEVER"
)

// AsksFirst says whether a step of the capability waits for the person's yes, in a run that they started or in one that nobody started
// (unattended). An ACTION that declares nothing, or something unknown, asks: a slip of its owner never sends anything.
func (d CapabilityDef) AsksFirst(unattended bool) bool {
	switch d.Approval {
	case AskNever:
		return false
	case AskUnattended:
		return unattended
	case "":
		return d.Kind != KindQuery
	default:
		return true
	}
}

// checkApproval refuses an ACTION that does not say whether it needs the person's yes, and a rule that is none.
func checkApproval(d CapabilityDef) error {
	switch d.Approval {
	case AskAlways, AskUnattended, AskNever:
		return nil
	case "":
		if d.Kind == KindQuery {
			return nil
		}
		return fmt.Errorf("an ACTION declares when it needs the person's yes: %s, %s or %s", AskAlways, AskUnattended, AskNever)
	}
	return fmt.Errorf("the approval rule %q is none of %s, %s and %s", d.Approval, AskAlways, AskUnattended, AskNever)
}

// asksFirst is AsksFirst of a capability of defs in a run of the person. Without its definition a step takes nothing from it (Compile).
func asksFirst(defs map[string]CapabilityDef, capability string) bool {
	def, ok := defs[capability]
	return ok && def.AsksFirst(false)
}

// The states of an approval: the person's yes to one step of a plan, asked for before the step
// is sent. Only an open one can be decided, and a decision is final.
const (
	ApprovalOpen       = "OPEN"
	ApprovalApproved   = "APPROVED"
	ApprovalRejected   = "REJECTED"
	ApprovalExpired    = "EXPIRED"
	ApprovalCancelled  = "CANCELLED"  // the work was stopped, or the person went on to something else
	ApprovalSuperseded = "SUPERSEDED" // what was asked is no longer what would be done
)

// The events that move an approval.
const (
	ApprovalApprove   = "APPROVE"
	ApprovalReject    = "REJECT"
	ApprovalExpire    = "EXPIRE"
	ApprovalCancel    = "CANCEL"
	ApprovalSupersede = "SUPERSEDE"
)

var approvalMoves = map[string]map[string]string{
	ApprovalApprove:   {ApprovalOpen: ApprovalApproved},
	ApprovalReject:    {ApprovalOpen: ApprovalRejected},
	ApprovalExpire:    {ApprovalOpen: ApprovalExpired},
	ApprovalSupersede: {ApprovalOpen: ApprovalSuperseded, ApprovalApproved: ApprovalSuperseded},
	// Stopping the work reaches an approval up to the moment the step is sent; an approval that is
	// approved but not yet used is still the person's to take back.
	ApprovalCancel: {ApprovalOpen: ApprovalCancelled, ApprovalApproved: ApprovalCancelled},
}

// NextApprovalState says where an event takes an approval from a state. It is pure and total:
// an event that does not fit the state is refused (ok false) and changes nothing, so that a late
// "yes" cannot undo a "no" and a second "no" is the same as the first.
func NextApprovalState(from, event string) (to string, ok bool) {
	if to, ok := approvalMoves[event][from]; ok {
		return to, true
	}
	if (event == ApprovalApprove && from == ApprovalApproved) || (event == ApprovalReject && from == ApprovalRejected) {
		return from, true // the same decision again
	}
	return "", false
}

// StepIdentity names what a step does: the capability, its version, the input and the key of the
// step, and nothing of the plan around it. A step that is the same in two plans is the same step:
// its Operation and its approval are the same, so a revised plan does not send again what was sent,
// and does not ask again what was answered. A step whose input changed is another step.
func StepIdentity(p Plan, s Step) string {
	version := ""
	for _, pin := range p.Pins {
		if pin.Capability == s.Capability {
			version = pin.Version
		}
	}
	raw, _ := json.Marshal(struct {
		Step       string          `json:"step"`
		Capability string          `json:"capability"`
		Version    string          `json:"version"`
		Input      json.RawMessage `json:"input"`
		Watch      *Watch          `json:"watch,omitempty"`
		Said       string          `json:"said,omitempty"`
	}{s.Key, s.Capability, version, compact(s.Input), s.Watch, s.Said})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ApprovalFingerprint names what an approval is for: this step, with this input, against this version
// of the capability (StepIdentity). An approval given for one fingerprint is no approval for another,
// so a step that changed after the person said yes is asked again, and a step that did not change
// is not, whatever else in the plan was revised.
func ApprovalFingerprint(p Plan, s Step) string {
	return "sha256:" + StepIdentity(p, s)
}

// Unattended returns the plan as a run that nobody started may carry it out, with its digest computed again: a step waits for the
// person's yes as its capability declares for such a run (ApprovalRule; ADR 0052 decision 6: unattended work is read-only unless the
// person said yes in advance). A capability that cat does not have counts as one that asks.
func (p Plan) Unattended(cat Catalog) (Plan, error) {
	out := p
	out.Steps = slices.Clone(p.Steps)
	for i, s := range out.Steps {
		if def, ok := cat.Lookup(s.Capability); !ok || def.AsksFirst(true) {
			out.Steps[i].Approval = true
		}
	}
	var err error
	if out.Digest, err = digest(out); err != nil {
		return Plan{}, fmt.Errorf("taskplanner: digest of the unattended plan: %w", err)
	}
	return out, nil
}
