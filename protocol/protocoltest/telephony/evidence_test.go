// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package telephony

import (
	"bytes"
	"encoding/json"
	"slices"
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
	for _, test := range []struct{ name, raw, want string }{
		{"other version", `{"version":2,"profile":"sip-lab","checks":{}}`, "unsupported telephony evidence version 2"},
		{"no checks", `{"version":1,"profile":"sip-lab"}`, "has no checks"},
		{"null checks", `{"version":1,"profile":"sip-lab","checks":null}`, "null"},
		{"unknown profile", `{"version":1,"profile":"unknown","checks":{}}`, "unknown telephony evidence profile"},
		{"unknown check", `{"version":1,"profile":"sip-lab","checks":{"unknown":true}}`, `unknown telephony check "unknown"`},
		{"unknown field", `{"version":1,"profile":"sip-lab","checks":{},"raw_audio":"forbidden"}`, `unknown field "raw_audio"`},
		{"second object", `{"version":1,"profile":"sip-lab","checks":{}} {}`, "trailing data"},
		{"profile twice", `{"version":1,"profile":"ims","profile":"sip-lab","checks":{}}`, "duplicate"},
		{"too long", strings.Repeat(" ", 65537), "exceeds 65536 bytes"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Read(strings.NewReader(test.raw)); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestNativeCriteriaApplyOnlyToTheSIPLab(t *testing.T) {
	for _, profile := range []Profile{IMS, MRF, Carrier} {
		e := NewEvidence(profile)
		for _, check := range slices.Concat(required, admissionChecks) {
			e.Record(check, true)
		}
		for _, report := range []Verdict{e.Grade(), e.GradeAdmission()} {
			if report.Passed || report.Profile != profile || !strings.Contains(report.NotApplicable, string(profile)) ||
				len(report.Failed)+len(report.Missing) != 0 {
				t.Fatalf("%s verdict: %+v", profile, report)
			}
		}
	}
}

func TestRecordOnZeroValue(t *testing.T) {
	var e Evidence
	e.Record(BeforeAToB, false)
	if report := e.Grade(); !slices.Equal(report.Failed, []Check{BeforeAToB}) {
		t.Fatalf("verdict: %+v", report)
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
