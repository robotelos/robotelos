// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"encoding/hex"
	"slices"
	"strings"
)

// IMSRun identifies the independent core and immutable qualification inputs.
// The lab driver supplies these metadata and checks from its captured run.
type IMSRun struct {
	Core        string `json:"core"`
	CoreVersion string `json:"core_version"`
	CoreImage   string `json:"core_image_digest"`
	ASImage     string `json:"as_image_digest"`
	VoiceImage  string `json:"voice_image_digest"`
	Fixture     string `json:"fixture_digest"`
}

const (
	IMSOriginating   Check = "originating-isc-invocation-and-return"
	IMSTerminating   Check = "terminating-isc-invocation-and-return"
	IMSBypass        Check = "ordinary-call-bypass"
	IMSDenied        Check = "unauthorized-participation-denied"
	IMSHangupCleanup Check = "hangup-resource-cleanup"
	IMSFaultIsolated Check = "assistant-fault-isolated-from-human-call"
)

var imsChecks = []Check{IMSOriginating, IMSTerminating, IMSBypass, IMSDenied, IMSHangupCleanup, IMSFaultIsolated}

func isDigest(value string) bool {
	raw, ok := strings.CutPrefix(value, "sha256:")
	if !ok || len(raw) != 64 || raw != strings.ToLower(raw) {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

// GradeIMS checks the declared IMS run, including real ISC evidence in both
// directions and the media and admission requirements of the SIP journey.
func (e Evidence) GradeIMS() Verdict {
	v := e.grade("ims-participation-qualification", slices.Concat(required, admissionChecks, imsChecks))
	if e.Profile != IMS {
		v.Failed = append(v.Failed, "ims-evidence-profile")
	}
	switch {
	case e.IMSRun == nil:
		v.Missing = append(v.Missing, "ims-run-metadata")
	case strings.TrimSpace(e.IMSRun.Core) == "" || strings.TrimSpace(e.IMSRun.CoreVersion) == "" ||
		!isDigest(e.IMSRun.CoreImage) || !isDigest(e.IMSRun.ASImage) || !isDigest(e.IMSRun.VoiceImage) || !isDigest(e.IMSRun.Fixture):
		v.Failed = append(v.Failed, "ims-run-metadata")
	}
	v.Passed = len(v.Failed)+len(v.Missing) == 0
	return v
}

// PortabilityVerdict keeps each core's evidence visible and lists common-profile
// mismatches independently of the observed call outcomes.
type PortabilityVerdict struct {
	Criterion  string    `json:"criterion"`
	Passed     bool      `json:"passed"`
	Mismatches []string  `json:"mismatches,omitempty"`
	Runs       []Verdict `json:"runs"`
}

// GradeIMSPortability requires two independently implemented cores using the
// same fixture definition and byte-identical AS and voice images.
func GradeIMSPortability(first, second Evidence) PortabilityVerdict {
	v := PortabilityVerdict{
		Criterion: "ims-two-core-portability",
		Runs:      []Verdict{first.GradeIMS(), second.GradeIMS()},
	}
	if a, b := first.IMSRun, second.IMSRun; a != nil && b != nil {
		if strings.EqualFold(strings.TrimSpace(a.Core), strings.TrimSpace(b.Core)) || a.CoreImage == b.CoreImage {
			v.Mismatches = append(v.Mismatches, "independent-cores")
		}
		if a.Fixture != b.Fixture {
			v.Mismatches = append(v.Mismatches, "fixture-digest")
		}
		if a.ASImage != b.ASImage {
			v.Mismatches = append(v.Mismatches, "as-image-digest")
		}
		if a.VoiceImage != b.VoiceImage {
			v.Mismatches = append(v.Mismatches, "voice-image-digest")
		}
	}
	v.Passed = v.Runs[0].Passed && v.Runs[1].Passed && len(v.Mismatches) == 0
	return v
}
