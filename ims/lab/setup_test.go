// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"slices"
	"strings"
	"testing"
)

func TestTheServerListensWhereTheFilterRulesSay(t *testing.T) {
	want := []string{
		"ROBOTELOS_IMS_AS_LISTEN=10.0.0.8:5090",
		"ROBOTELOS_IMS_AS_HOST=robotelos-ims-as",
		"ROBOTELOS_IMS_AS_PEERS=scscf.ims.lab=10.0.0.9:6060",
		"ROBOTELOS_IMS_AS_INSECURE_UDP=true",
		"ROBOTELOS_IMS_AS_HEALTH_LISTEN=127.0.0.1:8091",
		"ROBOTELOS_IMS_AS_DRAIN=0s",
	}
	if found := serverSettings(serverHost, "10.0.0.8", "10.0.0.9", testDomain); !slices.Equal(found, want) {
		t.Errorf("settings = %q, want %q", found, want)
	}
	want[1] = "ROBOTELOS_IMS_AS_HOST=wrong.invalid"
	if found := serverSettings(wrongHost, "10.0.0.8", "10.0.0.9", testDomain); !slices.Equal(found, want) {
		t.Errorf("with the wrong name: settings = %q, want %q", found, want)
	}
}

func TestEverySubscriberHasNumbersAndAPortOfItsOwn(t *testing.T) {
	first, third := newSubscriber(profiles[0], "00101", 0), newSubscriber(profiles[2], "001001", 2)
	if first.imsi != "001010000000001" || first.number != "5550101" || first.port != 5092 {
		t.Errorf("the first subscriber is %+v", first)
	}
	if third.imsi != "001001000000003" || third.number != "5550103" || third.port != 5094 {
		t.Errorf("the third subscriber is %+v", third)
	}
}

func TestOnlyAFreshLabIsUsed(t *testing.T) {
	if err := checkFresh([]byte("[]")); err != nil {
		t.Error(err)
	}
	for answer, want := range map[string]string{
		`[{"imsi": "1"}, {"imsi": "2"}]`: "2 subscribers already",
		`[{}]`:                           "compose.yaml down --volumes",
		`[{}, {}, {}]`:                   "-f deploy/ims-lab/compose.speech.yaml",
		`null`:                           "did not list",
		`{"result": "Failed"}`:           "did not list",
		`""`:                             "did not list",
		``:                               "did not list",
	} {
		if err := checkFresh([]byte(answer)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v, want %q", answer, err, want)
		}
	}
}
