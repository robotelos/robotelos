// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"strings"
	"testing"
)

// deviceSpec is a spec whose person books on one device and thanks on another.
func deviceSpec(personal, start, then string) string {
	return `{"id":"two-devices","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},` + personal +
		`"start":{"say":"Book a table","intent":"work"` + start + `},` +
		`"branches":[{"id":"later","when":{"agent_said_contains":"Done:"},"then":` + then + `}],` +
		`"success_criteria":[{"kind":"state_equals","key":"conversations","value":"1"}],"stop_conditions":{"max_turns":3,"max_seconds":30}}`
}

// A person's later device is named on what they say there, for a personal agent (ADR 0063).
func TestAPersonalSpecNamesTheDeviceSomethingIsSaidOn(t *testing.T) {
	s, err := Decode([]byte(deviceSpec(`"personal":true,`, ``, `{"say":"Thank you","intent":"chat","device":"laptop"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if !s.Personal || s.Branches[0].Then.Device != "laptop" || s.Start.Device != "" {
		t.Errorf("decoded %+v", s)
	}
}

// With an agent that is not personal another device is another conversation of the same person, whose goals are still theirs (ADR 0065).
func TestASpecOfAnOrdinaryAgentNamesTheDeviceToo(t *testing.T) {
	s, err := Decode([]byte(deviceSpec(``, ``, `{"say":"How is it going?","intent":"status","device":"laptop"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if s.Personal || s.Branches[0].Then.Device != "laptop" {
		t.Errorf("decoded %+v", s)
	}
}

func TestADeviceThatCannotBePlayedIsRefusedWithAReason(t *testing.T) {
	for name, c := range map[string]struct{ raw, want string }{
		"on the start":  {deviceSpec(`"personal":true,`, `,"device":"laptop"`, `{"say":"Thank you","intent":"chat"}`), "start: device"},
		"not said":      {deviceSpec(`"personal":true,`, ``, `{"pause_ms":100,"device":"laptop"}`), "something said"},
		"spaces around": {deviceSpec(`"personal":true,`, ``, `{"say":"Thank you","intent":"chat","device":" laptop"}`), "no spaces"},
	} {
		_, err := Decode([]byte(c.raw))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want a reason with %q", name, err, c.want)
		}
	}
}
