// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func completeIMS(core, image string) Evidence {
	e := NewEvidence(IMS)
	digest := func(digit string) string { return "sha256:" + strings.Repeat(digit, 64) }
	e.IMSRun = &IMSRun{
		Core: core, CoreVersion: "1.0", CoreImage: digest(image),
		ASImage: digest("a"), VoiceImage: digest("b"), Fixture: digest("c"),
	}
	for _, check := range slices.Concat(required, admissionChecks, imsChecks) {
		e.Record(check, true)
	}
	return e
}

func TestIMSQualificationRequiresPinnedProfileAndBothISCDirections(t *testing.T) {
	e := completeIMS("core-a", "d")
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Read(strings.NewReader(string(raw)))
	if err != nil || !decoded.GradeIMS().Passed {
		t.Fatalf("complete IMS evidence: %+v, %v", decoded, err)
	}
	delete(e.Checks, IMSTerminating)
	e.Record(IMSFaultIsolated, false)
	v := e.GradeIMS()
	if v.Passed || !slices.Equal(v.Missing, []Check{IMSTerminating}) ||
		!slices.Equal(v.Failed, []Check{IMSFaultIsolated}) {
		t.Fatalf("incomplete or failed IMS evidence: %+v", v)
	}
	e = completeIMS("core-a", "d")
	e.IMSRun.ASImage = "latest"
	e.Profile = SIPLab
	v = e.GradeIMS()
	if v.Passed || !slices.Contains(v.Failed, "ims-evidence-profile") || !slices.Contains(v.Failed, "ims-run-metadata") {
		t.Fatalf("native SIP report with unpinned metadata: %+v", v)
	}
	e.IMSRun = nil
	if v := e.GradeIMS(); !slices.Contains(v.Missing, "ims-run-metadata") {
		t.Fatalf("missing provenance: %+v", v)
	}
}

func TestIMSPortabilityRequiresDistinctCoresAndIdenticalCommonInputs(t *testing.T) {
	a, b := completeIMS("core-a", "d"), completeIMS("core-b", "e")
	if v := GradeIMSPortability(a, b); !v.Passed || len(v.Runs) != 2 {
		t.Fatalf("expected two valid independent runs: %+v", v)
	}
	b.IMSRun.Core = " CORE-A "
	b.IMSRun.Fixture = a.IMSRun.CoreImage
	b.IMSRun.ASImage = a.IMSRun.CoreImage
	b.IMSRun.VoiceImage = a.IMSRun.CoreImage
	v := GradeIMSPortability(a, b)
	if v.Passed || !slices.Equal(v.Mismatches, []string{"independent-cores", "fixture-digest", "as-image-digest", "voice-image-digest"}) {
		t.Fatalf("expected named provenance mismatches: %+v", v)
	}
}
