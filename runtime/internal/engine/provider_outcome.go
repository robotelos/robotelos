// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// interpretOutcome maps provider evidence into the operation states already
// supported by the durable ledger. PENDING is deliberately not representable
// until the ledger gains a durable wait/correlation state.
func interpretOutcome(outcome ProviderOutcome, transportErr error) (json.RawMessage, string, string) {
	switch outcome.Status {
	case OutcomeApplied:
		if strings.TrimSpace(outcome.EvidenceReference) == "" || !json.Valid(outcome.Result) {
			return nil, "UNKNOWN", "provider APPLIED outcome lacks a valid result or evidence reference"
		}
		// A valid receipt/read-back is authoritative even if the transport also
		// reports an error (for example, the connection closed after the reply).
		return outcome.Result, "SUCCEEDED", ""
	case OutcomeNotApplied:
		reason := strings.TrimSpace(outcome.Reason)
		if reason == "" {
			return nil, "UNKNOWN", "provider NOT_APPLIED outcome has no reason"
		}
		return nil, "FAILED", reason
	case OutcomeUnknown:
		if transportErr != nil {
			return nil, "UNKNOWN", transportErr.Error()
		}
		if reason := strings.TrimSpace(outcome.Reason); reason != "" {
			return nil, "UNKNOWN", reason
		}
		return nil, "UNKNOWN", "provider could not determine whether the effect was applied"
	default:
		return nil, "UNKNOWN", fmt.Sprintf("provider returned unsupported outcome %q", outcome.Status)
	}
}

func typedOutcomeError(state, reason string) (refused bool, err error) {
	switch state {
	case "SUCCEEDED":
		return false, nil
	case "FAILED":
		return true, fmt.Errorf("%s: %w", reason, ErrRefused)
	default:
		if strings.TrimSpace(reason) == "" {
			return false, errors.New("provider outcome is unknown")
		}
		return false, errors.New(reason)
	}
}
