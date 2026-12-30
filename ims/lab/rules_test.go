// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"slices"
	"strings"
	"testing"
)

const testDomain = "ims.lab"

func testProfile(t *testing.T, rules ...rule) string {
	t.Helper()
	text, err := userDataXML(testDomain, "001010000000001", "5550101", rules)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestAProfileHasTheFormOfTheCxInterface(t *testing.T) {
	const want = `<?xml version="1.0" encoding="UTF-8"?>
<IMSSubscription>
  <PrivateID>001010000000001@ims.lab</PrivateID>
  <ServiceProfile>
    <PublicIdentity>
      <BarringIndication>0</BarringIndication>
      <Identity>sip:001010000000001@ims.lab</Identity>
    </PublicIdentity>
    <PublicIdentity>
      <BarringIndication>0</BarringIndication>
      <Identity>sip:5550101@ims.lab</Identity>
    </PublicIdentity>
    <InitialFilterCriteria>
      <Priority>2</Priority>
      <TriggerPoint>
        <ConditionTypeCNF>1</ConditionTypeCNF>
        <SPT>
          <ConditionNegated>0</ConditionNegated>
          <Group>0</Group>
          <Method>INVITE</Method>
        </SPT>
        <SPT>
          <ConditionNegated>0</ConditionNegated>
          <Group>1</Group>
          <SessionCase>1</SessionCase>
        </SPT>
      </TriggerPoint>
      <ApplicationServer>
        <ServerName>sip:robotelos-ims-as:5090</ServerName>
        <DefaultHandling>1</DefaultHandling>
      </ApplicationServer>
    </InitialFilterCriteria>
  </ServiceProfile>
</IMSSubscription>
`
	if text := testProfile(t, rule{side: terminating, server: serverURI, priority: 2, endsCall: true}); text != want {
		t.Errorf("profile:\n%s\nwant:\n%s", text, want)
	}
}

func TestTheReturnedProfileMustBeTheWrittenOne(t *testing.T) {
	written := testProfile(t, rule{side: originating, server: serverURI}, rule{side: terminating, server: serverURI, priority: 1})
	oneLine := strings.ReplaceAll(strings.ReplaceAll(written, "\n", ""), "  ", "")
	if err := checkUserData(oneLine, written); err != nil {
		t.Errorf("only the spaces differ: %v", err)
	}
	for _, change := range [][2]string{
		{"<PrivateID>0", "<PrivateID>1"},
		{"sip:5550101@", "sip:5550102@"},
		{"<BarringIndication>0", "<BarringIndication>1"},
		{"<Priority>1", "<Priority>2"},
		{"<ConditionTypeCNF>1", "<ConditionTypeCNF>0"},
		{"<ConditionNegated>0", "<ConditionNegated>1"},
		{"<Group>1", "<Group>0"},
		{"<Method>INVITE</Method>", ""},
		{"<SessionCase>1", "<SessionCase>2"},
		{":5090", ":5091"},
		{"<DefaultHandling>0", "<DefaultHandling>1"},
		{"</ServiceProfile>", "</ServiceProfile><ServiceProfile></ServiceProfile>"},
		{"</IMSSubscription>", ""},
	} {
		returned := strings.Replace(oneLine, change[0], change[1], 1)
		if err := checkUserData(returned, written); returned == oneLine || err == nil {
			t.Errorf("%q instead of %q was accepted", change[1], change[0])
		}
	}
}

func TestNoPriorityOccursTwiceInAProfile(t *testing.T) {
	for _, p := range slices.Concat(profiles, speechProfiles) {
		seen := make(map[int]bool)
		for _, r := range p.rules {
			if seen[r.priority] {
				t.Errorf("%s has the priority %d twice", p.name, r.priority)
			}
			seen[r.priority] = true
		}
	}
}
