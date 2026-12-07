// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// interpretOutcome maps provider evidence into the operation states already
// supported by the durable ledger. PENDING is deliberately not representable
// until the ledger gains a durable wait/correlation state.
func interpretOutcome(outcome ProviderOutcome, transportErr error) (json.RawMessage, steps.OpState, string) {
	switch outcome.Status {
	case OutcomeApplied:
		if strings.TrimSpace(outcome.EvidenceReference) == "" || !json.Valid(outcome.Result) {
			return nil, steps.StateUnknown, "provider APPLIED outcome lacks a valid result or evidence reference"
		}
		// A valid receipt/read-back is authoritative even if the transport also
		// reports an error (for example, the connection closed after the reply).
		return outcome.Result, steps.StateSucceeded, ""
	case OutcomeNotApplied:
		reason := strings.TrimSpace(outcome.Reason)
		if reason == "" {
			return nil, steps.StateUnknown, "provider NOT_APPLIED outcome has no reason"
		}
		return nil, steps.StateFailed, reason
	case OutcomeUnknown:
		if transportErr != nil {
			return nil, steps.StateUnknown, transportErr.Error()
		}
		if reason := strings.TrimSpace(outcome.Reason); reason != "" {
			return nil, steps.StateUnknown, reason
		}
		return nil, steps.StateUnknown, "provider could not determine whether the effect was applied"
	default:
		return nil, steps.StateUnknown, fmt.Sprintf("provider returned unsupported outcome %q", outcome.Status)
	}
}

func typedOutcomeError(state steps.OpState, reason string) (refused bool, err error) {
	switch state {
	case steps.StateSucceeded:
		return false, nil
	case steps.StateFailed:
		return true, fmt.Errorf("%s: %w", reason, ErrRefused)
	default:
		if strings.TrimSpace(reason) == "" {
			return false, errors.New("provider outcome is unknown")
		}
		return false, errors.New(reason)
	}
}
