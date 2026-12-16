// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestEvidenceDistinguishesFailedMissingAndObservedChecks(t *testing.T) {
	e := NewEvidence(SIPLab)
	for _, check := range required {
		e.Record(check, true)
	}
	buf, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read(bytes.NewReader(buf))
	if err != nil || !got.Grade().Passed {
		t.Fatalf("read grade = %+v, %v", got.Grade(), err)
	}
	got.Record(AfterBToA, false)
	got.Record(AfterBToA, true)
	delete(got.Checks, AssistantRemoved)
	report := got.Grade()
	if report.Passed || len(report.Failed) != 1 || report.Failed[0] != AfterBToA ||
		len(report.Missing) != 1 || report.Missing[0] != AssistantRemoved || report.Profile != SIPLab {
		t.Fatalf("wrong verdict: %+v", report)
	}
}

func TestReadRejectsInvalidEvidence(t *testing.T) {
	for _, raw := range []string{
		`{"version":2,"profile":"sip-lab","checks":{}}`,
		`{"version":1,"profile":"unknown","checks":{}}`,
		`{"version":1,"profile":"sip-lab","checks":{"unknown":true}}`,
		`{"version":1,"profile":"sip-lab","checks":{},"raw_audio":"forbidden"}`,
		`{"version":1,"profile":"sip-lab","checks":{}} {}`,
		strings.Repeat(" ", 65537),
	} {
		if _, err := Read(strings.NewReader(raw)); err == nil {
			t.Fatal("accepted invalid evidence")
		}
	}
}

func TestAdmissionRequiresConsentAndAnnouncementEvidence(t *testing.T) {
	e := NewEvidence(SIPLab)
	for _, check := range required {
		e.Record(check, true)
	}
	if !e.Grade().Passed || e.GradeAdmission().Passed {
		t.Fatal("baseline media alone must not pass admission")
	}
	for _, check := range admissionChecks {
		e.Record(check, true)
	}
	if report := e.GradeAdmission(); !report.Passed || report.Criterion != "native-sip-admission" {
		t.Fatalf("admission verdict: %+v", report)
	}
}
