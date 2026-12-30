// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package telephony defines test evidence produced by independent media and
// signaling probes. Reports contain observations and no audio or SIP payloads.
package telephony

import (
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
}

func NewEvidence(profile Profile) Evidence {
	return Evidence{Version: evidenceVersion, Profile: profile, Checks: make(map[Check]bool)}
}

// Record records a probe result. A repeated observation cannot erase a failure.
func (e *Evidence) Record(check Check, passed bool) {
	if e.Checks == nil {
		e.Checks = make(map[Check]bool)
	}
	if previous, ok := e.Checks[check]; ok {
		passed = previous && passed
	}
	e.Checks[check] = passed
}

// Read decodes one versioned report and rejects unknown evidence fields.
func Read(r io.Reader) (Evidence, error) {
	var record Evidence
	if err := readStrict(r, 64<<10, &record); err != nil {
		return Evidence{}, fmt.Errorf("telephony evidence: %w", err)
	}
	if record.Version != evidenceVersion {
		return Evidence{}, fmt.Errorf("unsupported telephony evidence version %d", record.Version)
	}
	if record.Checks == nil {
		return Evidence{}, errors.New("telephony evidence has no checks")
	}
	switch record.Profile {
	case SIPLab, IMS, MRF, Carrier:
	default:
		return Evidence{}, errors.New("unknown telephony evidence profile")
	}
	for check := range record.Checks {
		if !slices.Contains(required, check) && !slices.Contains(admissionChecks, check) {
			return Evidence{}, fmt.Errorf("unknown telephony check %q", check)
		}
	}
	return record, nil
}

// Verdict reports failed and absent checks for the native SIP participation
// journey in the SIP lab. It makes no claim about IMS, MRF or carrier conformance.
type Verdict struct {
	Profile   Profile `json:"profile"`
	Criterion string  `json:"criterion"`
	Passed    bool    `json:"passed"`
	Failed    []Check `json:"failed,omitempty"`
	Missing   []Check `json:"missing,omitempty"`
	// NotApplicable says why the criterion does not cover the profile of the evidence. It is never a pass then.
	NotApplicable string `json:"not_applicable,omitempty"`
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
	if e.Profile != SIPLab {
		result.NotApplicable = fmt.Sprintf("the criterion covers the profile %q and not %q", SIPLab, e.Profile)
	}
	result.Passed = len(result.Missing)+len(result.Failed) == 0 && result.NotApplicable == ""
	return result
}
