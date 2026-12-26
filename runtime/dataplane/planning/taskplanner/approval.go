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

// Unattended returns the plan as a run that nobody started may carry it out, with its digest computed again: every step that has an
// effect waits for the person's yes, whether or not its capability asks for one in a run of the person, except a step whose capability
// only notifies them (ADR 0052 decision 6: unattended work is read-only unless the person said yes in advance). A capability that cat
// does not have counts as one with an effect.
func (p Plan) Unattended(cat Catalog) (Plan, error) {
	out := p
	out.Steps = slices.Clone(p.Steps)
	for i, s := range out.Steps {
		if def, ok := cat.Lookup(s.Capability); !ok || (def.Kind != KindQuery && !def.NotifyOnly) {
			out.Steps[i].Approval = true
		}
	}
	var err error
	if out.Digest, err = digest(out); err != nil {
		return Plan{}, fmt.Errorf("taskplanner: digest of the unattended plan: %w", err)
	}
	return out, nil
}
