// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package telephony defines test evidence produced by independent media and
// signaling probes. Reports contain observations and no audio or SIP payloads.
package telephony

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

const evidenceVersion = 1

// Profile classifies the environment in which the observations were made.
type Profile string

const (
	SIPLab  Profile = "sip-lab"
	IMS     Profile = "ims"
	MRF     Profile = "mrf"
	Carrier Profile = "carrier"
)

// Check is one independently observed condition of the SIP participation journey.
type Check string

const (
	BeforeAToB          Check = "before-human-a-to-b"
	BeforeBToA          Check = "before-human-b-to-a"
	DuringAToB          Check = "during-human-a-to-b"
	DuringBToA          Check = "during-human-b-to-a"
	AssistantToA        Check = "assistant-to-a"
	AssistantToB        Check = "assistant-to-b"
	AfterAToB           Check = "after-human-a-to-b"
	AfterBToA           Check = "after-human-b-to-a"
	AssistantRemoved    Check = "assistant-resource-removed"
	DeniedBeforeConsent Check = "no-resource-before-both-consent"
	NoticeToA           Check = "announcement-to-a"
	NoticeToB           Check = "announcement-to-b"
	DuplicateSuppressed Check = "duplicate-uses-same-reservation"
	LeaseRevoked        Check = "media-lease-revoked"
)

var required = []Check{
	BeforeAToB, BeforeBToA, DuringAToB, DuringBToA, AssistantToA, AssistantToB,
	AfterAToB, AfterBToA, AssistantRemoved,
}

var admissionChecks = []Check{DeniedBeforeConsent, NoticeToA, NoticeToB, DuplicateSuppressed, LeaseRevoked}

// Evidence holds the results of one journey. A missing check represents an
// observation that the driver did not make. False means it observed a failure.
type Evidence struct {
	Version int            `json:"version"`
	Profile Profile        `json:"profile"`
	Checks  map[Check]bool `json:"checks"`
	IMSRun  *IMSRun        `json:"ims_run,omitempty"`
}

func NewEvidence(profile Profile) Evidence {
	return Evidence{Version: evidenceVersion, Profile: profile, Checks: make(map[Check]bool)}
}

// Record records a probe result. A repeated observation cannot erase a failure.
func (e Evidence) Record(check Check, passed bool) {
	if previous, ok := e.Checks[check]; ok {
		passed = previous && passed
	}
	e.Checks[check] = passed
}

// Read decodes one versioned report and rejects unknown evidence fields.
func Read(r io.Reader) (Evidence, error) {
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return Evidence{}, fmt.Errorf("read telephony evidence: %w", err)
	}
	if len(data) > limit {
		return Evidence{}, errors.New("telephony evidence exceeds 64 KiB")
	}
	var record Evidence
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return Evidence{}, fmt.Errorf("decode telephony evidence: %w", err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return Evidence{}, errors.New("telephony evidence must contain one JSON object")
	}
	if record.Version != evidenceVersion || record.Checks == nil {
		return Evidence{}, errors.New("unsupported or incomplete telephony evidence schema")
	}
	switch record.Profile {
	case SIPLab, IMS, MRF, Carrier:
	default:
		return Evidence{}, errors.New("unknown telephony evidence profile")
	}
	for check := range record.Checks {
		if !slices.Contains(required, check) && !slices.Contains(admissionChecks, check) && !slices.Contains(imsChecks, check) {
			return Evidence{}, fmt.Errorf("unknown telephony check %q", check)
		}
	}
	return record, nil
}

// Verdict reports failed and absent checks for the native SIP participation
// journey. It makes no claim about IMS, MRF or carrier conformance.
type Verdict struct {
	Profile   Profile `json:"profile"`
	Criterion string  `json:"criterion"`
	Passed    bool    `json:"passed"`
	Failed    []Check `json:"failed,omitempty"`
	Missing   []Check `json:"missing,omitempty"`
}

func (e Evidence) Grade() Verdict {
	return e.grade("native-sip-participation", required)
}

// GradeAdmission adds scoped consent, announcement, retry and revocation
// results to the native SIP media and cleanup checks.
func (e Evidence) GradeAdmission() Verdict {
	return e.grade("native-sip-admission", slices.Concat(required, admissionChecks))
}

func (e Evidence) grade(criterion string, expected []Check) Verdict {
	result := Verdict{Profile: e.Profile, Criterion: criterion}
	for _, check := range expected {
		passed, present := e.Checks[check]
		switch {
		case !present:
			result.Missing = append(result.Missing, check)
		case !passed:
			result.Failed = append(result.Failed, check)
		}
	}
	result.Passed = len(result.Missing)+len(result.Failed) == 0
	return result
}
